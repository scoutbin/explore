package walk

import (
	"io/fs"
	"os"
	"path"

	"github.com/scoutbin/explore/internal/root"
)

// FS is every file access of a walk. Names are slash-separated and relative to
// the root, with "." for the root itself, as in io/fs.
type FS interface {
	fs.ReadDirFS
	fs.StatFS
	// Resolve returns the root-relative path of rel with its symlinks evaluated,
	// or an error wrapping root.ErrOutside when it leaves the root.
	Resolve(rel string) (string, error)
}

// OSFS is the FS of a directory on disk. Opens cannot leave the root, even when
// a symlink changes after Resolve. Files open relative to their directory,
// which is itself opened through the root, so a lookup is not repeated for
// every component of the path.
type OSFS struct {
	fsys fs.FS
	dir  *os.Root
	dirs *dirHandles
	root root.Root
}

// NewOSFS opens the files of r.
func NewOSFS(r root.Root) (*OSFS, error) {
	dir, err := os.OpenRoot(r.Dir)
	if err != nil {
		return nil, err
	}
	return &OSFS{fsys: dir.FS(), dir: dir, dirs: newDirHandles(dir), root: r}, nil
}

// Close releases the root directory.
func (o *OSFS) Close() error {
	o.dirs.close()
	return o.dir.Close()
}

// Open opens name below its directory handle. A name that handle refuses, such
// as a link to a sibling directory, is opened through the root, which decides
// whether it stays inside.
func (o *OSFS) Open(name string) (fs.File, error) {
	if f, ok := below(o, name, (*os.Root).Open); ok {
		return f, nil
	}
	return o.fsys.Open(name)
}

// Stat is Open's counterpart for the stat of the file the name leads to.
func (o *OSFS) Stat(name string) (fs.FileInfo, error) {
	if info, ok := below(o, name, (*os.Root).Stat); ok {
		return info, nil
	}
	return o.fsys.(fs.StatFS).Stat(name)
}

// below applies fn to the handle of the directory of name and to its last
// element. It reports false when that is not possible or fn failed, and the
// caller falls back to the root.
func below[T any](o *OSFS, name string, fn func(*os.Root, string) (T, error)) (T, bool) {
	var zero T
	dir, base := path.Split(name)
	if dir == "" || !fs.ValidPath(name) {
		return zero, false
	}
	h, err := o.dirs.acquire(dir[:len(dir)-1])
	if err != nil {
		return zero, false
	}
	defer o.dirs.release(h)
	v, err := fn(h.root, base)
	return v, err == nil
}

// ReadDir lists name below its directory handle. The entries carry the type the
// directory gives, and an entry is stat'ed only when its Info is asked for, so
// that an entry nobody looks at costs nothing.
func (o *OSFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == "." || !fs.ValidPath(name) {
		return o.fsys.(fs.ReadDirFS).ReadDir(name)
	}
	h, err := o.dirs.acquire(name)
	if err != nil {
		return o.fsys.(fs.ReadDirFS).ReadDir(name)
	}
	defer o.dirs.release(h)
	entries, lazy, err := listDir(h.root)
	if err != nil || !lazy {
		return entries, err
	}
	for i, e := range entries {
		entries[i] = &entry{DirEntry: e, o: o, dir: name}
	}
	return entries, nil
}

// entry is a directory entry whose stat is taken, relative to the handle of its
// directory, when it is asked for.
type entry struct {
	fs.DirEntry
	o   *OSFS
	dir string
}

func (e *entry) Info() (fs.FileInfo, error) {
	h, err := e.o.dirs.acquire(e.dir)
	if err != nil {
		return nil, err
	}
	defer e.o.dirs.release(h)
	return h.root.Lstat(e.Name())
}

func (o *OSFS) Resolve(rel string) (string, error) { return o.root.Resolve(rel) }
