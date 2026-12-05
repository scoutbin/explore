package app_test

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// determinismFixture is a repository of several languages, nested directories
// and a hidden directory, with the symbol Handle in many files so ranking has
// ties, and enough files that default caps cut the output.
func determinismFixture(t *testing.T) string {
	t.Helper()
	fs := files{
		"Pkg/Util.py":         "def handle(x):\n    return needle(x)\n\n\ndef needle(x):\n    return x\n",
		"web/handler.ts":      "export function Handle(req: string): string {\n  return req\n}\n\nexport class Handler {\n  Handle() {}\n}\n",
		"rs/lib.rs":           "pub fn handle() {}\n\npub struct Handler;\n\nimpl Handler {\n    pub fn handle(&self) {}\n}\n",
		"docs/guide.md":       "# Guide\n\nneedle in plain text\n",
		"docs/needle.txt":     "needle needle\n",
		"secret/Handle.go":    "package secret\n\nfunc Handle() {}\n",
		"secret/needle.txt":   "needle\n",
		"sub/deep/Handle.go":  "package deep\n\nfunc Handle() { Target() }\n\nfunc Target() {}\n",
		"sub/Handle.go":       "package sub\n\nfunc Handle() { Target() }\n\nfunc Target() {}\n",
		"sub/deep/needle.txt": "needle\n",
	}
	many, _ := manyFiles(25)
	for p, c := range many {
		fs[p] = c
	}
	return fixture(t, fs)
}

// determinismCases are calls written with paths relative to the root, each
// prefixed with @, which a variant rewrites to name the same file.
var determinismCases = [][]string{
	{"map"},
	{"find", "Handle"},
	{"find", "--text", "needle"},
	{"find", "--files", "handle"},
	{"find", "Handle", "@sub"},
	{"refs", "Target"},
	{"similar", "@d00/h.go#Handle00"},
	{"show", "@a.go", "@sub/b.go#Helper", "@Pkg/Util.py"},
	{"outline", "@."},
}

// determinismModes are appended to every case.
var determinismModes = [][]string{nil, {"--json"}, {"--all"}}

// spell turns the @-prefixed root-relative paths of args into the spelling f
// gives the path part, and leaves a selector as is. Paths are relative to the
// root, wherever the call runs.
func spell(args []string, f func(string) string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		rel, ok := strings.CutPrefix(a, "@")
		if !ok {
			out[i] = a
			continue
		}
		path, sel := rel, ""
		if j := strings.IndexAny(rel, "#:"); j >= 0 {
			path, sel = rel[:j], rel[j:]
		}
		out[i] = f(path) + sel
	}
	return out
}

// sameJSON reports whether two JSON documents agree apart from what a call
// echoes of itself and what the budget cuts. A document counts its echoed
// input against the budget, so the call with the longer input may show fewer
// results: the results of one must be the leading results of the other. The
// input, the command that continues the call, what was omitted and the budget
// used are not compared. Other output is compared whole.
func sameJSON(t *testing.T, got, want string) bool {
	t.Helper()
	var g, w map[string]any
	if json.Unmarshal([]byte(got), &g) != nil || json.Unmarshal([]byte(want), &w) != nil {
		return got == want
	}
	gr, _ := g["results"].([]any)
	wr, _ := w["results"].([]any)
	n := min(len(gr), len(wr))
	for _, doc := range []map[string]any{g, w} {
		delete(doc, "input")
		delete(doc, "omitted")
		delete(doc, "results")
		if budget, ok := doc["budget"].(map[string]any); ok {
			delete(budget, "used")
		}
	}
	return reflect.DeepEqual(g, w) && reflect.DeepEqual(gr[:n], wr[:n])
}

