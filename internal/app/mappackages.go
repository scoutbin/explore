package app

import (
	"cmp"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/detect"
	"github.com/scoutbin/explore/internal/graph"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
)

const (
	// maxCore is the most packages listed as core.
	maxCore = 8
	// maxCycles is the most import cycles listed.
	maxCycles = 5
	// maxUntested is the most untested packages named.
	maxUntested = 5
	// maxDependencies is the most dependencies named.
	maxDependencies = 8
	// maxLayerExamples is the most packages named for the entry and leaf layers.
	maxLayerExamples = 3
	// partialBelow is the percentage of internal imports that must resolve for the
	// layers and the absence of cycles to be taken as the whole picture.
	partialBelow = 80
)

type (
	mapCore struct {
		Path       string `json:"path"`
		ImportedBy int    `json:"importedBy"`
	}
	mapCycle struct {
		Path []string `json:"path"`
		Size int      `json:"size"`
	}
	mapLayer struct {
		Count    int      `json:"count"`
		Examples []string `json:"examples"`
	}
	// mapUntested counts the packages no test covers, and names the ones
	// imported by most packages.
	mapUntested struct {
		Count int       `json:"count"`
		Top   []mapCore `json:"top"`
	}
	mapDependency struct {
		Name     string `json:"name"`
		Packages int    `json:"packages"`
	}
	// mapDependencies counts the packages from outside the file set that the
	// packages import, and names the ones that most packages import.
	mapDependencies struct {
		Count int             `json:"count"`
		Top   []mapDependency `json:"top"`
	}
	// mapPackages is the import graph between packages: directories with parsed
	// source. Imports counts those that name something inside the file set and
	// Resolved those that were resolved to a package.
	mapPackages struct {
		Count      int         `json:"count"`
		Languages  []string    `json:"languages"`
		Edges      int         `json:"edges"`
		Imports    int         `json:"imports"`
		Resolved   int         `json:"resolved"`
		Partial    bool        `json:"partial"`
		Core       []mapCore   `json:"core"`
		Cycles     []mapCycle  `json:"cycles"`
		MoreCycles int         `json:"moreCycles,omitempty"`
		Entries    mapLayer    `json:"entries"`
		Leaves     mapLayer    `json:"leaves"`
		Untested   mapUntested `json:"untested"`
		// Dependencies is left out when no package imports one.
		Dependencies *mapDependencies `json:"dependencies,omitempty"`
	}
)

// ignoredByBuild reports whether no normal build compiles the file.
func ignoredByBuild(f *fileFacts) bool { return f != nil && f.build == symbols.BuildIgnored }

// packagesOf links the packages of the parsed files, or returns nil when no
// import names anything inside the file set. Test files and files in auxiliary
// directories are left out, as are the modules declared there.
func packagesOf(files []walk.File, facts []*fileFacts, mods []graph.Module) *mapPackages {
	var nodes []graph.Node
	for i, f := range files {
		if graph.PackageLang(f.Lang) && !detect.IsTest(f.Path) && !detect.IsAuxiliary(f.Path) && !ignoredByBuild(facts[i]) {
			nodes = append(nodes, graph.Node{Path: f.Path, Lang: f.Lang, Imports: facts[i].imports,
				Constrained: facts[i].build != symbols.BuildAll || facts[i].platform})
		}
	}
	mods = slices.DeleteFunc(slices.Clone(mods), func(m graph.Module) bool { return detect.IsAuxiliary(path.Join(m.Dir, "x")) })
	g := graph.NewPackages(nodes, mods)
	if g.Internal == 0 {
		return nil
	}
	in := g.FanIn()
	var core, entries, leaves []int
	for i := range g.Dirs {
		switch {
		case in[i] > 0:
			core = append(core, i)
			if len(g.Out[i]) == 0 {
				leaves = append(leaves, i)
			}
		case len(g.Out[i]) > 0:
			entries = append(entries, i)
		}
	}
	order := func(idx []int, weight func(int) int) {
		slices.SortFunc(idx, func(a, b int) int {
			return cmp.Or(cmp.Compare(weight(b), weight(a)), strings.Compare(g.Dirs[a], g.Dirs[b]))
		})
	}
	fanIn, fanOut := func(i int) int { return in[i] }, func(i int) int { return len(g.Out[i]) }
	order(core, fanIn)
	order(leaves, fanIn)
	order(entries, fanOut)
	names := func(idx []int, limit int) []string {
		out := []string{}
		for _, i := range idx[:min(len(idx), limit)] {
			out = append(out, g.Dirs[i])
		}
		return out
	}
	p := &mapPackages{
		Count: len(g.Dirs), Languages: g.Langs, Edges: g.Edges(), Imports: g.Internal, Resolved: g.Resolved,
		Partial: g.Resolved*100 < partialBelow*g.Internal,
		Core:    []mapCore{},
		Cycles:  []mapCycle{},
		Entries: mapLayer{len(entries), names(entries, maxLayerExamples)},
		Leaves:  mapLayer{len(leaves), names(leaves, maxLayerExamples)},
	}
	tested := testedPackages(files)
	var untested []int
	for i, d := range g.Dirs {
		if !tested(d) {
			untested = append(untested, i)
		}
	}
	order(untested, fanIn)
	p.Untested = mapUntested{Count: len(untested), Top: []mapCore{}}
	for _, i := range untested[:min(len(untested), maxUntested)] {
		if in[i] > 0 {
			p.Untested.Top = append(p.Untested.Top, mapCore{g.Dirs[i], in[i]})
		}
	}
	if len(g.Dependencies) > 0 {
		p.Dependencies = &mapDependencies{Count: len(g.Dependencies), Top: []mapDependency{}}
		for _, d := range g.Dependencies[:min(len(g.Dependencies), maxDependencies)] {
			p.Dependencies.Top = append(p.Dependencies.Top, mapDependency{d.Name, d.Packages})
		}
	}
	for _, i := range core[:min(len(core), maxCore)] {
		p.Core = append(p.Core, mapCore{g.Dirs[i], in[i]})
	}
	cycles := g.Cycles()
	p.MoreCycles = max(0, len(cycles)-maxCycles)
	for _, c := range cycles[:min(len(cycles), maxCycles)] {
		cycle := mapCycle{Size: c.Size}
		for _, i := range c.Path {
			cycle.Path = append(cycle.Path, g.Dirs[i])
		}
		p.Cycles = append(p.Cycles, cycle)
	}
	return p
}

