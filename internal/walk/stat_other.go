//go:build !linux && !darwin && !freebsd && !netbsd

package walk

import "io/fs"

// The cache manifest uses inode and change time only where the OS provides them.
func fileID(fs.FileInfo) (inode uint64, ctime int64) { return 0, 0 }
