package app

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/text"
)

// mapResult is the one result of a map document. A section the budget cut is
// left out.
type mapResult struct {
	Languages []mapLanguage `json:"languages"`
	// MoreLanguages counts the text-tier extensions left out of Languages.
	MoreLanguages int      `json:"moreLanguages,omitempty"`
	Manifests     []string `json:"manifests,omitempty"`
	// OtherManifests counts the manifests in testdata, vendor, fixture and
	// generator directories, which Manifests does not list.
	OtherManifests int          `json:"otherManifests,omitempty"`
	Packages       *mapPackages `json:"packages,omitempty"`
	EntryPoints    []mapEntry   `json:"entryPoints,omitempty"`
	// OtherEntryPoints counts the entry points in auxiliary directories, which
	// EntryPoints does not list.
	OtherEntryPoints int            `json:"otherEntryPoints,omitempty"`
	Build            []string       `json:"build,omitempty"`
	Tests            []mapTest      `json:"tests,omitempty"`
	Duplicates       *mapDuplicates `json:"duplicates,omitempty"`
	Tree             []mapDir       `json:"tree,omitempty"`
	TopFiles         []mapTop       `json:"topFiles,omitempty"`
}

// leadSections is the number of sections before the top files, in the order
// they are dropped from the end.
const leadSections = 7

// maxTextLanguages is the most text-tier extensions the summary names. A large
// repository has dozens, and the summary is never dropped.
const maxTextLanguages = 8

// maxEntryPoints is the most entry points a cut shows before the last cut,
// which shows all. A repository of generators and tools has hundreds, and they
// would crowd out the sections after them.
const maxEntryPoints = 20

// shownLanguages is the languages the summary names and the count of text-tier
// extensions it leaves out. The text tier comes last and by size.
func (m *mapModel) shownLanguages() ([]mapLanguage, int) {
	var out []mapLanguage
	texts := 0
	for _, l := range m.languages {
		if l.Tier == output.TierText {
			if texts++; texts > maxTextLanguages {
				continue
			}
		}
		out = append(out, l)
	}
	return out, max(0, texts-maxTextLanguages)
}

// mapCut says how much of the map is shown: the first keep lead sections, the
// first entries entry points, the tree down to depth levels and the first top
// top files. Top files are shown only with all the lead sections.
type mapCut struct{ keep, depth, top, entries int }

