//go:build unix

package walk

import (
	"io/fs"
	"os"
	"syscall"
)

// listDir lists the directory r without stat'ing its entries. A file opened
// through a root stats every entry it lists, so the directory is listed through
// a duplicate of its descriptor, which the root does not know. The directory
// was opened through the root, and only its entries' names and types are read
// from the duplicate. lazy is false when the entries were listed the other
// way, and carry their stat.
func listDir(r *os.Root) (entries []fs.DirEntry, lazy bool, err error) {
	f, err := r.Open(".")
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	fd, err := syscall.Dup(int(f.Fd()))
	if err != nil {
		entries, err = f.ReadDir(-1)
		return entries, false, err
	}
	syscall.CloseOnExec(fd)
	plain := os.NewFile(uintptr(fd), ".")
	defer plain.Close()
	entries, err = plain.ReadDir(-1)
	return entries, true, err
}
