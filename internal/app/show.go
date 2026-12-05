package app

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/spine/cli"
)

const defaultContext = 3

func (a *app) show(c *cli.Context) error {
	opts, err := commonOptions(c, defaultShowBudget)
	if err != nil {
		return err
	}
	lines, err := intFlag(c, "context", 0)
	if err != nil {
		return err
	}
	raws := c.Args()
	s, err := a.open(opts)
	if err != nil {
		return err
	}
	defer s.Close()
	sels := make([]selector, len(raws))
	for i, raw := range raws {
		if sels[i], err = s.parseSelector(raw); err != nil {
			return err
		}
	}
	ctx := context.Background()
	r := newResolver(ctx, s, lines)
	defer r.close()
	for _, sel := range sels {
		if sel.kind == selName {
			if _, err := r.walk(); err != nil {
				return err
			}
			break
		}
	}
	var blocks []*block
	for _, sel := range sels {
		b, why, err := r.resolve(sel)
		if err != nil {
			return err
		}
		if b == nil {
			a.note("%s: %s", sel.raw, why)
			continue
		}
		blocks = append(blocks, b)
	}
	v := &view{
		opts:    opts,
		context: lines,
		input:   output.Input{Selectors: raws, Flags: opts.flags(map[string]any{"context": lines})},
		cov:     r.cov,
	}
	return a.emitShow(v, blocks)
}

// shown is a block with the layout chosen for it.
type shown struct {
	p    *prepared
	segs []seg
}

func (a *app) emitShow(v *view, blocks []*block) error {
	out, footer, done, tooSmallFor, err := v.compose(blocks)
	if err != nil {
		return err
	}
	if out == nil {
		what := "for this output"
		if tooSmallFor != "" {
			what = "to show " + tooSmallFor
		}
		return tooSmall(what, v.opts.budget, func(budget int) bool {
			w := *v
			w.opts.budget = budget
			out, _, _, _, _ := w.compose(blocks)
			return out != nil
		})
	}
	if v.opts.json {
		_, err = a.env.Stdout.Write(out)
	} else {
		err = a.writeText(string(out), footer)
	}
	if err != nil {
		return err
	}
	if done == 0 {
		return &cli.ExitError{Code: 1}
	}
	return nil
}

// compose is the output that shows as much of blocks as the budget holds, and
// how many blocks it shows. In text the footer that names the blocks left out
// is returned apart from out, which holds the blocks only. out is nil when the budget cannot hold the first
// block, whose selector is then returned, or the output around it.
func (v *view) compose(blocks []*block) (out []byte, footer string, shownCount int, short string, err error) {
	preps := make([]*prepared, len(blocks))
	for i, b := range blocks {
		preps[i] = v.prepare(b)
	}
	limit := 4 * v.opts.budget
	var done []shown
	var omitted []*prepared
	used := 0
	for i, p := range preps {
		rest := preps[i+1:]
		sep := 0
		if v.opts.json && len(done) > 0 {
			sep = 1
		}
		segs, size, ok := v.layout(p, limit-v.overhead(rest)-used-sep)
		if !ok {
			if i == 0 {
				return nil, "", 0, p.sel.raw, nil
			}
			omitted = preps[i:]
			break
		}
		done = append(done, shown{p, segs})
		used += sep + size
	}
	refs := 0
	if v.opts.json {
		for refs < len(omitted) {
			out, err := v.render(done, omitted, refs+1)
			if err != nil {
				return nil, "", 0, "", err
			}
			if output.Tokens(counted(out, v.opts.json)) > v.opts.budget {
				break
			}
			refs++
		}
	}
	out, err = v.render(done, omitted, refs)
	if err != nil || !v.opts.all && output.Tokens(counted(out, v.opts.json)) > v.opts.budget {
		return nil, "", 0, "", err
	}
	if !v.opts.json && len(omitted) > 0 {
		footer = output.OmittedLine(len(omitted), v.next(omitted))
	}
	return out, footer, len(done), "", nil
}

// next is the command that shows what a call left out.
func (v *view) next(omitted []*prepared) string {
	args := []string{"show"}
	for _, p := range omitted {
		args = append(args, p.sel.raw)
	}
	if v.context != defaultContext {
		args = append(args, "--context", strconv.Itoa(v.context))
	}
	return output.Command(append(args, v.opts.carry(v.opts.budget)...)...)
}

