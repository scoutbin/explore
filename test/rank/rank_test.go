package rank_test

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/detect"
	"github.com/scoutbin/explore/internal/rank"
	"github.com/scoutbin/explore/internal/scan"
	"github.com/scoutbin/explore/internal/symbols"
)

func TestFindOrder(t *testing.T) {
	testcases := []struct {
		name  string
		query string
		opts  rank.Options
		files []rank.File
		extra []string // paths with no candidate file
		want  []string
	}{
		{
			name:  "exact name, then full coverage, then partial",
			query: "user session",
			files: []rank.File{file("a.go", sym("Session", 1), sym("NewUserSession", 10), sym("UserSession", 20), sym("User", 30))},
			want: []string{
				"def a.go:20 UserSession",
				"def a.go:10 NewUserSession",
				"def a.go:1 Session",
				"def a.go:30 User",
			},
		},
		{
			name:  "definitions above paths above content, whatever the coverage",
			query: "user session",
			opts:  rank.Options{Context: 1},
			files: []rank.File{{
				Path: "internal/user/session.go", Lang: "go", Lines: 50, Symbols: []symbols.Symbol{sym("Session", 5)},
				Hits: []scan.Hit{{Line: 20, Terms: 3}},
			}},
			extra: []string{"internal/user/session_store.go"},
			want: []string{
				"def internal/user/session.go:5 Session",
				"path internal/user/session.go",
				"path internal/user/session_store.go",
				"content internal/user/session.go:19-21",
			},
		},
		{
			name:  "a whole token beats a prefix match whatever the field",
			query: "spine",
			files: []rank.File{file("a.go", sym("Spineless", 1), sym("Handle", 10, doc("the spine here")), sym("Spine", 20))},
			want:  []string{"def a.go:20 Spine", "def a.go:10 Handle", "def a.go:1 Spineless"},
		},
		{
			name:  "a whole token in content beats a prefix definition",
			query: "spine",
			files: []rank.File{
				file("a.go", sym("Spineless", 1)),
				{Path: "b.txt", Lines: 9, Hits: []scan.Hit{{Line: 3, Terms: 1}}},
			},
			want: []string{"content b.txt:3-3", "def a.go:1 Spineless"},
		},
		{
			name:  "a prefix of three letters matches",
			query: "spi",
			files: []rank.File{file("a.go", sym("Spine", 1), sym("Other", 10))},
			want:  []string{"def a.go:1 Spine"},
		},
		{
			name:  "a term of two letters matches whole tokens only",
			query: "sp",
			files: []rank.File{file("a.go", sym("Spine", 1), sym("Sp", 10))},
			want:  []string{"def a.go:10 Sp"},
		},
		{
			name:  "exclusion is whole-token",
			query: "spi -spin",
			files: []rank.File{file("a.go", sym("Spine", 1), sym("Spin", 10), sym("Spinner", 20))},
			want:  []string{"def a.go:1 Spine", "def a.go:20 Spinner"},
		},
		{
			name:  "full coverage by prefix ranks between whole coverage and partial",
			query: "user sess",
			files: []rank.File{file("a.go", sym("User", 1), sym("UserSession", 10), sym("NewUserSess", 20), sym("UserSess", 30))},
			want: []string{
				"def a.go:30 UserSess",
				"def a.go:20 NewUserSess",
				"def a.go:10 UserSession",
				"def a.go:1 User",
			},
		},
		{
			name:  "the last word of a phrase may be a prefix",
			query: `"user sess"`,
			files: []rank.File{file("a.go", sym("SessionUser", 1), sym("UserSession", 10))},
			want:  []string{"def a.go:10 UserSession"},
		},
		{
			name:  "a path holds a word by prefix below a whole word",
			query: "session",
			files: []rank.File{file("a/sessionize.go"), file("b/sessions.go")},
			want:  []string{"path b/sessions.go", "path a/sessionize.go"},
		},
		{
			name:  "an excerpt with a whole token beats one with a prefix",
			query: "spine",
			files: []rank.File{
				{Path: "a.txt", Lines: 9, Hits: []scan.Hit{{Line: 3, Terms: 1, Prefix: 1}}},
				{Path: "b.txt", Lines: 9, Hits: []scan.Hit{{Line: 3, Terms: 1}}},
			},
			want: []string{"content b.txt:3-3", "content a.txt:3-3"},
		},
		{
			name:  "field boosts: a name match beats a doc match",
			query: "parse",
			files: []rank.File{file("a.go", sym("Handle", 1, doc("parse the input")), sym("ParseInput", 10))},
			want:  []string{"def a.go:10 ParseInput", "def a.go:1 Handle"},
		},
		{
			name:  "rare terms count more than common ones",
			query: "rare common",
			files: []rank.File{file("a.go",
				sym("Common1", 1), sym("Common2", 2), sym("Common3", 3), sym("Common4", 4), sym("Rare", 5))},
			want: []string{
				"def a.go:5 Rare",
				"def a.go:1 Common1",
				"def a.go:2 Common2",
				"def a.go:3 Common3",
				"def a.go:4 Common4",
			},
		},
		{
			name:  "signature, doc and owner words reach the symbol",
			query: "token store",
			files: []rank.File{file("a.go",
				sym("Get", 1, owner("TokenStore")),
				sym("Put", 10, sig("(token string, store int)")),
				sym("Del", 20, doc("removes a token from the store")),
				sym("Other", 30))},
			want: []string{"def a.go:1 Get", "def a.go:10 Put", "def a.go:20 Del"},
		},
		{
			name:  "tests rank below source",
			query: "handler",
			files: []rank.File{
				file("handler_test.go", sym("Handler", 1)),
				file("docs/handler.go", sym("Handler", 1)),
				file("src/handler.go", sym("Handler", 1)),
			},
			want: []string{
				"def src/handler.go:1 Handler",
				"def handler_test.go:1 Handler",
				"def docs/handler.go:1 Handler",
				"path src/handler.go",
				"path handler_test.go",
				"path docs/handler.go",
			},
		},
		{
			name:  "a query that names tests ranks them like source",
			query: "handler test",
			files: []rank.File{file("handler_test.go", sym("Handler", 1)), file("src/handler.go", sym("Handler", 1))},
			want:  []string{"def handler_test.go:1 Handler", "def src/handler.go:1 Handler", "path handler_test.go", "path src/handler.go"},
		},
		{
			name:  "--include targeting tests",
			query: "handler",
			opts:  rank.Options{Targeted: true},
			files: []rank.File{file("handler_test.go", sym("Handler", 1)), file("src/handler.go", sym("Handler", 1))},
			want:  []string{"def handler_test.go:1 Handler", "def src/handler.go:1 Handler", "path handler_test.go", "path src/handler.go"},
		},
		{
			name:  "tie-break: exported, kind, depth, path, line",
			query: "item",
			files: []rank.File{
				file("z.go", sym("Item", 9, kind(symbols.Type))),
				file("a/b/x.go", sym("Item", 1)),
				file("a.go", sym("item", 5, unexported), sym("Item", 8), sym("Item", 3)),
				file("b.go", sym("Item", 2)),
			},
			want: []string{
				"def a.go:3 Item",
				"def a.go:8 Item",
				"def b.go:2 Item",
				"def a/b/x.go:1 Item",
				"def z.go:9 Item",
				"def a.go:5 item",
			},
		},
		{
			name:  "exclusion drops symbols and paths that hold the term",
			query: "session -admin",
			files: []rank.File{
				file("a.go", sym("Session", 1), sym("AdminSession", 5), sym("Session2", 9, doc("for the admin"))),
				file("admin/s.go", sym("Session", 1)),
			},
			want: []string{"def a.go:1 Session"},
		},
		{
			name:  "phrase needs adjacent stems in one field",
			query: `"user session"`,
			files: []rank.File{file("a.go", sym("SessionUser", 1), sym("UserSession", 5), sym("UserLoginSession", 9))},
			want:  []string{"def a.go:5 UserSession"},
		},
		{
			name:  "kind filter keeps definitions of that kind only",
			query: "kind:type item",
			files: []rank.File{file("a.go", sym("Item", 1), sym("ItemKind", 5, kind(symbols.Type)))},
			want:  []string{"def a.go:5 ItemKind"},
		},
		{
			name:  "lang and path filters",
			query: "lang:go path:src/** item",
			files: []rank.File{
				file("src/a.go", sym("Item", 1)),
				{Path: "src/b.py", Lang: "python", Lines: 9, Symbols: []symbols.Symbol{sym("Item", 1)}},
				file("lib/c.go", sym("Item", 1)),
			},
			want: []string{"def src/a.go:1 Item"},
		},
		{
			name:  "lang:text selects the files without a language",
			query: "lang:text item",
			files: []rank.File{
				file("a.go", sym("Item", 1)),
				{Path: "b.txt", Lines: 9, Hits: []scan.Hit{{Line: 3, Terms: 1}}},
			},
			want: []string{"content b.txt:3-3"},
		},
		{
			name:  "content: coverage, then proximity",
			query: "alpha beta",
			opts:  rank.Options{Context: 1},
			files: []rank.File{
				{Path: "a.txt", Lines: 100, Hits: []scan.Hit{{Line: 10, Terms: 1}, {Line: 30, Terms: 2}}},
				{Path: "b.txt", Lines: 100, Hits: []scan.Hit{{Line: 10, Terms: 1}, {Line: 12, Terms: 2}}},
				{Path: "c.txt", Lines: 100, Hits: []scan.Hit{{Line: 5, Terms: 3}}},
				{Path: "d.txt", Lines: 100, Hits: []scan.Hit{{Line: 5, Terms: 1}}},
			},
			want: []string{
				"content c.txt:4-6",
				"content b.txt:9-13",
				"content a.txt:9-11",
				"content a.txt:29-31",
				"content d.txt:4-6",
			},
		},
		{
			name:  "a hit on a definition line is not listed twice",
			query: "item",
			opts:  rank.Options{Context: 1},
			files: []rank.File{{Path: "a.go", Lang: "go", Lines: 50, Symbols: []symbols.Symbol{sym("Item", 7)}, Hits: []scan.Hit{{Line: 7, Terms: 1}, {Line: 30, Terms: 1}}}},
			want:  []string{"def a.go:7 Item", "content a.go:29-31"},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := rank.Find(query(t, tc.query), walked(tc.files, tc.extra...), tc.files, tc.opts)
			if g, w := shown(got), strings.Join(tc.want, "\n"); g != w {
				t.Fatalf("got\n%s\nwant\n%s", g, w)
			}
		})
	}
}

