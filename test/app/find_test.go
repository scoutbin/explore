package app_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/output"
)

// findFiles are the files find tests add to the fixture: a test file, text
// files, and a file with a syntax error that the fixture already has.
var findFiles = files{
	"a_test.go":       "package a\n\nfunc TestNewStore(t *testing.T) {\n\tNewStore(\"x\")\n}\n",
	"docs/auth.md":    "# Auth\n\nNew sessions expire after 24 hours.\n",
	"config/app.yaml": "session:\n  ttl: 24h\n  cookie: sid\n",
}

const coverageNote = "-- scanned 8 files\n"

// findResult is the part of a find or refs result the tests read.
type findResult struct {
	Ref     string `json:"ref"`
	Path    string `json:"path"`
	Line    int    `json:"line"`
	End     int    `json:"end"`
	Tier    string `json:"tier"`
	Match   string `json:"match"`
	Preview string `json:"preview"`
	Symbol  *struct {
		Name string `json:"name"`
	} `json:"symbol"`
	Enclosing *struct {
		Name string `json:"name"`
	} `json:"enclosing"`
}

func resultsOf(t *testing.T, stdout string) []findResult {
	t.Helper()
	var out []findResult
	for _, raw := range parse(t, stdout).Results {
		var r findResult
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// refsOfText returns the ref of every result of a text output: the first word
// of each line that is not a footer or an excerpt line.
func refsOfText(stdout string) []string {
	var refs []string
	for _, line := range strings.Split(strings.TrimRight(stdout, "\n"), "\n") {
		if strings.HasPrefix(line, "-- ") || line == "" || (line[0] >= '0' && line[0] <= '9') {
			continue
		}
		ref, _, _ := strings.Cut(line, " ")
		refs = append(refs, ref)
	}
	return refs
}

func refsOfJSON(t *testing.T, stdout string) []string {
	var refs []string
	for _, r := range resultsOf(t, stdout) {
		refs = append(refs, r.Ref)
	}
	return refs
}

func TestFindText(t *testing.T) {
	dir := fixture(t, findFiles)
	testcases := []struct {
		name string
		args []string
		want string
	}{
		{
			"definitions, then content",
			[]string{"find", "store"},
			"a.go:4 type Store\n" +
				"a.go:8 function NewStore(db string) *Store\n" +
				"a_test.go:3 function TestNewStore(t *testing.T)\n" +
				"a.go:12 method Store.Open() error\n" +
				"a.go:19 method Store.close()\n" +
				"a.go:5 field Store.db string\n" +
				"a.go:3 // Store keeps sessions.\n" +
				"a.go:9 return &Store{db: db}\n" +
				"a_test.go:4 NewStore(\"x\")\n",
		},
		{
			"text tier files are marked",
			[]string{"find", "sessions"},
			"a.go:4 type Store\n" +
				"a.go:3 // Store keeps sessions.\n" +
				"config/app.yaml:1 [text] session:\n" +
				"docs/auth.md:3 [text] New sessions expire after 24 hours.\n",
		},
		{
			"a partial file is marked",
			[]string{"find", "Ok"},
			"broken.go:3 [partial] function Ok()\n",
		},
		{
			"a path match has the path as its ref",
			[]string{"find", "auth"},
			"docs/auth.md [text]\n" +
				"docs/auth.md:1 [text] # Auth\n",
		},
		{
			"fuzzy matches are marked",
			[]string{"find", "stare"},
			"a.go:4 [fuzzy] type Store\n" +
				"a.go:8 [fuzzy] function NewStore(db string) *Store\n" +
				"a_test.go:3 [fuzzy] function TestNewStore(t *testing.T)\n",
		},
		{
			"the start of a name matches",
			[]string{"find", "stor kind:function"},
			"a.go:8 function NewStore(db string) *Store\n" +
				"a_test.go:3 function TestNewStore(t *testing.T)\n",
		},
		{
			"a term of two letters is not a prefix, only fuzzy",
			[]string{"find", "st"},
			"a.go:4 [fuzzy] type Store\n" +
				"a.go:8 [fuzzy] function NewStore(db string) *Store\n" +
				"a_test.go:3 [fuzzy] function TestNewStore(t *testing.T)\n",
		},
		{
			"one typo in a name",
			[]string{"find", "opeen"},
			"a.go:12 [fuzzy] method Store.Open() error\n",
		},
		{
			"kind filter",
			[]string{"find", "kind:function store"},
			"a.go:8 function NewStore(db string) *Store\n" +
				"a_test.go:3 function TestNewStore(t *testing.T)\n",
		},
		{
			"excluded term",
			[]string{"find", "lang:go -open -close -test store"},
			"a.go:4 type Store\n" +
				"a.go:8 function NewStore(db string) *Store\n" +
				"a.go:5 field Store.db string\n" +
				"a.go:3 // Store keeps sessions.\n" +
				"a.go:9 return &Store{db: db}\n" +
				"a_test.go:4 NewStore(\"x\")\n",
		},
		{
			"text mode groups lines into excerpts",
			[]string{"find", "--text", "auth"},
			"docs/auth.md:1-2 [text]\n1\t# Auth\n2\t\n",
		},
		{
			"text mode context",
			[]string{"find", "--text", "store", "--context", "0"},
			"a.go:3-4\n3\t// Store keeps sessions.\n4\ttype Store struct {\n" +
				"a.go:8-9\n8\tfunc NewStore(db string) *Store {\n9\t\treturn &Store{db: db}\n" +
				"a.go:12\n12\tfunc (s *Store) Open() error {\n" +
				"a.go:19\n19\tfunc (s *Store) close() {}\n" +
				"a_test.go:3-4\n3\tfunc TestNewStore(t *testing.T) {\n4\t\tNewStore(\"x\")\n",
		},
		{
			"an upper-case letter makes text mode case-sensitive",
			[]string{"find", "--text", "Store{", "--context", "0"},
			"a.go:9\n9\t\treturn &Store{db: db}\n",
		},
		{
			"regex implies text",
			[]string{"find", "--regex", `func \w+\(`, "--context", "0", "--limit", "2"},
			"a.go:8\n8\tfunc NewStore(db string) *Store {\n" +
				"broken.go:3\n3\tfunc Ok() {}\n" +
				"-- 4 more: explore find 'func \\w+\\(' --regex --context 0 --limit 2 --offset 2 --no-cache\n",
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, append(tc.args, "--no-cache")...)
			if got.code != 0 || got.combined() != tc.want+coverageNote {
				t.Fatalf("code %d, got\n%s\nwant\n%s", got.code, got.combined(), tc.want+coverageNote)
			}
		})
	}
}

