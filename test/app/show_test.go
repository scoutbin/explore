package app_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// bigPy is a class of ten methods, each long enough that folding matters.
func bigPy() string {
	var b strings.Builder
	b.WriteString("class Big:\n")
	for i := range 10 {
		fmt.Fprintf(&b, "    def m%d(self):\n", i)
		for j := range 8 {
			fmt.Fprintf(&b, "        v%d = %d\n", j, i*j)
		}
		b.WriteString("        return v0\n\n")
	}
	return b.String()
}

func showFixture(t *testing.T) string {
	t.Helper()
	return fixture(t, map[string]string{
		"big.py":    bigPy(),
		"blob.bin":  "a\x00b",
		"q.go":      "package q\n\nvar u = \"http://x:80/p\"\n\nfunc Q() {}\n",
		"long.txt":  "short\n" + strings.Repeat("x", 3000) + "\nend\n",
		"a_test.go": "package a\n\nfunc NewStore() {}\n",
	})
}

func TestShowText(t *testing.T) {
	dir := showFixture(t)
	testcases := []struct {
		name string
		args []string
		want string
	}{
		{"whole file", []string{"show", "sub/b.go"}, "sub/b.go:1-5\n1\tpackage sub\n2\t\n3\tconst Limit = 3\n4\t\n5\tfunc Helper() int { return Limit }\n"},
		{"line with context", []string{"show", "a.go:13", "--context", "1"}, "a.go:12-14\n12\tfunc (s *Store) Open() error {\n13\t\tif s.db == \"\" {\n14\t\t\treturn nil\n"},
		{"line near the start is clamped", []string{"show", "a.go:1", "--context", "1"}, "a.go:1-2\n1\tpackage a\n2\t\n"},
		{"range", []string{"show", "a.go:8-9"}, "a.go:8-9\n8\tfunc NewStore(db string) *Store {\n9\t\treturn &Store{db: db}\n"},
		{"count form", []string{"show", "a.go:8+2"}, "a.go:8-9\n8\tfunc NewStore(db string) *Store {\n9\t\treturn &Store{db: db}\n"},
		{"range past the end is clamped", []string{"show", "sub/b.go:4-99"}, "sub/b.go:4-5\n4\t\n5\tfunc Helper() int { return Limit }\n"},
		{"regex shows the first match and lists the others", []string{"show", "a.go:/db/", "--context", "0"}, "a.go:5-5\n5\t\tdb string\n-- also: a.go:8\n-- also: a.go:9\n-- also: a.go:13\n"},
		{"regex with a colon and slashes", []string{"show", "q.go:/http://x:80/", "--context", "0"}, "q.go:3-3\n3\tvar u = \"http://x:80/p\"\n"},
		{"symbol", []string{"show", "sub/b.go#Helper"}, "sub/b.go:5-5 function Helper\n5\tfunc Helper() int { return Limit }\n"},
		{"member", []string{"show", "a.go#Store.close"}, "a.go:19-19 method Store.close\n19\tfunc (s *Store) close() {}\n"},
		{"bare name", []string{"show", "Helper"}, "sub/b.go:5-5 function Helper\n5\tfunc Helper() int { return Limit }\n"},
		{"bare name prefers code to tests", []string{"show", "NewStore"}, "a.go:8-10 function NewStore\n8\tfunc NewStore(db string) *Store {\n9\t\treturn &Store{db: db}\n10\t}\n-- also: a_test.go:3-3\n"},
		{"text file", []string{"show", "notes.md:1"}, "notes.md:1-3 [text]\n1\t# Notes\n2\t\n3\tplain text\n"},
		{"file path with dot segments", []string{"show", "sub/../sub/b.go:3"}, "sub/b.go:1-5\n1\tpackage sub\n2\t\n3\tconst Limit = 3\n4\t\n5\tfunc Helper() int { return Limit }\n"},
		{"several selectors keep their order", []string{"show", "sub/b.go:3", "a.go:1", "--context", "0"}, "sub/b.go:3-3\n3\tconst Limit = 3\na.go:1-1\n1\tpackage a\n"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, tc.args...)
			if got.code != 0 || got.stdout != tc.want {
				t.Fatalf("code %d, stdout:\n%s\nwant:\n%s\nstderr: %s", got.code, got.stdout, tc.want, got.stderr)
			}
		})
	}
}

