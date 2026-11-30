package app

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/spine/cli"
)

// piece is one result of a page, in the two forms a call can print.
type piece struct {
	ref  string
	text string
	json json.RawMessage
}

// page is the ranked results of a find or refs call from --offset on, and
// what it takes to print as many of them as the budget allows.
type page struct {
	command string
	input   output.Input
	opts    options
	cov     output.Coverage
	offset  int
	// pieces are the results that may be printed, in order. later are the refs
	// of the results after them, which only a later --offset reaches.
	pieces []piece
	later  []string
	resume resume
}

// resume builds the command that continues a call at an offset.
type resume struct {
	command    string
	positional []string
	flags      []string
	opts       options
}

func (r resume) at(offset int) string { return r.with("--offset", strconv.Itoa(offset)) }

// with is the command with extra flags added to the ones it carries.
func (r resume) with(extra ...string) string {
	flags := append(slices.Clone(r.flags), extra...)
	flags = append(flags, r.opts.carry(r.opts.budget)...)
	args := []string{r.command}
	if slices.ContainsFunc(r.positional, func(s string) bool { return strings.HasPrefix(s, "-") }) {
		args = append(append(args, flags...), "--")
		return output.Command(append(args, r.positional...)...)
	}
	return output.Command(append(append(args, r.positional...), flags...)...)
}

// emit prints the first results that fit the budget and exits 1 when there are
// none. A call whose output cannot hold even its first result is a usage
// error, so that the budget is never exceeded.
func (a *app) emit(p *page) error {
	total := len(p.pieces) + len(p.later)
	k, ok, body := p.fit(total)
	if !ok {
		return tooSmall("for this output", p.opts.budget, func(budget int) bool {
			q := *p
			q.opts.budget, q.resume.opts.budget = budget, budget
			_, ok, _ := q.fit(total)
			return ok
		})
	}
	coverage := output.CoverageLine(p.cov)
	var out []byte
	if p.opts.json {
		var err error
		if out, err = p.document(k, total, body(k)); err != nil {
			return err
		}
	} else {
		var b strings.Builder
		for _, pc := range p.pieces[:k] {
			b.WriteString(pc.text)
		}
		if k < total {
			b.WriteString(output.OmittedLine(total-k, p.resume.at(p.offset+k)))
		}
		b.WriteString(coverage)
		out = []byte(b.String())
	}
	if _, err := a.env.Stdout.Write(out); err != nil {
		return err
	}
	if k == 0 {
		return &cli.ExitError{Code: 1}
	}
	return nil
}

// fit is how many results the budget holds. ok is false when it cannot hold
// even the first, and body is the size in bytes of the results printed.
func (p *page) fit(total int) (k int, ok bool, body func(k int) int) {
	sizes := make([]int, len(p.pieces)+1)
	for i, pc := range p.pieces {
		sizes[i+1] = sizes[i] + len(pc.text)
		if p.opts.json {
			sizes[i+1] = sizes[i] + len(pc.json) + 1
		}
	}
	body = func(k int) int {
		if p.opts.json && k > 0 {
			return sizes[k] - 1
		}
		return sizes[k]
	}
	coverage := output.CoverageLine(p.cov)
	cost := func(k int) int {
		if p.opts.json {
			return p.overhead(k, total, nil) + body(k)
		}
		n := body(k) + len(coverage)
		if k < total {
			n += len(output.OmittedLine(total-k, p.resume.at(p.offset+k)))
		}
		return n
	}
	k, ok = output.Fit(len(p.pieces), p.opts.budget, cost)
	return k, ok && (len(p.pieces) == 0 || k > 0), body
}

func (p *page) doc(k, total int, results []json.RawMessage, refs []string) output.Doc {
	doc := output.Doc{Command: p.command, Input: p.input, Results: results, Coverage: p.cov, Limit: p.opts.budget}
	if k < total {
		doc.Omitted = &output.Omitted{Count: total - k, Refs: refs, Next: p.resume.at(p.offset + k)}
	}
	return doc
}

// overhead is the size of the JSON document around k results.
func (p *page) overhead(k, total int, refs []string) int {
	n, _ := p.doc(k, total, nil, refs).Overhead()
	return n
}

// document is the JSON document of the first k results, whose results take
// bodySize bytes. Its omitted refs are as many as still fit the budget.
func (p *page) document(k, total, bodySize int) ([]byte, error) {
	results := make([]json.RawMessage, k)
	for i := range results {
		results[i] = p.pieces[i].json
	}
	var refs []string
	if k < total {
		rest := make([]string, 0, total-k)
		for _, pc := range p.pieces[k:] {
			rest = append(rest, pc.ref)
		}
		rest = append(rest, p.later...)
		refs = fitRefs(rest, p.opts.budget, func(refs []string) int { return p.overhead(k, total, refs) + bodySize })
	}
	return p.doc(k, total, results, refs).Marshal()
}

// fitRefs returns as many of refs from the start as keep a document within
// the budget, where size is the bytes of the document that lists them.
func fitRefs(refs []string, budget int, size func(refs []string) int) []string {
	var fit []string
	for n := range refs {
		if output.Tokens(size(refs[:n+1])) > budget {
			break
		}
		fit = refs[:n+1]
	}
	return fit
}
