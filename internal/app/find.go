package app

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/lex"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/rank"
	"github.com/scoutbin/explore/internal/scan"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
	"github.com/scoutbin/spine/cli"
	"github.com/scoutbin/syntax/engine"
	"github.com/scoutbin/syntax/symbols"
)

// findRequest is what a find call asks.
type findRequest struct {
	query       string
	paths       []string
	filters     filters
	paging      paging
	contentOnly bool
	regex       bool
	files       bool
	around      int
	opts        options
}

// ranked is the outcome of a search: the results in rank order, and the tier
// of the files they are in.
type ranked struct {
	results []rank.Result
	tiers   map[string]string
}

// tier is the tier of the file at p, among files sorted by path.
func (r ranked) tier(files []walk.File, p string) string {
	if t, ok := r.tiers[p]; ok {
		return t
	}
	if f, ok := fileAt(files, p); ok {
		return fileTier(f, nil)
	}
	return output.TierText
}

// fileAt is the file at p, among files sorted by path.
func fileAt(files []walk.File, p string) (walk.File, bool) {
	i, ok := slices.BinarySearchFunc(files, p, func(f walk.File, p string) int { return strings.Compare(f.Path, p) })
	if !ok {
		return walk.File{}, false
	}
	return files[i], true
}

// fileTier is the tier of a file given what parsing it returned, nil for a
// file that was not parsed.
func fileTier(f walk.File, parsed *symbols.File) string {
	switch {
	case f.Lang == "":
		return output.TierText
	case parsed != nil && parsed.Partial:
		return output.TierPartial
	}
	return output.TierParsed
}

func (a *app) find(c *cli.Context) error {
	opts, err := commonOptions(c, defaultFindBudget)
	if err != nil {
		return err
	}
	pg, err := pagingOf(c)
	if err != nil {
		return err
	}
	fl, err := filtersOf(c)
	if err != nil {
		return err
	}
	regex, files := c.Bool("regex"), c.Bool("files")
	if files && (c.Bool("text") || regex || c.String("context") != "") {
		return usage("--files cannot be combined with --text, --regex or --context")
	}
	// An unset --context stays empty, so that --files can tell it from one given.
	around := defaultFindContext
	if c.String("context") != "" {
		if around, err = intFlag(c, "context", 0); err != nil {
			return err
		}
	}
	req := findRequest{
		query: c.Args()[0], paths: c.Args()[1:], filters: fl, paging: pg,
		contentOnly: c.Bool("text") || regex, regex: regex, files: files, around: around, opts: opts,
	}
	matcher, q, err := req.matcher()
	if err != nil {
		return err
	}
	s, err := a.open(opts)
	if err != nil {
		return err
	}
	defer s.Close()
	set, err := s.searchSet(req.paths, fl)
	if err != nil {
		return err
	}
	if req.files {
		p, err := req.page(s, set, ranked{results: rank.Files(q, set.files, req.rankOptions(0))})
		if err != nil {
			return err
		}
		return a.emit(p)
	}
	ctx := context.Background()
	eng := engine.New(ctx, s.compiled)
	defer eng.Close(ctx)
	var found ranked
	if req.contentOnly {
		found, err = req.searchContent(ctx, s, &set, matcher)
	} else {
		found, err = req.searchSymbols(ctx, s, eng, &set, q, matcher)
	}
	if err != nil {
		return err
	}
	p, err := req.page(s, set, found)
	if err != nil {
		return err
	}
	return a.emit(p)
}

// matcher reads the query: a literal or a regular expression for a content
// search, the terms and filters of a query otherwise.
func (r findRequest) matcher() (scan.Matcher, lex.Query, error) {
	switch {
	case r.regex:
		re, err := regexp.Compile(r.query)
		if err != nil {
			return scan.Matcher{}, lex.Query{}, usage("the query is not a regular expression: %v", err)
		}
		return scan.Regex(re), lex.Query{}, nil
	case r.contentOnly:
		m, err := scan.Literal(r.query)
		if err != nil {
			return scan.Matcher{}, lex.Query{}, usage("%v", err)
		}
		return m, lex.Query{}, nil
	}
	q, err := lex.Parse(r.query)
	if err != nil {
		return scan.Matcher{}, lex.Query{}, usage("%v", err)
	}
	if r.files && len(q.Kinds) > 0 {
		return scan.Matcher{}, lex.Query{}, usage("kind: does not apply to --files, which searches paths only")
	}
	return scan.Terms(q), q, nil
}

