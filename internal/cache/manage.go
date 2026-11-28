package cache

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Stats is what the cache directory holds.
type Stats struct {
	// Bytes is the size of every file in the directory.
	Bytes int64
	// Modules counts the compiled grammars and Files the parse results.
	Modules, Files int
	// Secure is whether the directory passes the check every call makes. An
	// absent directory does, because a call creates it private.
	Secure bool
}

// Inspect measures the cache directory dir without changing it or following a
// link. It does not look into a directory that fails the check, which no call
// uses.
func Inspect(dir string) (Stats, error) {
	switch err := checkPrivate(dir); {
	case errors.Is(err, fs.ErrNotExist):
		return Stats{Secure: true}, nil
	case errors.Is(err, ErrInsecure):
		return Stats{}, nil
	case err != nil:
		return Stats{}, err
	}
	st := Stats{Secure: true}
	walkFiles(dir, func(p string, size int64) {
		st.Bytes += size
		rel, _ := filepath.Rel(dir, p)
		top, _, _ := strings.Cut(rel, string(filepath.Separator))
		if strings.HasPrefix(filepath.Base(p), ".") {
			return
		}
		switch top {
		case "code":
			st.Modules++
		case "parse":
			st.Files++
		}
	})
	return st, nil
}

// Clear removes everything inside the cache directory dir and returns the bytes
// it freed. Links are removed, never followed, and a directory that fails the
// check is refused. A call that runs meanwhile misses what is gone.
func Clear(dir string) (int64, error) {
	if err := checkPrivate(dir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	var freed int64
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		var size int64
		walkFiles(p, func(_ string, n int64) { size += n })
		if err := os.RemoveAll(p); err != nil {
			return freed, err
		}
		freed += size
	}
	return freed, nil
}

// walkFiles calls fn for every regular file below root. A link or an entry that
// cannot be read is left out, and a link is not followed.
func walkFiles(root string, fn func(path string, size int64)) {
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			fn(p, info.Size())
		}
		return nil
	})
}
