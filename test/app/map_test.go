package app_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// mapFiles turns the fixture into a small polyglot repository: a Go module
// with a command and imports, plus Node, Rust, Python, Java and C# parts, build
// files, tests and a file that must stay hidden.
var mapFiles = files{
	"go.mod":                    "module example.com/m\n\ngo 1.22\n",
	"cmd/tool/main.go":          "package main\n\nimport \"example.com/m/sub\"\n\nfunc main() { _ = sub.Helper() }\n",
	"cmd/other/run.go":          "package run\n\nfunc Run() {}\n",
	"a_test.go":                 "package a\n\nimport \"testing\"\n\nfunc TestStore(t *testing.T) {}\n",
	"sub/deep/d.go":             "package deep\n\nimport \"example.com/m/sub\"\n\nfunc Deep() int { return sub.Limit }\n",
	"web/package.json":          `{"name":"web","main":"src/index.js","bin":{"web":"bin/web.js"}}`,
	"web/src/index.js":          "import { util } from './util.js'\nexport function start() { return util() }\n",
	"web/src/util.js":           "export function util() { return 1 }\n",
	"web/bin/web.js":            "#!/usr/bin/env node\nrequire('../src/index.js')\n",
	"web/src/util.test.js":      "test('util', () => {})\n",
	"rs/Cargo.toml":             "[package]\nname = \"crate-x\"\n\n[[bin]]\nname = \"tool\"\npath = \"src/tool.rs\"\n",
	"rs/src/main.rs":            "fn main() {}\n",
	"rs/src/tool.rs":            "pub fn tool() {}\n",
	"rs/src/bin/extra.rs":       "fn main() {}\n",
	"py/pyproject.toml":         "[project]\nname = \"pkg\"\n\n[project.scripts]\ncli = \"pkg.cli:main\"\n",
	"py/pkg/cli.py":             "def main():\n    pass\n\nif __name__ == \"__main__\":\n    main()\n",
	"py/pkg/__main__.py":        "from pkg import cli\ncli.main()\n",
	"py/pkg/test_cli.py":        "def test_cli():\n    pass\n",
	"java/App.java":             "public class App {\n    public static void main(String[] args) {}\n}\n",
	"cs/Program.cs":             "class Program {\n    static void Main() {}\n}\n",
	"scripts/run.sh":            "#!/bin/sh\necho run\n",
	"Dockerfile":                "FROM scratch\n",
	"Makefile":                  "all:\n\ttrue\n",
	"justfile":                  "default:\n\ttrue\n",
	".github/workflows/ci.yml":  "name: ci\n",
	".github/workflows/ci.yaml": "name: not matched\n",
	"test/it.txt":               "integration\n",
	"tests/more/t.txt":          "more\n",
	"requirements-dev.txt":      "pytest\n",
	".env":                      "TOKEN=1\n",
}

// mapJSON is the result of a map document as the tests read it.
type mapJSON struct {
	Languages []struct {
		Name  string `json:"name"`
		Tier  string `json:"tier"`
		Files int    `json:"files"`
	} `json:"languages"`
	Manifests        []string      `json:"manifests"`
	OtherManifests   int           `json:"otherManifests"`
	Packages         *packagesJSON `json:"packages"`
	OtherEntryPoints int           `json:"otherEntryPoints"`
	MoreLanguages    int           `json:"moreLanguages"`
	Build            []string      `json:"build"`
	EntryPoints      []struct {
		Ref    string `json:"ref"`
		Reason string `json:"reason"`
	} `json:"entryPoints"`
	Duplicates *struct {
		Groups    int `json:"groups"`
		Functions int `json:"functions"`
		Largest   []struct {
			Copies int      `json:"copies"`
			Refs   []string `json:"refs"`
		} `json:"largest"`
	} `json:"duplicates"`
	Tests []struct {
		Pattern string `json:"pattern"`
		Files   int    `json:"files"`
	} `json:"tests"`
	Tree []struct {
		Path    string   `json:"path"`
		Files   int      `json:"files"`
		Symbols []string `json:"symbols"`
	} `json:"tree"`
	TopFiles []struct {
		Path    string   `json:"path"`
		Symbols []string `json:"symbols"`
	} `json:"topFiles"`
}

