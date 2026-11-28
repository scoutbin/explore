package ignore

import "strings"

type tokenKind uint8

const (
	tokLiteral tokenKind = iota
	tokAnyByte
	tokStar
	tokClass
)

type token struct {
	kind   tokenKind
	b      byte
	negate bool
	ranges [][2]byte
}

func (t token) matches(c byte) bool {
	switch t.kind {
	case tokAnyByte:
		return true
	case tokLiteral:
		return t.b == c
	case tokClass:
		in := false
		for _, r := range t.ranges {
			if r[0] <= c && c <= r[1] {
				in = true
				break
			}
		}
		return in != t.negate
	}
	return false
}

// segment is one slash-free part of a pattern: a plain name, a glob, or **.
type segment struct {
	any     bool
	literal bool
	lit     string
	toks    []token
}

// compileSegment reports false for a pattern git cannot match, such as an
// unterminated character class or a trailing backslash.
func compileSegment(s string) (segment, bool) {
	if s == "**" {
		return segment{any: true}, true
	}
	var toks []token
	literal := true
	var lit strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '*':
			literal = false
			if n := len(toks); n == 0 || toks[n-1].kind != tokStar {
				toks = append(toks, token{kind: tokStar})
			}
		case '?':
			literal = false
			toks = append(toks, token{kind: tokAnyByte})
		case '[':
			literal = false
			tk, next, ok := compileClass(s, i)
			if !ok {
				return segment{}, false
			}
			toks = append(toks, tk)
			i = next - 1
		case '\\':
			i++
			if i >= len(s) {
				return segment{}, false
			}
			toks = append(toks, token{kind: tokLiteral, b: s[i]})
			lit.WriteByte(s[i])
		default:
			toks = append(toks, token{kind: tokLiteral, b: c})
			lit.WriteByte(c)
		}
	}
	return segment{literal: literal, lit: lit.String(), toks: toks}, true
}

// compileClass parses the class that opens at s[i] and returns the index after it.
func compileClass(s string, i int) (token, int, bool) {
	tk := token{kind: tokClass}
	j := i + 1
	if j < len(s) && (s[j] == '!' || s[j] == '^') {
		tk.negate = true
		j++
	}
	for first := true; ; first = false {
		if j >= len(s) {
			return token{}, 0, false
		}
		if s[j] == ']' && !first {
			return tk, j + 1, true
		}
		lo, next, ok := classByte(s, j)
		if !ok {
			return token{}, 0, false
		}
		j = next
		hi := lo
		if j+1 < len(s) && s[j] == '-' && s[j+1] != ']' {
			if hi, j, ok = classByte(s, j+1); !ok {
				return token{}, 0, false
			}
		}
		tk.ranges = append(tk.ranges, [2]byte{lo, hi})
	}
}

func classByte(s string, j int) (byte, int, bool) {
	if s[j] == '\\' {
		if j+1 >= len(s) {
			return 0, 0, false
		}
		return s[j+1], j + 2, true
	}
	return s[j], j + 1, true
}

// match reports whether the whole name matches. It backtracks only to the last
// star, which keeps it linear in the product of name and pattern lengths.
func (s segment) match(name string) bool {
	if s.literal {
		return name == s.lit
	}
	t, n := 0, 0
	starT, starN := -1, 0
	for n < len(name) {
		switch {
		case t < len(s.toks) && s.toks[t].kind == tokStar:
			starT, starN = t, n
			t++
		case t < len(s.toks) && s.toks[t].matches(name[n]):
			t++
			n++
		case starT >= 0:
			starN++
			n, t = starN, starT+1
		default:
			return false
		}
	}
	for t < len(s.toks) && s.toks[t].kind == tokStar {
		t++
	}
	return t == len(s.toks)
}
