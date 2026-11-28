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
		return Matcher{Needles: []string{strings.ToLower(q)}, Line: func(line []byte) (uint64, uint64) {
			return found(bytes.Contains(line, needle))
		}}, nil
	}
	needle := []byte(strings.ToLower(q))
	return Matcher{Needles: []string{string(needle)}, Line: func(line []byte) (uint64, uint64) {
		return found(bytes.Contains(bytes.ToLower(line), needle))
	}}, nil
}

// Regex matches lines that re matches, with the case rules of re.
func Regex(re *regexp.Regexp) Matcher {
	return Matcher{Line: func(line []byte) (uint64, uint64) { return found(re.Match(line)) }}
}

// Terms matches lines that hold a term of q, each as identifier tokens: a term
// is held when its stem is the stem of a token, or its last word starts a
// token. A quoted phrase is held when its stems are adjacent and in order. Bit
// i is set for q.Terms[i], and in prefix when the term is held only by the
// start of a token. A line that holds an excluded term is not a hit. A file
// that holds a word of q once underscores and hyphens are left out is a
// candidate too, for the definitions whose names run the word together.
func Terms(q lex.Query) Matcher {
	var joined []string
	for _, t := range q.Terms {
		if w := t.Word(); w != "" {
			joined = append(joined, w)
		}
	}
	return Matcher{Needles: q.AllStems(), Joined: joined, Line: func(line []byte) (uint64, uint64) {
		w := lex.Split(string(line))
		if len(w.Stems) == 0 {
			return 0, 0
		}
		var terms, prefix uint64
		for i, t := range q.Terms {
			switch t.In(w) {
			case lex.Whole:
				terms |= 1 << i
			case lex.Prefixed:
				terms |= 1 << i
				prefix |= 1 << i
			}
		}
		if terms == 0 || slices.ContainsFunc(q.Exclude, func(e []string) bool { return holdsAll(w.Stems, e) }) {
			return 0, 0
		}
		return terms, prefix
	}}
}

func found(ok bool) (uint64, uint64) {
	if ok {
		return 1, 0
	}
	return 0, 0
}

func holdsAll(stems, want []string) bool {
	return !slices.ContainsFunc(want, func(s string) bool { return !slices.Contains(stems, s) })
}
