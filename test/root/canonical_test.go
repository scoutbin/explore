package root_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/scoutbin/explore/internal/root"
)

func TestCanonical(t *testing.T) {
	tmp := real(t, t.TempDir())
	write(t, filepath.Join(tmp, "Src", "Util", "File.go"), "x")
	write(t, filepath.Join(tmp, "Src", "util2"), "x")
	if _, err := os.Lstat(filepath.Join(tmp, "SRC")); err != nil {
		t.Skip("file system is case-sensitive")
	}
	r, err := root.Open(tmp)
	if err != nil {
		t.Fatal(err)
	}
	testcases := []struct{ name, in, want string }{
		{"exact", "Src/Util/File.go", "Src/Util/File.go"},
		{"every component", "sRC/uTIL/fILE.GO", "Src/Util/File.go"},
		{"missing rest stays as typed", "SRC/Nope/Deep.GO", "Src/Nope/Deep.GO"},
		{"dot segments", "SRC/./Util/../UTIL2", "Src/util2"},
		{"root itself", ".", "."},
		{"empty", "", ""},
		{"outside the root", "../OTHER", "../OTHER"},
		{"absolute", filepath.Join(tmp, "SRC", "UTIL"), filepath.Join(tmp, "Src", "Util")},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := r.Canonical(filepath.FromSlash(tc.in)); got != filepath.FromSlash(tc.want) {
				t.Fatalf("Canonical(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestOpenUsesOnDiskCase(t *testing.T) {
	tmp := real(t, t.TempDir())
	want := mkdir(t, tmp, "MixedRoot")
	if _, err := os.Lstat(filepath.Join(tmp, "mixedroot")); err != nil {
		t.Skip("file system is case-sensitive")
	}
	r, err := root.Open(filepath.Join(tmp, "MIXEDROOT"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Dir != want {
		t.Fatalf("Dir = %q, want %q", r.Dir, want)
	}
}
