package app_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// refsFiles add uses of Store to the fixture: calls in Go, another type with
// a member of the same name, and a text file.
var refsFiles = files{
	"use.go":    "package a\n\nfunc Use() {\n\ts := NewStore(\"x\")\n\ts.Open()\n}\n\nvar global = Store{}\n",
	"other.go":  "package a\n\ntype Cache struct{}\n\nfunc (c *Cache) Open() error { return nil }\n\nfunc Warm(c *Cache) { c.Open() }\n",
	"notes.txt": "Store is where sessions live.\nOpen it with care.\n",
}

func TestRefsText(t *testing.T) {
	dir := fixture(t, refsFiles)
	testcases := []struct {
		name string
		args []string
		want string
	}{
		{
			"a name",
			[]string{"refs", "NewStore"},
			"use.go:4 in function Use: s := NewStore(\"x\")\n-- scanned 8 files\n",
		},
		{
			"a member, narrowed by its type",
			[]string{"refs", "Store.Open"},
			"notes.txt:2 [text] [token] Open it with care.\n" +
				"use.go:5 in function Use: s.Open()\n-- scanned 8 files\n",
		},
		{
			"a text file gives tokens",
			[]string{"refs", "sessions"},
			"notes.txt:1 [text] [token] Store is where sessions live.\n-- scanned 8 files\n",
		},
		{
			"scoped to a file",
			[]string{"refs", "Open", "other.go"},
			"other.go:7 in function Warm: func Warm(c *Cache) { c.Open() }\n-- scanned 1 file\n",
		},
		{
			"offset",
			[]string{"refs", "Open", "--offset", "1", "--limit", "1"},
			"other.go:7 in function Warm: func Warm(c *Cache) { c.Open() }\n" +
				"-- 1 more: explore refs Open --limit 1 --offset 2\n-- scanned 8 files\n",
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, tc.args...)
			if got.code != 0 || got.combined() != tc.want {
				t.Fatalf("code %d\ngot  %q\nwant %q", got.code, got.combined(), tc.want)
			}
		})
	}
}

func TestRefsIsByteIdentical(t *testing.T) {
	dir := fixture(t, refsFiles)
	for _, args := range [][]string{{"refs", "Open"}, {"refs", "Open", "--json"}, {"refs", "Store.Open", "--budget", "100"}} {
		first := run(t, dir, args...)
		for range 5 {
			if again := run(t, dir, args...); again != first {
				t.Fatalf("%v differs between runs:\n%+v\n%+v", args, first, again)
			}
		}
	}
}

func TestRefsFollowingNextYieldsEveryResultOnce(t *testing.T) {
	dir := fixture(t, refsFiles)
	s := schema(t)
	testcases := []struct {
		name    string
		budgets []int
		asJSON  bool
	}{
		{"text", []int{100, 130, 400}, false},
		{"json", []int{250, 450}, true},
	}
	for _, limit := range []string{"1000", "1", "2"} {
		for _, tc := range testcases {
			for _, budget := range tc.budgets {
				t.Run(fmt.Sprintf("limit %s %s %d", limit, tc.name, budget), func(t *testing.T) {
					flags := []string{"--limit", limit}
					if tc.asJSON {
						flags = append(flags, "--json")
					}
					call := func(extra ...string) []string {
						return slices.Concat([]string{"refs", "Open"}, flags, extra)
					}
					collect := func(out string) []string {
						if tc.asJSON {
							return refsOfJSON(t, out)
						}
						return refsOfText(out)
					}
					whole := run(t, dir, call("--budget", "100000", "--limit", "1000")...)
					want := collect(whole.stdout)
					if whole.code != 0 || len(want) < 3 {
						t.Fatalf("whole output: %+v", whole)
					}
					args := call("--budget", strconv.Itoa(budget))
					var got []string
					for page := 0; ; page++ {
						if page > 50 {
							t.Fatal("next does not advance")
						}
						r := run(t, dir, args...)
						if r.code != 0 {
							t.Fatalf("page %d: %+v", page, r)
						}
						withinBudget(t, r.stdout, budget)
						got = append(got, collect(r.stdout)...)
						next := omittedNext(r.stderr)
						if tc.asJSON {
							validate(t, s, r.stdout)
							doc := parse(t, r.stdout)
							if doc.Budget.Used > budget {
								t.Fatalf("budget %+v", doc.Budget)
							}
							next = ""
							if doc.Omitted != nil {
								next = doc.Omitted.Next
								cut := want[len(got) : len(got)+len(doc.Omitted.Refs)]
								if doc.Omitted.Count != len(want)-len(got) || !slices.Equal(doc.Omitted.Refs, cut) {
									t.Fatalf("omitted %+v, cut results are %q", doc.Omitted, cut)
								}
							}
						}
						if next == "" {
							break
						}
						args = nextArgs(t, next)
					}
					if !slices.Equal(got, want) {
						t.Fatalf("pages together %q\nwhole %q", got, want)
					}
				})
			}
		}
	}
}