func TestShowCutsLongLines(t *testing.T) {
	dir := showFixture(t)
	got := run(t, dir, "show", "long.txt:2", "--context", "0")
	if got.code != 0 {
		t.Fatalf("%+v", got)
	}
	line := strings.Split(got.stdout, "\n")[1]
	if !strings.HasSuffix(line, "…[cut]") || len(line) > 1024+len("2\t")+len("…[cut]") || len(line) < 1000 {
		t.Fatalf("line is %d bytes: %q", len(line), line[:40])
	}
}

func TestShowExitCodes(t *testing.T) {
	dir := showFixture(t)
	testcases := []struct {
		name       string
		args       []string
		code       int
		wantStderr string
		wantStdout string // text mode; "" means empty
	}{
		{"found", []string{"show", "a.go:1"}, 0, "", "a.go:1-4"},
		{"missing path among valid selectors", []string{"show", "a.go:1", "nope.go:1", "sub/b.go"}, 2, `no such path: "nope.go"`, ""},
		{"hidden path among valid selectors", []string{"show", "a.go:1", "secret/hidden.go:1"}, 2, "no such path", ""},
		{"unknown symbol among valid ones", []string{"show", "a.go:1", "Nothing", "sub/b.go:3"}, 0, "Nothing: no definition of that name", "a.go:1-4"},
		{"unknown symbol in a file among valid ones", []string{"show", "a.go#Nothing", "sub/b.go:3"}, 0, "a.go#Nothing", "sub/b.go:1-5"},
		{"nothing matches", []string{"show", "Nothing"}, 1, "no definition", ""},
		{"no line matches", []string{"show", "a.go:/zzz/"}, 1, "no line matches", ""},
		{"line past the end", []string{"show", "a.go:99"}, 1, "past the end", ""},
		{"directory", []string{"show", "sub"}, 2, "explore outline sub", ""},
		{"zero line is malformed", []string{"show", "a.go:0"}, 2, "malformed selector", ""},
		{"reversed range is malformed", []string{"show", "a.go:5-2"}, 2, "malformed selector", ""},
		{"bad regex is malformed", []string{"show", "a.go:/(/"}, 2, "malformed selector", ""},
		{"path outside the root", []string{"show", "../x"}, 2, "outside the root", ""},
		{"the git directory", []string{"show", ".git/HEAD:1"}, 2, "no such path", ""},
		{"budget below the minimum", []string{"show", "a.go", "--budget", "99"}, 2, "--budget", ""},
		{"negative context", []string{"show", "a.go:1", "--context=-1"}, 2, "--context", ""},
		{"binary file", []string{"show", "blob.bin:1"}, 1, "skipped", ""},
	}
	s := schema(t)
	for _, tc := range testcases {
		for _, asJSON := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s json=%v", tc.name, asJSON), func(t *testing.T) {
				args := tc.args
				if asJSON {
					args = append(append([]string{}, args...), "--json")
				}
				got := run(t, dir, args...)
				if got.code != tc.code {
					t.Fatalf("code %d, want %d\nstdout: %s\nstderr: %s", got.code, tc.code, got.stdout, got.stderr)
				}
				if !strings.Contains(got.stderr, tc.wantStderr) {
					t.Errorf("stderr %q does not contain %q", got.stderr, tc.wantStderr)
				}
				if asJSON {
					if got.stdout == "" && strings.Contains(got.stderr, "--budget") {
						return
					}
					validate(t, s, got.stdout)
					return
				}
				if !strings.HasPrefix(got.stdout, tc.wantStdout) || (tc.wantStdout == "" && got.stdout != "") {
					t.Errorf("stdout %q, want prefix %q", got.stdout, tc.wantStdout)
				}
			})
		}
	}
}

