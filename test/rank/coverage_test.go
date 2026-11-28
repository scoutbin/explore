package rank_test

import (
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/rank"
	"github.com/scoutbin/explore/internal/scan"
	"github.com/scoutbin/explore/internal/symbols"
)

func TestFindCoverage(t *testing.T) {
	testcases := []struct {
		name  string
		query string
		files []rank.File
		want  []string
	}{
		{
			name:  "a word in the path covers the query",
			query: "http server",
			files: []rank.File{
				file("net/rpc/server.go", sym("Server", 1, kind(symbols.Type))),
				file("net/http/server.go", sym("Server", 1, kind(symbols.Type)), sym("Handler", 10)),
			},
			want: []string{"def net/http/server.go:1 Server", "def net/rpc/server.go:1 Server", "def net/http/server.go:10 Handler"},
		},
		{
			name:  "a container word covers the query",
			query: "mutex lock",
			files: []rank.File{file("a.go", sym("Lock", 1), sym("Lock", 10, owner("Mutex")))},
			want:  []string{"def a.go:10 Lock", "def a.go:1 Lock"},
		},
		{
			name:  "a qualifier matches the container or the path, the last word the name",
			query: "store.Open",
			files: []rank.File{
				file("a.go", sym("Open", 1, owner("Store")), sym("Store", 10), sym("Open", 20, owner("Door"))),
				file("store/b.go", sym("Open", 1)),
			},
			want: []string{"def store/b.go:1 Open", "def a.go:1 Open", "def a.go:20 Open", "def a.go:10 Store"},
		},
		{
			name:  "a name that is a term beats one that holds it",
			query: "sort slice",
			files: []rank.File{file("sort/slice.go", sym("SliceIsSorted", 1), sym("Slice", 10))},
			want:  []string{"def sort/slice.go:10 Slice", "def sort/slice.go:1 SliceIsSorted"},
		},
		{
			name:  "a name made only of the terms beats one with another word",
			query: "read file",
			files: []rank.File{file("a.go", sym("ReadFileFS", 1), sym("ReadFile", 10))},
			want:  []string{"def a.go:10 ReadFile", "def a.go:1 ReadFileFS"},
		},
		{
			name:  "exported before private",
			query: "reader",
			files: []rank.File{file("a.go", sym("reader", 1, unexported), sym("Reader", 10))},
			want:  []string{"def a.go:10 Reader", "def a.go:1 reader"},
		},
		{
			name:  "hand-written before generated",
			query: "reader",
			files: []rank.File{file("a.pb.go", sym("Reader", 1)), file("b.go", sym("Reader", 1))},
			want:  []string{"def b.go:1 Reader", "def a.pb.go:1 Reader"},
		},
		{
			name:  "lowercase words run together match any case of the identifier",
			query: "readfile",
			files: []rank.File{file("a.go", sym("ReadFile", 1), sym("readFile", 10), sym("read_file", 20), sym("Read", 30))},
			want:  []string{"def a.go:1 ReadFile", "def a.go:10 readFile", "def a.go:20 read_file"},
		},
		{
			name:  "run together words do not match across unrelated tokens",
			query: "readfile",
			files: []rank.File{file("a.go", sym("ReadAFile", 1), sym("ReaderFile", 10))},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := rank.Find(query(t, tc.query), nil, tc.files, rank.Options{})
			if g, w := shown(got), strings.Join(tc.want, "\n"); g != w {
				t.Fatalf("got\n%s\nwant\n%s", g, w)
			}
		})
	}
}

func TestFuzzyBands(t *testing.T) {
	testcases := []struct {
		name  string
		query string
		files []rank.File
		want  []string
	}{
		{
			name:  "a prefix ranks above a typo",
			query: "unmarshall",
			files: []rank.File{file("a.go", sym("Unmarshal", 1), sym("UnmarshallAll", 10))},
			want:  []string{"def a.go:10 UnmarshallAll fuzzy", "def a.go:1 Unmarshal fuzzy"},
		},
		{
			name:  "five letters allow one typo, a transposition counts as one",
			query: "sesion",
			files: []rank.File{file("a.go", sym("Session", 1), sym("Sessoin", 10))},
			want:  []string{"def a.go:1 Session fuzzy"},
		},
		{
			name:  "four letters allow none",
			query: "usre",
			files: []rank.File{file("a.go", sym("User", 1))},
		},
		{
			name:  "nine letters allow two",
			query: "unmarshlla",
			files: []rank.File{file("a.go", sym("Unmarshal", 1), sym("Unmarsh", 10))},
			want:  []string{"def a.go:1 Unmarshal fuzzy"},
		},
		{
			name:  "a typo in the name with the other word in the path",
			query: "json unmarshall",
			files: []rank.File{file("json/a.go", sym("Unmarshal", 1)), file("xml/a.go", sym("Unmarshal", 1))},
			want:  []string{"def json/a.go:1 Unmarshal fuzzy"},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := rank.Fuzzy(query(t, tc.query), tc.files, rank.Options{})
			if g, w := shown(got), strings.Join(tc.want, "\n"); g != w {
				t.Fatalf("got\n%s\nwant\n%s", g, w)
			}
		})
	}
}

func TestSettledAndMerge(t *testing.T) {
	files := []rank.File{{
		Path: "a.go", Lang: "go", Lines: 50, Symbols: []symbols.Symbol{sym("Unmarshal", 5)},
		Hits: []scan.Hit{{Line: 20, Terms: 1}},
	}}
	testcases := []struct {
		name    string
		query   string
		settled bool
		want    []string
	}{
		{"a typo query with only content is not settled", "unmarshall", false, []string{"def a.go:5 Unmarshal fuzzy", "content a.go:19-21"}},
		{"a definition that covers the query settles it", "unmarshal", true, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			q := query(t, tc.query)
			found := rank.Find(q, walked(files), files, rank.Options{Context: 1})
			if got := rank.Settled(q, found); got != tc.settled {
				t.Fatalf("Settled = %v, want %v", got, tc.settled)
			}
			if tc.want == nil {
				return
			}
			merged := rank.Merge(found, rank.Fuzzy(q, files, rank.Options{}))
			if g, w := shown(merged), strings.Join(tc.want, "\n"); g != w {
				t.Fatalf("got\n%s\nwant\n%s", g, w)
			}
		})
	}
}
