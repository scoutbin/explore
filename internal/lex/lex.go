// Package lex splits identifiers and find queries into the lowercase, stemmed
// tokens that search matches on.
package lex

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// MaxTerms is the most terms a query may have, so the terms a line matched fit
// in one bit set.
const MaxTerms = 64

// Query is a parsed find query.
type Query struct {
	// Terms are the required terms in query order.
	Terms []Term
	// Exclude lists the terms that rule a match out. Each entry matches when all
	// of its stems are present.
	Exclude [][]string
	// Kinds, Langs and Paths are the kind:, lang: and path: filters. Values of one
	// filter are alternatives, the filters together all apply.
	Kinds, Langs, Paths []string
}

// MinPrefix is the fewest letters a word needs to also match as the start of a
// token.
const MinPrefix = 3

// Term is a required word or quoted phrase.
type Term struct {
	// Stems are the stems of its words. A phrase has several: they must be
	// adjacent, in order.
	Stems []string
	// Prefix is the last word in lower case when it has at least MinPrefix
	// letters, else empty. A token that starts with it holds the last word
	// too, but only as a weaker match than the whole token.
	Prefix string
}

// Words are the tokens of a text and their stems, in text order.
type Words struct {
	Tokens, Stems []string
}

// Split is Tokens together with Stems.
func Split(s string) Words {
	toks := Tokens(s)
	stems := make([]string, len(toks))
	for i, t := range toks {
		stems[i] = Stem(t)
	}
	return Words{Tokens: toks, Stems: stems}
}

// Hold is how a text holds a term, weakest first.
type Hold uint8

const (
	Absent Hold = iota
	// Prefixed means the last word of the term only starts a token.
	Prefixed
	// Whole means the stems of the term are adjacent stems of the text.
	Whole
)

// In reports how w holds t.
func (t Term) In(w Words) Hold {
	n := len(t.Stems)
	held := Absent
	for i := 0; i+n <= len(w.Stems); i++ {
		if !slices.Equal(w.Stems[i:i+n-1], t.Stems[:n-1]) {
			continue
		}
		switch {
		case w.Stems[i+n-1] == t.Stems[n-1]:
			return Whole
		case t.Prefix != "" && strings.HasPrefix(w.Tokens[i+n-1], t.Prefix):
			held = Prefixed
		}
	}
	return held
}

// term reads the tokens of a word or phrase as a Term.
func term(toks []string) Term {
	stems := make([]string, len(toks))
	for i, t := range toks {
		stems[i] = Stem(t)
	}
	last := toks[len(toks)-1]
	t := Term{Stems: stems}
	if len([]rune(last)) >= MinPrefix && !strings.ContainsFunc(last, func(r rune) bool { return !unicode.IsLetter(r) }) {
		t.Prefix = last
	}
	return t
}

var (
	// ErrNoTerms is returned for a query without a required term.
	ErrNoTerms = errors.New("query has no search term")
	// ErrTooManyTerms is returned for a query of more than MaxTerms terms.
	ErrTooManyTerms = errors.New("query has too many terms")
)

type class uint8

const (
	separator class = iota
	lower
	upper
	digit
)

func classOf(r rune) class {
	switch {
	case unicode.IsUpper(r):
		return upper
	case unicode.IsLetter(r):
		return lower
	case unicode.IsDigit(r):
		return digit
	}
	return separator
}

// Tokens splits s into lowercase tokens at case changes, between letters and
// digits and at every character that is neither. An upper-case run keeps its
// last letter for the next word, so HTTPServer is http and server.
func Tokens(s string) []string {
	rs := []rune(s)
	var out []string
	start := -1
	flush := func(end int) {
		if start >= 0 {
			out = append(out, strings.ToLower(string(rs[start:end])))
			start = -1
		}
	}
	for i, r := range rs {
		c := classOf(r)
		if c == separator {
			flush(i)
			continue
		}
		if start >= 0 && boundary(rs, i, c) {
			flush(i)
		}
		if start < 0 {
			start = i
		}
	}
	flush(len(rs))
	return out
}

// boundary reports whether a token ends before rs[i], which has class c and
// follows a character of the same token.
func boundary(rs []rune, i int, c class) bool {
	prev := classOf(rs[i-1])
	switch {
	case (prev == digit) != (c == digit):
		return true
	case prev == lower && c == upper:
		return true
	case prev == upper && c == upper && i+1 < len(rs):
		return classOf(rs[i+1]) == lower
	}
	return false
}