func (r findRequest) rankOptions(around int) rank.Options {
	return rank.Options{Context: around, Targeted: rank.Aims(r.filters.include)}
}

// searchContent finds the lines that hold the query in every file.
func (r findRequest) searchContent(ctx context.Context, s *session, set *searchSet, m scan.Matcher) (ranked, error) {
	hits, res, err := scan.Inspect(ctx, s.fsys, set.files, m, func(_ walk.File, data []byte) int { return text.LineCount(data) })
	if err != nil {
		return ranked{}, err
	}
	set.skip(res.Skipped, 0, res.Truncated)
	var files []rank.File
	for _, h := range hits {
		if len(h.Hits) > 0 {
			files = append(files, rank.File{Path: h.File.Path, Lang: h.File.Lang, Lines: h.Value, Hits: h.Hits})
		}
	}
	return ranked{results: rank.Text(files, r.rankOptions(r.around)), tiers: map[string]string{}}, nil
}

// candidate is a file that holds a term of the query, with what parsing gave.
type candidate struct {
	lines  int
	parsed *symbols.File
	failed bool
}

// searchSymbols ranks definitions, paths and content hits, and adds near
// matches of names when that finds no definition or path that covers the query.
func (r findRequest) searchSymbols(ctx context.Context, s *session, eng *engine.Engine, set *searchSet, q lex.Query, m scan.Matcher) (ranked, error) {
	cands, res, err := scan.Inspect(ctx, s.fsys, set.files, m, func(f walk.File, data []byte) candidate {
		parsed, ok := s.parse(ctx, eng, f, data)
		return candidate{lines: text.LineCount(data), parsed: parsed, failed: !ok}
	})
	if err != nil {
		return ranked{}, err
	}
	failed := 0
	out := ranked{tiers: map[string]string{}}
	var files []rank.File
	known := map[string]bool{}
	for _, c := range cands {
		if c.Value.failed {
			failed++
			continue
		}
		known[c.File.Path] = true
		out.tiers[c.File.Path] = fileTier(c.File, c.Value.parsed)
		f := rank.File{Path: c.File.Path, Lang: c.File.Lang, Lines: c.Value.lines, Hits: c.Hits}
		if c.Value.parsed != nil {
			f.Symbols = c.Value.parsed.Symbols
		}
		files = append(files, f)
	}
	set.skip(res.Skipped, failed, res.Truncated)
	opts := r.rankOptions(0)
	if out.results = rank.Find(q, set.files, files, opts); rank.Settled(q, out.results) {
		return out, nil
	}
	for _, f := range res.Unread {
		known[f.Path] = true
	}
	var rest []walk.File
	for _, f := range set.files {
		if f.Lang != "" && !known[f.Path] {
			rest = append(rest, f)
		}
	}
	parsed, dropped, failed, err := s.parseAll(ctx, eng, rest)
	if err != nil {
		return ranked{}, err
	}
	set.skip(dropped, failed, false)
	for i, p := range parsed {
		if p != nil {
			files = append(files, rank.File{Path: rest[i].Path, Lang: rest[i].Lang, Symbols: p.Symbols})
			out.tiers[rest[i].Path] = fileTier(rest[i], p)
		}
	}
	out.results = rank.Merge(out.results, rank.Fuzzy(q, files, opts))
	return out, nil
}

// findResult is a result of find in a JSON document.
type findResult struct {
	Ref     string         `json:"ref"`
	Path    string         `json:"path"`
	Line    int            `json:"line"`
	End     int            `json:"end"`
	Tier    string         `json:"tier"`
	Match   string         `json:"match"`
	Symbol  *output.Symbol `json:"symbol,omitempty"`
	Preview string         `json:"preview"`
}