func TestShowHiddenIsMissing(t *testing.T) {
	dir := showFixture(t)
	testcases := []struct{ hidden, missing string }{
		{"secret/hidden.go:3", "gone/hidden.go:3"},
		{"secret/hidden.go#Hidden", "gone/hidden.go#Hidden"},
		{"secret/more/x.txt:/hidden/", "gone/more/x.txt:/hidden/"},
		{".git/HEAD:1", "gone/HEAD:1"},
	}
	for _, tc := range testcases {
		for _, asJSON := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s json=%v", tc.hidden, asJSON), func(t *testing.T) {
				flags := []string{}
				if asJSON {
					flags = []string{"--json"}
				}
				h := run(t, dir, append([]string{"show", "a.go:1", tc.hidden}, flags...)...)
				m := run(t, dir, append([]string{"show", "a.go:1", tc.missing}, flags...)...)
				path := func(s string) string { return strings.SplitN(strings.SplitN(s, ":", 2)[0], "#", 2)[0] }
				same := func(r result, p string) result {
					r.stdout = strings.ReplaceAll(r.stdout, p, "PATH")
					r.stderr = strings.ReplaceAll(r.stderr, p, "PATH")
					return r
				}
				hr, mr := same(h, path(tc.hidden)), same(m, path(tc.missing))
				hr.stdout, mr.stdout = strings.ReplaceAll(hr.stdout, tc.hidden, "SEL"), strings.ReplaceAll(mr.stdout, tc.missing, "SEL")
				hr.stderr, mr.stderr = strings.ReplaceAll(hr.stderr, tc.hidden, "SEL"), strings.ReplaceAll(mr.stderr, tc.missing, "SEL")
				if hr != mr || h.code != 2 {
					t.Fatalf("hidden %+v\nmissing %+v", h, m)
				}
			})
		}
	}
}

func TestShowIsByteIdentical(t *testing.T) {
	dir := showFixture(t)
	for _, asJSON := range []bool{false, true} {
		args := []string{"show", "big.py#Big", "a.go#Store", "Helper", "q.go:/Q/", "--budget", "300"}
		if asJSON {
			args = append(args, "--json")
		}
		first := run(t, dir, args...)
		for range 3 {
			if again := run(t, dir, args...); again != first {
				t.Fatalf("json=%v: output differs between runs:\n%s\n---\n%s", asJSON, first.stdout, again.stdout)
			}
		}
	}
}

var headerLine = regexp.MustCompile(`^[^\t]+:\d+-\d+( |$)`)

// textRefs lists the refs of the results of a text output.
func textRefs(out string) []string {
	var refs []string
	for _, l := range strings.Split(out, "\n") {
		if headerLine.MatchString(l) && !strings.HasPrefix(l, "-- ") {
			refs = append(refs, strings.Fields(l)[0])
		}
	}
	return refs
}

func jsonRefs(t *testing.T, stdout string) []string {
	t.Helper()
	var refs []string
	for _, raw := range parse(t, stdout).Results {
		var r struct{ Ref string }
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		refs = append(refs, r.Ref)
	}
	return refs
}

func TestShowFollowingNextYieldsEveryResultOnce(t *testing.T) {
	dir := showFixture(t)
	s := schema(t)
	selectors := []string{"a.go", "sub/b.go", "notes.md", "q.go", "Helper", "big.py#Big", "a.go:8-10"}
	testcases := []struct {
		name    string
		budgets []int
		asJSON  bool
	}{
		{"text", []int{100, 150, 300, 600}, false},
		{"json", []int{300, 500, 900}, true},
	}
	for _, tc := range testcases {
		base := append([]string{"show"}, selectors...)
		if tc.asJSON {
			base = append(base, "--json")
		}
		whole := run(t, dir, append(base, "--budget", "100000")...)
		if whole.code != 0 {
			t.Fatalf("whole: %+v", whole)
		}
		var want []string
		if tc.asJSON {
			want = jsonRefs(t, whole.stdout)
		} else {
			want = textRefs(whole.stdout)
		}
		if len(want) != len(selectors) {
			t.Fatalf("whole output has %d results: %v", len(want), want)
		}
		for _, budget := range tc.budgets {
			t.Run(fmt.Sprintf("%s budget %d", tc.name, budget), func(t *testing.T) {
				var got []string
				args := append(append([]string{}, base...), "--budget", strconv.Itoa(budget))
				for page := 0; ; page++ {
					if page > 50 {
						t.Fatal("next does not advance")
					}
					r := run(t, dir, args...)
					if r.code != 0 {
						t.Fatalf("page %d: %+v", page, r)
					}
					withinBudget(t, r.stdout, budget)
					var next string
					if tc.asJSON {
						validate(t, s, r.stdout)
						doc := parse(t, r.stdout)
						if doc.Budget.Limit != budget || doc.Budget.Used > budget {
							t.Fatalf("budget: %+v", doc.Budget)
						}
						got = append(got, jsonRefs(t, r.stdout)...)
						if doc.Omitted != nil {
							next = doc.Omitted.Next
							if doc.Omitted.Count == 0 {
								t.Fatalf("omitted without a count: %s", r.stdout)
							}
						}
					} else {
						got = append(got, textRefs(r.stdout)...)
						next = textNext(r.stdout)
					}
					if next == "" {
						break
					}
					args = nextArgs(t, next)
				}
				if len(got) != len(want) {
					t.Fatalf("pages gave %v, whole output %v", got, want)
				}
				for i := range want {
					// A folded result keeps its start; its end may be the same.
					if !strings.HasPrefix(got[i], strings.Split(want[i], ":")[0]+":") {
						t.Fatalf("result %d is %s, want %s", i, got[i], want[i])
					}
				}
			})
		}
	}
}