func TestFindTiers(t *testing.T) {
	files := []rank.File{file("a.go", sym("UserSession", 1), sym("NewUserSession", 5), sym("User", 9))}
	got := rank.Find(query(t, "UserSession"), nil, files, rank.Options{})
	var tiers []rank.Tier
	for _, r := range got {
		tiers = append(tiers, r.Tier)
	}
	if want := []rank.Tier{rank.Exact, rank.Full, rank.Partial}; !equal(tiers, want) {
		t.Fatalf("tiers %v, want %v", tiers, want)
	}
}

func equal[T comparable](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The order is a function of the files, not of the order they are given in.
func TestFindOrderIsIndependentOfInputOrder(t *testing.T) {
	var files []rank.File
	for _, p := range []string{"a.go", "b.go", "c/d.go", "c/e_test.go", "docs/f.go", "g.go"} {
		files = append(files, rank.File{
			Path: p, Lang: "go", Lines: 40,
			Symbols: []symbols.Symbol{sym("Item", 3), sym("ItemList", 9, unexported), sym("Other", 12, doc("an item"))},
			Hits:    []scan.Hit{{Line: 3, Terms: 1}, {Line: 20, Terms: 1}, {Line: 22, Terms: 1}},
		})
	}
	q := query(t, "item")
	want := shown(rank.Find(q, walked(files), files, rank.Options{Context: 1}))
	rng := rand.New(rand.NewPCG(1, 2))
	for range 20 {
		shuffled := append([]rank.File(nil), files...)
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		if got := shown(rank.Find(q, walked(shuffled), shuffled, rank.Options{Context: 1})); got != want {
			t.Fatalf("order changed with the input order:\n%s\nvs\n%s", got, want)
		}
	}
}

func TestText(t *testing.T) {
	testcases := []struct {
		name  string
		opts  rank.Options
		files []rank.File
		want  []string
	}{
		{
			name: "hits within reach merge, others stay apart",
			opts: rank.Options{Context: 2},
			files: []rank.File{{Path: "a.txt", Lines: 100, Hits: []scan.Hit{
				{Line: 10, Terms: 1}, {Line: 15, Terms: 1}, {Line: 16, Terms: 1}, {Line: 30, Terms: 1},
			}}},
			want: []string{"content a.txt:8-18", "content a.txt:28-32"},
		},
		{
			name: "context zero merges adjacent lines only",
			opts: rank.Options{},
			files: []rank.File{{Path: "a.txt", Lines: 100, Hits: []scan.Hit{
				{Line: 4, Terms: 1}, {Line: 5, Terms: 1}, {Line: 7, Terms: 1},
			}}},
			want: []string{"content a.txt:4-5", "content a.txt:7-7"},
		},
		{
			name:  "excerpts stay inside the file",
			opts:  rank.Options{Context: 3},
			files: []rank.File{{Path: "a.txt", Lines: 6, Hits: []scan.Hit{{Line: 1, Terms: 1}, {Line: 6, Terms: 1}}}},
			want:  []string{"content a.txt:1-6"},
		},
		{
			name: "source before tests, then path and line",
			opts: rank.Options{},
			files: []rank.File{
				{Path: "z_test.go", Lines: 9, Hits: []scan.Hit{{Line: 1, Terms: 1}}},
				{Path: "b.go", Lines: 9, Hits: []scan.Hit{{Line: 5, Terms: 1}}},
				{Path: "a.go", Lines: 99, Hits: []scan.Hit{{Line: 2, Terms: 1}, {Line: 50, Terms: 1}}},
			},
			want: []string{"content a.go:2-2", "content a.go:50-50", "content b.go:5-5", "content z_test.go:1-1"},
		},
		{
			name: "targeted tests rank by path",
			opts: rank.Options{Targeted: true},
			files: []rank.File{
				{Path: "z_test.go", Lines: 9, Hits: []scan.Hit{{Line: 1, Terms: 1}}},
				{Path: "a_test.go", Lines: 9, Hits: []scan.Hit{{Line: 1, Terms: 1}}},
				{Path: "b.go", Lines: 9, Hits: []scan.Hit{{Line: 1, Terms: 1}}},
			},
			want: []string{"content a_test.go:1-1", "content b.go:1-1", "content z_test.go:1-1"},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if g, w := shown(rank.Text(tc.files, tc.opts)), strings.Join(tc.want, "\n"); g != w {
				t.Fatalf("got\n%s\nwant\n%s", g, w)
			}
		})
	}
}

