// Package rank orders find results with a fixed score: BM25F over the fields
// of a symbol, then match tier, kind of match, location and tie-breaks. Matches
// that hold the query only as the start of tokens come last. The same files
// and query always give the same order.
package rank

import (
	"cmp"
	"math"
	"math/bits"
	"path"
	"slices"
	"strings"

	"github.com/scoutbin/explore/internal/ignore"
	"github.com/scoutbin/explore/internal/lex"
	"github.com/scoutbin/explore/internal/scan"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/walk"
)

// Constants of the score. They are part of the documented ranking.
const (
	// K1 and B are the BM25 term saturation and length normalisation.
	K1 = 1.2
	B  = 0.75
	// Boosts are the BM25F field weights.
	BoostName      = 4.0
	BoostSignature = 2.0
	BoostDoc       = 1.5
	BoostOwner     = 1.0
	BoostPath      = 0.5
	// FuzzyWeight scales the score of a fuzzy match.
	FuzzyWeight = 0.5
	// PrefixWeight scales the term frequency of a query word that a symbol
	// holds only as the start of a token.
	PrefixWeight = 0.5
)

// Class is the kind of match, best first.
type Class uint8

const (
	Definition Class = iota
	Path
	Content
)

// Tier is how much of the query a match covers, best first. Only a definition
// can be Exact: its name is the whole query. Prefix covers the whole query,
// but at least one word only as the start of a token.
type Tier uint8

const (
	Exact Tier = iota
	Full
	Prefix
	Partial
)

// Result is one ranked match.
type Result struct {
	Class Class
	Tier  Tier
	Path  string
	// Start and End are the lines of the definition or the excerpt, zero for a
	// path match. Line is the symbol's first line or the first hit of the excerpt.
	Start, End, Line int
	// Symbol is the definition, a pointer into the Symbols of the File it came from.
	Symbol *symbols.Symbol
	Fuzzy  bool

	score    float64
	coverage int
	prefix   int
	span     int
	named    int
	lower    bool
	// core is the number of terms the name or container of a definition holds,
	// and path the number the path holds.
	core, path int
	// whole is set when the name of a definition is made of the words of the
	// query and nothing else.
	whole bool
	// typo is the number of terms a fuzzy definition holds only as a typo.
	typo int
}

// File is a candidate file: its symbols when it was parsed, its content hits
// when it was scanned.
type File struct {
	Path  string
	Lang  string
	Lines int
	// Symbols is empty for a text file and Hits for a file without a hit. Hits
	// are in line order.
	Symbols []symbols.Symbol
	Hits    []scan.Hit
}

// Options tune a ranking.
type Options struct {
	// Context is the number of lines an excerpt takes around a hit.
	Context int
	// Targeted is set when --include aims the call at tests, examples or docs.
	Targeted bool
}

// Find ranks the matches of q: definitions in files, paths in all and content
// hits in files. all is the whole file set, so path matches need no reads, and
// files are the candidates whose symbols and hits are known. Document
// frequencies come from files.
func Find(q lex.Query, all []walk.File, files []File, o Options) []Result {
	f := newFilter(q)
	lowerOn := !targeted(q, o)
	var out []Result
	if !f.kinds() {
		for _, w := range all {
			if f.file(w.Path, w.Lang) {
				if r, ok := pathMatch(q, w.Path); ok {
					r.lower = lowerOn && Lower(w.Path)
					out = append(out, r)
				}
			}
		}
	}
	defs := definitions(q, f, files)
	for i := range defs {
		defs[i].lower = lowerOn && Lower(defs[i].Path)
	}
	out = append(out, defs...)
	if !f.kinds() {
		starts := map[string][]int{}
		for _, d := range defs {
			starts[d.Path] = append(starts[d.Path], d.Start)
		}
		for _, file := range files {
			if f.file(file.Path, file.Lang) {
				hits := slices.DeleteFunc(slices.Clone(file.Hits), func(h scan.Hit) bool { return slices.Contains(starts[file.Path], h.Line) })
				out = append(out, excerpts(file, hits, len(q.Terms), o.Context, lowerOn)...)
			}
		}
	}
	sortResults(out)
	return out
}