func (m mapJSON) languages() []string {
	var out []string
	for _, l := range m.Languages {
		out = append(out, fmt.Sprintf("%s %s %d", l.Name, l.Tier, l.Files))
	}
	return out
}

func (m mapJSON) entries() []string {
	var out []string
	for _, e := range m.EntryPoints {
		out = append(out, e.Ref+" "+e.Reason)
	}
	return out
}

func (m mapJSON) tests() []string {
	var out []string
	for _, t := range m.Tests {
		out = append(out, fmt.Sprintf("%s %d", t.Pattern, t.Files))
	}
	return out
}

func (m mapJSON) tree() []string {
	var out []string
	for _, d := range m.Tree {
		out = append(out, d.Path)
	}
	return out
}

func (m mapJSON) top() []string {
	var out []string
	for _, f := range m.TopFiles {
		out = append(out, f.Path)
	}
	return out
}

// cachedMap returns a runner that keeps the parse cache between calls, which
// makes many calls on one repository fast. Its output equals an uncached run.
func cachedMap(t *testing.T, dir string) func(args ...string) result {
	t.Helper()
	age(t, dir)
	cacheDir := filepath.Join(t.TempDir(), "cache")
	return func(args ...string) result { return runCached(t, dir, cacheDir, testBuild, args...) }
}

