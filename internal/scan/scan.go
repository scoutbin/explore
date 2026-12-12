// Package scan searches the lines of walked files in parallel. Results come in
// the order of the files given whatever the worker count, and memory depends on
// the worker count and the hit caps, not on the size of the repository.
package scan

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
)

const (
	// MaxFileHits is the most hit lines kept per file.
	MaxFileHits = 10_000
	// MaxHits is the most hit lines kept in total. A search stops there.
	MaxHits = 200_000

	// batchPerWorker files are in flight per worker. A batch is searched in
	// parallel, then its results are taken in file order.
	batchPerWorker = 8
)

// Hit is a line that matched. Terms is the set of query terms the line holds,
// one bit per term. Prefix is the subset of Terms the line holds only as the
// start of a token.
type Hit struct {
	Line   int
	Terms  uint64
	Prefix uint64
}

// FileHits are the hits of one file, in line order.
type FileHits struct {
	Path string
	Hits []Hit
}

// Result is what a search found. Files holds only files with hits.
type Result struct {
	Files []FileHits
	// Skipped counts files that were searchable when walked and no longer are.
	Skipped walk.Skipped
	// Unread are those files.
	Unread []walk.File
	// Truncated is set when MaxFileHits or MaxHits dropped hits.
	Truncated bool
}

// Matcher decides which lines are hits.
type Matcher struct {
	// Needles are lower-case. A file whose text holds none of them, ignoring
	// case, has no hit and its lines are not examined, and neither is a line
	// of another file that holds none. Line must not hit such a line. No needles
	// means every line of every file is examined.
	Needles []string
	// Joined are lower-case words that also make a file a candidate when its
	// text holds one once underscores and hyphens are left out, so that a
	// word such as readfile finds read_file.
	Joined []string
	// Line returns the terms a line holds and which of them only as a prefix.
	// The terms are zero when the line is not a hit.
	Line func(line []byte) (terms, prefix uint64)
	// Index, when set, keeps the summaries by which a file that cannot hold a
	// needle is skipped unread.
	Index Index
}

// Search finds the hit lines of files, which come from a walk of fsys.
func Search(ctx context.Context, fsys fs.FS, files []walk.File, m Matcher) (Result, error) {
	found, res, err := Inspect(ctx, fsys, files, m, func(walk.File, []byte) struct{} { return struct{}{} })
	for _, f := range found {
		if len(f.Hits) > 0 {
			res.Files = append(res.Files, FileHits{Path: f.File.Path, Hits: f.Hits})
		}
	}
	return res, err
}

// Inspected is a file whose text holds a needle, with its hit lines and the
// value work made of its text.
type Inspected[T any] struct {
	File  walk.File
	Hits  []Hit
	Value T
}

// Inspect searches files like Search and, in the same read, runs work on the
// text of every file that holds a needle. work runs on several goroutines at
// once and must not keep the text. A file with a needle is returned even
// without hits. Result.Files is not set. A Matcher without Line finds no hits.
func Inspect[T any](ctx context.Context, fsys fs.FS, files []walk.File, m Matcher, work func(walk.File, []byte) T) ([]Inspected[T], Result, error) {
	var res Result
	var out []Inspected[T]
	needles, joined := toBytes(m.Needles), toBytes(m.Joined)
	total := 0
	type found struct {
		hits []Hit
		val  T
		ok   bool
	}
	sel := selector{index: m.Index, needles: needles, joined: joined}
	skipped, unread, err := each(ctx, fsys, files, sel, func(w *worker, f walk.File, data []byte) found {
		if !w.has(data, needles, joined) {
			return found{}
		}
		r := found{val: work(f, data), ok: true}
		if m.Line != nil {
			r.hits = w.lineHits(data, needles, m.Line)
		}
		return r
	}, func(f walk.File, r found) bool {
		if !r.ok {
			return true
		}
		hits := r.hits
		if len(hits) > MaxFileHits {
			hits, res.Truncated = hits[:MaxFileHits], true
		}
		room := MaxHits - total
		capped := len(hits) > room
		if capped {
			hits, res.Truncated = hits[:room], true
		}
		total += len(hits)
		out = append(out, Inspected[T]{File: f, Hits: hits, Value: r.val})
		return !capped
	})
	res.Skipped, res.Unread = skipped, unread
	return out, res, err
}

// Candidates returns the files whose text holds at least one needle, ignoring
// case, in the order they were given. Parsing only these never misses a match
// of a term whose stem is a needle.
func Candidates(ctx context.Context, fsys fs.FS, files []walk.File, needles []string) ([]walk.File, walk.Skipped, error) {
	want := toBytes(needles)
	var out []walk.File
	skipped, _, err := each(ctx, fsys, files, selector{}, func(w *worker, _ walk.File, data []byte) bool {
		return w.has(data, want, nil)
	}, func(f walk.File, ok bool) bool {
		if ok {
			out = append(out, f)
		}
		return true
	})
	return out, skipped, err
}

func toBytes(needles []string) [][]byte {
	out := make([][]byte, len(needles))
	for i, n := range needles {
		out[i] = []byte(n)
	}
	return out
}

// lineHits returns the hit lines of data. It reads one hit past MaxFileHits,
// which tells the caller that hits were dropped. With needles, only a line that
// holds one, ignoring case, is matched: a line without a needle cannot hit, by
// the rule that makes the needles select files.
func (w *worker) lineHits(data []byte, needles [][]byte, match func([]byte) (uint64, uint64)) []Hit {
	var hits []Hit
	lines := text.NewLines(data)
	for n := 1; n <= lines.Count() && len(hits) <= MaxFileHits; n++ {
		line, _ := lines.Line(n)
		if len(needles) > 0 && !w.holds(line, needles) {
			continue
		}
		if terms, prefix := match(line); terms != 0 {
			hits = append(hits, Hit{Line: n, Terms: terms, Prefix: prefix})
		}
	}
	return hits
}

