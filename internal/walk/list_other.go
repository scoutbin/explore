//go:build !unix

package walk

import (
	"io/fs"
	"os"
)

// listDir lists the directory r. Its entries carry their stat.
func listDir(r *os.Root) (entries []fs.DirEntry, lazy bool, err error) {
	f, err := r.Open(".")
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	entries, err = f.ReadDir(-1)
	return entries, false, err
}