func TestRefsJSON(t *testing.T) {
	dir := fixture(t, refsFiles)
	s := schema(t)
	testcases := []struct {
		name  string
		args  []string
		check func(t *testing.T, rs []findResult)
	}{
		{"reference", []string{"NewStore"}, func(t *testing.T, rs []findResult) {
			got := rs[0]
			if len(rs) != 1 || got.Ref != "use.go:4" || got.Line != 4 || got.End != 4 || got.Tier != "parsed" || got.Match != "reference" ||
				got.Enclosing == nil || got.Enclosing.Name != "Use" || got.Preview != `s := NewStore("x")` {
				t.Fatalf("results %+v", rs)
			}
		}},
		{"token", []string{"sessions"}, func(t *testing.T, rs []findResult) {
			got := rs[0]
			if len(rs) != 1 || got.Tier != "text" || got.Match != "token" || got.Enclosing != nil {
				t.Fatalf("results %+v", rs)
			}
		}},
		{"nothing found", []string{"Nowhere"}, func(t *testing.T, rs []findResult) {
			if len(rs) != 0 {
				t.Fatalf("results %+v", rs)
			}
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, append([]string{"refs"}, append(tc.args, "--json")...)...)
			if got.code > 1 {
				t.Fatalf("%+v", got)
			}
			validate(t, s, got.stdout)
			tc.check(t, resultsOf(t, got.stdout))
		})
	}

	t.Run("a budget too small for the document", func(t *testing.T) {
		got := run(t, fixture(t, wide), "refs", "Target", "--json", "--budget", "100")
		validate(t, s, got.stdout)
		if got.code != 2 || !strings.Contains(got.stderr, "--budget 100 is too small") {
			t.Fatalf("%+v", got)
		}
	})
}

func TestRefsResultsOpenWithShow(t *testing.T) {
	dir := fixture(t, refsFiles)
	var refs, previews []string
	for _, symbol := range []string{"Open", "Store.Open", "sessions", "NewStore"} {
		got := run(t, dir, "refs", symbol, "--json")
		if got.code != 0 {
			t.Fatalf("%s: %+v", symbol, got)
		}
		for _, r := range resultsOf(t, got.stdout) {
			refs = append(refs, r.Ref)
			previews = append(previews, r.Preview)
		}
	}
	got := run(t, dir, append([]string{"show", "--budget", "100000"}, refs...)...)
	if got.code != 0 {
		t.Fatalf("show %q: %+v", refs, got)
	}
	for _, line := range previews {
		if !strings.Contains(got.stdout, line) {
			t.Errorf("show of the refs lacks the preview line %q", line)
		}
	}
}

