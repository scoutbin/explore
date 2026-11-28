//go:build darwin || freebsd || netbsd

package walk

import (
	"io/fs"
	"syscall"
)

func fileID(info fs.FileInfo) (inode uint64, ctime int64) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return st.Ino, st.Ctimespec.Nano()
	}
	return 0, 0
}
