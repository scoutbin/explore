package walk

import (
	"os"
	"path"
	"sync"
)

// maxDirHandles bounds the open directory handles of an OSFS. It exceeds the
// worker count of any caller, so workers reading neighbouring files share one,
// and leaves room for the parents of their directories, so that a reopen does
// not climb the path again.
const maxDirHandles = 256

// dirHandles keeps the most recently used directories open, so that opening a
// file costs one lookup in its directory, not one per component of its path.
type dirHandles struct {
	top *os.Root

	mu    sync.Mutex
	byDir map[string]*dirHandle
	clock uint64
}

type dirHandle struct {
	root *os.Root
	dir  string
	refs int
	used uint64
	// evicted handles close when their last user lets go.
	evicted bool
}

func newDirHandles(top *os.Root) *dirHandles {
	return &dirHandles{top: top, byDir: map[string]*dirHandle{}}
}

// acquire returns the handle of dir, a validated slash-separated path below
// the root. It is opened relative to the handle of its parent, one component at
// a time through the root, so that it cannot leave the root and a lookup is not
// repeated for every component of the path.
func (d *dirHandles) acquire(dir string) (*dirHandle, error) {
	d.mu.Lock()
	if h, ok := d.byDir[dir]; ok {
		d.use(h)
		d.mu.Unlock()
		return h, nil
	}
	d.mu.Unlock()
	parent := d.top
	if above := path.Dir(dir); above != "." {
		ph, err := d.acquire(above)
		if err != nil {
			return nil, err
		}
		defer d.release(ph)
		parent = ph.root
	}
	sub, err := parent.OpenRoot(path.Base(dir))
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if h, ok := d.byDir[dir]; ok {
		sub.Close()
		d.use(h)
		return h, nil
	}
	h := &dirHandle{root: sub, dir: dir}
	d.byDir[dir] = h
	d.use(h)
	d.evict()
	return h, nil
}

func (d *dirHandles) use(h *dirHandle) {
	d.clock++
	h.used = d.clock
	h.refs++
}

func (d *dirHandles) release(h *dirHandle) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if h.refs--; h.refs == 0 && h.evicted {
		h.root.Close()
	}
}

// evict drops the least recently used handles over the bound. A handle in use
// leaves the map now and closes when its users are done.
func (d *dirHandles) evict() {
	for len(d.byDir) > maxDirHandles {
		var oldest *dirHandle
		for _, h := range d.byDir {
			if oldest == nil || h.used < oldest.used {
				oldest = h
			}
		}
		delete(d.byDir, oldest.dir)
		if oldest.refs == 0 {
			oldest.root.Close()
		} else {
			oldest.evicted = true
		}
	}
}

func (d *dirHandles) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for dir, h := range d.byDir {
		delete(d.byDir, dir)
		if h.refs == 0 {
			h.root.Close()
		} else {
			h.evicted = true
		}
	}
}
