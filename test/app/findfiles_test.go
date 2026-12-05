package app_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const brokenRouteGo = "package x\n\nfunc Bad( {\n"

// pathFiles are the files find --files tests add to the fixture. secret/ is
// hidden by the fixture, and a.go holds Store in its content but not its path.
var pathFiles = files{
	"internal/app/route.go": "package app\n\nfunc Route() {}\n",
	"route_test.go":         "package app\n\nfunc TestRoute() {}\n",
	"route/handler.go":      "package route\n\nfunc Handler() {}\n",
	"docs/routes.md":        "# Routes\n",
	"broken_route.go":       brokenRouteGo,
	"secret/route.go":       "package secret\n",
}

type fileHit struct {
	Ref  string `json:"ref"`
	Path string `json:"path"`
	Tier string `json:"tier"`
	Lang string `json:"lang"`
	Size int    `json:"size"`
}

func fileHits(t *testing.T, stdout string) []fileHit {
	t.Helper()
	var out []fileHit
	for _, raw := range parse(t, stdout).Results {
		var h fileHit
		if err := json.Unmarshal(raw, &h); err != nil {
			t.Fatal(err)
		}
		out = append(out, h)
	}
	return out
}

func TestFindFilesRanksPaths(t *testing.T) {
	dir := fixture(t, pathFiles)
	s := schema(t)
	testcases := []struct {
		name string
		args []string
		want []string
	}{
		{
			"whole before prefix, file name before directory, tests last among equals",
			[]string{"route"},
			[]string{"broken_route.go", "internal/app/route.go", "route_test.go", "route/handler.go", "docs/routes.md"},
		},
		{
			"a query for tests ranks them like source, after full coverage",
			[]string{"route test"},
			[]string{"route_test.go", "broken_route.go", "internal/app/route.go", "route/handler.go", "docs/routes.md"},
		},
		{
			"an include of tests ranks them like source",
			[]string{"--include", "route_test.go", "--include", "broken_route.go", "route"},
			[]string{"route_test.go", "broken_route.go"},
		},
		{"exclusion", []string{"route -handler"}, []string{"broken_route.go", "internal/app/route.go", "route_test.go", "docs/routes.md"}},
		{"lang filter", []string{"route lang:text"}, []string{"docs/routes.md"}},
		{"path filter", []string{"route path:internal/**"}, []string{"internal/app/route.go"}},
		{"--lang", []string{"--lang", "text", "route"}, []string{"docs/routes.md"}},
		{"--exclude", []string{"--exclude", "*_test.go", "--exclude", "*.md", "route"}, []string{"broken_route.go", "internal/app/route.go", "route/handler.go"}},
		{"a path argument", []string{"route", "internal"}, []string{"internal/app/route.go"}},
		{"stems", []string{"routes"}, []string{"docs/routes.md"}},
		{"content is not searched", []string{"store"}, nil},
		{"a hidden file is not listed", []string{"hidden"}, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"find", "--files", "--json", "--limit", "50"}, tc.args...)
			got := run(t, dir, args...)
			if strings.Contains(got.stdout, "secret/") {
				t.Fatalf("a hidden file is listed:\n%s", got.stdout)
			}
			if len(tc.want) == 0 {
				if got.code != 1 {
					t.Fatalf("code %d, want 1: %+v", got.code, got)
				}
				return
			}
			if got.code != 0 {
				t.Fatalf("code %d: %+v", got.code, got)
			}
			validate(t, s, got.stdout)
			var paths []string
			for _, h := range fileHits(t, got.stdout) {
				paths = append(paths, h.Path)
			}
			if !slices.Equal(paths, tc.want) {
				t.Fatalf("got %q, want %q", paths, tc.want)
			}
		})
	}
}

func TestFindFilesLists(t *testing.T) {
	dir := fixture(t, pathFiles)
	got := run(t, dir, "find", "--files", "route", "--exclude", "route/*", "--exclude", "*_test.go")
	want := fmt.Sprintf("broken_route.go go %d B\ninternal/app/route.go go %d B\ndocs/routes.md [text] %d B\n-- scanned ",
		len(brokenRouteGo), len(pathFiles["internal/app/route.go"]), len(pathFiles["docs/routes.md"]))
	if got.code != 0 || !strings.HasPrefix(got.combined(), want) {
		t.Fatalf("code %d, got\n%s\nwant prefix\n%s", got.code, got.combined(), want)
	}

	js := run(t, dir, "find", "--files", "--json", "--lang", "text", "route")
	hits := fileHits(t, js.stdout)
	if len(hits) != 1 || hits[0] != (fileHit{Ref: "docs/routes.md", Path: "docs/routes.md", Tier: "text", Size: len(pathFiles["docs/routes.md"])}) {
		t.Fatalf("got %+v", hits)
	}
}

