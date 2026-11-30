package app

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/spine/cli"
)

// mapResult is the one result of a map document. A section the budget cut is
// left out.
type mapResult struct {
	Languages   []mapLanguage `json:"languages"`
	Manifests   []string      `json:"manifests,omitempty"`
	EntryPoints []mapEntry    `json:"entryPoints,omitempty"`
	Build       []string      `json:"build,omitempty"`
	Tests       []mapTest     `json:"tests,omitempty"`
	Tree        []mapDir      `json:"tree,omitempty"`
	TopFiles    []mapTop      `json:"topFiles,omitempty"`
}

// leadSections is the number of sections before the top files, in the order
// they are dropped from the end.
const leadSections = 5

// mapCut says how much of the map is shown: the first keep lead sections, the
// tree down to depth levels and the first top top files. Top files are shown
// only with all the lead sections.
type mapCut struct{ keep, depth, top int }

func (m *mapModel) view(c mapCut) mapResult {
	v := mapResult{Languages: m.languages}
	if c.keep > 0 {
		v.Manifests = m.manifests
	}
	if c.keep > 1 {
		v.EntryPoints = m.entries
	}
	if c.keep > 2 {
		v.Build = m.build
	}
	if c.keep > 3 {
		v.Tests = m.tests
	}
	if c.keep > 4 {
		for _, d := range m.tree {
			if d.level <= c.depth {
				v.Tree = append(v.Tree, d)
			}
		}
		v.TopFiles = m.top[:c.top]
	}
	return v
}

func (v mapResult) items() int {
	return len(v.Manifests) + len(v.EntryPoints) + len(v.Build) + len(v.Tests) + len(v.Tree) + len(v.TopFiles)
}

// cuts lists the cuts of the map from the leanest to the full map, so that
// each shows more than the one before. Trimming goes from the end: top files
// first, then tree levels down to one, then whole sections.
func (m *mapModel) cuts() []mapCut {
	deepest := 1
	for _, d := range m.tree {
		deepest = max(deepest, d.level)
	}
	var all []mapCut
	for keep := range leadSections {
		all = append(all, mapCut{keep: keep, depth: 1})
	}
	for depth := 1; depth <= deepest; depth++ {
		all = append(all, mapCut{keep: leadSections, depth: depth})
	}
	for top := 1; top <= len(m.top); top++ {
		all = append(all, mapCut{keep: leadSections, depth: deepest, top: top})
	}
	cuts := all[:1]
	shown := m.view(all[0]).items()
	for _, c := range all[1:] {
		if n := m.view(c).items(); n > shown {
			cuts, shown = append(cuts, c), n
		}
	}
	return cuts
}

func (m *mapModel) summary() string {
	var b strings.Builder
	b.WriteString(text.Escape(m.name) + ": " + strconv.Itoa(m.files) + " " + output.Plural(m.files, "file"))
	for _, tier := range []string{output.TierParsed, output.TierText} {
		var parts []string
		for _, l := range m.languages {
			if l.Tier == tier {
				parts = append(parts, text.Escape(l.Name)+" "+strconv.Itoa(l.Files))
			}
		}
		if len(parts) > 0 {
			b.WriteString("; " + tier + ": " + strings.Join(parts, ", "))
		}
	}
	return b.String() + "\n"
}

// text renders the cut v of the map. omitted counts the items it leaves out
// and next is the command that shows them.
func (m *mapModel) text(v mapResult, omitted int, next string, cov output.Coverage) string {
	var b strings.Builder
	b.WriteString(m.summary())
	section := func(name string, lines []string, more int, noun string) {
		if len(lines) == 0 {
			return
		}
		b.WriteString(name + ":\n")
		for _, l := range lines {
			b.WriteString("  " + l + "\n")
		}
		if more > 0 {
			b.WriteString("-- " + strconv.Itoa(more) + " more " + noun + "\n")
		}
	}
	section("manifests", escaped(v.Manifests), 0, "")
	entries := make([]string, len(v.EntryPoints))
	for i, e := range v.EntryPoints {
		entries[i] = text.Escape(e.Ref) + " " + text.Escape(e.Reason)
	}
	section("entry points", entries, 0, "")
	section("build", escaped(v.Build), 0, "")
	tests := make([]string, len(v.Tests))
	for i, t := range v.Tests {
		tests[i] = text.Escape(t.Pattern) + " " + strconv.Itoa(t.Files) + " " + output.Plural(t.Files, "file")
	}
	section("tests", tests, 0, "")
	tree := make([]string, len(v.Tree))
	for i, d := range v.Tree {
		tree[i] = text.Escape(d.Path) + "/ " + strconv.Itoa(d.Files) + " " + output.Plural(d.Files, "file") + symbolList(": ", d.Symbols)
	}
	section("tree", tree, len(m.tree)-len(v.Tree), "directories")
	top := make([]string, len(v.TopFiles))
	for i, t := range v.TopFiles {
		marker := ""
		if t.partial {
			marker = output.Marker(output.TierPartial)
		}
		top[i] = text.Escape(t.Path) + marker + symbolList(" ", t.Symbols)
	}
	section("top files", top, len(m.top)-len(v.TopFiles), "files")
	if omitted > 0 {
		b.WriteString(output.OmittedLine(omitted, next))
	}
	b.WriteString(output.CoverageLine(cov))
	return b.String()
}