func (m *mapModel) view(c mapCut) mapResult {
	v := mapResult{}
	v.Languages, v.MoreLanguages = m.shownLanguages()
	if c.keep > 0 {
		v.Manifests, v.OtherManifests = m.manifests, m.otherManifests
	}
	if c.keep > 1 {
		v.Packages = m.packages
	}
	if c.keep > 2 {
		v.EntryPoints, v.OtherEntryPoints = m.entries[:c.entries], m.otherEntries
	}
	if c.keep > 3 {
		v.Build = m.build
	}
	if c.keep > 4 {
		v.Tests = m.tests
	}
	if c.keep > 5 {
		v.Duplicates = m.duplicates
	}
	if c.keep > 6 {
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
	n := 0
	if v.Packages != nil {
		n = 1
	}
	if v.Duplicates != nil {
		n++
	}
	return n + len(v.Manifests) + len(v.EntryPoints) + len(v.Build) + len(v.Tests) + len(v.Tree) + len(v.TopFiles)
}

// cuts lists the cuts of the map from the leanest to the full map, so that
// each shows more than the one before. Trimming goes from the end: top files
// first, then tree levels down to one, then whole sections. Entry points past
// the first maxEntryPoints come last.
func (m *mapModel) cuts() []mapCut {
	deepest := 1
	for _, d := range m.tree {
		deepest = max(deepest, d.level)
	}
	entries := min(len(m.entries), maxEntryPoints)
	var all []mapCut
	for keep := range leadSections {
		all = append(all, mapCut{keep: keep, depth: 1, entries: entries})
	}
	for depth := 1; depth <= deepest; depth++ {
		all = append(all, mapCut{keep: leadSections, depth: depth, entries: entries})
	}
	for top := 1; top <= len(m.top); top++ {
		all = append(all, mapCut{keep: leadSections, depth: deepest, top: top, entries: entries})
	}
	all = append(all, mapCut{keep: leadSections, depth: deepest, top: len(m.top), entries: len(m.entries)})
	cuts := all[:1]
	shown := m.view(all[0]).items()
	for _, c := range all[1:] {
		if n := m.view(c).items(); n > shown {
			cuts, shown = append(cuts, c), n
		}
	}
	return cuts
}

func (m *mapModel) summary(languages []mapLanguage, more int) string {
	var b strings.Builder
	b.WriteString(text.Escape(m.name) + ": " + strconv.Itoa(m.files) + " " + output.Plural(m.files, "file"))
	for _, tier := range []string{output.TierParsed, output.TierText} {
		var parts []string
		for _, l := range languages {
			if l.Tier == tier {
				parts = append(parts, text.Escape(l.Name)+" "+strconv.Itoa(l.Files))
			}
		}
		if tier == output.TierText && more > 0 {
			parts = append(parts, "+ "+strconv.Itoa(more)+" more extensions")
		}
		if len(parts) > 0 {
			b.WriteString("; " + tier + ": " + strings.Join(parts, ", "))
		}
	}
	return b.String() + "\n"
}

// text renders the cut v of the map.
func (m *mapModel) text(v mapResult) string {
	var b strings.Builder
	b.WriteString(m.summary(v.Languages, v.MoreLanguages))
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
	manifests := escaped(v.Manifests)
	if v.OtherManifests > 0 {
		manifests = append(manifests, "+ "+strconv.Itoa(v.OtherManifests)+" in testdata or generator dirs")
	}
	section("manifests", manifests, 0, "")
	if v.Packages != nil {
		section("packages", v.Packages.lines(), 0, "")
	}
	entries := make([]string, len(v.EntryPoints))
	for i, e := range v.EntryPoints {
		entries[i] = text.Escape(e.Ref) + " " + text.Escape(e.Reason)
	}
	if v.OtherEntryPoints > 0 {
		entries = append(entries, "+ "+strconv.Itoa(v.OtherEntryPoints)+" in testdata or generator dirs")
	}
	section("entry points", entries, len(m.entries)-len(v.EntryPoints), "entry points")
	section("build", escaped(v.Build), 0, "")
	tests := make([]string, len(v.Tests))
	for i, t := range v.Tests {
		tests[i] = text.Escape(t.Pattern) + " " + strconv.Itoa(t.Files) + " " + output.Plural(t.Files, "file")
	}
	section("tests", tests, 0, "")
	if v.Duplicates != nil {
		section("duplicates", v.Duplicates.lines(), 0, "")
	}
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
	return b.String()
}

// mapFooter is the text that follows the map on stderr: the omitted line when
// the cut leaves items out, and the coverage.
func mapFooter(omitted int, next string, cov output.Coverage) string {
	if omitted > 0 {
		return output.OmittedLine(omitted, next) + output.CoverageLine(cov)
	}
	return output.CoverageLine(cov)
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
	var packages []string
	if m.packages != nil && v.Packages == nil {
		packages = []string{"packages"}
	}
	var duplicates []string
	if m.duplicates != nil && v.Duplicates == nil {
		duplicates = []string{"duplicates"}
	}
	return slices.Concat(
		notShown(m.manifests, v.Manifests, id),
		packages,
		notShown(m.entries, v.EntryPoints, func(e mapEntry) string { return e.Ref }),
		notShown(m.build, v.Build, id),
		notShown(m.tests, v.Tests, func(t mapTest) string { return t.Pattern }),
		duplicates,
		notShown(m.tree, v.Tree, func(d mapDir) string { return d.Path }),
		notShown(m.top, v.TopFiles, func(t mapTop) string { return t.Path }),
	)
}

// render returns the fullest cut of the map that fits the budget. A budget
// that cannot hold the summary is a usage error, so that the budget is never
// exceeded.
func (r mapRequest) render(m *mapModel, cov output.Coverage) (out []byte, footer string, err error) {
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
				return nil, "", err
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
		return len(m.text(views[k]))
	}
	k, next := last, ""
	if !r.opts.all {
		next = r.next(last, size)
		// The omitted line of a JSON cut can make it larger than a fuller cut
		// that needs none, so the search goes from the full map down instead of
		// stopping at the first cut that does not fit.
		cutFor := func(budget int) int {
			k := last
			for k >= 0 && output.Tokens(size(budget, k, next, nil)) > budget {
				k--
			}
			return k
		}
		if k = cutFor(r.opts.budget); k < 0 {
			return nil, "", tooSmall("for this output", r.opts.budget, func(budget int) bool { return cutFor(budget) >= 0 })
		}
	}
	if r.opts.json {
		var refs []string
		if k < last {
			refs = fitRefs(m.omittedRefs(views[k]), r.opts.budget, func(refs []string) int { return size(r.opts.budget, k, next, refs) })
		}
		d := doc(r.opts.budget, k, next, refs)
		d.Results = []json.RawMessage{raws[k]}
		out, err = d.Marshal()
		return out, "", err
	}
	return []byte(m.text(views[k])), mapFooter(total-views[k].items(), next, cov), nil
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