// A prefix-only match is added below the matches a whole-token query has, and
// changes none of them.
func TestFindPrefixMatchesComeLast(t *testing.T) {
	prefixOnly := files{"storefront.go": "package a\n\nfunc Storefront() {}\n"}
	for _, args := range [][]string{{"find", "store"}, {"find", "store", "--json"}} {
		base := run(t, fixture(t, findFiles), args...)
		extended := run(t, fixture(t, findFiles.with(prefixOnly)), args...)
		if base.code != 0 || extended.code != 0 {
			t.Fatalf("%v: %+v %+v", args, base, extended)
		}
		if !strings.HasSuffix(args[len(args)-1], "json") {
			want, got := resultLines(base.stdout), resultLines(extended.stdout)
			if len(got) <= len(want) || !slices.Equal(got[:len(want)], want) {
				t.Fatalf("results of %v\n%q\nare not those of the base followed by prefix matches\n%q", args, got, want)
			}
			continue
		}
		want, got := refsOfJSON(t, base.stdout), refsOfJSON(t, extended.stdout)
		if len(got) <= len(want) || !slices.Equal(got[:len(want)], want) {
			t.Fatalf("refs of %v\n%q\nare not those of the base followed by prefix matches\n%q", args, got, want)
		}
	}
}

// resultLines are the lines of a text output without its coverage line.
func resultLines(stdout string) []string {
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	return lines[:len(lines)-1]
}

func TestFindIsByteIdentical(t *testing.T) {
	dir := fixture(t, findFiles)
	for _, args := range [][]string{
		{"find", "store"},
		{"find", "store", "--json"},
		{"find", "stare", "--json"},
		{"find", "--text", "e", "--budget", "150"},
	} {
		first := run(t, dir, args...)
		if first.code != 0 {
			t.Fatalf("%v: %+v", args, first)
		}
		for range 2 {
			if again := run(t, dir, args...); again != first {
				t.Fatalf("%v differs between runs:\n%s\n%s", args, first.stdout, again.stdout)
			}
		}
	}
}