func escaped(s []string) []string {
	out := make([]string, len(s))
	for i, v := range s {
		out[i] = text.Escape(v)
	}
	return out
}

// symbolList is the names after a separator, or nothing when there are none.
func symbolList(sep string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	return sep + text.Escape(strings.Join(names, ", "))
}

// notShown returns the refs of the items of all that shown leaves out.
func notShown[T any](all, shown []T, ref func(T) string) []string {
	have := make(map[string]bool, len(shown))
	for _, s := range shown {
		have[ref(s)] = true
	}
	var out []string
	for _, a := range all {
		if r := ref(a); !have[r] {
			out = append(out, r)
		}
	}
	return out
}

// omittedRefs lists what the cut v leaves out of the full map, in section
// order.
func (m *mapModel) omittedRefs(v mapResult) []string {
	id := func(s string) string { return s }
	return slices.Concat(
		notShown(m.manifests, v.Manifests, id),
		notShown(m.entries, v.EntryPoints, func(e mapEntry) string { return e.Ref }),
		notShown(m.build, v.Build, id),
		notShown(m.tests, v.Tests, func(t mapTest) string { return t.Pattern }),
		notShown(m.tree, v.Tree, func(d mapDir) string { return d.Path }),
		notShown(m.top, v.TopFiles, func(t mapTop) string { return t.Path }),
	)
}

// emitMap prints the fullest cut of the map that fits the budget. A budget
// that cannot hold the summary is a usage error, so that the budget is never
// exceeded. A map of no files exits 1.
func (a *app) emitMap(r mapRequest, m *mapModel, cov output.Coverage) error {
	cuts := m.cuts()
	last := len(cuts) - 1
	views := make([]mapResult, len(cuts))
	for i, c := range cuts {
		views[i] = m.view(c)
	}
	total := views[last].items()
	raws := make([]json.RawMessage, len(cuts))
	if r.opts.json {
		for i, v := range views {
			raw, err := output.Raw(v)
			if err != nil {
				return err
			}
			raws[i] = raw
		}
	}
	doc := func(limit, k int, next string, refs []string) output.Doc {
		d := output.Doc{Command: "map", Input: output.Input{Scope: r.paths, Flags: r.inputFlags()}, Coverage: cov, Limit: limit}
		if k < last {
			d.Omitted = &output.Omitted{Count: total - views[k].items(), Refs: refs, Next: next}
		}
		return d
	}
	size := func(limit, k int, next string, refs []string) int {
		if r.opts.json {
			n, _ := doc(limit, k, next, refs).Overhead()
			return n + len(raws[k])
		}
		return len(m.text(views[k], total-views[k].items(), next, cov))
	}
	next := r.next(last, size)
	// The footer of a cut can make it larger than a fuller cut that needs none,
	// so the search goes from the full map down instead of stopping at the
	// first cut that does not fit.
	cutFor := func(budget int) int {
		k := last
		for k >= 0 && output.Tokens(size(budget, k, next, nil)) > budget {
			k--
		}
		return k
	}
	k := cutFor(r.opts.budget)
	if k < 0 {
		return tooSmall("for this output", r.opts.budget, func(budget int) bool { return cutFor(budget) >= 0 })
	}
	var out []byte
	if r.opts.json {
		var refs []string
		if k < last {
			refs = fitRefs(m.omittedRefs(views[k]), r.opts.budget, func(refs []string) int { return size(r.opts.budget, k, next, refs) })
		}
		d := doc(r.opts.budget, k, next, refs)
		d.Results = []json.RawMessage{raws[k]}
		var err error
		if out, err = d.Marshal(); err != nil {
			return err
		}
	} else {
		out = []byte(m.text(views[k], total-views[k].items(), next, cov))
	}
	if _, err := a.env.Stdout.Write(out); err != nil {
		return err
	}
	if m.files == 0 {
		return &cli.ExitError{Code: 1}
	}
	return nil
}

// next is the command that prints the full map, which is the budget the full
// map needs. In JSON the budget is part of the document, so its size is found
// by repeating until the budget and the size agree.
func (r mapRequest) next(last int, size func(limit, k int, next string, refs []string) int) string {
	need := output.MinBudget
	for range 8 {
		n := max(output.Tokens(size(need, last, "", nil)), output.MinBudget)
		if n == need {
			break
		}
		need = n
	}
	o := r.opts
	o.budget = need
	return resume{command: "map", positional: r.paths, flags: r.carry(), opts: o}.with()
}