var suffixes = []string{"ing", "es", "ed", "er", "s"}

// Stem strips one English suffix from a token of at least five letters. The
// stem is always a prefix of the token.
func Stem(tok string) string {
	if len([]rune(tok)) < 5 || strings.ContainsFunc(tok, func(r rune) bool { return !unicode.IsLetter(r) }) {
		return tok
	}
	for _, suf := range suffixes {
		if s, ok := strings.CutSuffix(tok, suf); ok {
			return s
		}
	}
	return tok
}

// Stems is Tokens with every token stemmed.
func Stems(s string) []string {
	toks := Tokens(s)
	for i, t := range toks {
		toks[i] = Stem(t)
	}
	return toks
}

// AllStems lists the distinct stems of the required terms, in query order.
func (q Query) AllStems() []string {
	var out []string
	for _, t := range q.Terms {
		for _, s := range t.Stems {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// Parse reads a find query: words, "quoted phrases", -excluded words and the
// kind:, lang: and path: filters. A word that is not a filter is split into
// tokens, each of which is a term of its own. Anything unclosed or empty is an
// error, so a query never runs as something other than what was typed.
func Parse(s string) (Query, error) {
	var q Query
	rs := []rune(s)
	for i := 0; i < len(rs); {
		if unicode.IsSpace(rs[i]) {
			i++
			continue
		}
		var err error
		if i, err = q.next(rs, i); err != nil {
			return Query{}, err
		}
	}
	if len(q.Terms) == 0 {
		return Query{}, ErrNoTerms
	}
	if len(q.Terms) > MaxTerms {
		return Query{}, ErrTooManyTerms
	}
	return q, nil
}

// next reads the item that starts at rs[i] and returns where the next begins.
func (q *Query) next(rs []rune, i int) (int, error) {
	if rs[i] == '"' {
		phrase, next, err := quoted(rs, i)
		if err != nil {
			return 0, err
		}
		toks := Tokens(phrase)
		if len(toks) == 0 {
			return 0, errors.New("empty quoted phrase")
		}
		q.addTerm(term(toks))
		return next, nil
	}
	end := wordEnd(rs, i)
	word := string(rs[i:end])
	if rest, ok := strings.CutPrefix(word, "-"); ok {
		if end < len(rs) && rs[end] == '"' && rest == "" {
			return 0, errors.New("a quoted phrase cannot be excluded")
		}
		if stems := Stems(rest); len(stems) > 0 {
			q.Exclude = append(q.Exclude, stems)
		}
		return end, nil
	}
	if key, val, ok := strings.Cut(word, ":"); ok {
		if dst := q.filter(strings.ToLower(key)); dst != nil {
			if val == "" && end < len(rs) && rs[end] == '"' {
				var err error
				if val, end, err = quoted(rs, end); err != nil {
					return 0, err
				}
			}
			if val == "" {
				return 0, fmt.Errorf("filter %s: has no value", key)
			}
			*dst = append(*dst, normalise(strings.ToLower(key), val))
			return end, nil
		}
	}
	for _, tok := range Tokens(word) {
		q.addTerm(term([]string{tok}))
	}
	return end, nil
}

func (q *Query) addTerm(t Term) {
	if !slices.ContainsFunc(q.Terms, func(o Term) bool { return slices.Equal(o.Stems, t.Stems) }) {
		q.Terms = append(q.Terms, t)
	}
}

func (q *Query) filter(key string) *[]string {
	switch key {
	case "kind":
		return &q.Kinds
	case "lang":
		return &q.Langs
	case "path":
		return &q.Paths
	}
	return nil
}

// normalise lower-cases the values that name a kind or a language. A path
// pattern keeps its case.
func normalise(key, val string) string {
	if key == "path" {
		return val
	}
	return strings.ToLower(val)
}

func wordEnd(rs []rune, i int) int {
	for i < len(rs) && !unicode.IsSpace(rs[i]) && rs[i] != '"' {
		i++
	}
	return i
}

// quoted reads the quoted text that opens at rs[i] and returns it with the
// index after the closing quote.
func quoted(rs []rune, i int) (string, int, error) {
	end := slices.Index(rs[i+1:], '"')
	if end < 0 {
		return "", 0, errors.New("unclosed quote")
	}
	return string(rs[i+1 : i+1+end]), i + end + 2, nil
}