// mapOf runs map with a budget that holds the full map and decodes its result.
func mapOf(t *testing.T, exec func(args ...string) result, args ...string) mapJSON {
	t.Helper()
	res := exec(append([]string{"map", "--json", "--budget", "100000"}, args...)...)
	if res.code != 0 {
		t.Fatalf("map exited %d: %s", res.code, res.stderr)
	}
	d := parse(t, res.stdout)
	if len(d.Results) != 1 || d.Omitted != nil {
		t.Fatalf("want one result and nothing omitted:\n%s", res.stdout)
	}
	var m mapJSON
	if err := json.Unmarshal(d.Results[0], &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMapDetectors(t *testing.T) {
	m := mapOf(t, cachedMap(t, fixture(t, mapFiles)))
	testcases := []struct {
		name string
		got  []string
		want []string
	}{
		{"manifests", m.Manifests, []string{"go.mod", "requirements-dev.txt", "py/pyproject.toml", "rs/Cargo.toml", "web/package.json"}},
		{"build", m.Build, []string{".github/workflows/ci.yml", "Dockerfile", "Makefile", "justfile"}},
		{"entry points", m.entries(), []string{
			"cmd/tool/main.go:5 package main",
			"py/pkg/cli.py:4 __main__ block",
			"java/App.java:2 static void main",
			"cs/Program.cs:2 static Main",
			"scripts/run.sh:1 shebang",
			"web/bin/web.js:1 shebang",
			"py/pkg/__main__.py __main__.py",
			"rs/src/bin/extra.rs src/bin",
			"rs/src/main.rs src/main.rs",
			"rs/src/tool.rs Cargo.toml [[bin]]",
			"web/src/index.js package.json main",
			"cmd/other/run.go cmd/<name>",
		}},
		{"tests", m.tests(), []string{"*_test.go 1", "*.test.* 1", "test_*.py 1", "test/ 1", "tests/ 1"}},
		{"top files", m.top(), []string{"sub/b.go", "web/src/util.js", "web/src/index.js", "cmd/tool/main.go", "sub/deep/d.go", "web/bin/web.js"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if !slices.Equal(tc.got, tc.want) {
				t.Fatalf("got  %q\nwant %q", tc.got, tc.want)
			}
		})
	}
}

func TestMapOutputIsDeterministic(t *testing.T) {
	exec := cachedMap(t, fixture(t, mapFiles))
	for _, args := range [][]string{{"map"}, {"map", "--json"}, {"map", "--budget", "150"}} {
		first := exec(args...)
		for range 2 {
			if again := exec(args...); again != first {
				t.Fatalf("%v differs between runs:\n%s\n---\n%s", args, first.stdout, again.stdout)
			}
		}
	}
}

func TestMapFitsTheBudget(t *testing.T) {
	exec := cachedMap(t, fixture(t, mapFiles))
	headers := []string{"manifests:", "packages:", "entry points:", "build:", "tests:", "tree:", "top files:"}
	for _, format := range []string{"text", "json"} {
		for budget := 100; budget <= 800; budget += 50 {
			args := []string{"map", "--budget", fmt.Sprint(budget)}
			if format == "json" {
				args = append(args, "--json")
			}
			res := exec(args...)
			if res.code == 2 {
				if !strings.Contains(res.stderr, "--budget") {
					t.Fatalf("%v: unexpected failure: %s", args, res.stderr)
				}
				continue
			}
			if res.code != 0 {
				t.Fatalf("%v exited %d: %s", args, res.code, res.stderr)
			}
			withinBudget(t, res.stdout, budget)
			if format == "text" {
				assertSectionPrefix(t, res.stdout, headers)
			}
		}
	}
}

// assertSectionPrefix checks that the sections of a trimmed map are the first
// ones in order, which is how a map is trimmed from the end.
func assertSectionPrefix(t *testing.T, stdout string, headers []string) {
	t.Helper()
	var got []string
	for line := range strings.Lines(stdout) {
		if slices.Contains(headers, strings.TrimSpace(line)) && !strings.HasPrefix(line, " ") {
			got = append(got, strings.TrimSpace(line))
		}
	}
	if !slices.Equal(got, headers[:len(got)]) {
		t.Fatalf("sections %q are not the first of %q:\n%s", got, headers, stdout)
	}
}

func TestMapNextShowsTheFullMap(t *testing.T) {
	exec := cachedMap(t, fixture(t, mapFiles))
	testcases := []struct {
		name string
		args []string
	}{
		{"text", []string{"map", "--budget", "250"}},
		{"json", []string{"map", "--budget", "250", "--json"}},
		{"paths and filters", []string{"map", "sub", "web", "rs", "--lang", "go", "--lang", "javascript", "--lang", "rust", "--depth", "3", "--budget", "100"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			res := exec(tc.args...)
			if res.code != 0 {
				t.Fatalf("exit %d: %s", res.code, res.stderr)
			}
			next := mapTextNext(res.stderr)
			if slices.Contains(tc.args, "--json") {
				d := parse(t, res.stdout)
				if d.Omitted == nil {
					t.Fatalf("nothing omitted:\n%s", res.stdout)
				}
				next = d.Omitted.Next
			}
			if next == "" {
				t.Fatalf("no continuation:\n%s", res.stdout)
			}
			args := nextArgs(t, next)
			if args[0] != "map" {
				t.Fatalf("next is not a map: %q", next)
			}
			full := exec(args...)
			if full.code != 0 || strings.Contains(full.stderr, " more: ") || strings.Contains(full.stdout, `"omitted"`) {
				t.Fatalf("next %q did not print the full map (exit %d):\n%s", next, full.code, full.stdout)
			}
			withinBudget(t, full.stdout, mapBudgetOf(t, args))
		})
	}
}

// mapTextNext returns the command of the omitted footer of a text map, which
// the coverage line follows, or "".
func mapTextNext(stdout string) string {
	for line := range strings.Lines(stdout) {
		if strings.HasPrefix(line, "-- ") && strings.Contains(line, " more: ") {
			_, cmd, _ := strings.Cut(strings.TrimRight(line, "\n"), ": ")
			return cmd
		}
	}
	return ""
}

// mapBudgetOf is the --budget of args, or the default of map.
func mapBudgetOf(t *testing.T, args []string) int {
	t.Helper()
	if i := slices.Index(args, "--budget"); i >= 0 {
		var n int
		if _, err := fmt.Sscan(args[i+1], &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	return 1500
}

func TestMapJSONValidates(t *testing.T) {
	s := schema(t)
	exec := cachedMap(t, fixture(t, mapFiles))
	for _, args := range [][]string{
		{"map", "--json"},
		{"map", "--json", "--budget", "400"},
		{"map", "--json", "--budget", "600"},
		{"map", "--json", "--lang", "go", "--exclude", "sub"},
		{"map", "sub", "--json"},
	} {
		res := exec(args...)
		if res.code != 0 {
			t.Fatalf("%v exited %d: %s", args, res.code, res.stderr)
		}
		validate(t, s, res.stdout)
	}
}

func TestMapTreeDepth(t *testing.T) {
	dir := fixture(t, mapFiles)
	exec := cachedMap(t, dir)
	testcases := []struct {
		depth int
		// nested is whether directories at the second level are shown.
		nested bool
	}{{1, false}, {2, true}, {3, true}}
	for _, tc := range testcases {
		t.Run(fmt.Sprint("depth ", tc.depth), func(t *testing.T) {
			tree := mapOf(t, exec, "--depth", fmt.Sprint(tc.depth)).tree()
			for _, p := range tree {
				if n := strings.Count(p, "/") + 1; n > tc.depth {
					t.Errorf("%q is deeper than %d", p, tc.depth)
				}
			}
			for _, c := range []struct {
				dir  string
				want bool
			}{{"sub", true}, {"sub/deep", tc.nested}, {".github/workflows", tc.nested}, {"tests/more", tc.nested}, {"secret", false}} {
				if slices.Contains(tree, c.dir) != c.want {
					t.Errorf("%q in tree = %v, want %v: %q", c.dir, !c.want, c.want, tree)
				}
			}
		})
	}
	if res := exec("map", "--depth", "0"); res.code != 2 {
		t.Fatalf("--depth 0 exited %d", res.code)
	}
}

func TestMapPathsAndFilters(t *testing.T) {
	exec := cachedMap(t, fixture(t, mapFiles))
	testcases := []struct {
		name string
		args []string
		// langs, manifests and tree are what the map must hold.
		langs     []string
		manifests []string
		tree      []string
	}{
		{"one directory", []string{"web"}, []string{"javascript parsed 4", ".json text 1"}, nil, []string{"web", "web/bin", "web/src"}},
		{"several paths", []string{"web", "rs/src/main.rs"}, []string{"javascript parsed 4", "rust parsed 1", ".json text 1"}, nil, []string{"rs", "rs/src", "web", "web/bin", "web/src"}},
		{"lang", []string{"--lang", "python"}, []string{"python parsed 3"}, nil, []string{"py", "py/pkg"}},
		{"lang text", []string{"--lang", "text", "test"}, []string{".txt text 1"}, nil, nil},
		{"include", []string{"--include", "web/**"}, []string{"javascript parsed 4", ".json text 1"}, []string{"web/package.json"}, []string{"web", "web/bin", "web/src"}},
		{"exclude", []string{"--exclude", "web", "--exclude", "py", "--exclude", "rs", "--lang", "javascript", "--lang", "go"}, []string{"go parsed 8"}, nil, []string{"cmd", "cmd/other", "cmd/tool", "sub", "sub/deep"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			m := mapOf(t, exec, tc.args...)
			if got := m.languages(); !slices.Equal(got, tc.langs) {
				t.Errorf("languages %q, want %q", got, tc.langs)
			}
			if got := m.tree(); !slices.Equal(got, tc.tree) && tc.tree != nil {
				t.Errorf("tree %q, want %q", got, tc.tree)
			}
			if tc.manifests != nil && !slices.Equal(m.Manifests, tc.manifests) {
				t.Errorf("manifests %q, want %q", m.Manifests, tc.manifests)
			}
		})
	}
}

func TestMapNeverShowsHiddenFiles(t *testing.T) {
	exec := cachedMap(t, fixture(t, mapFiles))
	for _, args := range [][]string{{"map", "--depth", "4"}, {"map", "--json", "--depth", "4"}} {
		res := exec(append(args, "--budget", "5000")...)
		for _, leak := range []string{".env", "TOKEN", "secret", "hidden"} {
			if strings.Contains(res.stdout+res.stderr, leak) {
				t.Errorf("%v leaks %q:\n%s%s", args, leak, res.stdout, res.stderr)
			}
		}
	}
}

func TestMapHiddenPathIsMissing(t *testing.T) {
	dir := fixture(t, mapFiles)
	got, missing := run(t, dir, "map", ".env"), run(t, dir, "map", ".nothing")
	if got.code != missing.code || got.stdout != missing.stdout || strings.ReplaceAll(got.stderr, ".env", ".nothing") != missing.stderr {
		t.Fatalf("a hidden path is told apart from a missing one:\n%+v\n%+v", got, missing)
	}
}

func TestMapOfNothingExitsOne(t *testing.T) {
	dir := fixture(t, mapFiles)
	res := run(t, dir, "map", "--include", "*.nothing")
	if res.code != 1 || !strings.Contains(res.stdout, "0 files") {
		t.Fatalf("exit %d:\n%s", res.code, res.stdout)
	}
}

func TestMapCachedOutputEqualsUncached(t *testing.T) {
	dir := fixture(t, mapFiles)
	age(t, dir)
	cacheDir := filepath.Join(t.TempDir(), "cache")
	for _, args := range [][]string{{"map"}, {"map", "--json"}, {"map", "--budget", "200"}} {
		want := run(t, dir, args...)
		testcases := []struct {
			name string
			got  result
			want result
		}{
			{"cold", runCached(t, dir, cacheDir, testBuild, args...), want},
			{"warm", runCached(t, dir, cacheDir, testBuild, args...), want},
			{"no-cache", runCached(t, dir, cacheDir, testBuild, append(args, "--no-cache")...), run(t, dir, append(args, "--no-cache")...)},
		}
		for _, tc := range testcases {
			if tc.got != tc.want {
				t.Errorf("%v %s differs from the uncached run:\n%s\n---\n%s", args, tc.name, tc.got.stdout, tc.want.stdout)
			}
		}
	}
}

func TestMapListsManifestsOutsideAuxiliaryDirs(t *testing.T) {
	testcases := []struct {
		name      string
		extra     files
		manifests []string
		other     int
	}{
		{"nested module is listed", files{"go.mod": "module a\n", "tools/go.mod": "module a/tools\n"}, []string{"go.mod", "tools/go.mod"}, 0},
		{"testdata", files{"go.mod": "module a\n", "pkg/testdata/m/go.mod": "module m\n"}, []string{"go.mod"}, 1},
		{"underscore and dot directories", files{"go.mod": "module a\n", "crypto/_asm/go.mod": "module g\n", "x/_gen/go.mod": "module g\n", "x/.cache/package.json": "{}"}, []string{"go.mod"}, 3},
		{"fixtures and third party", files{"package.json": "{}", "fixtures/f/package.json": "{}", "third_party/t/Cargo.toml": ""}, []string{"package.json"}, 2},
		{"test directories are not auxiliary", files{"package.json": "{}", "__tests__/package.json": "{}", "tests/go.mod": "module t\n"}, []string{"package.json", "__tests__/package.json", "tests/go.mod"}, 0},
		{"names that only contain the word", files{"go.mod": "module a\n", "mytestdata/go.mod": "module b\n", "vendored/go.mod": "module c\n"}, []string{"go.mod", "mytestdata/go.mod", "vendored/go.mod"}, 0},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			exec := cachedMap(t, fixture(t, tc.extra))
			m := mapOf(t, exec)
			if !slices.Equal(m.Manifests, tc.manifests) || m.OtherManifests != tc.other {
				t.Fatalf("got %q and %d others\nwant %q and %d others", m.Manifests, m.OtherManifests, tc.manifests, tc.other)
			}
			line := fmt.Sprintf("+ %d in testdata or generator dirs", tc.other)
			if got := strings.Contains(exec("map", "--budget", "100000").stdout, line); got != (tc.other > 0) {
				t.Fatalf("text has the count line: %v, want %v", got, tc.other > 0)
			}
		})
	}
}

func TestMapCountsEntryPointsInAuxiliaryDirs(t *testing.T) {
	m := mapOf(t, cachedMap(t, fixture(t, files{
		"cmd/tool/main.go":           "package main\n\nfunc main() {}\n",
		"pkg/testdata/prog/main.go":  "package main\n\nfunc main() {}\n",
		"pkg/testdata/other/main.go": "package main\n\nfunc main() {}\n",
		"internal/_gen/generate.go":  "package main\n\nfunc main() {}\n",
	})))
	var refs []string
	for _, e := range m.EntryPoints {
		refs = append(refs, e.Ref)
	}
	if want := []string{"cmd/tool/main.go:3"}; !slices.Equal(refs, want) || m.OtherEntryPoints != 3 {
		t.Fatalf("got %q and %d others, want %q and 3 others", refs, m.OtherEntryPoints, want)
	}
}

func TestMapCapsTextExtensionsInTheSummary(t *testing.T) {
	// The fixture has .md files too, so it has one extension more than the count.
	testcases := []struct {
		name       string
		extensions int
		more       int
	}{
		{"at the cap", 7, 0},
		{"past the cap", 11, 4},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			extra := files{}
			for i := range tc.extensions {
				extra[fmt.Sprintf("data/f.ext%02d", i)] = "x\n"
			}
			exec := cachedMap(t, fixture(t, extra))
			if got := mapOf(t, exec).MoreLanguages; got != tc.more {
				t.Fatalf("moreLanguages %d, want %d", got, tc.more)
			}
			first, _, _ := strings.Cut(exec("map", "--budget", "100000").stdout, "\n")
			if got := strings.Contains(first, fmt.Sprintf("+ %d more extensions", tc.more)); got != (tc.more > 0) {
				t.Fatalf("summary has the remainder: %v, want %v\n%s", got, tc.more > 0, first)
			}
			if n := strings.Count(first, ".ext"); n > 8 {
				t.Fatalf("summary names %d extensions: %s", n, first)
			}
		})
	}
}

func TestMapLimitsEntryPointsUntilTheFullMap(t *testing.T) {
	extra := files{}
	for i := range 25 {
		extra[fmt.Sprintf("cmd/c%02d/main.go", i)] = "package main\n\nfunc main() {}\n"
	}
	exec := cachedMap(t, fixture(t, extra))
	if got := len(mapOf(t, exec).EntryPoints); got != 25 {
		t.Fatalf("the full map lists %d entry points, want 25", got)
	}
	capped := false
	for budget := 150; budget <= 3000 && !capped; budget += 25 {
		res := exec("map", "--budget", fmt.Sprint(budget))
		if res.code != 0 || !strings.Contains(res.stdout, "-- 5 more entry points") {
			continue
		}
		capped = true
		if n := strings.Count(res.stdout, "/main.go:3 package main"); n != 20 {
			t.Fatalf("budget %d lists %d entry points, want 20:\n%s", budget, n, res.stdout)
		}
	}
	if !capped {
		t.Fatal("no budget gave the capped entry points")
	}
}