// Files ranks the files whose paths match q, without looking at their content.
// The kind: filter does not apply. A file ranks by the share of terms it holds
// whole, then the terms it holds, then the terms in its name, then its
// location, then the length of its path.
func Files(q lex.Query, all []walk.File, o Options) []Result {
	f := newFilter(q)
	lowerOn := !targeted(q, o)
	var out []Result
	for _, w := range all {
		if !f.file(w.Path, w.Lang) {
			continue
		}
		r, ok := pathMatch(q, w.Path)
		if !ok {
			continue
		}
		name, _ := heldTerms(q.Terms, []lex.Words{lex.Split(path.Base(w.Path))})
		r.named = bits.OnesCount64(name)
		// Only tests rank lower here: a file is not tested for being an example or a doc.
		r.lower = lowerOn && IsTest(w.Path)
		out = append(out, r)
	}
	slices.SortFunc(out, compareFiles)
	return out
}

func compareFiles(a, b Result) int {
	return cmp.Or(
		cmp.Compare(boolInt(a.prefixOnly()), boolInt(b.prefixOnly())),
		cmp.Compare(b.coverage, a.coverage),
		cmp.Compare(b.named, a.named),
		cmp.Compare(boolInt(a.lower), boolInt(b.lower)),
		cmp.Compare(len(a.Path), len(b.Path)),
		strings.Compare(a.Path, b.Path),
	)
}

// Text ranks the hits of a content-only search.
func Text(files []File, o Options) []Result {
	var out []Result
	for _, file := range files {
		out = append(out, excerpts(file, file.Hits, 1, o.Context, !o.Targeted)...)
	}
	sortResults(out)
	return out
}

// prefixOnly reports whether every term the match holds is held only as the
// start of a token. Such a match ranks below every match with a whole token.
func (r Result) prefixOnly() bool { return r.prefix > 0 && r.prefix == r.coverage }

func sortResults(rs []Result) {
	slices.SortStableFunc(rs, compare)
}

