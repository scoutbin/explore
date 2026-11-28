package scan

import (
	"bytes"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/scoutbin/explore/internal/lex"
)

// Literal matches lines that hold q. It ignores case unless q has an
// upper-case letter.
func Literal(q string) (Matcher, error) {
	if q == "" {
		return Matcher{}, errors.New("empty search text")
	}
	if strings.ContainsFunc(q, unicode.IsUpper) {
		needle := []byte(q)
		return Matcher{Needles: []string{strings.ToLower(q)}, Line: func(line []byte) uint64 {
			return found(bytes.Contains(line, needle))
		}}, nil
	}
	needle := []byte(strings.ToLower(q))
	return Matcher{Needles: []string{string(needle)}, Line: func(line []byte) uint64 {
		return found(bytes.Contains(bytes.ToLower(line), needle))
	}}, nil
}

// Regex matches lines that re matches, with the case rules of re.
func Regex(re *regexp.Regexp) Matcher {
	return Matcher{Line: func(line []byte) uint64 { return found(re.Match(line)) }}
}

// Terms matches lines that hold a term of q, each as identifier tokens: a term
// is held when its stem is the stem of a token, a quoted phrase when its stems
// are adjacent and in order. Bit i of a hit is set for q.Terms[i]. A line that
// holds an excluded term is not a hit.
func Terms(q lex.Query) Matcher {
	return Matcher{Needles: q.AllStems(), Line: func(line []byte) uint64 {
		stems := lex.Stems(string(line))
		if len(stems) == 0 {
			return 0
		}
		var terms uint64
		for i, t := range q.Terms {
			if holds(stems, t) {
				terms |= 1 << i
			}
		}
		if terms == 0 || slices.ContainsFunc(q.Exclude, func(e []string) bool { return holdsAll(stems, e) }) {
			return 0
		}
		return terms
	}}
}

func found(ok bool) uint64 {
	if ok {
		return 1
	}
	return 0
}

// holds reports whether stems has t as a run of adjacent stems.
func holds(stems []string, t lex.Term) bool {
	for i := range stems {
		if i+len(t) <= len(stems) && slices.Equal(stems[i:i+len(t)], t) {
			return true
		}
	}
	return false
}

func holdsAll(stems, want []string) bool {
	return !slices.ContainsFunc(want, func(s string) bool { return !slices.Contains(stems, s) })
}
