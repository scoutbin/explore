package app_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

func TestOutlineText(t *testing.T) {
	dir := fixture(t, nil)
	testcases := []struct {
		name string
		args []string
		want string
	}{
		{"file", []string{"outline", "a.go"}, `a.go
4-6 type Store
  5-5 field Store.db string
8-10 function NewStore(db string) *Store
12-17 method Store.Open() error
19-19 method Store.close()
`},
		{"directory lists files, subdirectories as one line, and never the hidden", []string{"outline", "."}, `a.go
4-6 type Store
  5-5 field Store.db string
8-10 function NewStore(db string) *Store
12-17 method Store.Open() error
19-19 method Store.close()
broken.go [partial]
3-3 function Ok()
notes.md [text]
sub/ (2 files)
`},
		{"depth lists the next level", []string{"outline", "sub", "--depth", "2"}, `sub/b.go
3-3 constant Limit = 3
5-5 function Helper() int
sub/deep/c.go
3-3 function Deep()
`},
		{"depth 1 counts files below", []string{"outline", "sub"}, `sub/b.go
3-3 constant Limit = 3
5-5 function Helper() int
sub/deep/ (1 file)
`},
		{"offset skips entries and repeats the file header", []string{"outline", "a.go", "--offset", "2"}, `a.go
8-10 function NewStore(db string) *Store
12-17 method Store.Open() error
19-19 method Store.close()
`},
		{"offset skips whole directory entries", []string{"outline", ".", "--offset", "7"}, `sub/ (2 files)
`},
		{"absolute path inside the root", []string{"outline", dir + "/sub/b.go"}, `sub/b.go
3-3 constant Limit = 3
5-5 function Helper() int
`},
		{"dot segments", []string{"outline", "sub/../sub/b.go"}, `sub/b.go
3-3 constant Limit = 3
5-5 function Helper() int
`},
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

func TestOutlineNestsSameLineSymbolsByContainer(t *testing.T) {
	testcases := []struct {
		name string
		path string
		src  string
		want string
	}{
		{"fields declared together are siblings", "p.go", "package p\n\ntype Env struct {\n\tIn, Out int\n}\n", `p.go
3-5 type Env
  4-4 field Env.In int
  4-4 field Env.Out int
`},
		{"a one-line class holds its method", "p.ts", "export class P { m() {} }\n", `p.ts
1-1 class P
  1-1 method P.m()
`},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixture(t, files{tc.path: tc.src})
			got := run(t, dir, "outline", tc.path)
			if got.code != 0 || got.stdout != tc.want {
				t.Fatalf("code %d, stdout:\n%s\nwant:\n%s\nstderr: %s", got.code, got.stdout, tc.want, got.stderr)
			}
		})
	}
}

func TestOutlineFromSubdirectoryUsesTheRoot(t *testing.T) {
	dir := fixture(t, nil)
	got := run(t, dir+"/sub", "outline", "sub/b.go")
	if got.code != 0 || !strings.HasPrefix(got.stdout, "sub/b.go\n") {
		t.Fatalf("paths are relative to the root, not the current directory: code %d\n%s%s", got.code, got.stdout, got.stderr)
	}
}

func TestOutlineExitCodes(t *testing.T) {
	dir := fixture(t, map[string]string{"blob.bin": "a\x00b", "empty.go": ""})
	testcases := []struct {
		name       string
		args       []string
		code       int
		wantStderr string
	}{
		{"found", []string{"outline", "a.go"}, 0, ""},
		{"file without symbols", []string{"outline", "empty.go"}, 0, ""},
		{"text file prints nothing and hints", []string{"outline", "notes.md"}, 1, "explore find --text"},
		{"binary file", []string{"outline", "blob.bin"}, 1, ""},
		{"missing path", []string{"outline", "nope.go"}, 2, `error: no such path: "nope.go"`},
		{"the git directory", []string{"outline", ".git"}, 2, `error: no such path: ".git"`},
		{"path outside the root", []string{"outline", "../x"}, 2, "outside the root"},
		{"budget below the minimum", []string{"outline", "a.go", "--budget", "99"}, 2, "--budget"},
		{"budget that is not a number", []string{"outline", "a.go", "--budget", "many"}, 2, "--budget"},
		{"negative offset", []string{"outline", "a.go", "--offset=-1"}, 2, "--offset"},
		{"offset past the end", []string{"outline", "a.go", "--offset", "99"}, 1, ""},
		{"zero depth", []string{"outline", "sub", "--depth", "0"}, 2, "--depth"},
		{"unknown root", []string{"outline", "a.go", "--root", "nowhere"}, 2, "error:"},
	}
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
				if tc.code == 2 && strings.Contains(got.stderr, "\n\n") {
					t.Errorf("an error is one stderr line: %q", got.stderr)
				}
				switch {
				case asJSON:
					validate(t, schema(t), got.stdout)
				case tc.code != 0:
					if got.stdout != "" {
						t.Errorf("stdout must be empty, got %q", got.stdout)
					}
				}
			})
		}
	}
}

