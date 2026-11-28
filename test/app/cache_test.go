package app_test

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/cache"
	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/symbols"
)

const testBuild = "test-build"

// age moves the modification time of every file below dir out of the window in
// which the cache does not trust a stat.
func age(t testing.TB, dir string) {
	t.Helper()
	old := time.Now().Add(-time.Hour)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, old, old)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// snapshot is every file below dir with its content and modification time.
func snapshot(t testing.TB, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) || err == nil && d.IsDir() {
			return nil
		}
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		info, _ := d.Info()
		out[p] = string(data) + info.ModTime().String()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCachedOutputEqualsUncached(t *testing.T) {
	testcases := []struct {
		name string
		args []string
	}{
		{"map", []string{"map"}},
		{"map json", []string{"map", "--json"}},
		{"map tight budget", []string{"map", "--budget", "150"}},
		{"outline directory", []string{"outline", ".", "--depth", "2"}},
		{"outline json", []string{"outline", ".", "--depth", "2", "--json"}},
		{"outline partial file", []string{"outline", "broken.go"}},
		{"show symbol", []string{"show", "a.go#Store.Open"}},
		{"show symbol by name", []string{"show", "Helper"}},
		{"show json", []string{"show", "a.go#NewStore", "sub/b.go:1-5", "--json"}},
		{"show tight budget", []string{"show", "a.go", "--budget", "100"}},
		{"find symbols", []string{"find", "store"}},
		{"find json", []string{"find", "store", "--json"}},
		{"find fuzzy", []string{"find", "stare", "--json"}},
		{"find in a partial file", []string{"find", "ok"}},
		{"find text", []string{"find", "--text", "store"}},
		{"refs", []string{"refs", "Store"}},
		{"refs json", []string{"refs", "Open", "--json"}},
		{"refs member", []string{"refs", "Store.Open"}},
		{"refs in a partial file", []string{"refs", "Ok"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixture(t, nil)
			age(t, dir)
			cacheDir := filepath.Join(t.TempDir(), "cache")
			noCache := append(tc.args[:len(tc.args):len(tc.args)], "--no-cache")

			plain, plainNoCache := run(t, dir, tc.args...), run(t, dir, noCache...)
			testcases := []struct {
				name      string
				got, want result
			}{
				{"cold", runCached(t, dir, cacheDir, testBuild, tc.args...), plain},
				{"warm", runCached(t, dir, cacheDir, testBuild, tc.args...), plain},
				{"no-cache", runCached(t, dir, cacheDir, testBuild, noCache...), plainNoCache},
			}
			for _, tc := range testcases {
				if tc.got != tc.want {
					t.Errorf("%s differs from the uncached run:\n got %+v\nwant %+v", tc.name, tc.got, tc.want)
				}
			}
		})
	}
}

func TestNoCacheNeitherReadsNorWrites(t *testing.T) {
	dir := fixture(t, nil)
	age(t, dir)
	cacheDir := filepath.Join(t.TempDir(), "cache")
	args := []string{"outline", "a.go"}

	runCached(t, dir, cacheDir, testBuild, append(args, "--no-cache")...)
	if got := snapshot(t, cacheDir); len(got) != 0 {
		t.Fatalf("--no-cache wrote %d files", len(got))
	}

	runCached(t, dir, cacheDir, testBuild, args...)
	before := snapshot(t, cacheDir)
	if len(before) == 0 {
		t.Fatal("a cached call wrote nothing")
	}
	runCached(t, dir, cacheDir, testBuild, "outline", "sub", "--no-cache")
	if after := snapshot(t, cacheDir); !maps.Equal(after, before) {
		t.Fatal("--no-cache changed the cache directory")
	}

	plant(t, dir, cacheDir)
	testcases := []struct {
		name   string
		build  string
		args   []string
		cached bool
	}{
		{"cache is read", testBuild, args, true},
		{"no-cache does not read", testBuild, append(args, "--no-cache"), false},
		{"another build does not read", "other-build", args, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			out := runCached(t, dir, cacheDir, tc.build, tc.args...).stdout
			if got := strings.Contains(out, "Planted"); got != tc.cached {
				t.Fatalf("planted entry shown = %v, want %v:\n%s", got, tc.cached, out)
			}
		})
	}
}

// plant replaces the cached result of a.go with one that names a symbol Planted.
func plant(t *testing.T, dir, cacheDir string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "a.go"))
	if err != nil {
		t.Fatal(err)
	}
	l, _ := lang.ByID("go")
	c, err := cache.Open(cache.Config{Dir: cacheDir, Root: dir, Build: testBuild})
	if err != nil {
		t.Fatal(err)
	}
	c.Put(l, cache.Sum(data), symbols.File{Symbols: []symbols.Symbol{{Kind: symbols.Function, Name: "Planted", StartLine: 1, EndLine: 1}}})
}

func TestEditOfSameSizeChangesOutput(t *testing.T) {
	testcases := []struct {
		name string
		// edit rewrites the file with content of the same size.
		edit func(t *testing.T, path string, info os.FileInfo)
	}{
		{"right after the previous call", func(t *testing.T, path string, _ os.FileInfo) {
			rewrite(t, path)
		}},
		{"modification time restored", func(t *testing.T, path string, info os.FileInfo) {
			if runtime.GOOS == "windows" {
				t.Skip("no change time to tell the edit")
			}
			rewrite(t, path)
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixture(t, nil)
			age(t, dir)
			cacheDir := filepath.Join(t.TempDir(), "cache")
			path := filepath.Join(dir, "sub", "deep", "c.go")
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			before := runCached(t, dir, cacheDir, testBuild, "outline", "sub/deep/c.go").stdout
			runCached(t, dir, cacheDir, testBuild, "outline", "sub/deep/c.go")

			tc.edit(t, path, info)
			after := runCached(t, dir, cacheDir, testBuild, "outline", "sub/deep/c.go").stdout
			if after == before || !strings.Contains(after, "Peed") {
				t.Fatalf("outline did not follow the edit:\n%s", after)
			}
		})
	}
}

func rewrite(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "Deep", "Peed", 1)
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCacheDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits do not apply")
	}
	t.Run("created private", func(t *testing.T) {
		dir := fixture(t, nil)
		cacheDir := filepath.Join(t.TempDir(), "xdg", "explore")
		runCached(t, dir, cacheDir, testBuild, "outline", "a.go")
		info, err := os.Stat(cacheDir)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("cache directory has mode %o, want 700", info.Mode().Perm())
		}
	})
	t.Run("writable by others is ignored with one warning", func(t *testing.T) {
		dir := fixture(t, nil)
		cacheDir := t.TempDir()
		if err := os.Chmod(cacheDir, 0o777); err != nil {
			t.Fatal(err)
		}
		want := run(t, dir, "outline", "a.go")
		got := runCached(t, dir, cacheDir, testBuild, "outline", "a.go")
		if got.stdout != want.stdout || got.code != want.code {
			t.Fatalf("output changed:\n got %+v\nwant %+v", got, want)
		}
		if strings.Count(got.stderr, "\n") != 1 || !strings.HasPrefix(got.stderr, "warning: cache ignored: ") {
			t.Fatalf("want one warning line, got %q", got.stderr)
		}
		if files := snapshot(t, cacheDir); len(files) != 0 {
			t.Fatalf("an insecure cache directory was written to: %v", files)
		}
	})
}