// testedPackages returns whether a test covers the package in a directory: a
// test file in it, or a test file below a test directory whose path from that
// directory ends the package path, as test/app/x_test.go covers internal/app.
func testedPackages(files []walk.File) func(dir string) bool {
	type scope struct{ dir, rel string }
	scopes := map[scope]bool{}
	for _, f := range files {
		if f.Lang == "" {
			continue
		}
		if dir, rel, ok := detect.TestScope(f.Path); ok {
			scopes[scope{dir, rel}] = true
		}
	}
	return func(pkg string) bool {
		if scopes[scope{pkg, "."}] {
			return true
		}
		if pkg == "." {
			return false
		}
		segs := strings.Split(pkg, "/")
		for i := range segs {
			for j := i; j < len(segs); j++ {
				if scopes[scope{cmp.Or(path.Join(segs[:i]...), "."), path.Join(segs[j:]...)}] {
					return true
				}
			}
		}
		return false
	}
}

// lines is the text of the section.
func (p *mapPackages) lines() []string {
	count := func(n int, noun string) string { return strconv.Itoa(n) + " " + output.Plural(n, noun) }
	out := []string{count(p.Count, "package") + " (" + strings.Join(p.Languages, ", ") + "), " + count(p.Edges, "edge") +
		", " + strconv.Itoa(p.Resolved*100/p.Imports) + "% of " + count(p.Imports, "internal import") + " resolved"}
	if len(p.Core) > 0 {
		parts := make([]string, len(p.Core))
		for i, c := range p.Core {
			parts[i] = text.Escape(c.Path) + " " + strconv.Itoa(c.ImportedBy)
		}
		out = append(out, "core: "+strings.Join(parts, ", "))
	}
	if d := p.Dependencies; d != nil {
		parts := make([]string, len(d.Top))
		for i, dep := range d.Top {
			parts[i] = text.Escape(dep.Name) + " " + strconv.Itoa(dep.Packages)
		}
		out = append(out, "dependencies: "+strconv.Itoa(d.Count)+"; most used: "+strings.Join(parts, ", "))
	}
	label := func(name string) string {
		if p.Partial {
			return name + " (partial): "
		}
		return name + ": "
	}
	if len(p.Cycles) == 0 {
		out = append(out, label("cycles")+"none")
	}
	for _, c := range p.Cycles {
		line := "cycle: " + text.Escape(strings.Join(c.Path, " -> "))
		if c.Size > len(c.Path)-1 {
			line += " (" + count(c.Size, "package") + " in all)"
		}
		out = append(out, line)
	}
	if p.MoreCycles > 0 {
		out = append(out, "+ "+count(p.MoreCycles, "more cycle"))
	}
	layer := func(l mapLayer, name string) string {
		s := strconv.Itoa(l.Count) + " " + name
		if len(l.Examples) > 0 {
			s += " (" + text.Escape(strings.Join(l.Examples, ", ")) + ")"
		}
		return s
	}
	untested := "untested: none"
	if p.Untested.Count > 0 {
		untested = "untested: " + strconv.Itoa(p.Untested.Count) + " of " + count(p.Count, "package")
		if len(p.Untested.Top) > 0 {
			parts := make([]string, len(p.Untested.Top))
			for i, c := range p.Untested.Top {
				parts[i] = text.Escape(c.Path) + " " + strconv.Itoa(c.ImportedBy)
			}
			untested += "; most imported: " + strings.Join(parts, ", ")
		}
	}
	out = append(out, untested)
	return append(out, label("layers")+layer(p.Entries, "entry")+", "+layer(p.Leaves, "leaf"))
}
