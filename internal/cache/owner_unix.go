//go:build unix

package cache

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// insecure reports whether the directory belongs to another user or can be
// written by group or others.
func insecure(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return info.Mode().Perm()&0o022 != 0 || !ok || int(st.Uid) != os.Getuid()
}

// restrict removes the read and search access of group and others from a
// directory that passed the check, as it holds what the cache derives from
// source files. It works on the directory it opened, never through a link, and
// checks it again, so a directory swapped in after the check is left alone.
func restrict(dir string) error {
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.IsDir() || insecure(info) {
		return fmt.Errorf("%w: %s", ErrInsecure, dir)
	}
	if info.Mode().Perm()&0o077 == 0 {
		return nil
	}
	return f.Chmod(0o700)
}
