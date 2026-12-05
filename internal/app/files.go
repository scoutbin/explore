package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/scoutbin/explore/internal/cache"
	"github.com/scoutbin/explore/internal/hidden"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/progress"
	"github.com/scoutbin/explore/internal/root"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
	"github.com/scoutbin/syntax/engine"
	"github.com/scoutbin/syntax/lang"
	"github.com/scoutbin/syntax/symbols"
)

// Why a file is not read.
const (
	skipSize     = "size"
	skipEncoding = "encoding"
	skipLong     = "long-lines"
	skipBinary   = "binary"
	skipGone     = "gone"
	skipParse    = "parse"
)

// session is the root a call works in, with the file system view that cannot
// leave it. cache is nil when the call does not use it. compiled is the
// directory for compiled grammars, empty when they are compiled in memory.
type session struct {
	root     root.Root
	fsys     *walk.OSFS
	cache    *cache.Cache
	compiled string
	// progress shows the parsing on a terminal. It is nil elsewhere.
	progress *progress.Reporter
	// walked runs after each walk, see Deps.Walked.
	walked func()
	// extracted counts the files this call parsed, not taking from the cache.
	extracted atomic.Int64
}

func (a *app) open(opts options) (*session, error) {
	r, err := a.openRoot(opts.root)
	if err != nil {
		return nil, err
	}
	fsys, err := walk.NewOSFS(r)
	if err != nil {
		return nil, err
	}
	c := a.openCache(opts, r)
	compiled, err := c.CompiledDir()
	if err != nil {
		a.note("warning: compiled code cache ignored: %s: %v", compiled, err)
		compiled = ""
	}
	return &session{root: r, fsys: fsys, cache: c, compiled: compiled, progress: a.reporter(parsingLine), walked: a.deps.Walked}, nil
}

// openCache returns the cache of the call, or nil with a warning when the
// directory cannot be used.
func (a *app) openCache(opts options, r root.Root) *cache.Cache {
	if opts.noCache || a.deps.CacheDir == "" {
		return nil
	}
	c, err := cache.Open(cache.Config{Dir: a.deps.CacheDir, Root: r.Dir, Build: a.deps.Build})
	if err != nil {
		a.note("warning: cache ignored: %s: %v", a.deps.CacheDir, err)
		return nil
	}
	return c
}

func (s *session) Close() {
	s.cache.Close()
	s.fsys.Close()
}

// walk lists the files of the root like walk.Walk. With a cache, files whose
// stat it knows are judged without being read, and what the walk finds is kept
// for the next call.
func (s *session) walk(o walk.Options) (walk.Result, error) {
	if s.cache != nil {
		o.Known = s.cache.Known
	}
	res, err := walk.Walk(s.root, s.fsys, o)
	if err == nil {
		s.cache.Learn(res.Judged)
		if s.walked != nil {
			s.walked()
		}
	}
	return res, err
}

// extract returns the symbols of data, parsed as l, from the cache when it has
// them. The digest of data comes with them for Remember.
func (s *session) extract(ctx context.Context, eng *engine.Engine, l lang.Language, data []byte) (symbols.File, cache.Digest, error) {
	d := cache.Sum(data)
	if res, ok := s.cache.Get(l, d); ok {
		return res, d, nil
	}
	res, err := eng.Extract(ctx, l, data)
	if err == nil {
		s.extracted.Add(1)
		s.cache.Put(l, d, res)
	}
	return res, d, err
}