func compare(a, b Result) int {
	if c := cmp.Or(cmp.Compare(boolInt(a.prefixOnly()), boolInt(b.prefixOnly())), cmp.Compare(a.Class, b.Class), cmp.Compare(a.Tier, b.Tier)); c != 0 {
		return c
	}
	var c int
	switch a.Class {
	case Definition:
		sa, sb := Site{a.Path, a.Symbol}, Site{b.Path, b.Symbol}
		c = cmp.Or(
			cmp.Compare(boolInt(a.lower), boolInt(b.lower)),
			cmp.Compare(a.typo, b.typo),
			cmp.Compare(boolInt(!a.whole), boolInt(!b.whole)),
			cmp.Compare(b.core+b.path, a.core+a.path),
			cmp.Compare(b.path, a.path),
			compareImportance(sa, sb),
			cmp.Compare(b.score, a.score),
			compareSites(sa, sb),
		)
	case Path:
		c = cmp.Or(
			cmp.Compare(b.coverage, a.coverage),
			cmp.Compare(a.prefix, b.prefix),
			cmp.Compare(boolInt(a.lower), boolInt(b.lower)),
			cmp.Compare(depth(a.Path), depth(b.Path)),
		)
	case Content:
		c = cmp.Or(
			cmp.Compare(b.coverage, a.coverage),
			cmp.Compare(a.prefix, b.prefix),
			cmp.Compare(a.span, b.span),
			cmp.Compare(boolInt(a.lower), boolInt(b.lower)),
		)
	}
	return cmp.Or(c, strings.Compare(a.Path, b.Path), cmp.Compare(a.Start, b.Start), cmp.Compare(a.Line, b.Line))
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func depth(p string) int { return strings.Count(p, "/") }

// Site is a definition in a file.
type Site struct {
	Path   string
	Symbol *symbols.Symbol
}

// Best orders two definitions best first: code before tests, examples and
// docs, exported before not, by kind, then the shallower and earlier path.
func Best(a, b Site) int {
	return cmp.Or(cmp.Compare(boolInt(Lower(a.Path)), boolInt(Lower(b.Path))), compareSites(a, b))
}

// compareImportance orders two definitions that match alike: exported before
// not, where the language says which, and hand-written files before generated
// ones.
func compareImportance(a, b Site) int {
	return cmp.Or(
		cmp.Compare(boolInt(!a.Symbol.Exported), boolInt(!b.Symbol.Exported)),
		cmp.Compare(boolInt(Generated(a.Path)), boolInt(Generated(b.Path))),
	)
}

func compareSites(a, b Site) int {
	return cmp.Or(
		compareImportance(a, b),
		cmp.Compare(a.Symbol.Kind, b.Symbol.Kind),
		cmp.Compare(depth(a.Path), depth(b.Path)),
		strings.Compare(a.Path, b.Path),
		cmp.Compare(a.Symbol.StartLine, b.Symbol.StartLine),
		strings.Compare(a.Symbol.Name, b.Symbol.Name),
	)
}

// IsTest reports whether p is a test file or lies in a test directory.
func IsTest(p string) bool {
	for _, seg := range strings.Split(path.Dir(p), "/") {
		switch seg {
		case "test", "tests", "__tests__", "spec", "specs":
			return true
		}
	}
	stem := strings.TrimSuffix(path.Base(p), path.Ext(p))
	return strings.HasSuffix(stem, "_test") || strings.HasPrefix(stem, "test_") ||
		strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") ||
		strings.HasSuffix(stem, "Test") || strings.HasSuffix(stem, "Tests")
}

// Lower reports whether p ranks below source: tests, examples and docs.
func Lower(p string) bool {
	if IsTest(p) {
		return true
	}
	return slices.ContainsFunc(strings.Split(path.Dir(p), "/"), func(seg string) bool {
		switch seg {
		case "example", "examples", "doc", "docs":
			return true
		}
		return false
	})
}

// generatedSuffixes and generatedPrefixes are the names of generated files,
// matched on the file name without its extension.
var (
	generatedSuffixes = []string{"_gen", "_generated", ".gen", ".generated", ".g", ".pb", "_pb2"}
	generatedPrefixes = []string{"zz_generated"}
)

// Generated reports whether the name of p is that of a generated file, which
// is all that is known of it without reading it.
func Generated(p string) bool {
	stem := strings.TrimSuffix(path.Base(p), path.Ext(p))
	return slices.ContainsFunc(generatedSuffixes, func(s string) bool { return strings.HasSuffix(stem, s) }) ||
		slices.ContainsFunc(generatedPrefixes, func(s string) bool { return strings.HasPrefix(stem, s) })
}

var locationStems = lex.Stems("test tests spec specs example examples doc docs")

// targeted reports whether the query or the call aims at tests, examples or
// docs, which then rank like source.
func targeted(q lex.Query, o Options) bool {
	if o.Targeted {
		return true
	}
	stems := q.AllStems()
	for _, p := range q.Paths {
		stems = append(stems, lex.Stems(p)...)
	}
	return aimsAt(stems)
}

// Aims reports whether include patterns name tests, examples or docs, which
// then rank like source.
func Aims(patterns []string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return aimsAt(lex.Stems(p)) })
}

func aimsAt(stems []string) bool {
	return slices.ContainsFunc(stems, func(s string) bool { return slices.Contains(locationStems, s) })
}

// filter is the kind:, lang: and path: filters of a query.
type filter struct {
	kindNames, langs []string
	paths            *ignore.Rules
}

func newFilter(q lex.Query) filter {
	f := filter{kindNames: q.Kinds, langs: q.Langs}
	if len(q.Paths) > 0 {
		f.paths = ignore.Parse("", []byte(strings.Join(q.Paths, "\n")))
	}
	return f
}

func (f filter) kinds() bool { return len(f.kindNames) > 0 }

// textLang is the name of the files without a language in a lang: filter.
const textLang = "text"

func (f filter) file(p, lang string) bool {
	if lang == "" {
		lang = textLang
	}
	if len(f.langs) > 0 && !slices.Contains(f.langs, lang) {
		return false
	}
	return f.paths == nil || f.paths.Ignored(p, false)
}

func (f filter) symbol(s *symbols.Symbol) bool {
	if !f.kinds() {
		return true
	}
	name := s.Kind.String()
	if s.Tag != "" {
		name = strings.ToLower(s.Tag)
	}
	return slices.Contains(f.kindNames, name)
}

// field indexes the five BM25F fields.
type field int

const (
	fName field = iota
	fSignature
	fDoc
	fOwner
	fPath
	fields
)

var boosts = [fields]float64{BoostName, BoostSignature, BoostDoc, BoostOwner, BoostPath}

