package symbols

import (
	"strings"
)

// commentSyntax is how a language writes the comments that document a definition.
type commentSyntax struct {
	line                  string // marker of a line comment
	blockOpen, blockClose string // delimiters of a block comment
	// attributes start the lines of decorators and attributes, which sit between a
	// doc comment and its definition when the definition's span does not include them.
	attributes []string
}

// Python has no entry: its docs are docstrings, which the query captures with @doc.
var commentSyntaxes = map[string]commentSyntax{
	"go":         {"//", "/*", "*/", []string{"//go:"}},
	"typescript": {"//", "/*", "*/", []string{"@"}},
	"javascript": {"//", "/*", "*/", []string{"@"}},
	"java":       {"//", "/*", "*/", []string{"@"}},
	"csharp":     {"//", "/*", "*/", []string{"["}},
	"rust":       {"//", "/*", "*/", []string{"#["}},
	"bash":       {line: "#"},
}

// doc returns the doc text of d: its @doc captures, or else the comment block that ends
// on the line above the definition and above its attributes.
func (b *builder) doc(d *definition, startLine int) string {
	var raw []string
	if len(d.docs) > 0 {
		for _, s := range d.docs {
			raw = append(raw, b.text(s))
		}
	} else if syntax, ok := commentSyntaxes[b.lang]; ok {
		raw = b.commentAbove(syntax, startLine)
	}
	return cut(clean(raw), MaxDoc)
}

// commentAbove returns the lines of the comment block that ends directly above line n,
// skipping attribute lines. Without such a block it returns nil.
func (b *builder) commentAbove(s commentSyntax, n int) []string {
	line := func(i int) string {
		l, _ := b.lines.Line(i)
		return strings.TrimSpace(string(l))
	}
	last := n - 1
	for last >= 1 && hasAnyPrefix(line(last), s.attributes) {
		last--
	}
	if last < 1 {
		return nil
	}
	first := last
	switch l := line(last); {
	case strings.HasPrefix(l, s.line) && !strings.HasPrefix(l, "#!"):
		for first > 1 && strings.HasPrefix(line(first-1), s.line) && !strings.HasPrefix(line(first-1), "#!") {
			first--
		}
	case s.blockClose != "" && strings.HasSuffix(l, s.blockClose) && (strings.HasPrefix(l, s.blockOpen) || strings.HasPrefix(l, "*")):
		for first >= 1 && !strings.HasPrefix(line(first), s.blockOpen) {
			first--
		}
		if first < 1 {
			return nil
		}
	default:
		return nil
	}
	out := make([]string, 0, last-first+1)
	for i := first; i <= last; i++ {
		out = append(out, line(i))
	}
	return out
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// clean joins captured or scanned doc text into lines without comment markers or string
// quotes, and without blank lines at either end.
func clean(raw []string) string {
	var lines []string
	for _, r := range raw {
		r = strings.TrimSpace(r)
		if inner, ok := unstring(r); ok {
			for l := range strings.SplitSeq(inner, "\n") {
				lines = append(lines, strings.TrimSpace(l))
			}
			continue
		}
		for l := range strings.SplitSeq(r, "\n") {
			lines = append(lines, stripComment(l))
		}
	}
	return strings.Join(trimBlank(lines), "\n")
}

func trimBlank(lines []string) []string {
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// stripComment removes the comment markers of one line: // /// //!, #, /* /** /*!, a
// leading * and a trailing */.
func stripComment(line string) string {
	s := strings.TrimSuffix(strings.TrimSpace(line), "*/")
	switch {
	case strings.HasPrefix(s, "//"):
		s = strings.TrimPrefix(strings.TrimLeft(s, "/"), "!")
	case strings.HasPrefix(s, "#"):
		s = strings.TrimLeft(s, "#")
	case strings.HasPrefix(s, "/*"):
		s = strings.TrimPrefix(strings.TrimLeft(s, "/*"), "!")
	case strings.HasPrefix(s, "*"):
		s = s[1:]
	}
	return strings.TrimSpace(s)
}

// unstring returns the text of a string literal, which is how Python writes a docstring:
// optional prefix letters, then single or triple quotes.
func unstring(s string) (string, bool) {
	t := strings.TrimLeft(s, "rRbBuUfF")
	if len(s)-len(t) > 2 {
		return "", false
	}
	for _, q := range []string{`"""`, `'''`, `"`, `'`} {
		if inner, ok := strings.CutPrefix(t, q); ok {
			inner, ok = strings.CutSuffix(inner, q)
			return inner, ok
		}
	}
	return "", false
}
