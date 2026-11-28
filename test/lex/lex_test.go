package lex_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/lex"
)

func TestTokens(t *testing.T) {
	testcases := []struct {
		in   string
		want []string
	}{
		{"UserSession", []string{"user", "session"}},
		{"user_session", []string{"user", "session"}},
		{"user-session", []string{"user", "session"}},
		{"userSession", []string{"user", "session"}},
		{"HTTPServer", []string{"http", "server"}},
		{"parseHTTP", []string{"parse", "http"}},
		{"base64Encode", []string{"base", "64", "encode"}},
		{"utf8", []string{"utf", "8"}},
		{"__init__", []string{"init"}},
		{"internal/auth/session.go", []string{"internal", "auth", "session", "go"}},
		{"ÉcoleSupérieure", []string{"école", "supérieure"}},
		{"日本語Name", []string{"日本語", "name"}},
		{"X", []string{"x"}},
		{"", nil},
		{"---", nil},
	}
	for _, tc := range testcases {
		t.Run(tc.in, func(t *testing.T) {
			if got := lex.Tokens(tc.in); !slices.Equal(got, tc.want) {
				t.Fatalf("Tokens(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestStem(t *testing.T) {
	testcases := []struct{ in, want string }{
		{"sessions", "session"},
		{"classes", "class"},
		{"parsed", "pars"},
		{"parsing", "pars"},
		{"parser", "pars"},
		{"users", "user"},
		{"user", "user"},
		{"uses", "uses"}, // four letters: left alone
		{"12345", "12345"},
		{"string", "string"}, // three letters would remain
		{"strings", "string"},
		{"files", "file"},
		{"builder", "build"},
		{"session", "session"},
	}
	for _, tc := range testcases {
		t.Run(tc.in, func(t *testing.T) {
			got := lex.Stem(tc.in)
			if got != tc.want {
				t.Fatalf("Stem(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if !strings.HasPrefix(tc.in, got) {
				t.Fatalf("stem %q is not a prefix of %q", got, tc.in)
			}
		})
	}
}

func TestParse(t *testing.T) {
	testcases := []struct {
		name string
		in   string
		want lex.Query
	}{
		{"words", "user session", lex.Query{Terms: []lex.Term{term("user"), term("session")}}},
		{"identifier splits into terms that ran together", "UserSession", lex.Query{Terms: []lex.Term{run(term("user")), run(term("session"))}}},
		{"qualified word", "http.Server", lex.Query{Terms: []lex.Term{qualifier(term("http")), term("server")}}},
		{"longer qualifier", "a.net.Server", lex.Query{Terms: []lex.Term{qualifier(lex.Term{Stems: []string{"a"}}), qualifier(term("net")), term("server")}}},
		{"a word that is a name once is a name", "http.Server http", lex.Query{Terms: []lex.Term{term("http"), term("server")}}},
		{"dots that are not identifiers do not qualify", "a..b 1.5", lex.Query{Terms: []lex.Term{run(lex.Term{Stems: []string{"a"}}), run(lex.Term{Stems: []string{"b"}}), run(lex.Term{Stems: []string{"1"}}), run(lex.Term{Stems: []string{"5"}})}}},
		{"stemmed, prefix keeps the word", "sessions", lex.Query{Terms: []lex.Term{term("sessions")}}},
		{"duplicates collapse", "user User", lex.Query{Terms: []lex.Term{term("user")}}},
		{"phrase", `"user session" token`, lex.Query{Terms: []lex.Term{term("user", "session"), term("token")}}},
		{"exclude", "user -admin", lex.Query{Terms: []lex.Term{term("user")}, Exclude: [][]string{{"admin"}}}},
		{"exclude identifier", "user -AdminRole", lex.Query{Terms: []lex.Term{term("user")}, Exclude: [][]string{{"admin", "role"}}}},
		{"lone dash is dropped", "user - x", lex.Query{Terms: []lex.Term{term("user"), {Stems: []string{"x"}}}}},
		{"short word and number have no prefix", "go 404", lex.Query{Terms: []lex.Term{{Stems: []string{"go"}}, {Stems: []string{"404"}}}}},
		{"filters", "Kind:Function lang:Go path:internal/** user", lex.Query{
			Terms: []lex.Term{term("user")}, Kinds: []string{"function"}, Langs: []string{"go"}, Paths: []string{"internal/**"},
		}},
		{"repeated filter", "kind:function kind:method user", lex.Query{Terms: []lex.Term{term("user")}, Kinds: []string{"function", "method"}}},
		{"quoted filter value keeps case and spaces", `path:"My Dir/*.go" user`, lex.Query{Terms: []lex.Term{term("user")}, Paths: []string{"My Dir/*.go"}}},
		{"unknown key is a term", "http:path", lex.Query{Terms: []lex.Term{run(term("http")), run(term("path"))}}},
		{"quote ends a word", `foo"bar baz"`, lex.Query{Terms: []lex.Term{term("foo"), term("bar", "baz")}}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := lex.Parse(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Parse(%q)\n got %+v\nwant %+v", tc.in, got, tc.want)
			}
		})
	}
}

func manyWords(n int) string {
	words := make([]string, n)
	for i := range words {
		words[i] = string(rune('a'+i/26)) + string(rune('a'+i%26))
	}
	return strings.Join(words, " ")
}

func TestParseErrors(t *testing.T) {
	testcases := []struct {
		name string
		in   string
		is   error
	}{
		{"empty", "", lex.ErrNoTerms},
		{"blank", "  \t ", lex.ErrNoTerms},
		{"only an exclusion", "-user", lex.ErrNoTerms},
		{"only a filter", "kind:function", lex.ErrNoTerms},
		{"too many terms", manyWords(lex.MaxTerms + 1), lex.ErrTooManyTerms},
		{"unclosed quote", `"user session`, nil},
		{"empty phrase", `"--"`, nil},
		{"excluded phrase", `user -"a b"`, nil},
		{"filter without value", "kind: user", nil},
		{"unclosed quoted filter value", `path:"a user`, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := lex.Parse(tc.in)
			if err == nil {
				t.Fatalf("Parse(%q) succeeded", tc.in)
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Fatalf("Parse(%q) error %v, want %v", tc.in, err, tc.is)
			}
		})
	}
}

func TestAllStems(t *testing.T) {
	q, err := lex.Parse(`"user session" session token`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := q.AllStems(), []string{"user", "session", "token"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// term is the Term of a word or phrase given as its tokens, whose Prefix is
// the last token.
func term(toks ...string) lex.Term {
	stems := make([]string, len(toks))
	for i, tok := range toks {
		stems[i] = lex.Stem(tok)
	}
	return lex.Term{Stems: stems, Prefix: toks[len(toks)-1]}
}

func run(t lex.Term) lex.Term {
	t.Run = true
	return t
}

func qualifier(t lex.Term) lex.Term {
	t.Qualifier = true
	return t
}