// doc is a symbol with the statistics BM25F needs.
type doc struct {
	file int
	sym  int
	tf   []float64 // per query stem and field
	lens [fields]int
	reach
}

// reach is how a symbol holds the terms of a query.
type reach struct {
	// held is the set of terms held in any field, and prefix the subset of held
	// that is held only as the start of a token.
	held, prefix uint64
	// covered is the set of terms held by the name, the container or the path,
	// as the roles of the terms allow, and coverPrefix the subset of covered held
	// only as a prefix.
	covered, coverPrefix uint64
	// core is the number of terms the name or the container holds.
	core int
	// path is the number of terms the path holds.
	path int
	// named is set when the name holds a term, whole when the name has only
	// words of the names, and exact when it is the whole query.
	named, whole, exact bool
}

// probe holds what reachOf needs from a query.
type probe struct {
	terms     []lex.Term
	qualified bool
	// names are the terms that name the definition and nameStems their stems in
	// order.
	names     []lex.Term
	nameStems []string
	// runStems are the stems of the names typed as one word.
	runStems []string
}

func newProbe(q lex.Query) probe {
	p := probe{terms: q.Terms, qualified: q.Qualified()}
	for _, t := range q.Terms {
		if !t.Qualifier {
			p.names = append(p.names, t)
			p.nameStems = append(p.nameStems, t.Stems...)
		}
	}
	for _, t := range p.names {
		if t.Run {
			p.runStems = append(p.runStems, t.Stems...)
		}
	}
	return p
}

// reachOf says how a symbol with these words holds the terms. A term that
// qualifies is covered by the container or the path, a term of a qualified
// query that does not by the name, any term of a plain query by either.
func (p probe) reachOf(ws [fields]lex.Words, path lex.Words) reach {
	var r reach
	for i, t := range p.terms {
		bit := uint64(1) << i
		name, owner, dir := t.InName(ws[fName]), t.InName(ws[fOwner]), t.In(path)
		var cover lex.Hold
		switch {
		case t.Qualifier:
			cover = max(owner, dir)
		case p.qualified:
			cover = name
		default:
			cover = max(name, owner, dir)
		}
		held := max(name, owner, dir)
		if held != lex.Whole {
			held = max(held, t.In(ws[fSignature]), t.In(ws[fDoc]), t.In(ws[fPath]))
		}
		set(&r.held, &r.prefix, bit, held)
		set(&r.covered, &r.coverPrefix, bit, cover)
		if !t.Qualifier && name != lex.Absent {
			r.named = true
		}
		if !t.Qualifier && name != lex.Absent || owner != lex.Absent && (t.Qualifier || !p.qualified) {
			r.core++
		}
		if dir == lex.Whole {
			r.path++
		}
		r.whole = r.whole || !t.Qualifier && t.Joined(ws[fName]) == lex.Whole
	}
	toks := ws[fName].Tokens
	r.whole = r.whole || len(toks) > 0 && !slices.ContainsFunc(toks, func(tok string) bool {
		return !slices.ContainsFunc(p.names, func(t lex.Term) bool { return t.Spells(tok) })
	})
	r.exact = len(p.names) == 1 && p.names[0].Is(ws[fName]) || len(p.runStems) > 1 && slices.Equal(ws[fName].Stems, p.runStems)
	return r
}

// set adds bit to all when hold is any hold, and to prefix when it is a prefix.
func set(all, prefix *uint64, bit uint64, hold lex.Hold) {
	switch hold {
	case lex.Whole:
		*all |= bit
	case lex.Prefixed:
		*all |= bit
		*prefix |= bit
	}
}

