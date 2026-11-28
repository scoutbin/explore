package app

import (
	"context"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/engine"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/refs"
	"github.com/scoutbin/explore/internal/scan"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
	"github.com/scoutbin/spine/cli"
)

// refsRequest is what a refs call asks.
type refsRequest struct {
	symbol  string
	target  refs.Target
	paths   []string
	filters filters
	paging  paging
	opts    options
}

// usageFile is the usages found in one file, with the tier of the file.
type usageFile struct {
	refs.File
	tier   string
	failed bool
}

// usage is one site of a name and the file it is in.
type usageSite struct {
	file *usageFile
	refs.Site
}

func (a *app) refs(c *cli.Context) error {
	opts, err := commonOptions(c, defaultRefsBudget)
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
	req := refsRequest{symbol: c.Args()[0], paths: c.Args()[1:], filters: fl, paging: pg, opts: opts}
	if req.target, err = refs.ParseTarget(req.symbol); err != nil {
		return usage("%v", err)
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
	ctx := context.Background()
	eng := engine.New(ctx, s.compiled)
	defer eng.Close(ctx)
	sites, err := req.search(ctx, s, eng, &set)
	if err != nil {
		return err
	}
	p, err := req.page(s, set, sites)
	if err != nil {
		return err
	}
	return a.emit(p)
}

// search returns the sites of the target, file by file in the order of refs.Order
// and in line order within a file.
func (r refsRequest) search(ctx context.Context, s *session, eng *engine.Engine, set *searchSet) ([]usageSite, error) {
	m := scan.Matcher{Needles: []string{r.target.Needle()}}
	found, res, err := scan.Inspect(ctx, s.fsys, set.files, m, func(f walk.File, data []byte) usageFile {
		parsed, ok := s.parse(ctx, eng, f, data)
		if !ok {
			return usageFile{failed: true}
		}
		return usageFile{File: refs.Find(f.Path, data, r.target, parsed), tier: fileTier(f, parsed)}
	})
	if err != nil {
		return nil, err
	}
	failed := 0
	var files []refs.File
	tiers := map[string]string{}
	for _, f := range found {
		switch {
		case f.Value.failed:
			failed++
		case len(f.Value.Sites) > 0:
			files = append(files, f.Value.File)
			tiers[f.File.Path] = f.Value.tier
		}
	}
	set.skip(res.Skipped, failed, res.Truncated)
	refs.Order(files)
	var sites []usageSite
	for _, f := range files {
		uf := &usageFile{File: f, tier: tiers[f.Path]}
		for _, site := range f.Sites {
			sites = append(sites, usageSite{file: uf, Site: site})
		}
	}
	return sites, nil
}

// refsResult is a result of refs in a JSON document.
type refsResult struct {
	Ref       string         `json:"ref"`
	Path      string         `json:"path"`
	Line      int            `json:"line"`
	End       int            `json:"end"`
	Tier      string         `json:"tier"`
	Match     string         `json:"match"`
	Enclosing *output.Symbol `json:"enclosing,omitempty"`
	Preview   string         `json:"preview"`
}

func (u usageSite) ref() string { return lineRef(u.file.Path, u.Line, u.Line) }

func (r refsRequest) page(s *session, set searchSet, sites []usageSite) (*page, error) {
	avail := sites[min(r.paging.offset, len(sites)):]
	shown := avail[:min(r.paging.limit, len(avail))]
	p := &page{
		command: "refs", opts: r.opts, cov: set.cov, offset: r.paging.offset,
		input:  output.Input{Query: r.symbol, Scope: r.paths, Flags: r.inputFlags()},
		resume: resume{command: "refs", positional: append([]string{r.symbol}, r.paths...), flags: r.carry(), opts: r.opts},
	}
	prev := newPreviewer(s)
	for _, site := range shown {
		pc, err := site.piece(prev)
		if err != nil {
			return nil, err
		}
		p.pieces = append(p.pieces, pc)
	}
	for _, site := range avail[len(shown):] {
		p.later = append(p.later, site.ref())
	}
	return p, nil
}

func (r refsRequest) inputFlags() map[string]any {
	m := r.opts.flags(map[string]any{"limit": r.paging.limit, "offset": r.paging.offset})
	r.filters.flags(m)
	return m
}

func (r refsRequest) carry() []string {
	args := r.filters.carry()
	if r.paging.limit != defaultRefsLimit {
		args = append(args, "--limit", strconv.Itoa(r.paging.limit))
	}
	return args
}

// piece renders one site: its ref, how it was found, the symbol around it and
// its line.
func (u usageSite) piece(prev *previewer) (piece, error) {
	preview, err := prev.preview(u.file.Path, u.Line)
	if err != nil {
		return piece{}, err
	}
	j := refsResult{Ref: u.ref(), Path: u.file.Path, Line: u.Line, End: u.Line, Tier: u.file.tier, Match: "reference", Preview: preview}
	var b strings.Builder
	b.WriteString(text.Escape(j.Ref) + output.Marker(j.Tier))
	if u.file.Token {
		j.Match = "token"
		b.WriteString(" [token]")
	}
	if u.Enclosing != nil {
		sym := symbolOf(u.Enclosing)
		j.Enclosing = &sym
		b.WriteString(" in " + text.Escape(sym.Label()) + ":")
	}
	if preview != "" {
		b.WriteString(" " + text.Escape(preview))
	}
	b.WriteString("\n")
	raw, err := output.Raw(j)
	if err != nil {
		return piece{}, err
	}
	return piece{ref: j.Ref, text: b.String(), json: raw}, nil
}
