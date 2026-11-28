//go:build unix

package cache

import (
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