func definitions(q lex.Query, f filter, files []File) []Result {
	stems := q.AllStems()
	prefixes := prefixesOf(q, stems)
	probe := newProbe(q)
	// joined are the terms whose word may run across tokens, with their stem.
	type joinedTerm struct {
		term lex.Term
		stem int
	}
	var joined []joinedTerm
	for _, t := range q.Terms {
		if t.Word() != "" {
			joined = append(joined, joinedTerm{t, slices.Index(stems, t.Stems[0])})
		}
	}
	var docs []doc
	var sumLen [fields]float64
	df := make([]int, len(stems))
	prefixTF := make([]float64, len(stems)*int(fields))
	n := 0
	for fi, file := range files {
		if !f.file(file.Path, file.Lang) {
			continue
		}
		pathWords := lex.Split(file.Path)
		dirs := lex.Split(strings.TrimSuffix(file.Path, path.Ext(file.Path)))
		for si := range file.Symbols {
			s := &file.Symbols[si]
			if !f.symbol(s) {
				continue
			}
			var ws [fields]lex.Words
			ws[fName], ws[fSignature], ws[fDoc], ws[fOwner], ws[fPath] = lex.Split(s.Name), lex.Split(s.Signature), lex.Split(s.Doc), lex.Split(s.Container), pathWords
			n++
			d := doc{file: fi, sym: si, tf: make([]float64, len(stems)*int(fields))}
			clear(prefixTF)
			for fl := range ws {
				d.lens[fl] = len(ws[fl].Stems)
				sumLen[fl] += float64(len(ws[fl].Stems))
				for k, stem := range ws[fl].Stems {
					for i, want := range stems {
						switch {
						case stem == want:
							d.tf[i*int(fields)+fl]++
						case prefixes[i] != "" && strings.HasPrefix(ws[fl].Tokens[k], prefixes[i]):
							prefixTF[i*int(fields)+fl]++
						}
					}
				}
			}
			for fl := range ws {
				if fl != int(fName) && fl != int(fOwner) {
					continue
				}
				for _, j := range joined {
					switch j.term.Joined(ws[fl]) {
					case lex.Whole:
						d.tf[j.stem*int(fields)+fl]++
					case lex.Prefixed:
						prefixTF[j.stem*int(fields)+fl]++
					}
				}
			}
			seen := false
			for i := range stems {
				row := d.tf[i*int(fields) : (i+1)*int(fields)]
				if !slices.ContainsFunc(row, func(c float64) bool { return c > 0 }) {
					for fl := range row {
						row[fl] = prefixTF[i*int(fields)+fl] * PrefixWeight
					}
				}
				if slices.ContainsFunc(row, func(c float64) bool { return c > 0 }) {
					df[i]++
					seen = true
				}
			}
			if !seen {
				continue
			}
			if slices.ContainsFunc(q.Exclude, func(e []string) bool { return heldAll(e, ws[:]) }) {
				continue
			}
			d.reach = probe.reachOf(ws, dirs)
			if d.held != 0 {
				docs = append(docs, d)
			}
		}
	}
	var out []Result
	for _, d := range docs {
		file := files[d.file]
		s := &file.Symbols[d.sym]
		tier := Partial
		if d.named && bits.OnesCount64(d.covered) == len(q.Terms) {
			tier = tierOf(d.coverPrefix)
			if d.exact {
				tier = Exact
			}
		}
		out = append(out, Result{
			Class: Definition, Tier: tier, Path: file.Path, Start: s.StartLine, End: s.EndLine, Line: s.StartLine, Symbol: s,
			score:    bm25f(d, df, n, sumLen),
			coverage: bits.OnesCount64(d.held),
			prefix:   bits.OnesCount64(d.prefix),
			core:     d.core,
			path:     d.path,
			whole:    d.whole,
		})
	}
	return out
}

// tierOf is the tier of a match that covers the whole query, given the terms
// it holds only as a prefix.
func tierOf(prefix uint64) Tier {
	if prefix != 0 {
		return Prefix
	}
	return Full
}

// prefixesOf lists for each of stems the word that may also match as the start
// of a token: the last word of the first term that ends in the stem.
func prefixesOf(q lex.Query, stems []string) []string {
	out := make([]string, len(stems))
	for _, t := range q.Terms {
		if i := slices.Index(stems, t.Stems[len(t.Stems)-1]); out[i] == "" {
			out[i] = t.Prefix
		}
	}
	return out
}

// bm25f is the BM25F score of d. Terms are summed in query order, so the
// float result does not depend on anything but the input.
func bm25f(d doc, df []int, n int, sumLen [fields]float64) float64 {
	var score float64
	for i := range df {
		var w float64
		for fl := range fields {
			tf := d.tf[i*int(fields)+int(fl)]
			if tf == 0 {
				continue
			}
			norm := 1.0
			if avg := sumLen[fl] / float64(n); avg > 0 {
				norm = 1 - B + B*float64(d.lens[fl])/avg
			}
			w += boosts[fl] * tf / norm
		}
		if w > 0 {
			idf := math.Log(1 + (float64(n-df[i])+0.5)/(float64(df[i])+0.5))
			score += idf * w / (K1 + w)
		}
	}
	return score
}

