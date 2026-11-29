package cache_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/scoutbin/explore/internal/cache"
)

func TestInspectCounts(t *testing.T) {
	dir := t.TempDir()
	seed := open(t, dir, build)
	seed.Put(goLang(t), cache.Sum([]byte("a")), sample())
	seed.Put(goLang(t), cache.Sum([]byte("b")), sample())
	seed.Remember(file("a.go"), cache.Sum([]byte("a")))
	code, err := seed.CompiledDir()
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(code, "module"), []byte("compiled"))
	write(t, filepath.Join(code, ".renewed"), nil)
	write(t, filepath.Join(dir, "parse", ".tmp-1"), []byte("partial"))
	seed.Close()

	got, err := cache.Inspect(dir)
	if err != nil {
		t.Fatal(err)
	}
	var bytes int64
	for _, p := range files(t, dir) {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		bytes += info.Size()
	}
	if want := (cache.Stats{Bytes: bytes, Modules: 1, Files: 2, Secure: true}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestInspectAndClearOfADirectoryThatIsNotPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links and permission bits need privileges or do not apply")
	}
	testcases := []struct {
		name string
		make func(t *testing.T, base string) string
	}{
		{"writable by others", func(t *testing.T, base string) string {
			dir := filepath.Join(base, "cache")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, "keep"), []byte("x"))
			return chmod(t, dir, 0o777)
		}},
		{"a link to a directory", func(t *testing.T, base string) string {
			target := filepath.Join(base, "target")
			if err := os.Mkdir(target, 0o700); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(target, "keep"), []byte("x"))
			link := filepath.Join(base, "cache")
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			return link
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := tc.make(t, t.TempDir())
			st, err := cache.Inspect(dir)
			if err != nil || st != (cache.Stats{}) {
				t.Errorf("Inspect = %+v, %v, want no stats and a failed check", st, err)
			}
			freed, err := cache.Clear(dir, nil)
			if !errors.Is(err, cache.ErrInsecure) || freed != 0 {
				t.Errorf("Clear = %d, %v, want ErrInsecure", freed, err)
			}
			if got := files(t, dir); len(got) != 1 {
				t.Errorf("files after Clear: %v", got)
			}
		})
	}
}

func TestClearDoesNotFollowLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges")
	}
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(filepath.Join(outside, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(outside, "sub", "keep"), []byte("outside"))

	dir := filepath.Join(base, "cache")
	seed := open(t, dir, build)
	seed.Put(goLang(t), cache.Sum([]byte("a")), sample())
	for name, target := range map[string]string{"link-to-dir": outside, "link-to-file": filepath.Join(outside, "sub", "keep")} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	want := int64(0)
	for _, p := range entries(t, dir) {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		want += info.Size()
	}

	freed, err := cache.Clear(dir, nil)
	if err != nil || freed != want {
		t.Fatalf("Clear = %d, %v, want %d freed", freed, err, want)
	}
	left, err := os.ReadDir(dir)
	if err != nil || len(left) != 0 {
		t.Errorf("left in the cache directory: %v, %v", left, err)
	}
	if data, err := os.ReadFile(filepath.Join(outside, "sub", "keep")); err != nil || string(data) != "outside" {
		t.Errorf("a file outside the cache was touched: %q, %v", data, err)
	}
}
