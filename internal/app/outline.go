package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/cache"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
	"github.com/scoutbin/spine/cli"
	"github.com/scoutbin/syntax/engine"
	"github.com/scoutbin/syntax/lang"
	"github.com/scoutbin/syntax/symbols"
)

// fileHead is a file as the outline shows it.
type fileHead struct {
	path string
	tier string
}

// entry is one unit of an outline, the unit --offset counts: a symbol, a file
// that has none to list, or a subdirectory.
type entry struct {
	file *fileHead
	sym  *symbols.Symbol
	dir  string // set for a subdirectory
	n    int    // files below a subdirectory
}

func (e entry) ref() (string, bool) {
	if e.sym == nil {
		return "", false
	}
	return refOf(e.file.path, e.sym.StartLine, e.sym.EndLine), true
}

func refOf(p string, start, end int) string {
	return p + ":" + strconv.Itoa(start) + "-" + strconv.Itoa(end)
}

type outliner struct {
	arg     string
	opts    options
	offset  int
	depth   int
	entries []entry
	cov     output.Coverage
}

func (a *app) outline(c *cli.Context) error {
	opts, err := commonOptions(c, defaultOutlineBudget)
	if err != nil {
		return err
	}
	offset, err := intFlag(c, "offset", 0)
	if err != nil {
		return err
	}
	depth, err := intFlag(c, "depth", 1)
	if err != nil {
		return err
	}
	arg := c.Args()[0]
	s, err := a.open(opts)
	if err != nil {
		return err
	}
	defer s.Close()
	target, info, err := s.locate(arg)
	if err != nil {
		return err
	}
	res, err := s.walk(walk.Options{Scope: []string{target}})
	if err != nil {
		return err
	}
	ctx := context.Background()
	eng := s.newEngine(ctx)
	defer eng.Close(ctx)
	o := &outliner{arg: arg, opts: opts, offset: offset, depth: depth, cov: coverageOf(res.Coverage)}
	if o.entries, err = o.build(ctx, s, eng, target, info.IsDir(), res.Files); err != nil {
		return err
	}
	if !info.IsDir() && len(o.entries) == 1 && o.entries[0].file.tier == output.TierText {
		a.note("hint: %s has no symbols to list, use explore find --text or explore show", arg)
		o.entries = nil
	} else if !info.IsDir() && len(o.entries) == 0 {
		a.note("hint: %s is not text explore can read, so it has no outline", arg)
	}
	return a.emitOutline(o)
}

// build lists the entries of the files below target. A directory shows files
// down to depth levels and the directories at that level as one entry each. A
// file that cannot be parsed is counted as skipped and left out.
func (o *outliner) build(ctx context.Context, s *session, eng *engine.Engine, target string, isDir bool, files []walk.File) ([]entry, error) {
	prefix := ""
	if target != "" {
		prefix = target + "/"
	}
	var entries []entry
	dirs := map[string]int{}
	for _, f := range files {
		if isDir {
			segs := strings.Split(strings.TrimPrefix(f.Path, prefix), "/")
			if len(segs) > o.depth {
				d := prefix + strings.Join(segs[:o.depth], "/")
				i, seen := dirs[d]
				if !seen {
					i = len(entries)
					dirs[d] = i
					entries = append(entries, entry{dir: d})
				}
				entries[i].n++
				continue
			}
		}
		head := &fileHead{path: f.Path, tier: output.TierText}
		if f.Lang == "" {
			entries = append(entries, entry{file: head})
			continue
		}
		l, _ := lang.ByID(f.Lang)
		parsed, ok := s.cache.Lookup(l, f)
		if !ok {
			data, reason, err := s.loadWalked(f.Path, false)
			if err != nil {
				return nil, err
			}
			if reason == skipGone {
				o.cov.Scanned--
				continue
			}
			var d cache.Digest
			if reason == "" {
				parsed, d, err = s.extract(ctx, eng, l, data)
			}
			if reason != "" || err != nil {
				o.cov.Skipped.Parse++
				o.cov.Scanned--
				continue
			}
			s.cache.Remember(f, d)
		}
		head.tier = output.TierParsed
		if parsed.Partial {
			head.tier = output.TierPartial
		}
		if len(parsed.Symbols) == 0 {
			entries = append(entries, entry{file: head})
		}
		for i := range parsed.Symbols {
			entries = append(entries, entry{file: head, sym: &parsed.Symbols[i]})
		}
	}
	return entries, nil
}