func TestFindFilesParsesNothing(t *testing.T) {
	dir := fixture(t, pathFiles)
	got := run(t, dir, "find", "--files", "route")
	if strings.Contains(got.stdout, "[partial]") || strings.Contains(got.stdout, "parse") {
		t.Fatalf("a file was parsed:\n%s", got.stdout)
	}
	if !strings.Contains(got.stderr, "-- scanned 10 files\n") {
		t.Fatalf("coverage:\n%s", got.stderr)
	}
}

func TestFindFilesUsageErrors(t *testing.T) {
	dir := fixture(t, pathFiles)
	testcases := []struct {
		name string
		args []string
		want string
	}{
		{"a kind filter", []string{"find", "--files", "route kind:function"}, "kind: does not apply to --files"},
		{"--text", []string{"find", "--files", "--text", "route"}, "--files cannot be combined"},
		{"--regex", []string{"find", "--files", "--regex", "route"}, "--files cannot be combined"},
		{"--context", []string{"find", "--files", "--context", "1", "route"}, "--files cannot be combined"},
		{"--context 0", []string{"--files", "--context", "0", "route"}, "--files cannot be combined"},
	}
	for _, tc := range testcases {
		for _, asJSON := range []bool{false, true} {
			args := tc.args
			if asJSON {
				args = append([]string{"--json"}, args...)
			}
			t.Run(fmt.Sprint(tc.name, asJSON), func(t *testing.T) {
				got := run(t, dir, args...)
				if got.code != 2 || !strings.Contains(got.stderr, tc.want) {
					t.Fatalf("got %+v, want exit 2 and %q", got, tc.want)
				}
			})
		}
	}
}

func TestFindFilesDoesNotFallBackToFuzzy(t *testing.T) {
	dir := fixture(t, findFiles)
	if got := run(t, dir, "find", "stare"); got.code != 0 {
		t.Fatalf("find has no fuzzy match: %+v", got)
	}
	if got := run(t, dir, "find", "--files", "stare"); got.code != 1 || strings.Contains(got.stdout, "fuzzy") {
		t.Fatalf("got %+v", got)
	}
}

func TestFindFilesIsDeterministicWithAndWithoutTheCache(t *testing.T) {
	dir := fixture(t, pathFiles)
	cacheDir := t.TempDir()
	args := []string{"find", "--files", "--json", "route"}
	want := run(t, dir, args...)
	for range 2 {
		if got := runCached(t, dir, cacheDir, "test", args...); got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
}

func TestFindFilesFollowingNextYieldsEveryFileOnce(t *testing.T) {
	dir := fixture(t, pathFiles)
	s := schema(t)
	for _, asJSON := range []bool{false, true} {
		t.Run(fmt.Sprint("json=", asJSON), func(t *testing.T) {
			flags := []string{"find", "--files", "--limit", "2", "--lang", "go", "--lang", "text"}
			if asJSON {
				flags = append(flags, "--json")
			}
			collect := func(out string) []string {
				if asJSON {
					return refsOfJSON(t, out)
				}
				var refs []string
				for _, line := range strings.Split(out, "\n") {
					if path, _, ok := strings.Cut(line, " "); ok && !strings.HasPrefix(path, "--") {
						refs = append(refs, path)
					}
				}
				return refs
			}
			whole := run(t, dir, append(slices.Clone(flags), "--limit", "50", "route")...)
			want := collect(whole.stdout)
			if len(want) != 5 {
				t.Fatalf("whole output: %+v", whole)
			}
			args := append(slices.Clone(flags), "route")
			var got []string
			for page := 0; ; page++ {
				if page > 5 {
					t.Fatal("next does not advance")
				}
				r := run(t, dir, args...)
				if r.code != 0 {
					t.Fatalf("page %d: %+v", page, r)
				}
				got = append(got, collect(r.stdout)...)
				next := omittedNext(r.stderr)
				if asJSON {
					validate(t, s, r.stdout)
					next = ""
					if o := parse(t, r.stdout).Omitted; o != nil {
						next = o.Next
					}
				}
				if next == "" {
					break
				}
				args = nextArgs(t, next)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}