func TestOutlineHiddenIsMissing(t *testing.T) {
	dir := fixture(t, map[string]string{"key.pem": "package k\n", "link.go": ""})
	testcases := []struct{ name, hidden, missing string }{
		{"exploreignore directory", "secret", "absent"},
		{"file in a hidden directory", "secret/hidden.go", "absent/hidden.go"},
		{"nested hidden directory", "secret/more", "absent/more"},
		{"built-in credential file", "key.pem", "nokey.pem"},
		{"the ignore file itself", ".exploreignore", ".noignore"},
	}
	for _, tc := range testcases {
		for _, asJSON := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s json=%v", tc.name, asJSON), func(t *testing.T) {
				flags := []string{}
				if asJSON {
					flags = append(flags, "--json")
				}
				h := run(t, dir, append([]string{"outline", tc.hidden}, flags...)...)
				m := run(t, dir, append([]string{"outline", tc.missing}, flags...)...)
				normalise := func(r result, arg string) result {
					r.stdout = strings.ReplaceAll(r.stdout, strconv.Quote(arg), "ARG")
					r.stdout = strings.ReplaceAll(r.stdout, strings.ReplaceAll(strconv.Quote(arg), `"`, `\"`), "ARG")
					r.stderr = strings.ReplaceAll(r.stderr, strconv.Quote(arg), "ARG")
					return r
				}
				if h.code != 2 || normalise(h, tc.hidden) != normalise(m, tc.missing) {
					t.Fatalf("hidden: %+v\nmissing: %+v", h, m)
				}
			})
		}
	}
}

func TestOutlineNeverListsHiddenPaths(t *testing.T) {
	dir := fixture(t, map[string]string{"key.pem": "x\n"})
	for _, args := range [][]string{{"outline", ".", "--depth", "5"}, {"outline", ".", "--depth", "5", "--json"}} {
		got := run(t, dir, args...)
		for _, leak := range []string{"secret", "Hidden", "key.pem", "exploreignore"} {
			if strings.Contains(got.stdout+got.stderr, leak) {
				t.Errorf("%v leaks %q:\n%s", args, leak, got.stdout)
			}
		}
	}
}

func TestOutlineIsByteIdentical(t *testing.T) {
	dir := fixture(t, nil)
	for _, args := range [][]string{
		{"outline", ".", "--depth", "3"},
		{"outline", ".", "--depth", "3", "--json"},
		{"outline", "a.go", "--budget", "100"},
	} {
		first := run(t, dir, args...)
		for range 2 {
			if again := run(t, dir, args...); again != first {
				t.Fatalf("%v differs between runs:\n%s\n%s", args, first.stdout, again.stdout)
			}
		}
	}
}

func TestOutlineJSON(t *testing.T) {
	dir := fixture(t, nil)
	s := schema(t)
	got := run(t, dir, "outline", ".", "--depth", "2", "--json")
	if got.code != 0 {
		t.Fatalf("code %d: %s", got.code, got.stderr)
	}
	validate(t, s, got.stdout)
	doc := parse(t, got.stdout)
	if doc.Omitted != nil {
		t.Fatalf("nothing was cut, got %+v", doc.Omitted)
	}
	type node struct {
		Path    string
		Tier    string
		Files   *int
		Symbols []struct {
			Ref      string
			Children []json.RawMessage
		}
	}
	var tree []node
	for _, r := range doc.Results {
		var v node
		if err := json.Unmarshal(r, &v); err != nil {
			t.Fatal(err)
		}
		tree = append(tree, v)
	}
	var paths []string
	for _, f := range tree {
		paths = append(paths, f.Path+":"+f.Tier)
	}
	if want := "a.go:parsed broken.go:partial notes.md:text sub/b.go:parsed sub/deep:"; strings.Join(paths, " ") != want {
		t.Fatalf("results: %v", paths)
	}
	if tree[0].Symbols[0].Ref != "a.go:4-6" || len(tree[0].Symbols[0].Children) != 1 {
		t.Fatalf("the type holds its field as a child: %+v", tree[0].Symbols[0])
	}
	if tree[4].Files == nil || *tree[4].Files != 1 {
		t.Fatalf("a directory result carries its file count: %+v", tree[4])
	}
}

