package app

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
	"github.com/scoutbin/syntax/engine"
	"github.com/scoutbin/syntax/lang"
	"github.com/scoutbin/syntax/symbols"
)

// previewBytes is where the preview of a line is cut.
const previewBytes = 200

// searchSet is what a find or refs call covers: the files the paths and the
// filters leave, and what the walk saw.
type searchSet struct {
	files []walk.File
	cov   output.Coverage
}

// searchSet walks the paths given, or the whole root when there are none.
func (s *session) searchSet(paths []string, f filters) (searchSet, error) {
	scope := make([]string, 0, len(paths))
	for _, arg := range paths {
		target, _, err := s.locate(arg)
		if err != nil {
			return searchSet{}, err
		}
		scope = append(scope, target)
	}
	res, err := s.walk(f.walkOptions(scope))
	if err != nil {
		return searchSet{}, err
	}
	files := f.keep(res.Files)
	cov := coverageOf(res.Coverage)
	cov.Scanned = len(files)
	return searchSet{files: files, cov: cov}, nil
}

// skip moves files a later stage could not search from scanned to skipped.
func (c *searchSet) skip(s walk.Skipped, parse int, truncated bool) {
	c.cov.Skipped.Size += s.Size
	c.cov.Skipped.LongLines += s.LongLines
	c.cov.Skipped.Encoding += s.Encoding
	c.cov.Skipped.Parse += parse
	c.cov.Scanned -= s.Size + s.LongLines + s.Encoding + s.Gone + parse
	c.cov.Truncated = c.cov.Truncated || truncated
}

// parse returns the symbols of the file f, whose text is data. It returns nil
// for a file without a built-in language, which is text. ok is false when the
// file cannot be parsed.
func (s *session) parse(ctx context.Context, eng *engine.Engine, f walk.File, data []byte) (parsed *symbols.File, ok bool) {
	l, found := lang.ByID(f.Lang)
	if !found {
		return nil, true
	}
	res, d, err := s.extract(ctx, eng, l, text.TrimBOM(data))
	if err != nil {
		return nil, false
	}
	s.cache.Remember(f, d)
	return &res, true
}

// parseAll returns the symbols of files, which all have a built-in language,
// from the cache or by parsing them in parallel. A file that is no longer
// usable has none. skipped counts the files that stopped being text, and
// failed the files that could not be parsed.
func (s *session) parseAll(ctx context.Context, eng *engine.Engine, files []walk.File) (parsed []*symbols.File, skipped walk.Skipped, failed int, err error) {
	return parseEach(ctx, s, eng, files, func(_ walk.File, res *symbols.File) *symbols.File { return res })
}

// parseEach parses files like parseAll and keeps what reduce makes of each
// result, so that a call that needs little of every file does not hold them
// all. reduce runs on several goroutines at once. A file that is no longer
// usable or cannot be parsed has the zero value.
func parseEach[T any](ctx context.Context, s *session, eng *engine.Engine, files []walk.File, reduce func(walk.File, *symbols.File) T) (out []T, skipped walk.Skipped, failed int, err error) {
	out = make([]T, len(files))
	var done atomic.Int64
	var mu sync.Mutex
	var errs []error
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, f := range files {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() {
				s.progress.Report(done.Add(1), int64(len(files)))
				<-sem
				wg.Done()
			}()
			res, why, err := s.parseStored(ctx, eng, f)
			if res != nil {
				out[i] = reduce(f, res)
			}
			mu.Lock()
			defer mu.Unlock()
			switch why {
			case skipSize:
				skipped.Size++
			case skipEncoding:
				skipped.Encoding++
			case skipLong:
				skipped.LongLines++
			case skipBinary, skipGone:
				skipped.Gone++
			case skipParse:
				failed++
			}
			if err != nil {
				errs = append(errs, err)
			}
		}()
	}
	wg.Wait()
	s.progress.Finish()
	return out, skipped, failed, errors.Join(errs...)
}

// parseStored returns the symbols of f from the cache, or reads and parses it.
// The result is nil for a file that is no longer usable or that could not be
// parsed, and why says which.
func (s *session) parseStored(ctx context.Context, eng *engine.Engine, f walk.File) (parsed *symbols.File, why string, err error) {
	l, _ := lang.ByID(f.Lang)
	if res, ok := s.cache.Lookup(l, f); ok {
		return &res, "", nil
	}
	data, reason, err := s.loadWalked(f.Path, false)
	if err != nil || reason != "" {
		return nil, reason, err
	}
	res, d, err := s.extract(ctx, eng, l, data)
	if err != nil {
		return nil, skipParse, nil
	}
	s.cache.Remember(f, d)
	return &res, "", nil
}

// previewer reads the lines results show, each file once.
type previewer struct {
	s     *session
	files map[string]text.Lines
}

func newPreviewer(s *session) *previewer {
	return &previewer{s: s, files: map[string]text.Lines{}}
}

// line returns line n of the file at rel. A file that is gone or no longer text
// has no lines.
func (p *previewer) line(rel string, n int) ([]byte, bool, error) {
	lines, ok := p.files[rel]
	if !ok {
		data, _, err := p.s.loadWalked(rel, true)
		if err != nil {
			return nil, false, err
		}
		lines = text.NewLines(data)
		p.files[rel] = lines
	}
	line, found := lines.Line(n)
	return line, found, nil
}

// preview is the one-line preview of line n of the file at rel.
func (p *previewer) preview(rel string, n int) (string, error) {
	line, _, err := p.line(rel, n)
	if err != nil {
		return "", err
	}
	line = bytes.TrimSpace(line)
	if len(line) <= previewBytes {
		return string(line), nil
	}
	cut := previewBytes
	for cut > 0 && !utf8.RuneStart(line[cut]) {
		cut--
	}
	return string(line[:cut]) + text.CutMark, nil
}
