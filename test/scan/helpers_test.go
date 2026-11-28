package scan_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/root"
	"github.com/scoutbin/explore/internal/walk"
)

// repo writes files (path to content) into a temporary root and walks it.
func repo(t testing.TB, files map[string]string) (*walk.OSFS, []walk.File, string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for p, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := root.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := walk.NewOSFS(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fsys.Close() })
	res, err := walk.Walk(r, fsys, walk.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return fsys, res.Files, dir
}

func lines(n int, line string) string { return strings.Repeat(line+"\n", n) }