func TestFindFilters(t *testing.T) {
	dir := fixture(t, findFiles)
	testcases := []struct {
		name string
		args []string
		want []string
	}{
		{"language", []string{"sessions", "--lang", "go"}, []string{"a.go:4", "a.go:3"}},
		{"text tier", []string{"sessions", "--lang", "text"}, []string{"config/app.yaml:1", "docs/auth.md:3"}},
		{"several languages", []string{"sessions", "--lang", "text", "--lang", "go"}, []string{"a.go:4", "a.go:3", "config/app.yaml:1", "docs/auth.md:3"}},
		{"include", []string{"sessions", "--include", "*.md"}, []string{"docs/auth.md:3"}},
		{"exclude", []string{"sessions", "--exclude", "docs", "--exclude", "*.yaml"}, []string{"a.go:4", "a.go:3"}},
		{"include and exclude", []string{"store", "--include", "*.go", "--exclude", "*_test.go", "--lang", "go", "--limit", "2"}, []string{"a.go:4", "a.go:8"}},
		{"include aims at tests", []string{"store", "--include", "**/*_test.go"}, []string{"a_test.go:3", "a_test.go:4"}},
		{"path scope", []string{"sessions", "docs"}, []string{"docs/auth.md:3"}},
		{"several paths", []string{"sessions", "docs", "config/app.yaml"}, []string{"config/app.yaml:1", "docs/auth.md:3"}},
		{"path filter", []string{"sessions path:docs"}, []string{"docs/auth.md:3"}},
		{"lang filter", []string{"sessions lang:text"}, []string{"config/app.yaml:1", "docs/auth.md:3"}},
		{"text mode scope", []string{"--text", "24", "config"}, []string{"config/app.yaml:1-3"}},
		{"text mode language", []string{"--text", "24", "--lang", "go"}, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, append([]string{"find"}, tc.args...)...)
			want := 0
			if tc.want == nil {
				want = 1
			}
			if got.code != want {
				t.Fatalf("code %d: %+v", got.code, got)
			}
			if refs := refsOfText(got.stdout); !slices.Equal(refs, tc.want) {
				t.Fatalf("refs %q, want %q\n%s", refs, tc.want, got.stdout)
			}
		})
	}
}

func TestFindPagingAndContinuation(t *testing.T) {
	dir := fixture(t, findFiles)
	testcases := []struct {
		name string
		args []string
		want string
		code int
	}{
		{
			"the first page names the rest",
			[]string{"find", "store", "--limit", "2"},
			"a.go:4 type Store\na.go:8 function NewStore(db string) *Store\n-- 7 more: explore find store --limit 2 --offset 2\n",
			0,
		},
		{
			"the last page has no footer",
			[]string{"find", "store", "--offset", "8"},
			"a_test.go:4 NewStore(\"x\")\n",
			0,
		},
		{
			"everything is carried",
			[]string{"find", "--regex", "e", "--lang", "go", "--include", "*.go", "--exclude", "sub", "--context", "2", "--limit", "1", "--budget", "500", "--root", dir, "--no-cache", "--json"},
			"explore find e --lang go --include '*.go' --exclude sub --regex --context 2 --limit 1 --offset 1 --budget 500 --root " + output.Quote(dir) + " --no-cache --json",
			0,
		},
		{"beyond the results", []string{"find", "store", "--offset", "50"}, "", 1},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, tc.args...)
			if got.code != tc.code {
				t.Fatalf("code %d: %+v", got.code, got)
			}
			switch {
			case slices.Contains(tc.args, "--json"):
				if next := parse(t, got.stdout).Omitted.Next; next != tc.want {
					t.Fatalf("next %q, want %q", next, tc.want)
				}
			case !strings.HasPrefix(got.combined(), tc.want) || !strings.Contains(got.stderr, "-- scanned"):
				t.Fatalf("got\n%s\nwant prefix\n%s", got.combined(), tc.want)
			}
		})
	}

	t.Run("a dash-led query is quoted for the next call", func(t *testing.T) {
		got := run(t, dir, "find", "--limit", "1", "--", "-zzz store")
		next := omittedNext(got.stderr)
		if got.code != 0 || next != "explore find --limit 1 --offset 1 -- '-zzz store'" {
			t.Fatalf("code %d, next %q\n%s", got.code, next, got.stdout)
		}
		if again := run(t, dir, nextArgs(t, next)...); again.code != 0 || !strings.HasPrefix(again.stdout, "a.go:8 ") {
			t.Fatalf("the next call does not continue:\n%s", again.stdout)
		}
	})
}

