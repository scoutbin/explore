package app_test

import (
	"slices"
	"strings"
	"testing"
)

var similarFiles = files{
	"add.go": `package a

func Add(x, y int) int { return x + y }

func sumTwo(p, q int) int {
	// names and comments change nothing
	return p + q
}

func sub(x, y int) int { return x - y }

func twice(x int) int { return x + x }

func (c *Cache) Plus(a, b int) int { return a + b }
`,
	"pick.go": `package a

func pick(x, y int) int {
	if x > y {
		return x
	}
	return y
}

func pickOne(x, y int) int {
	if x > y {
		return x
	}
	return y
	println(x)
}

func pickTwo(x, y int) int {
	if x > y {
		return x
	}
	return y
	println(x)
	println(y)
}
`,
	"add_test.go": "package a\n\nfunc addForTest(x, y int) int { return x + y }\n",
	"other.py":    "def add(x, y):\n    return x + y\n",
	"other.ts":    "function add(x: number, y: number): number { return x + y; }\n",
}

// refsOf is the ref of every result line of a text output.
func refsOf(stdout string) []string {
	var out []string
	for _, line := range strings.Split(stdout, "\n") {
		if line != "" && !strings.HasPrefix(line, "-- ") {
			out = append(out, strings.Fields(line)[0])
		}
	}
	return out
}

func TestSimilarOrder(t *testing.T) {
	dir := fixture(t, similarFiles)
	const pickQuery = "if a > b {\n\treturn a\n}\nreturn b"
	testcases := []struct {
		name string
		args []string
		want []string
	}{
		{"names do not matter", []string{"similar", "--lang", "go", "return a + b", "add.go"},
			[]string{"add.go:3", "add.go:5-8", "add.go:14", "add.go:12"}},
		{"a test comes after the code of one shape", []string{"similar", "--lang", "go", "return a + b", "add.go", "add_test.go"},
			[]string{"add.go:3", "add.go:5-8", "add.go:14", "add_test.go:3", "add.go:12"}},
		{"a whole function is a snippet", []string{"similar", "--lang", "go", "func f(a, b int) int { return a + b }", "add.go"},
			[]string{"add.go:3", "add.go:5-8", "add.go:14", "add.go:12"}},
		{"the whole body first, then the smaller of the rest", []string{"similar", "--lang", "go", pickQuery, "pick.go"},
			[]string{"pick.go:3-8", "pick.go:10-16", "pick.go:18-25"}},
		{"another language is never returned", []string{"similar", "--lang", "python", "return a + b"},
			[]string{"other.py:1-2"}},
		{"nor in a search of the whole root", []string{"similar", "--lang", "go", "return a + b"},
			[]string{"add.go:3", "add.go:5-8", "add.go:14", "add_test.go:3", "add.go:12"}},
		{"a symbol is not its own match", []string{"similar", "add.go#Add", "add.go"},
			[]string{"add.go:5-8", "add.go:14", "add.go:12"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, tc.args...)
			if got.code != 0 || !slices.Equal(refsOf(got.stdout), tc.want) {
				t.Fatalf("code %d, refs %v, want %v\n%s%s", got.code, refsOf(got.stdout), tc.want, got.stdout, got.stderr)
			}
		})
	}
}

func TestSimilarTellsStructureApart(t *testing.T) {
	dir := fixture(t, similarFiles)
	testcases := []struct {
		name    string
		snippet string
		first   string
		// below is a function that may be listed but never above first.
		below string
	}{
		{"an operator", "return a - b", "add.go:10", "add.go:3"},
		{"a repeated operand", "return a + a", "add.go:12", "add.go:3"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, "similar", "--lang", "go", tc.snippet, "add.go")
			refs := refsOf(got.stdout)
			if len(refs) == 0 || refs[0] != tc.first {
				t.Fatalf("refs %v, want %s first\n%s", refs, tc.first, got.stdout)
			}
			if i := slices.Index(refs, tc.below); i >= 0 && i < slices.Index(refs, tc.first) {
				t.Fatalf("%s ranks above %s: %v", tc.below, tc.first, refs)
			}
		})
	}
}

func TestSimilarLine(t *testing.T) {
	dir := fixture(t, similarFiles)
	got := run(t, dir, "similar", "--lang", "go", "return a + b", "add.go")
	want := "add.go:3 function Add(x, y int) int  100% identical\n"
	if !strings.HasPrefix(got.stdout, want) {
		t.Fatalf("got %q, want it to start with %q", got.stdout, want)
	}
	if !strings.HasSuffix(got.stdout, "-- scanned 1 file\n") {
		t.Fatalf("got %q", got.stdout)
	}
}

