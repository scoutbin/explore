package lex_test

import (
	"testing"

	"github.com/scoutbin/explore/internal/lex"
)

func TestWithin(t *testing.T) {
	testcases := []struct {
		name  string
		a, b  string
		limit int
		want  bool
	}{
		{"same", "session", "session", 1, true},
		{"substitution", "sessian", "session", 1, true},
		{"insertion", "sesion", "session", 1, true},
		{"deletion", "sessions", "session", 1, true},
		{"transposition counts as one", "sessoin", "session", 1, true},
		{"two edits are too many for one", "sesxxon", "session", 1, false},
		{"two edits fit two", "sesxxon", "session", 2, true},
		{"length gap beyond the limit", "ses", "session", 2, false},
		{"unicode letters are one edit each", "caché", "cache", 1, true},
		{"no limit allows only the same", "user", "usre", 0, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := lex.Within(tc.a, tc.b, tc.limit); got != tc.want {
				t.Fatalf("Within(%q, %q, %d) = %v, want %v", tc.a, tc.b, tc.limit, got, tc.want)
			}
		})
	}
}

func TestTypos(t *testing.T) {
	testcases := []struct{ letters, want int }{{0, 0}, {4, 0}, {5, 1}, {8, 1}, {9, 2}, {20, 2}}
	for _, tc := range testcases {
		if got := lex.Typos(tc.letters); got != tc.want {
			t.Errorf("Typos(%d) = %d, want %d", tc.letters, got, tc.want)
		}
	}
}

func TestJoined(t *testing.T) {
	testcases := []struct {
		name  string
		word  string
		ident string
		want  lex.Hold
	}{
		{"camel case", "readfile", "ReadFile", lex.Whole},
		{"lower camel", "readfile", "readFile", lex.Whole},
		{"snake case", "readfile", "read_file", lex.Whole},
		{"a longer name starting with the word", "readfile", "ReadFileFS", lex.Prefixed},
		{"a token in between", "readfile", "ReadAFile", lex.Absent},
		{"a longer last token", "readfile", "ReadFiles", lex.Prefixed},
		{"one token is a plain prefix match", "readfile", "readfileish", lex.Absent},
		{"a different first token", "readfile", "ReaderFile", lex.Absent},
		{"a word under three letters has none", "go", "GoLang", lex.Absent},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			q, err := lex.Parse(tc.word)
			if err != nil {
				t.Fatal(err)
			}
			if got := q.Terms[0].Joined(lex.Split(tc.ident)); got != tc.want {
				t.Fatalf("Joined(%q) = %v, want %v", tc.ident, got, tc.want)
			}
		})
	}
}