// holds reports whether data holds a needle, ignoring case.
func (w *worker) holds(data []byte, needles [][]byte) bool {
	w.lower = appendLower(w.lower[:0], data)
	return slices.ContainsFunc(needles, func(n []byte) bool { return bytes.Contains(w.lower, n) })
}

// worker owns the buffers one goroutine reuses for every file.
type worker struct {
	buf   bytes.Buffer
	lower []byte
	bits  []byte
}

// selector skips the files whose summary in index says they hold none of
// needles and joined, and keeps the summary of the files it reads.
type selector struct {
	index           Index
	needles, joined [][]byte
}

// skips reports whether f cannot hold a needle, by its summary. ok is false
// when the index has no summary of f, which reading f then makes.
func (s selector) skips(f walk.File) (skip, ok bool) {
	if s.index == nil || len(s.needles) == 0 {
		return false, true
	}
	summary, ok := s.index.Summary(f)
	if !ok {
		return false, false
	}
	return !mayHold(summary, s.needles) && !mayHold(summary, s.joined), true
}

// has reports whether data holds a needle, ignoring case, or a joined word
// ignoring case, underscores and hyphens. With no needles it does.
func (w *worker) has(data []byte, needles, joined [][]byte) bool {
	if len(needles) == 0 {
		return true
	}
	if w.holds(data, needles) {
		return true
	}
	if len(joined) == 0 {
		return false
	}
	w.lower = slices.DeleteFunc(w.lower, func(c byte) bool { return c == '_' || c == '-' })
	return slices.ContainsFunc(joined, func(n []byte) bool { return bytes.Contains(w.lower, n) })
}

// appendLower lower-cases src rune by rune, as strings.ToLower does, so the
// needles a query derives from its tokens are found.
func appendLower(dst, src []byte) []byte {
	for i := 0; i < len(src); {
		if c := src[i]; c < utf8.RuneSelf {
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			dst = append(dst, c)
			i++
			continue
		}
		r, n := utf8.DecodeRune(src[i:])
		dst = utf8.AppendRune(dst, unicode.ToLower(r))
		i += n
	}
	return dst
}

type reason uint8

const (
	readable reason = iota
	// unheld is a file whose summary says it holds no needle, left unread.
	unheld
	gone
	tooBig
	notUTF8
	longLines
)

// load reads the file at name and says whether it can still be searched. The
// walk judged the file when it listed it, and a file may change after that.
func (w *worker) load(fsys fs.FS, name string) ([]byte, reason, error) {
	f, err := fsys.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, gone, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	w.buf.Reset()
	if _, err := w.buf.ReadFrom(io.LimitReader(f, text.MaxSize+1)); err != nil {
		return nil, 0, err
	}
	data := w.buf.Bytes()
	if len(data) > text.MaxSize {
		return nil, tooBig, nil
	}
	switch text.Inspect(data) {
	case text.Binary:
		return nil, gone, nil
	case text.Encoding:
		return nil, notUTF8, nil
	case text.LongLines:
		return nil, longLines, nil
	}
	return data, readable, nil
}

// each runs work on the text of every file that can still be searched, in
// parallel, and hands the values to consume in the order of files. It stops
// when consume returns false. The first read error ends the call.
func each[T any](ctx context.Context, fsys fs.FS, files []walk.File, sel selector, work func(*worker, walk.File, []byte) T, consume func(walk.File, T) bool) (walk.Skipped, []walk.File, error) {
	type outcome struct {
		val T
		why reason
	}
	var skipped walk.Skipped
	var unread []walk.File
	workers := make([]worker, max(1, min(runtime.GOMAXPROCS(0), len(files))))
	batch := len(workers) * batchPerWorker
	outs := make([]outcome, batch)
	for lo := 0; lo < len(files); lo += batch {
		if err := ctx.Err(); err != nil {
			return skipped, unread, err
		}
		chunk := files[lo:min(lo+batch, len(files))]
		var next atomic.Int64
		var failed atomic.Bool
		var wg sync.WaitGroup
		errs := make([]error, len(workers))
		for wi := range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w := &workers[wi]
				for !failed.Load() {
					i := int(next.Add(1)) - 1
					if i >= len(chunk) {
						return
					}
					skip, summarized := sel.skips(chunk[i])
					if skip {
						outs[i] = outcome{why: unheld}
						continue
					}
					data, why, err := w.load(fsys, chunk[i].Path)
					if err != nil {
						errs[wi] = err
						failed.Store(true)
						return
					}
					o := outcome{why: why}
					if why == readable {
						if !summarized {
							sel.index.Keep(chunk[i], w.summarize(data))
						}
						o.val = work(w, chunk[i], data)
					}
					outs[i] = o
				}
			}()
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			return skipped, unread, err
		}
		for i, f := range chunk {
			switch outs[i].why {
			case tooBig:
				skipped.Size++
				unread = append(unread, f)
			case gone:
				skipped.Gone++
				unread = append(unread, f)
			case notUTF8:
				skipped.Encoding++
				unread = append(unread, f)
			case longLines:
				skipped.LongLines++
				unread = append(unread, f)
			case readable:
				if !consume(f, outs[i].val) {
					return skipped, unread, nil
				}
			}
		}
		clear(outs)
	}
	return skipped, unread, nil
}
