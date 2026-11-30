package app_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type builtResult struct {
	Root    string         `json:"root"`
	Files   int            `json:"files"`
	Text    int            `json:"text"`
	Parsed  int            `json:"parsed"`
	Cached  int            `json:"cached"`
	Skipped map[string]int `json:"skipped"`
}

func buildJSON(t *testing.T, dir, cacheDir string, args ...string) builtResult {
	t.Helper()
	got := runCached(t, dir, cacheDir, testBuild, append([]string{"cache", "--json"}, args...)...)
	if got.code != 0 || got.stderr != "" {
		t.Fatalf("cache build failed: %+v", got)
	}
	validate(t, schema(t), got.stdout)
	doc := parse(t, got.stdout)
	if len(doc.Results) != 1 {
		t.Fatalf("want one result, got %s", got.stdout)
	}
	var res builtResult
	if err := json.Unmarshal(doc.Results[0], &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func TestCacheBuildMakesLaterCallsWarm(t *testing.T) {
	dir := fixture(t, files{"long.js": "var s = '" + strings.Repeat("x", 20000) + "';\n"})
	cacheDir := filepath.Join(t.TempDir(), "explore")

	first := buildJSON(t, dir, cacheDir)
	if want, err := filepath.EvalSymlinks(dir); err != nil || first.Root != want {
		t.Errorf("root = %q, want %q, %v", first.Root, want, err)
	}
	if first.Parsed == 0 || first.Skipped["long-lines"] != 1 {
		t.Errorf("a cold build parses files and skips the one with long lines: %+v", first)
	}
	if want := first.Files - first.Text; first.Parsed+first.Cached != want {
		t.Errorf("parsed %d + cached %d, want the %d files with a grammar", first.Parsed, first.Cached, want)
	}
	if info := cacheInfoJSON(t, dir, cacheDir); info.Files == 0 || info.Files > first.Parsed {
		t.Errorf("the cache holds %d entries after parsing %d files", info.Files, first.Parsed)
	}

	second := buildJSON(t, dir, cacheDir)
	want := first
	want.Parsed, want.Cached = 0, first.Parsed+first.Cached
	if second.Parsed != 0 || second.Cached != want.Cached || second.Files != first.Files || second.Skipped["long-lines"] != 1 {
		t.Errorf("second build = %+v, want %+v", second, want)
	}

	// The cache of the build serves later calls: they need no write, apart from
	// the memo of a map.
	notMemo := func(snap map[string]string) map[string]string {
		maps.DeleteFunc(snap, func(p string, _ string) bool {
			return strings.HasPrefix(p, filepath.Join(cacheDir, "memo")+string(filepath.Separator))
		})
		return snap
	}
	before := notMemo(snapshot(t, cacheDir))
	for _, args := range [][]string{{"find", "Store"}, {"find", "Unstore"}, {"refs", "Store"}, {"map"}} {
		cached := runCached(t, dir, cacheDir, testBuild, args...)
		uncached := runCached(t, dir, cacheDir, testBuild, append(args, "--no-cache")...)
		if cached != uncached {
			t.Errorf("%v differs from --no-cache:\n%+v\n%+v", args, cached, uncached)
		}
	}
	if after := notMemo(snapshot(t, cacheDir)); len(after) != len(before) {
		t.Errorf("calls after a build added %d cache files", len(after)-len(before))
	}
}

func TestCacheBuildPlainOutput(t *testing.T) {
	dir := fixture(t, nil)
	cacheDir := filepath.Join(t.TempDir(), "explore")
	got := runCached(t, dir, cacheDir, testBuild, "cache")
	if got.code != 0 || got.stderr != "" {
		t.Fatalf("cache build failed: %+v", got)
	}
	for _, prefix := range []string{"root: ", "files: ", "text: ", "parsed: ", "cached: ", "skipped: "} {
		if !strings.Contains(got.stdout, "\n"+prefix) && !strings.HasPrefix(got.stdout, prefix) {
			t.Errorf("output lacks %q:\n%s", prefix, got.stdout)
		}
	}
}

func TestCacheBuildLeavesHiddenFilesOut(t *testing.T) {
	baseline := buildJSON(t, fixture(t, nil), filepath.Join(t.TempDir(), "explore"))
	testcases := []struct {
		name string
		path string
	}{
		{"credential file", ".env"},
		{"nested credential file", "sub/.env.local"},
		{"private key", "id_rsa"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixture(t, files{tc.path: "package leak\n\nfunc LeakedSecret() {}\n"})
			cacheDir := filepath.Join(t.TempDir(), "explore")
			got := buildJSON(t, dir, cacheDir)
			if got.Files != baseline.Files || got.Parsed != baseline.Parsed || got.Text != baseline.Text {
				t.Errorf("a hidden file changed the counts: %+v, want %+v", got, baseline)
			}
			for _, name := range []string{"LeakedSecret", "leak"} {
				if out := runCached(t, dir, cacheDir, testBuild, "find", name); out.code != 1 || strings.Contains(out.stdout, tc.path) {
					t.Errorf("find %s: %+v", name, out)
				}
			}
		})
	}
}

func TestCacheBuildNeedsAUsableCache(t *testing.T) {
	testcases := []struct {
		name  string
		args  []string
		setup func(t *testing.T, cacheDir string) string
		want  string
	}{
		{name: "no cache directory", args: []string{"cache"}, setup: func(*testing.T, string) string { return "" }, want: "no cache directory"},
		{
			name: "cache writable by others", args: []string{"cache"}, want: "cache",
			setup: func(t *testing.T, cacheDir string) string {
				if runtime.GOOS == "windows" {
					t.Skip("the permission check is Unix only")
				}
				if err := os.Mkdir(cacheDir, 0o777); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(cacheDir, 0o777); err != nil {
					t.Fatal(err)
				}
				return cacheDir
			},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixture(t, nil)
			cacheDir := filepath.Join(t.TempDir(), "explore")
			if tc.setup != nil {
				cacheDir = tc.setup(t, cacheDir)
			}
			got := runCached(t, dir, cacheDir, testBuild, tc.args...)
			if got.code != 2 || got.stdout != "" || !strings.Contains(got.stderr, tc.want) {
				t.Errorf("got %+v, want exit 2 with %q on stderr", got, tc.want)
			}
		})
	}
}
