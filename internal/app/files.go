package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/scoutbin/explore/internal/hidden"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/root"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
)

// Why a file is not read.
const (
	skipSize     = "size"
	skipEncoding = "encoding"
	skipLong     = "long-lines"
	skipBinary   = "binary"
)

// session is the root a call works in, with the file system view that cannot
// leave it.
type session struct {
	root root.Root
	fsys *walk.OSFS
}

func (a *app) open(arg string) (*session, error) {
	r, err := a.openRoot(arg)
	if err != nil {
		return nil, err
	}
	fsys, err := walk.NewOSFS(r)
	if err != nil {
		return nil, err
	}
	return &session{root: r, fsys: fsys}, nil
}

func (s *session) Close() { s.fsys.Close() }

// locate resolves a path the user typed to the path that is read, relative to
// the root, and stats it. A hidden path is reported exactly like a missing
// one, and nothing is looked up for it beyond the name checks. The hidden
// check applies to the path as typed and to where it leads, so a link to a
// hidden file is hidden too.
func (s *session) locate(arg string) (string, fs.FileInfo, error) {
	lexical, err := s.lexical(arg)
	if err != nil {
		return "", nil, s.pathError(arg, err)
	}
	if h, err := s.hidden(lexical); err != nil || h {
		return "", nil, orNoPath(arg, err)
	}
	target, err := s.root.Resolve(arg)
	if err != nil {
		return "", nil, s.pathError(arg, err)
	}
	if target != lexical {
		if h, err := s.hidden(target); err != nil || h {
			return "", nil, orNoPath(arg, err)
		}
	}
	info, err := s.fsys.Stat(fsPath(target))
	if errors.Is(err, fs.ErrNotExist) {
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

func (s *session) pathError(arg string, err error) error {
	switch {
	case errors.Is(err, root.ErrOutside):
		return &failure{code: output.CodePath, msg: fmt.Sprintf("path is outside the root: %q", arg)}
	case errors.Is(err, fs.ErrNotExist):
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
	if slices.Contains(strings.Split(rel, "/"), ".git") {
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
	return bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), "", nil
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
