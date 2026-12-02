// Package refs finds the usage sites of a name and orders the files that hold
// them.
package refs

import (
	"bytes"
	"cmp"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/scoutbin/explore/internal/detect"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/text"
)

// Site is one usage of a name.
type Site struct {
	Line int
	// Enclosing is the innermost symbol around the line, nil when there is none.
	Enclosing *symbols.Symbol
}

// File holds the usages found in one file, in line order.
type File struct {
	Path  string
	Sites []Site
	// Token is set when the sites are identifier tokens, not reference captures.
	Token bool
}

// Target is what refs looks for: a name, narrowed by the type it belongs to.
type Target struct {
	Name string
	// Qualifier is the Type of Type.member. It only removes sites: files in
	// which the token Type does not appear have none.
	Qualifier string
}

// ParseTarget reads a name or Type.member.
func ParseTarget(arg string) (Target, error) {
	qualifier, name := symbols.SplitMember(arg)
	if !identifier(name) || (qualifier != "" && !identifier(qualifier)) {
		return Target{}, errors.New("refs takes a name or Type.member")
	}
	return Target{Name: name, Qualifier: qualifier}, nil
}

func identifier(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return !isIdent(r) })
}

func isIdent(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// Needle is what a file must contain, ignoring case, to hold a site.
func (t Target) Needle() string { return strings.ToLower(t.Name) }

// Find returns the usages of the target in the file at path, whose content is
// data. parsed is the result of parsing it, nil for a text file or one that
// could not be parsed. A parsed file gives the sites its grammar captures as
// references, so comments and strings do not count. Any other file gives
// every line with the name as an identifier token. A file without sites gives
// a File with none.
func Find(path string, data []byte, t Target, parsed *symbols.File) File {
	out := File{Path: path, Token: parsed == nil}
	if t.Qualifier != "" && !hasIdent(data, t.Qualifier) {
		return out
	}
	var lines []int
	if parsed != nil {
		for _, r := range parsed.References {
			if r.Name == t.Name {
				lines = append(lines, r.Line)
			}
		}
	} else {
		idx := text.NewLines(data)
		for n := 1; n <= idx.Count(); n++ {
			if line, _ := idx.Line(n); hasIdent(line, t.Name) {
				lines = append(lines, n)
			}
		}
	}
	slices.Sort(lines)
	for _, n := range slices.Compact(lines) {
		out.Sites = append(out.Sites, Site{Line: n, Enclosing: enclosing(parsed, n)})
	}
	return out
}

// enclosing is the smallest symbol whose lines hold line.
func enclosing(f *symbols.File, line int) *symbols.Symbol {
	if f == nil {
		return nil
	}
	var best *symbols.Symbol
	for i := range f.Symbols {
		s := &f.Symbols[i]
		if s.StartLine <= line && line <= s.EndLine && (best == nil || s.EndLine-s.StartLine < best.EndLine-best.StartLine) {
			best = s
		}
	}
	return best
}

// hasIdent reports whether b holds ident as a whole identifier.
func hasIdent(b []byte, ident string) bool {
	needle := []byte(ident)
	for from := 0; ; {
		i := bytes.Index(b[from:], needle)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(needle)
		before, _ := utf8.DecodeLastRune(b[:start])
		after, _ := utf8.DecodeRune(b[end:])
		if (start == 0 || !isIdent(before)) && (end == len(b) || !isIdent(after)) {
			return true
		}
		from = start + 1
	}
}

// Order sorts files best first: code before tests, then more sites, then by
// path.
func Order(files []File) {
	slices.SortStableFunc(files, func(a, b File) int {
		return cmp.Or(
			cmp.Compare(boolInt(detect.IsTest(a.Path)), boolInt(detect.IsTest(b.Path))),
			cmp.Compare(len(b.Sites), len(a.Sites)),
			strings.Compare(a.Path, b.Path),
		)
	})
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