// doc is the JSON document of the call, without results.
func (v *view) doc(omitted []*prepared, refs int) output.Doc {
	d := output.Doc{Command: "show", Input: v.input, Coverage: v.cov, Limit: v.opts.budget}
	if len(omitted) > 0 {
		d.Omitted = &output.Omitted{Count: len(omitted), Next: v.next(omitted)}
		for _, p := range omitted[:min(refs, len(omitted))] {
			d.Omitted.Refs = append(d.Omitted.Refs, p.ref())
		}
	}
	return d
}

// overhead is the size of everything around the results when omitted is left
// out.
func (v *view) overhead(omitted []*prepared) int {
	if !v.opts.json {
		return 0
	}
	n, _ := v.doc(omitted, 0).Overhead()
	return n
}

func (v *view) render(done []shown, omitted []*prepared, refs int) ([]byte, error) {
	if !v.opts.json {
		var b strings.Builder
		for _, d := range done {
			b.WriteString(v.textPiece(d.p, d.segs))
		}
		return []byte(b.String()), nil
	}
	d := v.doc(omitted, refs)
	for _, s := range done {
		raw, err := v.jsonPiece(s.p, s.segs)
		if err != nil {
			return nil, err
		}
		d.Results = append(d.Results, json.RawMessage(raw))
	}
	return d.Marshal()
}

func (v *view) textPiece(p *prepared, segs []seg) string {
	var b strings.Builder
	b.WriteString(header(p.block))
	for _, s := range segs {
		if s.fold {
			b.WriteString(output.FoldLine(s.a, s.b, v.foldOf(p, s.a, s.b).cmd))
			continue
		}
		for n := s.a; n <= s.b; n++ {
			b.WriteString(output.Excerpt(n, lineText(p.src, n)))
		}
	}
	for _, ref := range p.also {
		b.WriteString("-- also: " + text.Escape(ref) + "\n")
	}
	if p.alsoMore > 0 {
		b.WriteString("-- also: " + strconv.Itoa(p.alsoMore) + " more\n")
	}
	return b.String()
}

func header(b *block) string {
	h := text.Escape(b.ref()) + output.Marker(b.src.tier)
	if b.sym != nil {
		h += " " + text.Escape(symbolOf(b.sym).Label())
	}
	return h + "\n"
}

func lineText(src *source, n int) string {
	line, _ := src.lines.Line(n)
	return string(text.Cut(line))
}

type lineObj struct {
	N    int    `json:"n"`
	Text string `json:"text"`
}

type foldObj struct {
	Line int    `json:"line"`
	End  int    `json:"end"`
	Next string `json:"next"`
}

type showResult struct {
	Ref      string         `json:"ref"`
	Path     string         `json:"path"`
	Line     int            `json:"line"`
	End      int            `json:"end"`
	Tier     string         `json:"tier"`
	Symbol   *output.Symbol `json:"symbol,omitempty"`
	Lines    []lineObj      `json:"lines"`
	Folded   []foldObj      `json:"folded,omitempty"`
	Also     []string       `json:"also,omitempty"`
	AlsoMore int            `json:"alsoMore,omitempty"`
}

// result is the JSON form of a block without lines and folds.
func result(b *block) showResult {
	r := showResult{
		Ref: b.ref(), Path: b.src.path, Line: b.start, End: b.end, Tier: b.src.tier,
		Lines: []lineObj{}, Also: b.also, AlsoMore: b.alsoMore,
	}
	if b.sym != nil {
		sym := symbolOf(b.sym)
		r.Symbol = &sym
	}
	return r
}

func (v *view) jsonPiece(p *prepared, segs []seg) (json.RawMessage, error) {
	r := result(p.block)
	for _, s := range segs {
		if s.fold {
			r.Folded = append(r.Folded, foldObj{s.a, s.b, v.foldOf(p, s.a, s.b).cmd})
			continue
		}
		for n := s.a; n <= s.b; n++ {
			r.Lines = append(r.Lines, lineObj{n, lineText(p.src, n)})
		}
	}
	return output.Raw(r)
}