func TestRefsNeverSearchesHiddenFiles(t *testing.T) {
	dir := fixture(t, refsFiles)
	for _, args := range [][]string{
		{"refs", "Hidden"},
		{"refs", "hidden", "--json"},
		{"refs", "Hidden", "--include", "secret/**"},
		{"refs", "heads"},
		{"refs", "exploreignore"},
	} {
		got := run(t, dir, args...)
		if got.code != 1 {
			t.Errorf("%v: code %d\n%s", args, got.code, got.stdout)
		}
		for _, leak := range []string{"secret", ".git"} {
			if strings.Contains(got.stdout+got.stderr, leak) {
				t.Errorf("%v leaks %q:\n%s", args, leak, got.stdout)
			}
		}
	}
	if got := run(t, dir, "refs", "Hidden", "secret"); got.code != 2 || !strings.Contains(got.stderr, "no such path") {
		t.Errorf("a scope of secret: %+v", got)
	}
}

func TestRefsFilters(t *testing.T) {
	dir := fixture(t, refsFiles)
	testcases := []struct {
		name string
		args []string
		want []string
	}{
		{"lang text", []string{"--lang", "text"}, []string{"notes.txt:2"}},
		{"lang go", []string{"--lang", "go"}, []string{"other.go:7", "use.go:5"}},
		{"include", []string{"--include", "use.*"}, []string{"use.go:5"}},
		{"exclude", []string{"--exclude", "*.txt", "--exclude", "other.go"}, []string{"use.go:5"}},
		{"path", []string{"sub"}, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, append([]string{"refs", "Open", "--json"}, tc.args...)...)
			refs := refsOfJSON(t, got.stdout)
			slices.Sort(refs)
			if !slices.Equal(refs, tc.want) {
				t.Fatalf("got %q, want %q\n%s", refs, tc.want, got.stdout)
			}
		})
	}
}

func TestRefsFailures(t *testing.T) {
	dir := fixture(t, refsFiles)
	s := schema(t)
	testcases := []struct {
		name string
		args []string
		want string
	}{
		{"not a name", []string{"refs", "a b"}, "refs takes a name or Type.member"},
		{"empty", []string{"refs", ""}, "refs takes a name or Type.member"},
		{"too many dots", []string{"refs", "a.b.c"}, "refs takes a name or Type.member"},
		{"unknown language", []string{"refs", "Open", "--lang", "cobol"}, `--lang names no language: "cobol"`},
		{"limit", []string{"refs", "Open", "--limit", "0"}, "--limit must be a whole number of at least 1"},
		{"missing path", []string{"refs", "Open", "nowhere"}, `no such path: "nowhere"`},
		{"no symbol", []string{"refs"}, "error"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, tc.args...)
			if got.code != 2 || got.stdout != "" || !strings.HasPrefix(got.stderr, "error: ") || !strings.Contains(got.stderr, tc.want) {
				t.Fatalf("%v: %+v", tc.args, got)
			}
			got = run(t, dir, append([]string{tc.args[0], "--json"}, tc.args[1:]...)...)
			if got.code != 2 || !strings.Contains(got.stderr, tc.want) {
				t.Fatalf("%v: %+v", tc.args, got)
			}
			validate(t, s, got.stdout)
		})
	}
}

func TestRefsExitCodes(t *testing.T) {
	dir := fixture(t, refsFiles)
	testcases := []struct {
		args []string
		want int
	}{
		{[]string{"refs", "Open"}, 0},
		{[]string{"refs", "Nowhere"}, 1},
		{[]string{"refs", "Nowhere", "--json"}, 1},
		{[]string{"refs", "Open", "--offset", "99"}, 1},
		{[]string{"refs", "Open", "--lang", "rust"}, 1},
		{[]string{"refs", "Cache.Nowhere"}, 1},
	}
	for _, tc := range testcases {
		got := run(t, dir, tc.args...)
		if got.code != tc.want {
			t.Errorf("%v: code %d, want %d\n%+v", tc.args, got.code, tc.want, got)
		}
		if tc.want == 1 && !strings.Contains(got.combined(), "scanned") {
			t.Errorf("%v: no coverage with nothing found:\n%s", tc.args, got.combined())
		}
	}
}