func TestFindFollowingNextYieldsEveryResultOnce(t *testing.T) {
	dir := fixture(t, findFiles)
	s := schema(t)
	queries := [][]string{
		{"store"},
		{"--", "-zzz store"},
		{"--text", "a", "--context", "0"},
	}
	testcases := []struct {
		name    string
		budgets []int
		asJSON  bool
	}{
		{"text", []int{100, 130, 400}, false},
		{"json", []int{250, 450}, true},
	}
	for _, query := range queries {
		for _, tc := range testcases {
			for _, budget := range tc.budgets {
				t.Run(fmt.Sprintf("%v %s %d", query, tc.name, budget), func(t *testing.T) {
					flags := []string{"--limit", "1000"}
					if tc.asJSON {
						flags = append(flags, "--json")
					}
					call := func(extra ...string) []string {
						return slices.Concat([]string{"find"}, flags, extra, query)
					}
					collect := func(out string) []string {
						if tc.asJSON {
							return refsOfJSON(t, out)
						}
						return refsOfText(out)
					}
					whole := run(t, dir, call("--budget", "100000")...)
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

func TestFindJSON(t *testing.T) {
	dir := fixture(t, findFiles)
	s := schema(t)
	testcases := []struct {
		name  string
		args  []string
		check func(t *testing.T, rs []findResult)
	}{
		{"symbols", []string{"store"}, func(t *testing.T, rs []findResult) {
			first := rs[0]
			if first.Ref != "a.go:4" || first.Line != 4 || first.End != 6 || first.Tier != "parsed" || first.Match != "symbol" ||
				first.Symbol == nil || first.Symbol.Name != "Store" || first.Preview != "type Store struct {" {
				t.Fatalf("first result %+v", first)
			}
			last := rs[len(rs)-1]
			if last.Ref != "a_test.go:4" || last.Match != "content" || last.Preview != `NewStore("x")` || last.Symbol != nil {
				t.Fatalf("last result %+v", last)
			}
		}},
		{"text tier", []string{"sessions"}, func(t *testing.T, rs []findResult) {
			if got := rs[2]; got.Path != "config/app.yaml" || got.Tier != "text" || got.Match != "content" || got.Preview != "session:" {
				t.Fatalf("result %+v", got)
			}
		}},
		{"partial tier", []string{"Ok"}, func(t *testing.T, rs []findResult) {
			if len(rs) != 1 || rs[0].Tier != "partial" {
				t.Fatalf("results %+v", rs)
			}
		}},
		{"path match", []string{"auth"}, func(t *testing.T, rs []findResult) {
			if got := rs[0]; got.Ref != "docs/auth.md" || got.Match != "path" || got.Line != 1 || got.End != 1 || got.Preview != "" {
				t.Fatalf("result %+v", got)
			}
		}},
		{"fuzzy", []string{"stare"}, func(t *testing.T, rs []findResult) {
			for _, r := range rs {
				if r.Match != "fuzzy" || r.Symbol == nil {
					t.Fatalf("result %+v", r)
				}
			}
		}},
		{"excerpt", []string{"--text", "store", "--context", "0"}, func(t *testing.T, rs []findResult) {
			if got := rs[1]; got.Ref != "a.go:8-9" || got.Line != 8 || got.End != 9 || got.Preview != "func NewStore(db string) *Store {\n\treturn &Store{db: db}" {
				t.Fatalf("result %+v", got)
			}
		}},
		{"nothing found", []string{"zzzz"}, func(t *testing.T, rs []findResult) {
			if len(rs) != 0 {
				t.Fatalf("results %+v", rs)
			}
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, append([]string{"find"}, append(tc.args, "--json")...)...)
			if got.code > 1 {
				t.Fatalf("%+v", got)
			}
			validate(t, s, got.stdout)
			tc.check(t, resultsOf(t, got.stdout))
		})
	}

	t.Run("a budget too small for the document", func(t *testing.T) {
		got := run(t, fixture(t, wide), "find", "AAAA", "--json", "--budget", "100")
		validate(t, s, got.stdout)
		if got.code != 2 || !strings.Contains(got.stderr, "--budget 100 is too small") {
			t.Fatalf("%+v", got)
		}
	})

	t.Run("input", func(t *testing.T) {
		got := run(t, dir, "find", "store", "docs", "--lang", "go", "--regex", "--json", "--context", "2")
		var doc struct {
			Input struct {
				Query string         `json:"query"`
				Scope []string       `json:"scope"`
				Flags map[string]any `json:"flags"`
			} `json:"input"`
		}
		if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
			t.Fatal(err)
		}
		in := doc.Input
		want := map[string]any{"budget": 1000.0, "limit": 20.0, "offset": 0.0, "lang": []any{"go"}, "regex": true, "text": true, "context": 2.0}
		if in.Query != "store" || !slices.Equal(in.Scope, []string{"docs"}) || fmt.Sprint(in.Flags) != fmt.Sprint(want) {
			t.Fatalf("input %+v, want flags %v", in, want)
		}
	})
}

func TestFindResultsOpenWithShow(t *testing.T) {
	dir := fixture(t, findFiles)
	var refs []string
	var previews []string
	for _, query := range [][]string{{"store"}, {"auth"}, {"stor"}, {"Ok"}, {"--text", "24"}, {"--text", "store", "--context", "0"}} {
		got := run(t, dir, append(append([]string{"find"}, query...), "--json")...)
		if got.code != 0 {
			t.Fatalf("%v: %+v", query, got)
		}
		for _, r := range resultsOf(t, got.stdout) {
			refs = append(refs, r.Ref)
			previews = append(previews, strings.Split(r.Preview, "\n")...)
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

func TestFindNeverSearchesHiddenFiles(t *testing.T) {
	dir := fixture(t, findFiles)
	for _, args := range [][]string{
		{"find", "Hidden"},
		{"find", "secret"},
		{"find", "--text", "hidden"},
		{"find", "--regex", "hid+en|package secret"},
		{"find", "--text", "refs/heads"},
		{"find", "exploreignore"},
		{"find", "Hidden", "--json"},
		{"find", "stor", "--include", "secret/**"},
	} {
		got := run(t, dir, args...)
		if got.code != 1 {
			t.Errorf("%v: code %d\n%s", args, got.code, got.stdout)
		}
		for _, leak := range []string{"secret", "Hidden", "hidden", ".git", "exploreignore"} {
			if strings.Contains(got.stdout+got.stderr, leak) && !strings.Contains(strings.Join(args, " "), leak) {
				t.Errorf("%v leaks %q:\n%s", args, leak, got.stdout)
			}
		}
	}
	for _, arg := range []string{"secret", "secret/hidden.go", ".git"} {
		if got := run(t, dir, "find", "package", arg); got.code != 2 || got.stdout != "" || !strings.Contains(got.stderr, "no such path") {
			t.Errorf("a scope of %q: %+v", arg, got)
		}
	}
}

func TestFindNeverReadsLinksIntoTheGitDirectory(t *testing.T) {
	const token = "SECRETTOKEN"
	dir := fixture(t, findFiles.with(files{".git/config": "[remote \"origin\"]\n\turl = https://user:" + token + "@example.com/x.git\n"}))
	for name, target := range map[string]string{"cfg.txt": ".git/config", "gitdir": ".git", "HEAD.txt": ".git/HEAD"} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Skip(err)
		}
	}
	testcases := []struct {
		name string
		args []string
	}{
		{"find", []string{"find", token}},
		{"find text", []string{"find", "--text", token}},
		{"find text json", []string{"find", "--text", token, "--json"}},
		{"find regex", []string{"find", "--regex", "SECRET.+"}},
		{"find head", []string{"find", "--text", "refs/heads"}},
		{"scoped to the link", []string{"find", "--text", token, "cfg.txt"}},
		{"scoped to the directory link", []string{"find", "--text", token, "gitdir"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, tc.args...)
			// The query is echoed in the output, so look for content the queries do not contain.
			if strings.Contains(got.stdout, "example.com") || strings.Contains(got.stdout, "ref: ") {
				t.Errorf("%v leaks the git directory:\n%s", tc.args, got.stdout)
			}
		})
	}
}

func TestFindCoverage(t *testing.T) {
	dir := fixture(t, findFiles.with(files{
		"big.txt":   strings.Repeat("sessions\n", 200_000),
		"latin.txt": "caf\xe9 sessions\n",
	}))
	s := schema(t)
	got := run(t, dir, "find", "sessions")
	if want := "-- scanned 8 files; skipped 2 (1 size, 1 encoding)\n"; got.stderr != want || strings.Contains(got.stdout, "big.txt") || strings.Contains(got.stdout, "latin.txt") {
		t.Fatalf("got\n%s", got.stdout)
	}
	got = run(t, dir, "find", "sessions", "--lang", "go", "--json")
	validate(t, s, got.stdout)
	var doc struct {
		Coverage struct {
			Scanned int            `json:"scanned"`
			Skipped map[string]int `json:"skipped"`
		} `json:"coverage"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Coverage.Scanned != 5 || doc.Coverage.Skipped["size"] != 1 || doc.Coverage.Skipped["encoding"] != 1 {
		t.Fatalf("coverage %+v", doc.Coverage)
	}
}

func TestFindFailures(t *testing.T) {
	dir := fixture(t, findFiles)
	s := schema(t)
	testcases := []struct {
		name string
		args []string
		want string
	}{
		{"empty query", []string{"find", ""}, "no search term"},
		{"only an exclusion", []string{"find", "--", "-store"}, "no search term"},
		{"unclosed phrase", []string{"find", `"store`}, "error"},
		{"unknown language", []string{"find", "store", "--lang", "cobol"}, `--lang names no language: "cobol"`},
		{"limit", []string{"find", "store", "--limit", "0"}, "--limit must be a whole number of at least 1"},
		{"offset", []string{"find", "store", "--offset", "x"}, "--offset must be a whole number of at least 0"},
		{"context", []string{"find", "--text", "a", "--context", "x"}, "--context must be a whole number of at least 0"},
		{"budget", []string{"find", "store", "--budget", "5"}, "--budget must be a whole number of at least 100"},
		{"regex", []string{"find", "--regex", "("}, "not a regular expression"},
		{"empty text", []string{"find", "--text", ""}, "empty search text"},
		{"missing path", []string{"find", "store", "nowhere"}, `no such path: "nowhere"`},
		{"outside the root", []string{"find", "store", "../x"}, "outside the root"},
		{"no query", []string{"find"}, "error"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			for _, asJSON := range []bool{false, true} {
				args := tc.args
				if asJSON {
					args = append([]string{args[0], "--json"}, args[1:]...)
				}
				got := run(t, dir, args...)
				if got.code != 2 || !strings.Contains(got.stderr, tc.want) || !strings.HasPrefix(got.stderr, "error: ") {
					t.Fatalf("%v: %+v", args, got)
				}
				if !asJSON {
					if got.stdout != "" {
						t.Fatalf("stdout %q", got.stdout)
					}
					continue
				}
				validate(t, s, got.stdout)
			}
		})
	}
}

func TestFindExitCodes(t *testing.T) {
	dir := fixture(t, findFiles)
	testcases := []struct {
		args []string
		want int
	}{
		{[]string{"find", "store"}, 0},
		{[]string{"find", "zzzz"}, 1},
		{[]string{"find", "--text", "zzzz"}, 1},
		{[]string{"find", "zzzz", "--json"}, 1},
		{[]string{"find", "store", "--lang", "rust"}, 1},
		{[]string{"find", "store", "--offset", "99"}, 1},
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

func (f files) with(more files) files {
	out := files{}
	for _, m := range []files{f, more} {
		for p, c := range m {
			out[p] = c
		}
	}
	return out
}

// omittedNext returns the command of the omitted footer of a text output, which
// the coverage line follows, or "".
func omittedNext(stdout string) string {
	for _, line := range strings.Split(stdout, "\n") {
		if rest, ok := strings.CutPrefix(line, "-- "); ok && strings.Contains(rest, " more: ") {
			_, cmd, _ := strings.Cut(rest, ": ")
			return cmd
		}
	}
	return ""
}