// textEntries lists what a page of text output shows, one item per outline entry,
// so pages can be compared with the whole outline.
func textEntries(out string) []string {
	var items []string
	head, pending := "", false
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		switch {
		case line == "" || strings.HasPrefix(line, "-- "):
		case line[0] != ' ' && !unicode.IsDigit(rune(line[0])):
			head, pending = line, true
			items = append(items, head+"|")
		default:
			if pending {
				items = items[:len(items)-1]
				pending = false
			}
			items = append(items, head+"|"+strings.TrimSpace(line))
		}
	}
	return items
}

func jsonEntries(t *testing.T, stdout string) []string {
	t.Helper()
	var items []string
	var walk func(path string, nodes []json.RawMessage)
	walk = func(path string, nodes []json.RawMessage) {
		for _, n := range nodes {
			var v struct {
				Ref      string
				Children []json.RawMessage
			}
			if err := json.Unmarshal(n, &v); err != nil {
				t.Fatal(err)
			}
			items = append(items, path+"|"+v.Ref)
			walk(path, v.Children)
		}
	}
	for _, r := range parse(t, stdout).Results {
		var v struct {
			Path    string
			Files   *int
			Symbols []json.RawMessage
		}
		if err := json.Unmarshal(r, &v); err != nil {
			t.Fatal(err)
		}
		if len(v.Symbols) == 0 {
			items = append(items, v.Path+"|")
		}
		walk(v.Path, v.Symbols)
	}
	return items
}

func TestOutlineFollowingNextYieldsEveryEntryOnce(t *testing.T) {
	dir := fixture(t, nil)
	s := schema(t)
	testcases := []struct {
		name    string
		budgets []int
		asJSON  bool
	}{
		{"text", []int{100, 120, 200, 400}, false},
		{"json", []int{200, 300, 600}, true},
	}
	for _, tc := range testcases {
		collect := func(out string) []string {
			if tc.asJSON {
				return jsonEntries(t, out)
			}
			return textEntries(out)
		}
		base := []string{"outline", ".", "--depth", "3"}
		if tc.asJSON {
			base = append(base, "--json")
		}
		whole := run(t, dir, append(base, "--budget", "100000")...)
		if whole.code != 0 {
			t.Fatalf("whole outline: %+v", whole)
		}
		want := collect(whole.stdout)
		for _, budget := range tc.budgets {
			t.Run(fmt.Sprintf("%s budget %d", tc.name, budget), func(t *testing.T) {
				var got []string
				args := append(append([]string{}, base...), "--budget", strconv.Itoa(budget))
				for page := 0; ; page++ {
					if page > 100 {
						t.Fatal("next does not advance")
					}
					r := run(t, dir, args...)
					if r.code != 0 {
						t.Fatalf("page %d: %+v", page, r)
					}
					withinBudget(t, r.stdout, budget)
					got = append(got, collect(r.stdout)...)
					var next string
					if tc.asJSON {
						validate(t, s, r.stdout)
						doc := parse(t, r.stdout)
						if doc.Budget.Limit != budget || doc.Budget.Used > budget {
							t.Fatalf("budget: %+v", doc.Budget)
						}
						if doc.Omitted != nil {
							next = doc.Omitted.Next
						}
					} else {
						next = textNext(r.stdout)
					}
					if next == "" {
						break
					}
					args = nextArgs(t, next)
				}
				if strings.Join(got, "\n") != strings.Join(want, "\n") {
					t.Fatalf("pages together:\n%s\nwhole outline:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
			})
		}
	}
}

func TestOutlineOmittedBlockListsWhatWasCut(t *testing.T) {
	dir := fixture(t, nil)
	r := run(t, dir, "outline", "a.go", "--budget", "200", "--json")
	if r.code != 0 {
		t.Fatalf("%+v", r)
	}
	validate(t, schema(t), r.stdout)
	doc := parse(t, r.stdout)
	if doc.Omitted == nil || doc.Omitted.Count < 1 {
		t.Fatalf("a 200 token budget cuts the outline: %s", r.stdout)
	}
	shown := jsonEntries(t, r.stdout)
	if total := len(shown) + doc.Omitted.Count; total != 5 {
		t.Fatalf("shown %d plus omitted %d is not the 5 entries of the file", len(shown), doc.Omitted.Count)
	}
	for i, ref := range doc.Omitted.Refs {
		if want := []string{"a.go:8-10", "a.go:12-17", "a.go:19-19"}; !strings.HasPrefix(ref, "a.go:") || i >= len(want) {
			t.Errorf("unexpected omitted ref %q", ref)
		}
	}
}