func (a *app) emitOutline(o *outliner) error {
	avail := len(o.entries) - min(o.offset, len(o.entries))
	k := avail
	if !o.opts.all {
		var ok bool
		var err error
		if k, ok, err = o.fit(avail); err != nil {
			return err
		}
		if !ok {
			return tooSmall("for this output", o.opts.budget, func(budget int) bool {
				q := *o
				q.opts.budget = budget
				_, ok, _ := q.fit(avail)
				return ok
			})
		}
	}
	refs := 0
	if o.opts.json && k < avail {
		for refs < o.omittedRefs(k) {
			b, err := o.render(k, refs+1)
			if err != nil {
				return err
			}
			if output.Tokens(counted(b, o.opts.json)) > o.opts.budget {
				break
			}
			refs++
		}
	}
	out, err := o.render(k, refs)
	if err != nil {
		return err
	}
	if o.opts.json {
		_, err = a.env.Stdout.Write(out)
	} else {
		footer := ""
		if k < avail {
			footer = output.OmittedLine(avail-k, o.next(k))
		}
		err = a.writeText(string(out), footer)
	}
	if err != nil {
		return err
	}
	if k == 0 {
		return &cli.ExitError{Code: 1}
	}
	return nil
}

// omittedRefs is the number of refs the entries after the first k have.
// fit is how many entries of the page the budget holds. ok is false when it
// cannot hold even the first.
func (o *outliner) fit(avail int) (k int, ok bool, err error) {
	k, ok = output.Fit(avail, o.opts.budget, func(k int) int {
		b, e := o.render(k, 0)
		err = e
		return counted(b, o.opts.json)
	})
	return k, ok && (avail == 0 || k > 0), err
}

// omittedRefs is the number of refs the entries after the first k have.
func (o *outliner) omittedRefs(k int) int {
	n := 0
	for _, e := range o.entries[min(o.offset, len(o.entries))+k:] {
		if _, ok := e.ref(); ok {
			n++
		}
	}
	return n
}

// next is the command that continues after the first k entries of the page.
func (o *outliner) next(k int) string {
	args := []string{"outline", o.arg, "--offset", strconv.Itoa(o.offset + k)}
	if o.depth != 1 {
		args = append(args, "--depth", strconv.Itoa(o.depth))
	}
	return output.Command(append(args, o.opts.carry(o.opts.budget)...)...)
}

// render writes the first k entries of the page. refs is how
// many refs of the omitted entries the JSON document lists.
func (o *outliner) render(k, refs int) ([]byte, error) {
	avail := o.entries[min(o.offset, len(o.entries)):]
	page, rest := avail[:k], avail[k:]
	if !o.opts.json {
		var b strings.Builder
		writeOutlineText(&b, page)
		return []byte(b.String()), nil
	}
	results, err := outlineResults(page)
	if err != nil {
		return nil, err
	}
	doc := output.Doc{
		Command: "outline",
		Input: output.Input{
			Scope: []string{o.arg},
			Flags: o.opts.flags(map[string]any{"depth": o.depth, "offset": o.offset}),
		},
		Results:  results,
		Coverage: o.cov,
		Limit:    o.opts.budget,
	}
	if len(rest) > 0 {
		doc.Omitted = &output.Omitted{Count: len(rest), Next: o.next(k)}
		for _, e := range rest {
			if len(doc.Omitted.Refs) == refs {
				break
			}
			if r, ok := e.ref(); ok {
				doc.Omitted.Refs = append(doc.Omitted.Refs, r)
			}
		}
	}
	return doc.Marshal()
}

