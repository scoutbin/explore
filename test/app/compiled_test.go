package app_test

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// codeFiles maps the compiled grammar files below cacheDir to their content.
// Files the cache keeps for itself, whose names start with a dot, are not
// grammars.
func codeFiles(t testing.TB, cacheDir string) map[string]string {
	t.Helper()
	out := snapshot(t, filepath.Join(cacheDir, "code"))
	for p := range out {
		if strings.HasPrefix(filepath.Base(p), ".") {
			delete(out, p)
		}
	}
	return out
}

// variant is a repository whose a.go the parse cache has not seen for n.
func variant(t *testing.T, n int) string {
	t.Helper()
	return fixture(t, files{"a.go": storeGo + fmt.Sprintf("\nfunc Variant%d() {}\n", n)})
}

func TestCompiledGrammars(t *testing.T) {
	args := []string{"outline", "a.go"}

	t.Run("warm output equals cold and compiles nothing", func(t *testing.T) {
		cacheDir := filepath.Join(t.TempDir(), "cache")
		cold, warm := variant(t, 1), variant(t, 2)
		want := run(t, cold, args...)
		if got := runCached(t, cold, cacheDir, testBuild, args...); got != want {
			t.Fatalf("cold output differs:\n got %+v\nwant %+v", got, want)
		}
		written := codeFiles(t, cacheDir)
		if len(written) == 0 {
			t.Fatal("no compiled grammar was written")
		}
		want = run(t, warm, args...)
		if got := runCached(t, warm, cacheDir, testBuild, args...); got != want {
			t.Fatalf("warm output differs:\n got %+v\nwant %+v", got, want)
		}
		if after := codeFiles(t, cacheDir); !maps.Equal(after, written) {
			t.Fatal("a warm call changed the compiled grammars")
		}
	})

	t.Run("builds do not share compiled grammars", func(t *testing.T) {
		cacheDir := filepath.Join(t.TempDir(), "cache")
		runCached(t, variant(t, 1), cacheDir, "build-a", args...)
		first := codeFiles(t, cacheDir)
		runCached(t, variant(t, 2), cacheDir, "build-b", args...)
		second := codeFiles(t, cacheDir)
		if len(second) != 2*len(first) {
			t.Fatalf("want a second set of compiled grammars for the other build, got %d files after %d", len(second), len(first))
		}
	})

	t.Run("a corrupt file is replaced and the output is unchanged", func(t *testing.T) {
		cacheDir := filepath.Join(t.TempDir(), "cache")
		runCached(t, variant(t, 1), cacheDir, testBuild, args...)
		corruptions := map[string]func([]byte) []byte{
			"truncated":    func(b []byte) []byte { return b[:len(b)/2] },
			"empty":        func([]byte) []byte { return nil },
			"garbage":      func(b []byte) []byte { return []byte(strings.Repeat("x", len(b))) },
			"flipped code": func(b []byte) []byte { c := append([]byte(nil), b...); c[len(c)/2] ^= 0xff; return c },
		}
		for name, corrupt := range corruptions {
			t.Run(name, func(t *testing.T) {
				for p := range codeFiles(t, cacheDir) {
					data, err := os.ReadFile(p)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, corrupt(data), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				dir := variant(t, len(name))
				want := run(t, dir, args...)
				if got := runCached(t, dir, cacheDir, testBuild, args...); got != want {
					t.Fatalf("output differs:\n got %+v\nwant %+v", got, want)
				}
				// The files are good again: a later call that must load them succeeds.
				dir = variant(t, 100+len(name))
				want = run(t, dir, args...)
				if got := runCached(t, dir, cacheDir, testBuild, args...); got != want {
					t.Fatalf("output after repair differs:\n got %+v\nwant %+v", got, want)
				}
			})
		}
	})

	t.Run("an insecure directory compiles in memory with one warning", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("permission bits do not apply")
		}
		cacheDir := filepath.Join(t.TempDir(), "cache")
		runCached(t, variant(t, 1), cacheDir, testBuild, args...)
		var codeDirs []string
		filepath.WalkDir(filepath.Join(cacheDir, "code"), func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() && filepath.Dir(p) == filepath.Join(cacheDir, "code") {
				codeDirs = append(codeDirs, p)
			}
			return nil
		})
		if len(codeDirs) != 1 {
			t.Fatalf("want one compiled directory, got %v", codeDirs)
		}
		if err := os.Chmod(codeDirs[0], 0o777); err != nil {
			t.Fatal(err)
		}
		before := codeFiles(t, cacheDir)

		dir := variant(t, 2)
		want := run(t, dir, args...)
		got := runCached(t, dir, cacheDir, testBuild, args...)
		if got.stdout != want.stdout || got.code != want.code {
			t.Fatalf("output changed:\n got %+v\nwant %+v", got, want)
		}
		if strings.Count(got.stderr, "\n") != 1 || !strings.HasPrefix(got.stderr, "warning: compiled code cache ignored: ") {
			t.Fatalf("want one warning line, got %q", got.stderr)
		}
		if after := codeFiles(t, cacheDir); !maps.Equal(after, before) {
			t.Fatal("an insecure directory was used")
		}
	})
}