// page prints the results from --offset on, reading the lines of those that
// may be shown.
func (r findRequest) page(s *session, set searchSet, found ranked) (*page, error) {
	avail := found.results[min(r.paging.offset, len(found.results)):]
	shown := avail[:min(r.paging.limit, len(avail))]
	p := &page{
		command: "find", opts: r.opts, cov: set.cov, offset: r.paging.offset,
		input:  output.Input{Query: r.query, Scope: r.paths, Flags: r.inputFlags()},
		resume: resume{command: "find", positional: append([]string{r.query}, r.paths...), flags: r.carry(), opts: r.opts},
	}
	prev := newPreviewer(s)
	for _, res := range shown {
		if r.files {
			f, _ := fileAt(set.files, res.Path)
			pc, err := filePiece(f)
			if err != nil {
				return nil, err
			}
			p.pieces = append(p.pieces, pc)
			continue
		}
		pc, err := r.piece(prev, res, found.tier(set.files, res.Path))
		if err != nil {
			return nil, err
		}
		p.pieces = append(p.pieces, pc)
	}
	for _, res := range avail[len(shown):] {
		p.later = append(p.later, findRef(res))
	}
	return p, nil
}

func (r findRequest) inputFlags() map[string]any {
	m := r.opts.flags(map[string]any{"limit": r.paging.limit, "offset": r.paging.offset})
	r.filters.flags(m)
	if r.contentOnly {
		m["text"] = true
		m["context"] = r.around
	}
	if r.regex {
		m["regex"] = true
	}
	if r.files {
		m["files"] = true
	}
	return m
}

// carry lists the flags a continuation repeats, apart from --offset and the
// common ones.
func (r findRequest) carry() []string {
	args := r.filters.carry()
	if r.files {
		args = append(args, "--files")
	}
	if r.regex {
		args = append(args, "--regex")
	} else if r.contentOnly {
		args = append(args, "--text")
	}
	if r.contentOnly && r.around != defaultFindContext {
		args = append(args, "--context", strconv.Itoa(r.around))
	}
	if r.paging.limit != defaultFindLimit {
		args = append(args, "--limit", strconv.Itoa(r.paging.limit))
	}
	return args
}

// lineRef is the ref of lines start to end of a file.
func lineRef(path string, start, end int) string {
	if start == end {
		return path + ":" + strconv.Itoa(start)
	}
	return refOf(path, start, end)
}

// findRef names a result: a definition by its first line, a path by itself
// and an excerpt by its lines.
func findRef(r rank.Result) string {
	switch r.Class {
	case rank.Definition:
		return lineRef(r.Path, r.Start, r.Start)
	case rank.Path:
		return r.Path
	}
	return lineRef(r.Path, r.Start, r.End)
}

// piece renders one result.
func (r findRequest) piece(prev *previewer, res rank.Result, tier string) (piece, error) {
	ref := findRef(res)
	j := findResult{Ref: ref, Path: res.Path, Line: max(res.Start, 1), End: max(res.End, 1), Tier: tier}
	var b strings.Builder
	b.WriteString(text.Escape(ref) + output.Marker(tier))
	if res.Fuzzy {
		b.WriteString(" [fuzzy]")
	}
	var err error
	switch res.Class {
	case rank.Definition:
		j.Match = "symbol"
		if res.Fuzzy {
			j.Match = "fuzzy"
		}
		sym := symbolOf(res.Symbol)
		j.Symbol = &sym
		if j.Preview, err = prev.preview(res.Path, res.Start); err != nil {
			return piece{}, err
		}
		b.WriteString(" " + text.Escape(sym.Declaration()) + "\n")
	case rank.Path:
		j.Match = "path"
		b.WriteString("\n")
	case rank.Content:
		j.Match = "content"
		if r.contentOnly {
			var lines []string
			b.WriteString("\n")
			for n := res.Start; n <= res.End; n++ {
				line, ok, err := prev.line(res.Path, n)
				if err != nil {
					return piece{}, err
				}
				if !ok {
					break
				}
				cut := string(text.Cut(line))
				lines = append(lines, cut)
				b.WriteString(output.Excerpt(n, cut))
			}
			j.Preview = strings.Join(lines, "\n")
			break
		}
		if j.Preview, err = prev.preview(res.Path, res.Line); err != nil {
			return piece{}, err
		}
		if j.Preview != "" {
			b.WriteString(" " + text.Escape(j.Preview))
		}
		b.WriteString("\n")
	}
	raw, err := output.Raw(j)
	if err != nil {
		return piece{}, err
	}
	return piece{ref: ref, text: b.String(), json: raw}, nil
}