// heldTerms returns the set of terms that hold in one of the fields, and the
// subset that holds only as a prefix.
func heldTerms(terms []lex.Term, ws []lex.Words) (held, prefix uint64) {
	for i, t := range terms {
		best := lex.Absent
		for _, w := range ws {
			if best = max(best, t.In(w)); best == lex.Whole {
				break
			}
		}
		switch best {
		case lex.Whole:
			held |= 1 << i
		case lex.Prefixed:
			held |= 1 << i
			prefix |= 1 << i
		}
	}
	return held, prefix
}

// heldAll reports whether every stem is in some field.
func heldAll(stems []string, ws []lex.Words) bool {
	return !slices.ContainsFunc(stems, func(s string) bool {
		return !slices.ContainsFunc(ws, func(w lex.Words) bool { return slices.Contains(w.Stems, s) })
	})
}

func pathMatch(q lex.Query, p string) (Result, bool) {
	w := lex.Split(p)
	if slices.ContainsFunc(q.Exclude, func(e []string) bool { return heldAll(e, []lex.Words{w}) }) {
		return Result{}, false
	}
	held, prefix := heldTerms(q.Terms, []lex.Words{w})
	if held == 0 {
		return Result{}, false
	}
	r := Result{Class: Path, Tier: Partial, Path: p, coverage: bits.OnesCount64(held), prefix: bits.OnesCount64(prefix)}
	if r.coverage == len(q.Terms) {
		r.Tier = tierOf(prefix)
	}
	return r, true
}

// excerpts merges the hits of a file into excerpts. Hits whose excerpts
// overlap or touch share one.
func excerpts(file File, hits []scan.Hit, total, context int, lowerOn bool) []Result {
	var out []Result
	for lo := 0; lo < len(hits); {
		hi := lo + 1
		for hi < len(hits) && hits[hi].Line-hits[hi-1].Line <= 2*context+1 {
			hi++
		}
		group := hits[lo:hi]
		var terms, whole uint64
		for _, h := range group {
			terms |= h.Terms
			whole |= h.Terms &^ h.Prefix
		}
		prefix := terms &^ whole
		r := Result{
			Class: Content, Tier: Partial, Path: file.Path, Line: group[0].Line,
			Start:    max(1, group[0].Line-context),
			End:      min(file.Lines, group[len(group)-1].Line+context),
			coverage: bits.OnesCount64(terms),
			prefix:   bits.OnesCount64(prefix),
			span:     span(group, bits.OnesCount64(terms)),
			lower:    lowerOn && Lower(file.Path),
		}
		if r.coverage == total {
			r.Tier = tierOf(prefix)
		}
		out = append(out, r)
		lo = hi
	}
	return out
}

// span is the fewest lines that hold every term of hits: zero when one line
// does.
func span(hits []scan.Hit, want int) int {
	if want <= 1 {
		return 0
	}
	var count [64]int
	have, best := 0, math.MaxInt
	for lo, hi := 0, 0; hi < len(hits); hi++ {
		for t := hits[hi].Terms; t != 0; t &= t - 1 {
			i := bits.TrailingZeros64(t)
			if count[i]++; count[i] == 1 {
				have++
			}
		}
		for have == want {
			best = min(best, hits[hi].Line-hits[lo].Line)
			for t := hits[lo].Terms; t != 0; t &= t - 1 {
				i := bits.TrailingZeros64(t)
				if count[i]--; count[i] == 0 {
					have--
				}
			}
			lo++
		}
	}
	return best
}

// Settled reports whether rs answers the query without typo matching: it has a
// definition or a path that covers the query by whole tokens or prefixes, or
// the query has no word long enough to hold a typo and rs is not empty.
func Settled(q lex.Query, rs []Result) bool {
	if len(rs) == 0 {
		return false
	}
	if !slices.ContainsFunc(q.Terms, func(t lex.Term) bool { return lex.Typos(len([]rune(t.Word()))) > 0 }) {
		return true
	}
	return slices.ContainsFunc(rs, func(r Result) bool { return r.Class != Content && r.Tier <= Prefix && !r.prefixOnly() })
}

