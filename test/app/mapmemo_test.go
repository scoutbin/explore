package app_test

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// settle moves one file out of the window in which the cache does not trust a
// stat, to a time no other file has.
func settle(t testing.TB, dir, rel string, ago time.Duration) {
	t.Helper()
	old := time.Now().Add(-ago)
	if err := os.Chtimes(filepath.Join(dir, rel), old, old); err != nil {
		t.Fatal(err)
	}
}

func write(t testing.TB, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	settle(t, dir, rel, 2*time.Hour)
}

// forgetParses removes the parse results from the cache, so that a call which
// does not take its output from the memo has to recreate them.
func forgetParses(t testing.TB, cacheDir string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(cacheDir, "parse")); err != nil {
		t.Fatal(err)
	}
}

func parsed(cacheDir string) bool {
	_, err := os.Stat(filepath.Join(cacheDir, "parse"))
	return err == nil
}

func TestMapMemoIsServedForAnUnchangedRoot(t *testing.T) {
	testcases := []struct {
		name string
		args []string
	}{
		{"text", []string{"map"}},
		{"json", []string{"map", "--json"}},
		{"explicit budget", []string{"map", "--budget", "150"}},
		{"scoped", []string{"map", "sub", "--depth", "1"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixture(t, nil)
			age(t, dir)
			cacheDir := filepath.Join(t.TempDir(), "cache")
			want := run(t, dir, tc.args...)

			if got := runCached(t, dir, cacheDir, testBuild, tc.args...); got != want {
				t.Fatalf("first call differs from the uncached one:\n got %+v\nwant %+v", got, want)
			}
			forgetParses(t, cacheDir)
			if got := runCached(t, dir, cacheDir, testBuild, tc.args...); got != want {
				t.Fatalf("memoized call differs from the uncached one:\n got %+v\nwant %+v", got, want)
			}
			if parsed(cacheDir) {
				t.Error("the second call parsed files instead of taking the map from the memo")
			}
		})
	}
}

func TestMapMemoIsNeverStale(t *testing.T) {
	testcases := []struct {
		name   string
		change func(t *testing.T, dir string)
		args   []string // of the second call, when it differs from the first
		json   bool     // both calls print JSON, which shows the budget
	}{
		{"file edited", func(t *testing.T, dir string) {
			write(t, dir, "sub/b.go", "package sub\n\nfunc Renamed() int { return 1 }\n")
		}, nil, false},
		{"file added", func(t *testing.T, dir string) {
			write(t, dir, "sub/new.go", "package sub\n\nfunc Added() {}\n")
		}, nil, false},
		{"file removed", func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "sub/deep/c.go")); err != nil {
				t.Fatal(err)
			}
		}, nil, false},
		{"file grows past the size limit", func(t *testing.T, dir string) {
			write(t, dir, "notes.md", string(make([]byte, 3<<20)))
		}, nil, false},
		{"budget", func(*testing.T, string) {}, []string{"map", "--json", "--budget", "150"}, true},
		{"depth", func(*testing.T, string) {}, []string{"map", "--depth", "1"}, false},
		{"include", func(*testing.T, string) {}, []string{"map", "--include", "sub/"}, false},
		{"format", func(*testing.T, string) {}, []string{"map", "--json"}, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixture(t, nil)
			age(t, dir)
			cacheDir := filepath.Join(t.TempDir(), "cache")
			firstArgs := []string{"map"}
			if tc.json {
				firstArgs = append(firstArgs, "--json")
			}
			first := runCached(t, dir, cacheDir, testBuild, firstArgs...)
			if first.code != 0 {
				t.Fatalf("first call: %+v", first)
			}

			tc.change(t, dir)
			args := tc.args
			if args == nil {
				args = []string{"map"}
			}
			got := runCached(t, dir, cacheDir, testBuild, args...)
			if want := run(t, dir, args...); got != want {
				t.Errorf("output differs from the uncached one:\n got %+v\nwant %+v", got, want)
			}
			if got == first {
				t.Error("output is the one of the unchanged root")
			}
		})
	}
}

func TestMapMemoOfAnotherBuildIsNotUsed(t *testing.T) {
	dir := fixture(t, nil)
	age(t, dir)
	cacheDir := filepath.Join(t.TempDir(), "cache")
	runCached(t, dir, cacheDir, testBuild, "map")
	forgetParses(t, cacheDir)
	runCached(t, dir, cacheDir, "other-build", "map")
	if !parsed(cacheDir) {
		t.Fatal("a call of another build took the map from the memo")
	}
}

func TestMapMemoCorruptIsAMiss(t *testing.T) {
	testcases := []struct {
		name    string
		corrupt func(data []byte) []byte
	}{
		{"truncated", func(data []byte) []byte { return data[:len(data)/2] }},
		{"empty", func([]byte) []byte { return nil }},
		{"flipped byte", func(data []byte) []byte { data[len(data)/2] ^= 0xff; return data }},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixture(t, nil)
			age(t, dir)
			cacheDir := filepath.Join(t.TempDir(), "cache")
			want := run(t, dir, "map")
			runCached(t, dir, cacheDir, testBuild, "map")

			memos := 0
			err := filepath.WalkDir(filepath.Join(cacheDir, "memo"), func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				data, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				memos++
				return os.WriteFile(p, tc.corrupt(data), 0o600)
			})
			if err != nil || memos == 0 {
				t.Fatalf("memo files: %d, err %v", memos, err)
			}
			forgetParses(t, cacheDir)
			if got := runCached(t, dir, cacheDir, testBuild, "map"); got != want {
				t.Errorf("output differs from the uncached one:\n got %+v\nwant %+v", got, want)
			}
			if !parsed(cacheDir) {
				t.Error("a corrupt memo was served")
			}
		})
	}
}

func TestMapNoCacheLeavesTheMemoAlone(t *testing.T) {
	dir := fixture(t, nil)
	age(t, dir)
	cacheDir := filepath.Join(t.TempDir(), "cache")
	runCached(t, dir, cacheDir, testBuild, "map")
	before := snapshot(t, cacheDir)
	if len(before) == 0 {
		t.Fatal("a cached call wrote nothing")
	}

	runCached(t, dir, cacheDir, testBuild, "map", "--no-cache")
	runCached(t, dir, cacheDir, testBuild, "map", "--depth", "1", "--no-cache")
	if after := snapshot(t, cacheDir); !maps.Equal(after, before) {
		t.Fatal("--no-cache changed the cache directory")
	}
}

func TestMapMemoIsNotStoredForRecentlyChangedFiles(t *testing.T) {
	dir := fixture(t, nil)
	cacheDir := filepath.Join(t.TempDir(), "cache")
	runCached(t, dir, cacheDir, testBuild, "map")
	if _, err := os.Stat(filepath.Join(cacheDir, "memo")); err == nil {
		t.Fatal("a map was stored although its files had just changed")
	}
}