func TestFuzzy(t *testing.T) {
	testcases := []struct {
		name  string
		query string
		files []rank.File
		want  []string
	}{
		{
			name:  "a prefix matches",
			query: "sess",
			files: []rank.File{file("a.go", sym("UserSession", 1), sym("Token", 5))},
			want:  []string{"def a.go:1 UserSession fuzzy"},
		},
		{
			name:  "one typo matches, after a prefix",
			query: "sesion",
			files: []rank.File{file("a.go", sym("Session", 1), sym("Sesion2", 5))},
			want:  []string{"def a.go:5 Sesion2 fuzzy", "def a.go:1 Session fuzzy"},
		},
		{
			name:  "short terms match as a prefix only",
			query: "usr",
			files: []rank.File{file("a.go", sym("User", 1), sym("Usr", 5), sym("Usrs", 9))},
			want:  []string{"def a.go:5 Usr fuzzy", "def a.go:9 Usrs fuzzy"},
		},
		{
			name:  "every term must match",
			query: "sess tokenn",
			files: []rank.File{file("a.go", sym("SessionToken", 1), sym("SessionStore", 5))},
			want:  []string{"def a.go:1 SessionToken fuzzy"},
		},
		{
			name:  "two typos do not match",
			query: "sesxxon",
			files: []rank.File{file("a.go", sym("Session", 1))},
		},
		{
			name:  "filters and exclusions apply",
			query: "sess -admin kind:type",
			files: []rank.File{file("a.go", sym("Session", 1, kind(symbols.Type)), sym("AdminSession", 5, kind(symbols.Type)), sym("Sessions", 9))},
			want:  []string{"def a.go:1 Session fuzzy"},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := rank.Fuzzy(query(t, tc.query), tc.files, rank.Options{})
			for _, r := range got {
				if !r.Fuzzy {
					t.Fatal("result is not marked fuzzy")
				}
			}
			if g, w := shown(got), strings.Join(tc.want, "\n"); g != w {
				t.Fatalf("got\n%s\nwant\n%s", g, w)
			}
		})
	}
}

