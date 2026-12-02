package app

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/detect"
	"github.com/scoutbin/explore/internal/engine"
	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/shape"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
	"github.com/scoutbin/spine/cli"
)

// minSimilarity is the least share of the grams of the query, in percent, that
// a function has to hold to be listed. Below it, bodies of one language share
// grams by chance: the grams of a loop header or an error check.
const minSimilarity = 70

// wrapper is the code a snippet is put in to make it parse, and the indent of
// each of its lines.
type wrapper struct{ before, after, indent string }

// wrappers lists, per language, the ways to make a snippet parse once it does
// not parse as it is: as a function body, the common case, or as a
// declaration that needs its enclosing unit.
var wrappers = map[string][]wrapper{
	"go":         {{before: "package p\n"}, {before: "package p\nfunc f() {\n", after: "\n}"}},
	"typescript": {{before: "function f() {\n", after: "\n}"}},
	"javascript": {{before: "function f() {\n", after: "\n}"}},
	"python":     {{before: "def f():\n", after: "\n", indent: "    "}},
	"rust":       {{before: "fn f() {\n", after: "\n}"}, {before: "struct S;\nimpl S {\n", after: "\n}"}},
	"java":       {{before: "class C {\n", after: "\n}"}, {before: "class C { void f() {\n", after: "\n} }"}},
	"csharp":     {{before: "class C {\n", after: "\n}"}, {before: "class C { void F() {\n", after: "\n} }"}},
	"bash":       {{before: "f() {\n", after: "\n}"}},
}

func (w wrapper) wrap(src []byte) []byte {
	if w.indent != "" {
		src = []byte(w.indent + strings.ReplaceAll(string(src), "\n", "\n"+w.indent))
	}
	return []byte(w.before + string(src) + w.after)
}

// similarRequest is what a similar call asks.
type similarRequest struct {
	query   string
	paths   []string
	lang    string // the language of a snippet query, empty for a path#Symbol
	filters filters
	paging  paging
	opts    options
}

// target is the function the query stands for.
type target struct {
	shape shape.Shape
	lang  lang.Language
	// self is the definition the query names, which is not its own match.
	selfPath string
	selfLine int
}

// similarHit is a function that is like the query.
type similarHit struct {
	path      string
	tier      string
	sym       symbols.Symbol
	score     int
	identical bool
}

func (a *app) similar(c *cli.Context) error {
	opts, err := commonOptions(c, defaultSimilarBudget)
	if err != nil {
		return err
	}
	pg, err := pagingOf(c)
	if err != nil {
		return err
	}
	req := similarRequest{
		query: c.Args()[0], paths: c.Args()[1:], lang: strings.ToLower(c.String("lang")), paging: pg, opts: opts,
		filters: filters{include: c.Strings("include"), exclude: c.Strings("exclude")},
	}
	if req.lang != "" {
		if _, ok := lang.ByID(req.lang); !ok {
			return usage("--lang names no language: %q", req.lang)
		}
	}
	s, err := a.open(opts)
	if err != nil {
		return err
	}
	defer s.Close()
	ctx := context.Background()
	eng := engine.New(ctx, s.compiled)
	defer eng.Close(ctx)
	t, err := req.resolve(ctx, s, eng)
	if err != nil {
		return err
	}
	set, err := s.searchSet(req.paths, filters{langs: []string{t.lang.ID}, include: req.filters.include, exclude: req.filters.exclude})
	if err != nil {
		return err
	}
	hits, err := req.search(ctx, s, eng, &set, t)
	if err != nil {
		return err
	}
	return a.emit(req.page(set, hits))
}

// resolve reads the query into the function shape it stands for.
func (r similarRequest) resolve(ctx context.Context, s *session, eng *engine.Engine) (target, error) {
	if r.lang == "" {
		return r.resolveSymbol(ctx, s)
	}
	if strings.Contains(r.query, "\x00") || len(r.query) > text.MaxSize {
		return target{}, usage("the snippet is not text of a usable size")
	}
	l, _ := lang.ByID(r.lang)
	src := []byte(r.query)
	tries := append([]wrapper{{after: "\n"}}, wrappers[l.ID]...)
	for _, w := range tries {
		sh, ok, err := eng.Snippet(ctx, l, w.wrap(src))
		if err != nil {
			return target{}, err
		}
		if ok {
			return usableTarget(target{shape: sh, lang: l})
		}
	}
	return target{}, usage("the snippet does not parse as %s", l.ID)
}

func (r similarRequest) resolveSymbol(ctx context.Context, s *session) (target, error) {
	sel, err := s.parseSelector(r.query)
	if err != nil {
		return target{}, err
	}
	if sel.kind != selSymbol {
		return target{}, usage("%q is neither a path#Symbol nor, with --lang, a snippet", r.query)
	}
	res := newResolver(ctx, s, 0)
	defer res.close()
	b, reason, err := res.resolve(sel)
	if err != nil {
		return target{}, err
	}
	switch {
	case b == nil:
		return target{}, usage("%s: %s", r.query, reason)
	case b.src.lang == "":
		return target{}, usage("%s is not in a parsed language", b.src.path)
	}
	l, _ := lang.ByID(b.src.lang)
	return usableTarget(target{shape: b.sym.Shape, lang: l, selfPath: b.src.path, selfLine: b.sym.StartLine})
}