// Merge ranks the results of Find together with those of Fuzzy. A fuzzy
// definition replaces the match of the same symbol.
func Merge(rs, fuzzy []Result) []Result {
	type site struct {
		path  string
		start int
	}
	fuzzed := map[site]bool{}
	for _, r := range fuzzy {
		fuzzed[site{r.Path, r.Start}] = true
	}
	out := slices.DeleteFunc(slices.Clone(rs), func(r Result) bool { return r.Class == Definition && fuzzed[site{r.Path, r.Start}] })
	out = append(out, fuzzy...)
	sortResults(out)
	return out
}

// Fuzzy ranks the symbols whose names hold a term of q as the start of a word
// or with a typo, the other terms being held the same way by the container or
// the path. It is for a call whose exact pass found no definition, and it needs
// the symbols of every parsed file in scope. The kind:, lang: and path:
// filters and exclusions apply. Results rank without typos first, then by the
// terms the name and the container hold, then by importance.
func Fuzzy(q lex.Query, files []File, o Options) []Result {
	f := newFilter(q)
	lowerOn := !targeted(q, o)
	stems := q.AllStems()
	var out []Result
	for _, file := range files {
		if !f.file(file.Path, file.Lang) {
			continue
		}
		pathWords := lex.Split(file.Path)
		dirs := lex.Tokens(strings.TrimSuffix(file.Path, path.Ext(file.Path)))
		for si := range file.Symbols {
			s := &file.Symbols[si]
			if !f.symbol(s) {
				continue
			}
			name := lex.Tokens(s.Name)
			m, ok := fuzzyMatch(stems, name, lex.Tokens(s.Container), dirs)
			if !ok {
				continue
			}
			if len(q.Exclude) > 0 {
				ws := []lex.Words{lex.Split(s.Name), pathWords}
				if slices.ContainsFunc(q.Exclude, func(e []string) bool { return heldAll(e, ws) }) {
					continue
				}
			}
			out = append(out, Result{
				Class: Definition, Tier: Full, Path: file.Path, Start: s.StartLine, End: s.EndLine, Line: s.StartLine,
				Symbol: s, Fuzzy: true, score: m.quality * FuzzyWeight, coverage: len(q.Terms), lower: lowerOn && Lower(file.Path),
				core: m.core, path: m.path, typo: m.typos, whole: len(name) == 1,
			})
		}
	}
	sortResults(out)
	return out
}

// minPrefix is the shortest stem that may match as a prefix, which shorter
// ones would do too often.
const minPrefix = 2

// fuzzy is how well a symbol holds the stems of a query.
type fuzzy struct {
	// quality is the mean of the best match of each stem: 1 for a prefix, 0.5 for
	// a typo.
	quality float64
	// typos counts the stems held only as a typo, core the stems the name or the
	// container holds and path the stems the path holds.
	typos, core, path int
}

// fuzzyMatch says how the tokens of a name, its container and its path hold
// stems. It fails when a stem matches no token or the name matches none.
func fuzzyMatch(stems, name, owner, dirs []string) (fuzzy, bool) {
	var m fuzzy
	named := false
	for _, s := range stems {
		inName, inOwner := fuzzyHold(s, name), fuzzyHold(s, owner)
		inPath := fuzzyHold(s, dirs)
		best := max(inName, inOwner, inPath)
		if best == 0 {
			return fuzzy{}, false
		}
		named = named || inName > 0
		if inName > 0 || inOwner > 0 {
			m.core++
		}
		if inPath > 0 {
			m.path++
		}
		if best < 1 {
			m.typos++
		}
		m.quality += best
	}
	m.quality /= float64(len(stems))
	return m, named
}

// fuzzyHold is how well the stem is held by the best of toks: 1 for a prefix,
// 0.5 for a typo and 0 for neither.
func fuzzyHold(stem string, toks []string) float64 {
	letters := len([]rune(stem))
	typos := lex.Typos(letters)
	best := 0.0
	for _, t := range toks {
		switch {
		case letters >= minPrefix && strings.HasPrefix(t, stem):
			return 1
		case typos > 0 && lex.Within(t, stem, typos):
			best = 0.5
		}
	}
	return best
}