func TestOutputIsIdenticalAcrossInvocations(t *testing.T) {
	root := determinismFixture(t)
	outside := t.TempDir()
	keep := func(p string) string { return p }

	// A variant runs args, written for root, and returns every result it got.
	// echoes is true when the variant changes what a call echoes of itself, so
	// only the stdout without that echo and the exit code are compared. warm is
	// the cache the baseline filled, and shared one the variant fills over its
	// calls.
	type variant struct {
		name     string
		echoes   bool
		caseOnly bool
		run      func(t *testing.T, args []string, warm, shared string) []result
	}
	variants := []variant{
		{"warm", false, false, func(t *testing.T, base []string, warm, _ string) []result {
			return []result{runCached(t, root, warm, testBuild, spell(base, keep)...)}
		}},
		{"no-cache", true, false, func(t *testing.T, base []string, _, shared string) []result {
			args := append(spell(base, keep), "--no-cache")
			return []result{runCached(t, root, shared, testBuild, args...)}
		}},
		{"8 parallel cold calls", false, false, func(t *testing.T, base []string, _, _ string) []result {
			cache := filepath.Join(t.TempDir(), "explore")
			got := make([]result, 8)
			var wg sync.WaitGroup
			for i := range got {
				wg.Add(1)
				go func() {
					defer wg.Done()
					got[i] = runCached(t, root, cache, testBuild, spell(base, keep)...)
				}()
			}
			wg.Wait()
			return got
		}},
		{"subdirectory", true, false, func(t *testing.T, base []string, _, shared string) []result {
			return []result{runCached(t, filepath.Join(root, "sub"), shared, testBuild, spell(base, keep)...)}
		}},
		{"absolute root from outside", true, false, func(t *testing.T, base []string, _, shared string) []result {
			args := append(spell(base, keep), "--root", root)
			return []result{runCached(t, outside, shared, testBuild, args...)}
		}},
		{"upper case root and paths", true, true, func(t *testing.T, base []string, _, shared string) []result {
			args := append(spell(base, strings.ToUpper), "--root", strings.ToUpper(root))
			return []result{runCached(t, outside, shared, testBuild, args...)}
		}},
	}

	type entry struct {
		args     []string
		baseline result
		cache    string
	}
	var entries []entry
	for _, c := range determinismCases {
		for _, mode := range determinismModes {
			args := slices.Concat(c, mode)
			cache := filepath.Join(t.TempDir(), "explore")
			baseline := runCached(t, root, cache, testBuild, spell(args, keep)...)
			if baseline.code != 0 && baseline.code != 1 {
				t.Fatalf("%v: baseline exit %d: %+v", args, baseline.code, baseline)
			}
			entries = append(entries, entry{args, baseline, cache})
		}
	}
	paged := slices.ContainsFunc(entries, func(e entry) bool {
		return e.args[0] == "find" && strings.Contains(e.baseline.stderr, " more: ")
	})
	if !paged {
		t.Fatal("no find call is cut by the default caps, so the fixture does not page")
	}

	compare := func(t *testing.T, v variant, e entry, got []result) {
		t.Helper()
		for i, g := range got {
			same := g.stdout == e.baseline.stdout
			if v.echoes && slices.Contains(e.args, "--json") {
				same = sameJSON(t, g.stdout, e.baseline.stdout)
			}
			if g.code != e.baseline.code || !same {
				t.Errorf("%s run %d of %v differs:\n got %+v\nwant %+v", v.name, i, e.args, g, e.baseline)
			}
			if !v.echoes && g.stderr != e.baseline.stderr {
				t.Errorf("%s run %d of %v: stderr differs:\n got %q\nwant %q", v.name, i, e.args, g.stderr, e.baseline.stderr)
			}
		}
	}

	t.Run("variants", func(t *testing.T) {
		for _, v := range variants {
			t.Run(v.name, func(t *testing.T) {
				if v.caseOnly {
					skipCaseSensitive(t, outside)
				}
				t.Parallel()
				shared := filepath.Join(t.TempDir(), "explore")
				for _, e := range entries {
					compare(t, v, e, v.run(t, e.args, e.cache, shared))
				}
			})
		}
	})

	// GOMAXPROCS is process wide, so it runs once the parallel variants are done.
	t.Run("GOMAXPROCS=1", func(t *testing.T) {
		defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
		v := variant{name: "GOMAXPROCS=1"}
		shared := filepath.Join(t.TempDir(), "explore")
		for _, e := range entries {
			compare(t, v, e, []result{runCached(t, root, shared, testBuild, spell(e.args, keep)...)})
		}
	})
}