// usableTarget rejects a query too small to hold a gram.
func usableTarget(t target) (target, error) {
	if len(t.shape.Grams) == 0 {
		return target{}, usage("the query has too few tokens to compare, it needs at least %d", shape.K)
	}
	return t, nil
}

// search finds the functions like the target in the files of the set and
// returns them in rank order.
func (r similarRequest) search(ctx context.Context, s *session, eng *engine.Engine, set *searchSet, t target) ([]similarHit, error) {
	found, failed, err := parseEach(ctx, s, eng, set.files, func(f walk.File, res *symbols.File) []similarHit {
		var hits []similarHit
		for _, sym := range res.Symbols {
			if !sym.Kind.Callable() || sym.Shape.Size == 0 || (f.Path == t.selfPath && sym.StartLine == t.selfLine) {
				continue
			}
			if h, ok := t.compare(sym); ok {
				h.path, h.tier = f.Path, fileTier(f, res)
				hits = append(hits, h)
			}
		}
		return hits
	})
	if err != nil {
		return nil, err
	}
	set.skip(walk.Skipped{}, failed, false)
	hits := slices.Concat(found...)
	slices.SortFunc(hits, func(a, b similarHit) int {
		return cmp.Or(
			-boolInt(a.identical)+boolInt(b.identical),
			cmp.Compare(b.score, a.score),
			cmp.Compare(a.sym.Shape.Size, b.sym.Shape.Size),
			boolInt(detect.IsTest(a.path))-boolInt(detect.IsTest(b.path)),
			strings.Compare(a.path, b.path),
			cmp.Compare(a.sym.StartLine, b.sym.StartLine),
		)
	})
	return hits, nil
}

// compare scores sym against the target. It reports false for a function that
// is not like it: one under the threshold, or one whose sample of grams says
// too little about the query.
func (t target) compare(sym symbols.Symbol) (similarHit, bool) {
	h := similarHit{sym: sym}
	if sym.Shape.Whole == t.shape.Whole && sym.Shape.Size == t.shape.Size {
		h.identical, h.score = true, 100
		return h, true
	}
	held, judged := sym.Shape.Overlap(t.shape)
	if judged == 0 || judged*2 < len(t.shape.Grams) {
		return h, false
	}
	if h.score = held * 100 / judged; h.score < minSimilarity {
		return h, false
	}
	return h, true
}

// similarResult is a result of similar in a JSON document.
type similarResult struct {
	Ref    string        `json:"ref"`
	Path   string        `json:"path"`
	Line   int           `json:"line"`
	End    int           `json:"end"`
	Tier   string        `json:"tier"`
	Match  string        `json:"match"`
	Score  int           `json:"score"`
	Symbol output.Symbol `json:"symbol"`
}

// page prints the hits from --offset on.
func (r similarRequest) page(set searchSet, hits []similarHit) *page {
	avail := hits[min(r.paging.offset, len(hits)):]
	shown := avail[:min(r.paging.limit, len(avail))]
	p := &page{
		command: "similar", opts: r.opts, cov: set.cov, offset: r.paging.offset,
		input:  output.Input{Query: r.query, Scope: r.paths, Flags: r.inputFlags()},
		resume: resume{command: "similar", positional: append([]string{r.query}, r.paths...), flags: r.carry(), opts: r.opts},
	}
	for _, h := range shown {
		p.pieces = append(p.pieces, h.piece())
	}
	for _, h := range avail[len(shown):] {
		p.later = append(p.later, h.ref())
	}
	return p
}

func (h similarHit) ref() string { return lineRef(h.path, h.sym.StartLine, h.sym.EndLine) }

func (h similarHit) piece() piece {
	ref := h.ref()
	sym := symbolOf(&h.sym)
	j := similarResult{
		Ref: ref, Path: h.path, Line: max(h.sym.StartLine, 1), End: max(h.sym.EndLine, 1), Tier: h.tier,
		Match: "similar", Score: h.score, Symbol: sym,
	}
	line := text.Escape(ref) + output.Marker(h.tier) + " " + text.Escape(sym.Declaration()) + "  " + strconv.Itoa(h.score) + "%"
	if h.identical {
		j.Match = "identical"
		line += " identical"
	}
	raw, _ := output.Raw(j)
	return piece{ref: ref, text: line + "\n", json: raw}
}

func (r similarRequest) inputFlags() map[string]any {
	m := r.opts.flags(map[string]any{"limit": r.paging.limit, "offset": r.paging.offset})
	if r.lang != "" {
		m["lang"] = r.lang
	}
	r.filters.flags(m)
	return m
}

// carry lists the flags a continuation repeats, apart from --offset and the
// common ones.
func (r similarRequest) carry() []string {
	var args []string
	if r.lang != "" {
		args = append(args, "--lang", r.lang)
	}
	args = append(args, r.filters.carry()...)
	if r.paging.limit != defaultSimilarLimit {
		args = append(args, "--limit", strconv.Itoa(r.paging.limit))
	}
	return args
}
