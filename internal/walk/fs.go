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
	dir, base := path.Split(name)
	if dir == "" || !fs.ValidPath(name) {
		return o.fsys.Open(name)
	}
	h, err := o.dirs.acquire(dir[:len(dir)-1])
	if err != nil {
		return o.fsys.Open(name)
	}
	defer o.dirs.release(h)
	if f, err := h.root.Open(base); err == nil {
		return f, nil
	}
	return o.fsys.Open(name)
}

func (o *OSFS) ReadDir(name string) ([]fs.DirEntry, error) {
	return o.fsys.(fs.ReadDirFS).ReadDir(name)
}

func (o *OSFS) Stat(name string) (fs.FileInfo, error) { return o.fsys.(fs.StatFS).Stat(name) }

func (o *OSFS) Resolve(rel string) (string, error) { return o.root.Resolve(rel) }