func TestSimilarUsage(t *testing.T) {
	dir := fixture(t, similarFiles)
	testcases := []struct {
		name string
		args []string
		msg  string
	}{
		{"a snippet without a language", []string{"similar", "return a + b"}, "path#Symbol"},
		{"a snippet that does not parse", []string{"similar", "--lang", "go", "return a +"}, "does not parse"},
		{"a snippet with too few tokens", []string{"similar", "--lang", "python", "pass"}, "too few tokens"},
		{"an unknown language", []string{"similar", "--lang", "cobol", "x"}, "names no language"},
		{"a language with a selector", []string{"similar", "--lang", "go", "add.go#Add"}, "does not parse"},
		{"a symbol that is not there", []string{"similar", "add.go#Missing"}, "no symbol"},
		{"a file", []string{"similar", "add.go"}, "path#Symbol"},
		{"a budget too small", []string{"similar", "add.go#Add", "--budget", "1"}, "--budget"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, tc.args...)
			if got.code != 2 || !strings.Contains(got.stderr, tc.msg) {
				t.Fatalf("code %d, stderr %q, want 2 with %q", got.code, got.stderr, tc.msg)
			}
		})
	}
}

func TestSimilarNothingFound(t *testing.T) {
	dir := fixture(t, similarFiles)
	got := run(t, dir, "similar", "--lang", "go", "for i := range a {\n\tgo b(i)\n\tdefer c(i)\n}", "add.go")
	if got.code != 1 || strings.Contains(got.stdout, "add.go") {
		t.Fatalf("code %d, got %q", got.code, got.stdout)
	}
}

func TestSimilarDeterministic(t *testing.T) {
	dir := fixture(t, similarFiles)
	args := []string{"similar", "--lang", "go", "return a + b"}
	first := run(t, dir, args...)
	for range 3 {
		if got := run(t, dir, args...); got != first {
			t.Fatalf("got %+v, want %+v", got, first)
		}
	}
}

func TestSimilarPagesWithinTheBudget(t *testing.T) {
	dir := fixture(t, similarFiles)
	args := []string{"similar", "--lang", "go", "return a + b"}
	all := refsOf(run(t, dir, args...).stdout)
	if len(all) < 4 {
		t.Fatalf("setup: %v", all)
	}
	var paged []string
	next := append(slices.Clone(args), "--limit", "2")
	for range 10 {
		got := run(t, dir, next...)
		if got.code != 0 {
			t.Fatalf("code %d: %s%s", got.code, got.stdout, got.stderr)
		}
		withinBudget(t, got.stdout, 1000)
		paged = append(paged, refsOf(got.stdout)...)
		cmd := moreCommand(got.stdout)
		if cmd == "" {
			break
		}
		next = nextArgs(t, cmd)
	}
	if !slices.Equal(paged, all) {
		t.Fatalf("pages gave %v, one call gave %v", paged, all)
	}
	small := run(t, dir, append(slices.Clone(args), "--budget", "100")...)
	withinBudget(t, small.stdout, 100)
}

func TestSimilarJSON(t *testing.T) {
	dir := fixture(t, similarFiles)
	s := schema(t)
	testcases := []struct {
		name string
		args []string
	}{
		{"a snippet", []string{"similar", "--lang", "go", "return a + b", "--json"}},
		{"a symbol", []string{"similar", "add.go#Add", "--json"}},
		{"a page", []string{"similar", "--lang", "go", "return a + b", "--limit", "1", "--json"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, tc.args...)
			if got.code != 0 {
				t.Fatalf("code %d: %s", got.code, got.stderr)
			}
			validate(t, s, got.stdout)
			if d := parse(t, got.stdout); len(d.Results) == 0 {
				t.Fatalf("no results: %s", got.stdout)
			}
		})
	}
}

func TestSimilarIsNotRouted(t *testing.T) {
	dir := fixture(t, similarFiles)
	got := run(t, dir, "similar")
	if got.code != 2 {
		t.Fatalf("code %d, want 2: %s", got.code, got.stderr)
	}
}

// moreCommand is the command of the line that says how many results follow.
func moreCommand(stdout string) string {
	for _, line := range strings.Split(stdout, "\n") {
		if strings.HasPrefix(line, "-- ") && strings.Contains(line, " more: ") {
			_, cmd, _ := strings.Cut(line, ": ")
			return cmd
		}
	}
	return ""
}

func TestSimilarSameFromTheCache(t *testing.T) {
	dir := fixture(t, similarFiles)
	cacheDir := t.TempDir()
	args := []string{"similar", "--lang", "go", "return a + b"}
	cold := runCached(t, dir, cacheDir, "b1", args...)
	warm := runCached(t, dir, cacheDir, "b1", args...)
	if cold.code != 0 || warm != cold {
		t.Fatalf("cold %+v\nwarm %+v", cold, warm)
	}
}
