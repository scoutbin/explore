//go:build !unix

package cache

import "io/fs"

// Permission bits and owners do not describe access on these systems. The
// directory lies in the per-user cache location.
func insecure(fs.FileInfo) bool { return false }

func restrict(string) error { return nil }