func TestLocation(t *testing.T) {
	testcases := []struct {
		path        string
		test, lower bool
	}{
		{"internal/auth/session.go", false, false},
		{"internal/auth/session_test.go", true, true},
		{"test/auth.go", true, true},
		{"src/__tests__/a.js", true, true},
		{"src/a.test.ts", true, true},
		{"lib/test_models.py", true, true},
		{"src/UserTest.java", true, true},
		{"spec/models/user.rb", true, true},
		{"examples/basic/main.go", false, true},
		{"docs/guide/x.go", false, true},
		{"src/contest/a.go", false, false},
		{"src/latest.go", false, false},
	}
	for _, tc := range testcases {
		t.Run(tc.path, func(t *testing.T) {
			if got := detect.IsTest(tc.path); got != tc.test {
				t.Fatalf("IsTest = %v", got)
			}
			if got := rank.Lower(tc.path); got != tc.lower {
				t.Fatalf("Lower = %v", got)
			}
		})
	}
}

func TestBest(t *testing.T) {
	s := func(name string, line int, opts ...func(*symbols.Symbol)) *symbols.Symbol {
		v := sym(name, line, opts...)
		return &v
	}
	sites := []rank.Site{
		{Path: "a_test.go", Symbol: s("X", 1)},
		{Path: "z.go", Symbol: s("X", 1, unexported)},
		{Path: "z.go", Symbol: s("X", 1, kind(symbols.Type))},
		{Path: "z.go", Symbol: s("X", 1)},
		{Path: "a/z.go", Symbol: s("X", 1)},
		{Path: "z.go", Symbol: s("X", 7)},
	}
	best := []int{3, 5, 4, 2, 1, 0}
	for i := 0; i+1 < len(best); i++ {
		a, b := sites[best[i]], sites[best[i+1]]
		if rank.Best(a, b) >= 0 || rank.Best(b, a) <= 0 {
			t.Fatalf("site %d should rank before site %d", best[i], best[i+1])
		}
	}
}

func TestAims(t *testing.T) {
	testcases := []struct {
		patterns []string
		want     bool
	}{
		{nil, false},
		{[]string{"internal/**"}, false},
		{[]string{"**/*_test.go"}, true},
		{[]string{"docs/"}, true},
		{[]string{"src/", "examples/**"}, true},
		{[]string{"contest/"}, false},
	}
	for _, tc := range testcases {
		if got := rank.Aims(tc.patterns); got != tc.want {
			t.Errorf("Aims(%q) = %v, want %v", tc.patterns, got, tc.want)
		}
	}
}
