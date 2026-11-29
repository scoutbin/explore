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
// check is refused. A call that runs meanwhile misses what is gone. progress,
// when set, is called with the bytes freed so far and the total as the files
// go.
func Clear(dir string, progress func(freed, total int64)) (int64, error) {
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
	type file struct {
		path string
		size int64
	}
	var files []file
	var total int64
	for _, e := range entries {
		walkFiles(filepath.Join(dir, e.Name()), func(p string, n int64) {
			files = append(files, file{p, n})
			total += n
		})
	}
	var freed int64
	for _, f := range files {
		if err := os.Remove(f.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return freed, err
		}
		freed += f.size
		if progress != nil {
			progress(freed, total)
		}
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return freed, err
		}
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
