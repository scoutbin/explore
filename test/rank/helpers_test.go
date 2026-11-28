package rank_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/lex"
	"github.com/scoutbin/explore/internal/rank"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/walk"
)

func query(t testing.TB, q string) lex.Query {
	t.Helper()
	parsed, err := lex.Parse(q)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// sym is an exported function at the given line unless opts change it.
func sym(name string, line int, opts ...func(*symbols.Symbol)) symbols.Symbol {
	s := symbols.Symbol{Kind: symbols.Function, Name: name, Exported: true, StartLine: line, EndLine: line + 2}
	for _, o := range opts {
		o(&s)
	}
	return s
}

func kind(k symbols.Kind) func(*symbols.Symbol) { return func(s *symbols.Symbol) { s.Kind = k } }
func unexported(s *symbols.Symbol)              { s.Exported = false }
func doc(d string) func(*symbols.Symbol)        { return func(s *symbols.Symbol) { s.Doc = d } }
func sig(g string) func(*symbols.Symbol)        { return func(s *symbols.Symbol) { s.Signature = g } }
func owner(o string) func(*symbols.Symbol)      { return func(s *symbols.Symbol) { s.Container = o } }

func file(path string, syms ...symbols.Symbol) rank.File {
	return rank.File{Path: path, Lang: "go", Lines: 100, Symbols: syms}
}

func walked(files []rank.File, more ...string) []walk.File {
	var out []walk.File
	for _, f := range files {
		out = append(out, walk.File{Path: f.Path, Lang: f.Lang})
	}
	for _, p := range more {
		out = append(out, walk.File{Path: p})
	}
	return out
}

var classNames = map[rank.Class]string{rank.Definition: "def", rank.Path: "path", rank.Content: "content"}

// show writes a result as a short line that says what ranked where.
func show(r rank.Result) string {
	switch r.Class {
	case rank.Definition:
		fuzzy := ""
		if r.Fuzzy {
			fuzzy = " fuzzy"
		}
		return fmt.Sprintf("def %s:%d %s%s", r.Path, r.Line, r.Symbol.Name, fuzzy)
	case rank.Path:
		return "path " + r.Path
	}
	return fmt.Sprintf("content %s:%d-%d", r.Path, r.Start, r.End)
}

func shown(rs []rank.Result) string {
	lines := make([]string, len(rs))
	for i, r := range rs {
		lines[i] = show(r)
	}
	return strings.Join(lines, "\n")
}
