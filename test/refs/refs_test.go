package refs_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/scoutbin/explore/internal/engine"
	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/refs"
	"github.com/scoutbin/explore/internal/symbols"
)

const source = `package p

// Run calls helper.
type Server struct{}

func (s *Server) Run() {
	helper()
	text := "helper"
	_ = text
}

func helper() {}

func other() { helper(); helper() }
`

func parse(t *testing.T, id, src string) *symbols.File {
	t.Helper()
	ctx := context.Background()
	eng := engine.New(ctx, "")
	defer eng.Close(ctx)
	l, ok := lang.ByID(id)
	if !ok {
		t.Fatalf("no language %q", id)
	}
	f, err := eng.Extract(ctx, l, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return &f
}

func lines(f refs.File) []int {
	var out []int
	for _, s := range f.Sites {
		out = append(out, s.Line)
	}
	return out
}

func TestFind(t *testing.T) {
	parsed := parse(t, "go", source)
	testcases := []struct {
		name   string
		target refs.Target
		parsed *symbols.File
		token  bool
		lines  []int
	}{
		{"captures skip comments and strings", refs.Target{Name: "helper"}, parsed, false, []int{7, 14}},
		{"token fallback counts every identifier line", refs.Target{Name: "helper"}, nil, true, []int{3, 7, 8, 12, 14}},
		{"qualifier present keeps the sites", refs.Target{Name: "helper", Qualifier: "Server"}, parsed, false, []int{7, 14}},
		{"qualifier absent removes the sites", refs.Target{Name: "helper", Qualifier: "Missing"}, parsed, false, nil},
		{"substring of an identifier is no site", refs.Target{Name: "help"}, nil, true, nil},
		{"name is case sensitive", refs.Target{Name: "Helper"}, nil, true, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := refs.Find("p.go", []byte(source), tc.target, tc.parsed)
			if got.Token != tc.token {
				t.Errorf("token = %v, want %v", got.Token, tc.token)
			}
			if l := lines(got); !reflect.DeepEqual(l, tc.lines) {
				t.Errorf("lines = %v, want %v", l, tc.lines)
			}
		})
	}
}

func TestFindEnclosing(t *testing.T) {
	got := refs.Find("p.go", []byte(source), refs.Target{Name: "helper"}, parse(t, "go", source))
	testcases := []struct {
		line int
		want string
	}{
		{7, "Run"},
		{14, "other"},
	}
	if len(got.Sites) != len(testcases) {
		t.Fatalf("sites = %v", lines(got))
	}
	for i, tc := range testcases {
		e := got.Sites[i].Enclosing
		if got.Sites[i].Line != tc.line || e == nil || e.Name != tc.want {
			t.Errorf("site %d = line %d in %v, want line %d in %s", i, got.Sites[i].Line, e, tc.line, tc.want)
		}
	}
	if tok := refs.Find("p.go", []byte(source), refs.Target{Name: "helper"}, nil); tok.Sites[0].Enclosing != nil {
		t.Error("a token site has an enclosing symbol")
	}
}

func TestParseTarget(t *testing.T) {
	testcases := []struct {
		arg  string
		want refs.Target
		ok   bool
	}{
		{"helper", refs.Target{Name: "helper"}, true},
		{"Server.Run", refs.Target{Name: "Run", Qualifier: "Server"}, true},
		{"_x1", refs.Target{Name: "_x1"}, true},
		{"", refs.Target{}, false},
		{"a b", refs.Target{}, false},
		{"a-b", refs.Target{}, false},
		{".Run", refs.Target{}, false},
		{"Server.", refs.Target{}, false},
		{"a(b).c", refs.Target{}, false},
	}
	for _, tc := range testcases {
		t.Run(tc.arg, func(t *testing.T) {
			got, err := refs.ParseTarget(tc.arg)
			if (err == nil) != tc.ok || got != tc.want {
				t.Errorf("ParseTarget(%q) = %+v, %v", tc.arg, got, err)
			}
		})
	}
}

func TestNeedle(t *testing.T) {
	if got := (refs.Target{Name: "HttpClient"}).Needle(); got != "httpclient" {
		t.Errorf("needle = %q", got)
	}
}

func TestOrder(t *testing.T) {
	file := func(path string, n int) refs.File {
		return refs.File{Path: path, Sites: make([]refs.Site, n)}
	}
	files := []refs.File{
		file("b/x_test.go", 5),
		file("z.go", 2),
		file("a.go", 2),
		file("b/x.go", 5),
		file("c.go", 9),
	}
	refs.Order(files)
	var got []string
	for _, f := range files {
		got = append(got, f.Path)
	}
	want := []string{"c.go", "b/x.go", "a.go", "z.go", "b/x_test.go"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}
