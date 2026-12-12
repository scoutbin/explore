// Package lex splits identifiers and find queries into the lowercase, stemmed
// tokens that search matches on.
package lex

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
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
	// Qualifier is set for a word before the last dot of a qualified word such
	// as http.Server: it names the container or the path of a definition, not
	// the definition.
	Qualifier bool
	// Run is set for a token of a word that has several, such as ReadFile: typed
	// together, the tokens name one identifier.
	Run bool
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

// Word is the single word of t, in lower case: empty for a phrase and for a
// word of fewer than MinPrefix letters.
func (t Term) Word() string {
	if len(t.Stems) == 1 {
		return t.Prefix
	}
	return ""
}

// InName is In for an identifier, which t also holds when the identifier's
// tokens run together into the word of t: readfile is held by ReadFile and
// read_file, as the whole name, or as the start of ReadFileFS. A word inside
// one token is a prefix match of In already.
func (t Term) InName(w Words) Hold {
	return max(t.In(w), t.Joined(w))
}

// Joined reports how the tokens of w, from the first, run together into the
// word of t.
func (t Term) Joined(w Words) Hold {
	word := t.Word()
	if word == "" {
		return Absent
	}
	return joinedHold(w.Tokens, word)
}

// Is reports whether w is exactly t: the same stems, or tokens that run
// together into the word of t.
func (t Term) Is(w Words) bool {
	return slices.Equal(w.Stems, t.Stems) || t.Joined(w) == Whole
}

// Spells reports whether tok is the word of t as it was typed, not a word that
// merely stems like it: locker is not lock.
func (t Term) Spells(tok string) bool {
	if len(t.Stems) != 1 {
		return false
	}
	if t.Prefix == "" {
		return Stem(tok) == t.Stems[0]
	}
	return tok == t.Prefix
}

// joinedHold reports how the concatenation of toks holds word, where the word
// spans at least two tokens: Whole when they are the same, Prefixed when the
// concatenation starts with the word.
func joinedHold(toks []string, word string) Hold {
	if len(toks) < 2 || len(word) <= len(toks[0]) || !strings.HasPrefix(word, toks[0]) {
		return Absent
	}
	rest := word[len(toks[0]):]
	for i, t := range toks[1:] {
		switch {
		case strings.HasPrefix(rest, t):
			if rest = rest[len(t):]; rest == "" {
				if i == len(toks)-2 {
					return Whole
				}
				return Prefixed
			}
		case strings.HasPrefix(t, rest):
			return Prefixed
		default:
			return Absent
		}
	}
	return Absent
}

// Typos is the edit distance a word of that many letters may be from a token
// and still match it as a typo: none under five letters, one under nine, else two.
func Typos(letters int) int {
	switch {
	case letters >= 9:
		return 2
	case letters >= 5:
		return 1
	}
	return 0
}

// Typo reports whether a token of w is a typo of the word of t: within
// Typos(letters) edits, transposed letters counting as one.
func (t Term) Typo(w Words) bool {
	word := t.Word()
	limit := Typos(len([]rune(word)))
	return limit > 0 && slices.ContainsFunc(w.Tokens, func(tok string) bool { return Within(tok, word, limit) })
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
	var out []string
	start := -1
	prev := separator
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		c := classOf(r)
		if start >= 0 && (c == separator || boundary(prev, c, s[i+n:])) {
			out = append(out, strings.ToLower(s[start:i]))
			start = -1
		}
		if start < 0 && c != separator {
			start = i
		}
		prev = c
		i += n
	}
	if start >= 0 {
		out = append(out, strings.ToLower(s[start:]))
	}
	return out
}

// boundary reports whether a token ends before a character of class c, which
// follows a character of class prev in the same token; rest is the text after it.
func boundary(prev, c class, rest string) bool {
	switch {
	case (prev == digit) != (c == digit):
		return true
	case prev == lower && c == upper:
		return true
	case prev == upper && c == upper && rest != "":
		r, _ := utf8.DecodeRuneInString(rest)
		return classOf(r) == lower
	}
	return false
}

// minStem is the fewest letters a stem keeps.
const minStem = 4

var suffixes = []string{"ing", "es", "ed", "er", "s"}

// Stem strips one English suffix from a token of at least five letters, when
// at least four letters remain, so that string is not str. The stem is always a
// prefix of the token.
func Stem(tok string) string {
	if len([]rune(tok)) < 5 || strings.ContainsFunc(tok, func(r rune) bool { return !unicode.IsLetter(r) }) {
		return tok
	}
	for _, suf := range suffixes {
		if s, ok := strings.CutSuffix(tok, suf); ok && len(s) >= minStem {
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
	parts := strings.Split(word, ".")
	if !slices.ContainsFunc(parts, func(p string) bool { return len(Tokens(p)) == 0 || !identifier(p) }) {
		for _, qualifier := range parts[:len(parts)-1] {
			q.addWord(qualifier, true)
		}
		word = parts[len(parts)-1]
	}
	q.addWord(word, false)
	return end, nil
}

// addWord adds the tokens of word as terms.
func (q *Query) addWord(word string, qualifier bool) {
	toks := Tokens(word)
	for _, tok := range toks {
		t := term([]string{tok})
		t.Qualifier = qualifier
		t.Run = len(toks) > 1
		q.addTerm(t)
	}
}

// identifier reports whether s starts with a letter or an underscore and holds
// only letters, digits and underscores, which is what lets a dot qualify it.
func identifier(s string) bool {
	for i, r := range s {
		if r != '_' && !unicode.IsLetter(r) && (i == 0 || !unicode.IsDigit(r)) {
			return false
		}
	}
	return s != ""
}

// addTerm adds t unless the query has its stems. A word that is a qualifier
// once and a name once is a name.
func (q *Query) addTerm(t Term) {
	i := slices.IndexFunc(q.Terms, func(o Term) bool { return slices.Equal(o.Stems, t.Stems) })
	switch {
	case i < 0:
		q.Terms = append(q.Terms, t)
	case !t.Qualifier:
		q.Terms[i].Qualifier = false
	}
}

// Qualified reports whether the query has a qualifier, which then makes every
// other term name the definition.
func (q Query) Qualified() bool {
	return slices.ContainsFunc(q.Terms, func(t Term) bool { return t.Qualifier })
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