// excerptNumbers lists the line numbers of the excerpt lines of a text output.
func excerptNumbers(out string) []int {
	var ns []int
	for _, l := range strings.Split(out, "\n") {
		if n, _, ok := strings.Cut(l, "\t"); ok {
			if v, err := strconv.Atoi(n); err == nil {
				ns = append(ns, v)
			}
		}
	}
	return ns
}

var foldLine = regexp.MustCompile(`(?m)^-- folded (\d+)-(\d+): (explore show .*)$`)

func TestShowFoldCommandsShowExactlyTheirRange(t *testing.T) {
	dir := showFixture(t)
	testcases := []struct {
		name string
		args []string
	}{
		{"symbol folded by its members", []string{"show", "big.py#Big", "--budget", "400"}},
		{"symbol folded down to its head", []string{"show", "big.py#Big", "--budget", "150"}},
		{"file", []string{"show", "big.py", "--budget", "300"}},
		{"line range cutting through symbols", []string{"show", "big.py:5-70", "--budget", "200"}},
		{"regex excerpt", []string{"show", "big.py:/v3/", "--context", "40", "--budget", "200"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, tc.args...)
			if got.code != 0 {
				t.Fatalf("%+v", got)
			}
			withinBudget(t, got.stdout, budgetOf(t, tc.args))
			folds := foldLine.FindAllStringSubmatch(got.stdout, -1)
			if len(folds) == 0 {
				t.Fatalf("nothing is folded:\n%s", got.stdout)
			}
			shown := excerptNumbers(got.stdout)
			for _, f := range folds {
				a, _ := strconv.Atoi(f[1])
				b, _ := strconv.Atoi(f[2])
				for _, n := range shown {
					if n >= a && n <= b {
						t.Errorf("line %d is both shown and folded %d-%d", n, a, b)
					}
				}
				r := run(t, dir, nextArgs(t, f[3])...)
				if r.code != 0 {
					t.Fatalf("%s: %+v", f[3], r)
				}
				ns := excerptNumbers(r.stdout)
				if len(ns) == 0 || ns[0] != a || ns[len(ns)-1] != b || len(ns) != b-a+1 {
					t.Errorf("%s shows lines %v, want %d-%d", f[3], ns, a, b)
				}
			}
		})
	}
}

func budgetOf(t *testing.T, args []string) int {
	t.Helper()
	for i, a := range args {
		if a == "--budget" {
			n, _ := strconv.Atoi(args[i+1])
			return n
		}
	}
	return 2000
}

func TestShowFoldsAreComplete(t *testing.T) {
	dir := showFixture(t)
	// Shown and folded lines together are exactly the block.
	got := run(t, dir, "show", "big.py#Big", "--budget", "400")
	m := regexp.MustCompile(`^big.py:(\d+)-(\d+)`).FindStringSubmatch(got.stdout)
	start, _ := strconv.Atoi(m[1])
	end, _ := strconv.Atoi(m[2])
	covered := map[int]bool{}
	for _, n := range excerptNumbers(got.stdout) {
		covered[n] = true
	}
	for _, f := range foldLine.FindAllStringSubmatch(got.stdout, -1) {
		a, _ := strconv.Atoi(f[1])
		b, _ := strconv.Atoi(f[2])
		for n := a; n <= b; n++ {
			covered[n] = true
		}
	}
	for n := start; n <= end; n++ {
		if !covered[n] {
			t.Errorf("line %d is neither shown nor folded:\n%s", n, got.stdout)
		}
	}
}