// locate resolves a path the user typed to the path that is read, relative to
// the root, and stats it. A hidden path is reported exactly like a missing
// one, and nothing is looked up for it beyond the name checks. The hidden
// check applies to the path as typed and to where it leads, so a link to a
// hidden file is hidden too. A name with a ':' that cannot be looked up is a
// missing path whatever the OS reports, because some file systems reject such
// a name with an error other than not-exist, and a selector is such a name.
func (s *session) locate(arg string) (string, fs.FileInfo, error) {
	canon := s.root.Canonical(arg)
	lexical, err := s.lexical(canon)
	if err != nil {
		return "", nil, s.pathError(arg, false, err)
	}
	if h, err := s.hidden(lexical); err != nil || h {
		return "", nil, orNoPath(arg, err)
	}
	colon := strings.Contains(lexical, ":")
	target, err := s.root.Resolve(canon)
	if err != nil {
		return "", nil, s.pathError(arg, colon, err)
	}
	if target != lexical {
		if h, err := s.hidden(target); err != nil || h {
			return "", nil, orNoPath(arg, err)
		}
	}
	info, err := s.fsys.Stat(fsPath(target))
	if errors.Is(err, fs.ErrNotExist) || colon && err != nil {
		return "", nil, noPath(arg)
	}
	if err != nil {
		return "", nil, err
	}
	return target, info, nil
}

func orNoPath(arg string, err error) error {
	if err != nil {
		return err
	}
	return noPath(arg)
}

func (s *session) pathError(arg string, colon bool, err error) error {
	switch {
	case errors.Is(err, root.ErrOutside):
		return &failure{code: output.CodePath, msg: fmt.Sprintf("path is outside the root: %q", arg)}
	case errors.Is(err, fs.ErrNotExist), colon:
		return noPath(arg)
	}
	return err
}

// lexical is the root-relative path as typed, with dot segments removed and
// the directory of an absolute path resolved. It is what the hidden list is
// first checked against.
func (s *session) lexical(arg string) (string, error) {
	if arg == "" {
		return "", fs.ErrNotExist
	}
	if filepath.IsAbs(arg) {
		dir, err := s.root.Resolve(filepath.Dir(arg))
		if err != nil {
			return "", err
		}
		return path.Join(dir, filepath.Base(arg)), nil
	}
	rel := path.Clean(filepath.ToSlash(arg))
	switch {
	case rel == ".":
		return "", nil
	case rel == ".." || strings.HasPrefix(rel, "../"):
		return "", root.ErrOutside
	}
	return rel, nil
}

// hidden reports whether rel is hidden or inside .git, whichever kind of path
// it is.
func (s *session) hidden(rel string) (bool, error) {
	if hidden.InGit(rel) {
		return true, nil
	}
	for _, isDir := range []bool{false, true} {
		if h, err := hidden.Check(s.root.Dir, rel, isDir); err != nil || h {
			return h, err
		}
	}
	return false, nil
}

// load reads the text of the file at rel. reason is set instead when the file
// is not text this call may use. A file with long lines is text when
// allowLong is set, for a call that cuts them.
func (s *session) load(rel string, allowLong bool) (data []byte, reason string, err error) {
	if text.BinaryName(rel) {
		return nil, skipBinary, nil
	}
	f, err := s.fsys.Open(fsPath(rel))
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err = io.ReadAll(io.LimitReader(f, text.MaxSize+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > text.MaxSize {
		return nil, skipSize, nil
	}
	switch text.Inspect(data) {
	case text.Binary:
		return nil, skipBinary, nil
	case text.Encoding:
		return nil, skipEncoding, nil
	case text.LongLines:
		if !allowLong {
			return nil, skipLong, nil
		}
	}
	return text.TrimBOM(data), "", nil
}

// loadWalked is load for a file the walk listed. One that vanished since has
// the reason skipGone, because a file may change while a call runs.
func (s *session) loadWalked(rel string, allowLong bool) ([]byte, string, error) {
	data, reason, err := s.load(rel, allowLong)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, skipGone, nil
	}
	return data, reason, err
}

func fsPath(rel string) string {
	if rel == "" {
		return "."
	}
	return rel
}

func coverageOf(c walk.Coverage) output.Coverage {
	return output.Coverage{
		Scanned:     c.Scanned,
		Skipped:     output.Skipped{Size: c.Skipped.Size, LongLines: c.Skipped.LongLines, Encoding: c.Skipped.Encoding},
		NotSearched: output.NotSearched{Ignored: c.NotSearched.Ignored, Dependency: c.NotSearched.Dependency, NestedRepo: c.NotSearched.NestedRepo},
		Truncated:   c.Truncated,
	}
}
