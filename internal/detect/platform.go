package detect

import (
	"path"
	"slices"
	"strings"
)

var (
	goSystems = []string{"aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos", "ios", "js", "linux",
		"nacl", "netbsd", "openbsd", "plan9", "solaris", "wasip1", "windows", "zos"}
	goArchs = []string{"386", "amd64", "amd64p32", "arm", "armbe", "arm64", "arm64be", "loong64", "mips", "mipsle",
		"mips64", "mips64le", "mips64p32", "mips64p32le", "ppc", "ppc64", "ppc64le", "riscv", "riscv64", "s390",
		"s390x", "sparc", "sparc64", "wasm"}
)

// IsPlatformFile reports whether the name of the Go file p ends in a system or
// an architecture, as in file_linux.go or file_linux_arm64.go, which limits the
// file to that build.
func IsPlatformFile(p string) bool {
	parts := strings.Split(strings.TrimSuffix(strings.TrimSuffix(path.Base(p), ".go"), "_test"), "_")
	n := len(parts)
	if n < 2 {
		return false
	}
	last := parts[n-1]
	return slices.Contains(goArchs, last) || slices.Contains(goSystems, last)
}