// encloses reports whether inner nests under outer. Two symbols on the same
// lines, such as fields declared together, nest only when inner names outer as
// its container.
func encloses(outer, inner *symbols.Symbol) bool {
	if outer.StartLine == inner.StartLine && outer.EndLine == inner.EndLine {
		return inner.Container == outer.Name
	}
	return outer.StartLine <= inner.StartLine && inner.EndLine <= outer.EndLine
}

func writeOutlineText(b *strings.Builder, page []entry) {
	var head *fileHead
	var stack []*symbols.Symbol
	for _, e := range page {
		if e.file == nil {
			head = nil
			fmt.Fprintf(b, "%s/ (%s)\n", text.Escape(e.dir), fileCount(e.n))
			continue
		}
		if e.file != head {
			head, stack = e.file, nil
			b.WriteString(text.Escape(head.path) + output.Marker(head.tier) + "\n")
		}
		if e.sym == nil {
			continue
		}
		for len(stack) > 0 && !encloses(stack[len(stack)-1], e.sym) {
			stack = stack[:len(stack)-1]
		}
		b.WriteString(strings.Repeat("  ", len(stack)))
		fmt.Fprintf(b, "%d-%d %s\n", e.sym.StartLine, e.sym.EndLine, text.Escape(symbolOf(e.sym).Declaration()))
		stack = append(stack, e.sym)
	}
}

func fileCount(n int) string {
	if n == 1 {
		return "1 file"
	}
	return strconv.Itoa(n) + " files"
}

func symbolOf(s *symbols.Symbol) output.Symbol {
	return output.Symbol{
		Name: s.Name, Kind: s.Kind.String(), Tag: s.Tag, Container: s.Container,
		Signature: s.Signature, Spaced: s.Spaced, Exported: s.Exported,
	}
}

type outlineNode struct {
	Ref  string `json:"ref"`
	Line int    `json:"line"`
	End  int    `json:"end"`
	output.Symbol
	Children []*outlineNode `json:"children,omitempty"`
}

type outlineFile struct {
	Path    string         `json:"path"`
	Tier    string         `json:"tier"`
	Symbols []*outlineNode `json:"symbols"`
}

type outlineDir struct {
	Path  string `json:"path"`
	Files int    `json:"files"`
}

func outlineResults(page []entry) ([]json.RawMessage, error) {
	var results []any
	var file *outlineFile
	var head *fileHead
	var stack []*symbols.Symbol
	var nodes []*outlineNode
	for _, e := range page {
		if e.file == nil {
			head = nil
			results = append(results, outlineDir{Path: e.dir, Files: e.n})
			continue
		}
		if e.file != head {
			head, stack, nodes = e.file, nil, nil
			file = &outlineFile{Path: head.path, Tier: head.tier, Symbols: []*outlineNode{}}
			results = append(results, file)
		}
		if e.sym == nil {
			continue
		}
		for len(stack) > 0 && !encloses(stack[len(stack)-1], e.sym) {
			stack, nodes = stack[:len(stack)-1], nodes[:len(nodes)-1]
		}
		ref, _ := e.ref()
		node := &outlineNode{Ref: ref, Line: e.sym.StartLine, End: e.sym.EndLine, Symbol: symbolOf(e.sym)}
		if len(stack) == 0 {
			file.Symbols = append(file.Symbols, node)
		} else {
			parent := nodes[len(nodes)-1]
			parent.Children = append(parent.Children, node)
		}
		stack, nodes = append(stack, e.sym), append(nodes, node)
	}
	out := make([]json.RawMessage, 0, len(results))
	for _, r := range results {
		raw, err := output.Raw(r)
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}
