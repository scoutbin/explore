package app_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// cacheFixture is a repository with a file named like the command, which the
// command must win over.
func cacheFixture(t *testing.T) string {
	t.Helper()
	return fixture(t, files{"cache": "plain text\n"})
}

// fill runs a call that stores parse results and compiled grammars.
func fill(t *testing.T, dir, cacheDir string) {
	t.Helper()
	if got := runCached(t, dir, cacheDir, testBuild, "outline", "a.go"); got.code != 0 {
		t.Fatalf("outline failed: %+v", got)
	}
}

// sizeOf is the size of every file below dir.
func sizeOf(t *testing.T, dir string) int64 {
	t.Helper()
	var n int64
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		n += info.Size()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

type infoResult struct {
	Path    string `json:"path"`
	Bytes   int64  `json:"bytes"`
	Limit   int64  `json:"limit"`
	Modules int    `json:"modules"`
	Files   int    `json:"files"`
	Secure  bool   `json:"secure"`
}

func cacheInfoJSON(t *testing.T, dir, cacheDir string) infoResult {
	t.Helper()
	got := runCached(t, dir, cacheDir, testBuild, "cache", "info", "--json")
	if got.code != 0 || got.stderr != "" {
		t.Fatalf("cache info failed: %+v", got)
	}
	validate(t, schema(t), got.stdout)
	doc := parse(t, got.stdout)
	if len(doc.Results) != 1 {
		t.Fatalf("want one result, got %s", got.stdout)
	}
	var res infoResult
	if err := json.Unmarshal(doc.Results[0], &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func TestCacheInfo(t *testing.T) {
	testcases := []struct {
		name  string
		setup func(t *testing.T, dir, cacheDir string)
		// check judges the report against the directory it describes.
		check func(t *testing.T, cacheDir string, got infoResult)
		text  []string
	}{
		{
			name:  "a cache that was never created is empty",
			setup: func(*testing.T, string, string) {},
			check: func(t *testing.T, cacheDir string, got infoResult) {
				if got.Bytes != 0 || got.Modules != 0 || got.Files != 0 || !got.Secure {
					t.Errorf("want an empty secure cache, got %+v", got)
				}
				if _, err := os.Stat(cacheDir); !os.IsNotExist(err) {
					t.Errorf("info created the cache directory: %v", err)
				}
			},
			text: []string{"size: 0 bytes of 536870912", "modules: 0", "files: 0", "secure: yes"},
		},
		{
			name:  "a populated cache",
			setup: fill,
			check: func(t *testing.T, cacheDir string, got infoResult) {
				if want := sizeOf(t, cacheDir); got.Bytes != want {
					t.Errorf("bytes = %d, want the %d the files hold", got.Bytes, want)
				}
				if got.Files != 1 || got.Modules == 0 || !got.Secure {
					t.Errorf("want one parse result, some modules and a secure cache, got %+v", got)
				}
			},
			text: []string{"files: 1", "secure: yes"},
		},
		{
			name: "a directory others can write to",
			setup: func(t *testing.T, dir, cacheDir string) {
				if runtime.GOOS == "windows" {
					t.Skip("permission bits do not apply")
				}
				if err := os.Mkdir(cacheDir, 0o777); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(cacheDir, 0o777); err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(cacheDir, "planted"), "x")
			},
			check: func(t *testing.T, _ string, got infoResult) {
				if got.Secure || got.Files != 0 || got.Bytes != 0 {
					t.Errorf("want an insecure cache that is not looked into, got %+v", got)
				}
			},
			text: []string{"secure: no"},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := cacheFixture(t)
			cacheDir := filepath.Join(t.TempDir(), "explore")
			tc.setup(t, dir, cacheDir)
			got := cacheInfoJSON(t, dir, cacheDir)
			if got.Path != cacheDir || got.Limit != 512<<20 {
				t.Errorf("path and limit = %q, %d", got.Path, got.Limit)
			}
			tc.check(t, cacheDir, got)

			plain := runCached(t, dir, cacheDir, testBuild, "cache", "info")
			if plain.code != 0 || plain.stderr != "" || !strings.HasPrefix(plain.stdout, "path: "+cacheDir+"\n") {
				t.Fatalf("text output: %+v", plain)
			}
			for _, line := range tc.text {
				if !strings.Contains(plain.stdout, line+"\n") {
					t.Errorf("text output lacks %q:\n%s", line, plain.stdout)
				}
			}
		})
	}
}

func TestCacheClear(t *testing.T) {
	dir := cacheFixture(t)
	cacheDir := filepath.Join(t.TempDir(), "explore")
	want := runCached(t, dir, cacheDir, testBuild, "outline", "a.go")
	before := cacheInfoJSON(t, dir, cacheDir)

	got := runCached(t, dir, cacheDir, testBuild, "cache", "clear", "--json")
	if got.code != 0 || got.stderr != "" {
		t.Fatalf("cache clear failed: %+v", got)
	}
	validate(t, schema(t), got.stdout)
	var doc struct {
		Command string `json:"command"`
		Results []struct {
			Path  string `json:"path"`
			Freed int64  `json:"freed"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Command != "cache" || len(doc.Results) != 1 || doc.Results[0].Path != cacheDir || doc.Results[0].Freed != before.Bytes {
		t.Errorf("want %d bytes freed in %s, got %s", before.Bytes, cacheDir, got.stdout)
	}
	if left := snapshot(t, cacheDir); len(left) != 0 {
		t.Errorf("files left after clear: %v", left)
	}
	if info, err := os.Stat(cacheDir); err != nil || info.Mode().Perm() != 0o700 && runtime.GOOS != "windows" {
		t.Errorf("the cache directory is not kept private: %v, %v", info, err)
	}

	if again := runCached(t, dir, cacheDir, testBuild, "outline", "a.go"); again != want {
		t.Errorf("output after clear differs:\n got %+v\nwant %+v", again, want)
	}

	t.Run("an absent cache has nothing to clear", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "explore")
		got := runCached(t, dir, missing, testBuild, "cache", "clear")
		if got.code != 0 || !strings.Contains(got.stdout, "freed: 0 bytes\n") {
			t.Errorf("got %+v", got)
		}
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Errorf("clear created the cache directory: %v", err)
		}
	})
}

func TestCacheClearStaysInsideTheCacheDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links and permission bits need privileges or do not apply")
	}
	testcases := []struct {
		name string
		// setup returns the cache directory the call is given and the file that
		// must survive it.
		setup func(t *testing.T, base string) (cacheDir, survivor string)
		// refused is whether the call fails.
		refused bool
	}{
		{
			name: "a cache directory that is a link",
			setup: func(t *testing.T, base string) (string, string) {
				target := filepath.Join(base, "target")
				if err := os.Mkdir(target, 0o700); err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(target, "keep"), "x")
				link := filepath.Join(base, "explore")
				if err := os.Symlink(target, link); err != nil {
					t.Fatal(err)
				}
				return link, filepath.Join(target, "keep")
			},
			refused: true,
		},
		{
			name: "a directory others can write to",
			setup: func(t *testing.T, base string) (string, string) {
				cacheDir := filepath.Join(base, "explore")
				if err := os.Mkdir(cacheDir, 0o700); err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(cacheDir, "keep"), "x")
				if err := os.Chmod(cacheDir, 0o777); err != nil {
					t.Fatal(err)
				}
				return cacheDir, filepath.Join(cacheDir, "keep")
			},
			refused: true,
		},
		{
			name: "links inside the cache",
			setup: func(t *testing.T, base string) (string, string) {
				outside := filepath.Join(base, "outside")
				if err := os.MkdirAll(filepath.Join(outside, "sub"), 0o700); err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(outside, "sub", "keep"), "x")
				cacheDir := filepath.Join(base, "explore")
				if err := os.Mkdir(cacheDir, 0o700); err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"parse", "code"} {
					if err := os.Symlink(outside, filepath.Join(cacheDir, name)); err != nil {
						t.Fatal(err)
					}
				}
				return cacheDir, filepath.Join(outside, "sub", "keep")
			},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := cacheFixture(t)
			cacheDir, survivor := tc.setup(t, t.TempDir())
			got := runCached(t, dir, cacheDir, testBuild, "cache", "clear", "--json")
			if tc.refused != (got.code == 2) {
				t.Fatalf("refused = %v, got %+v", tc.refused, got)
			}
			validate(t, schema(t), got.stdout)
			if tc.refused && !strings.Contains(got.stdout, `"error"`) {
				t.Errorf("want the error document, got %s", got.stdout)
			}
			if _, err := os.Stat(survivor); err != nil {
				t.Errorf("a file outside the cache was removed: %v", err)
			}
			if _, err := os.Lstat(cacheDir); err != nil {
				t.Errorf("the cache directory itself is gone: %v", err)
			}
		})
	}
}

func TestCacheClearWhileCallsRun(t *testing.T) {
	dir := cacheFixture(t)
	cacheDir := filepath.Join(t.TempDir(), "explore")
	args := [][]string{{"outline", "a.go"}, {"find", "Store"}, {"map"}}
	want := make([]result, len(args))
	for i, a := range args {
		want[i] = run(t, dir, a...)
	}

	stop := make(chan struct{})
	var clearing sync.WaitGroup
	clearing.Add(1)
	go func() {
		defer clearing.Done()
		for {
			select {
			case <-stop:
				return
			default:
				runCached(t, dir, cacheDir, testBuild, "cache", "clear")
			}
		}
	}()
	var calls sync.WaitGroup
	for i := range 4 {
		calls.Add(1)
		go func() {
			defer calls.Done()
			for range 5 {
				for j, a := range args {
					// A call may warn that it lost the cache, and must not change.
					got := runCached(t, dir, cacheDir, testBuild, a...)
					for line := range strings.Lines(got.stderr) {
						if !strings.HasPrefix(line, "warning: ") && !strings.HasPrefix(line, "-- ") {
							t.Errorf("caller %d, %v: unexpected stderr %q", i, a, line)
						}
					}
					got.stderr = want[j].stderr
					if got != want[j] {
						t.Errorf("caller %d, %v: output changed while the cache was cleared:\n got %+v\nwant %+v", i, a, got, want[j])
					}
				}
			}
		}()
	}
	calls.Wait()
	close(stop)
	clearing.Wait()
}

func TestCacheTakesOnlyItsSubcommand(t *testing.T) {
	dir := cacheFixture(t)
	testcases := []struct {
		name string
		args []string
	}{
		{"--no-cache without a subcommand", []string{"cache", "--no-cache"}},
		{"an unknown subcommand", []string{"cache", "prune"}},
		{"an extra argument", []string{"cache", "info", "extra"}},
		{"--budget", []string{"cache", "info", "--budget", "500"}},
		{"--root", []string{"cache", "info", "--root", dir}},
		{"--no-cache with a subcommand", []string{"cache", "clear", "--no-cache"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			cacheDir := filepath.Join(t.TempDir(), "explore")
			got := runCached(t, dir, cacheDir, testBuild, append(tc.args, "--json")...)
			if got.code != 2 || !strings.Contains(got.stdout, `"code":"usage"`) {
				t.Fatalf("want a usage error, got %+v", got)
			}
			validate(t, schema(t), got.stdout)
			if _, err := os.Stat(cacheDir); !os.IsNotExist(err) {
				t.Errorf("a refused call touched the cache directory: %v", err)
			}
		})
	}
}