func TestShowOutlineRefsRoundTrip(t *testing.T) {
	dir := showFixture(t)
	outline := run(t, dir, "outline", ".", "--depth", "3", "--budget", "100000", "--json")
	if outline.code != 0 {
		t.Fatalf("%+v", outline)
	}
	var refs []string
	for _, raw := range parse(t, outline.stdout).Results {
		var f struct {
			Symbols []struct{ Ref string } `json:"symbols"`
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		for _, s := range f.Symbols {
			refs = append(refs, s.Ref)
		}
	}
	if len(refs) < 10 {
		t.Fatalf("outline gave %d refs", len(refs))
	}
	s := schema(t)
	for _, ref := range refs {
		for _, asJSON := range []bool{false, true} {
			args := []string{"show", ref, "--budget", "100000"}
			if asJSON {
				args = append(args, "--json")
			}
			got := run(t, dir, args...)
			if got.code != 0 {
				t.Fatalf("%s: %+v", ref, got)
			}
			if asJSON {
				validate(t, s, got.stdout)
				if r := jsonRefs(t, got.stdout); len(r) != 1 || r[0] != ref {
					t.Fatalf("%s shows %v", ref, r)
				}
			} else if head, _, _ := strings.Cut(got.stdout, "\n"); strings.Fields(head)[0] != ref {
				t.Fatalf("%s shows:\n%s", ref, got.stdout)
			}
		}
	}
}

func TestShowJSON(t *testing.T) {
	dir := showFixture(t)
	s := schema(t)
	got := run(t, dir, "show", "big.py#Big", "a.go:/db/", "--budget", "500", "--json")
	if got.code != 0 {
		t.Fatalf("%+v", got)
	}
	validate(t, s, got.stdout)
	var results []struct {
		Ref    string
		Lines  []struct{ N int }
		Folded []struct{ Line, End int }
		Also   []string
	}
	for _, raw := range parse(t, got.stdout).Results {
		var r struct {
			Ref    string
			Lines  []struct{ N int }
			Folded []struct{ Line, End int }
			Also   []string
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		results = append(results, r)
	}
	if len(results) == 0 || len(results[0].Folded) == 0 || len(results[0].Lines) == 0 {
		t.Fatalf("the class is not folded:\n%s", got.stdout)
	}
	for _, f := range results[0].Folded {
		for _, l := range results[0].Lines {
			if l.N >= f.Line && l.N <= f.End {
				t.Errorf("line %d is both shown and folded", l.N)
			}
		}
	}
}

func TestPathThroughFileIsMissing(t *testing.T) {
	dir := showFixture(t)
	testcases := []struct {
		name string
		args func(p string) []string
	}{
		{"show", func(p string) []string { return []string{"show", p + ":1"} }},
		{"outline", func(p string) []string { return []string{"outline", p} }},
		{"refs", func(p string) []string { return []string{"refs", "Store", p} }},
	}
	const throughFile, missing = "a.go/x", "gone/x"
	same := func(r result, p string) result {
		r.stdout = strings.ReplaceAll(r.stdout, p, "PATH")
		r.stderr = strings.ReplaceAll(r.stderr, p, "PATH")
		return r
	}
	for _, tc := range testcases {
		for _, asJSON := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s json=%v", tc.name, asJSON), func(t *testing.T) {
				flags := []string{}
				if asJSON {
					flags = []string{"--json"}
				}
				f := run(t, dir, append(tc.args(throughFile), flags...)...)
				m := run(t, dir, append(tc.args(missing), flags...)...)
				if same(f, throughFile) != same(m, missing) || f.code != 2 || !strings.Contains(f.stderr+f.stdout, "no such path") {
					t.Fatalf("through a file %+v\nmissing %+v", f, m)
				}
			})
		}
	}
}
