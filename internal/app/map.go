package app

import (
	"cmp"
	"context"
	"encoding/json"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/detect"
	"github.com/scoutbin/explore/internal/graph"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/rank"
	"github.com/scoutbin/explore/internal/scan"
	"github.com/scoutbin/explore/internal/walk"
	"github.com/scoutbin/spine/cli"
	"github.com/scoutbin/syntax/engine"
	"github.com/scoutbin/syntax/symbols"
)

const (
	// maxTopFiles is the most files the full map lists as top files.
	maxTopFiles = 20
	// topSymbols is the most symbol names shown for a file or a directory.
	topSymbols = 3
)

// mapRequest is what a map call asks.
type mapRequest struct {
	paths   []string
	filters filters
	depth   int
	opts    options
}

func (a *app) mapCommand(c *cli.Context) error {
	opts, err := commonOptions(c, defaultMapBudget)
	if err != nil {
		return err
	}
	depth, err := intFlag(c, "depth", 1)
	if err != nil {
		return err
	}
	fl, err := filtersOf(c)
	if err != nil {
		return err
	}
	req := mapRequest{paths: c.Args(), filters: fl, depth: depth, opts: opts}
	s, err := a.open(opts)
	if err != nil {
		return err
	}
	defer s.Close()
	set, err := s.searchSet(req.paths, fl)
	if err != nil {
		return err
	}
	key, memo := s.cache.MemoKey(req.memoInput(set.cov), set.files)
	if stored, ok := s.cache.GetMemo(key); memo && ok {
		if body, footer, ok := unpackMemo(stored); ok {
			return a.writeText(body, footer)
		}
	}
	ctx := context.Background()
	eng := engine.New(ctx, s.compiled)
	defer eng.Close(ctx)
	m, err := req.survey(ctx, s, eng, &set)
	if err != nil {
		return err
	}
	out, footer, err := req.render(m, set.cov)
	if err != nil {
		return err
	}
	if err := a.writeText(string(out), footer); err != nil {
		return err
	}
	if m.files == 0 {
		return &cli.ExitError{Code: 1}
	}
	if memo && set.cov.Skipped.Parse == 0 {
		s.cache.PutMemo(key, packMemo(string(out), footer))
	}
	return nil
}

// packMemo stores a rendered call as the length of the footer, a newline, the
// footer and the body.
func packMemo(body, footer string) []byte {
	return []byte(strconv.Itoa(len(footer)) + "\n" + footer + body)
}

func unpackMemo(stored []byte) (body, footer string, ok bool) {
	head, rest, found := strings.Cut(string(stored), "\n")
	n, err := strconv.Atoi(head)
	if !found || err != nil || n < 0 || n > len(rest) {
		return "", "", false
	}
	return rest[n:], rest[:n], true
}

// memoInput is everything about the call, apart from the files, that the
// output depends on. The coverage of the walk is part of it, because it is
// printed and some of it counts files that are not in the file set.
func (r mapRequest) memoInput(cov output.Coverage) []byte {
	in, _ := json.Marshal(struct {
		Input    output.Input
		JSON     bool
		Coverage output.Coverage
	}{output.Input{Scope: r.paths, Flags: r.inputFlags()}, r.opts.json, cov})
	return in
}

// fileFacts is what map keeps of a parsed file.
type fileFacts struct {
	imports []string
	// top are the best top-level symbols, at most topSymbols with distinct names.
	top     []symbols.Symbol
	defines map[string]bool
	partial bool
	// bodies are the functions large enough to be compared for duplicates.
	bodies []duplicateBody
	// build is the build constraint of a Go file, and platform is set when the
	// file name limits it to a system or an architecture.
	build    symbols.Build
	platform bool
}

// entryNames are the symbol names the entry point rules ask a file to define.
var entryNames = func() map[string]bool {
	names := map[string]bool{}
	for _, r := range detect.Rules {
		if r.Symbol != "" {
			names[r.Symbol] = true
		}
	}
	return names
}()

func factsOf(f walk.File, res *symbols.File) *fileFacts {
	facts := &fileFacts{partial: res.Partial, defines: map[string]bool{}, build: res.Build, platform: f.Lang == "go" && detect.IsPlatformFile(f.Path)}
	for _, imp := range res.Imports {
		facts.imports = append(facts.imports, imp.Path)
	}
	var sites []rank.Site
	for i := range res.Symbols {
		sym := &res.Symbols[i]
		if sym.Kind.Callable() && sym.Shape.Size >= minDuplicateSize {
			facts.bodies = append(facts.bodies, duplicateBody{qualified(*sym), sym.StartLine, sym.Shape.Whole, sym.Shape.Size})
		}
		if entryNames[sym.Name] {
			facts.defines[sym.Name] = true
		}
		if sym.Container == "" {
			sites = append(sites, rank.Site{Path: f.Path, Symbol: sym})
		}
	}
	slices.SortFunc(sites, rank.Best)
	for _, site := range sites {
		if len(facts.top) == topSymbols {
			break
		}
		if !slices.ContainsFunc(facts.top, func(s symbols.Symbol) bool { return s.Name == site.Symbol.Name }) {
			facts.top = append(facts.top, *site.Symbol)
		}
	}
	return facts
}

func (f *fileFacts) names() []string {
	names := make([]string, len(f.top))
	for i, s := range f.top {
		names[i] = s.Name
	}
	return names
}

// The pieces of the map, in the order the JSON result and the text list them.
type (
	mapLanguage struct {
		Name  string `json:"name"`
		Tier  string `json:"tier"`
		Files int    `json:"files"`
	}
	mapEntry struct {
		Ref    string `json:"ref"`
		Reason string `json:"reason"`
	}
	mapTest struct {
		Pattern string `json:"pattern"`
		Files   int    `json:"files"`
	}
	mapDir struct {
		Path    string   `json:"path"`
		Files   int      `json:"files"`
		Symbols []string `json:"symbols"`
		level   int
	}
	mapTop struct {
		Path    string   `json:"path"`
		Symbols []string `json:"symbols"`
		partial bool
	}
)

// mapModel is everything map knows about the file set, before the budget cuts
// it down.
type mapModel struct {
	name      string
	files     int
	languages []mapLanguage
	manifests []string
	// otherManifests counts the manifests in auxiliary directories, which are
	// not listed.
	otherManifests int
	packages       *mapPackages
	entries        []mapEntry
	// otherEntries counts the entry points in auxiliary directories, which are
	// not listed.
	otherEntries int
	build        []string
	tests        []mapTest
	duplicates   *mapDuplicates
	tree         []mapDir
	top          []mapTop
}

// survey reads the file set: it parses every file with a grammar, resolves
// their imports into a graph, ranks it and runs the detectors.
func (r mapRequest) survey(ctx context.Context, s *session, eng *engine.Engine, set *searchSet) (*mapModel, error) {
	var parsed []walk.File
	for _, f := range set.files {
		if f.Lang != "" {
			parsed = append(parsed, f)
		}
	}
	found, dropped, failed, err := parseEach(ctx, s, eng, parsed, factsOf)
	if err != nil {
		return nil, err
	}
	set.skip(dropped, failed, false)
	facts := make(map[string]*fileFacts, len(parsed))
	var live []walk.File
	var liveFacts []*fileFacts
	for i, f := range parsed {
		if found[i] != nil {
			facts[f.Path] = found[i]
			live = append(live, f)
			liveFacts = append(liveFacts, found[i])
		}
	}
	m := &mapModel{name: filepath.Base(s.root.Dir), files: len(set.files), languages: languagesOf(set.files)}
	paths := make([]string, len(set.files))
	for i, f := range set.files {
		paths[i] = f.Path
	}
	var allManifests []string
	for _, p := range paths {
		switch {
		case detect.IsManifest(p):
			allManifests = append(allManifests, p)
			if detect.IsAuxiliary(p) {
				m.otherManifests++
			} else {
				m.manifests = append(m.manifests, p)
			}
		case detect.IsBuild(p):
			m.build = append(m.build, p)
		}
	}
	slices.SortStableFunc(m.manifests, func(a, b string) int { return cmp.Compare(strings.Count(a, "/"), strings.Count(b, "/")) })
	for _, g := range detect.Tests(paths) {
		m.tests = append(m.tests, mapTest{g.Pattern, g.Files})
	}
	manifests, err := readManifests(s, allManifests)
	if err != nil {
		return nil, err
	}
	if m.entries, m.otherEntries, err = r.entryPoints(ctx, s, set.files, facts, manifests); err != nil {
		return nil, err
	}
	m.tree = r.tree(set.files, facts)
	mods := moduleList(manifests)
	m.packages = packagesOf(live, liveFacts, mods)
	m.duplicates = duplicatesOf(live, liveFacts)
	m.top = rankFiles(live, liveFacts, mods)
	return m, nil
}

// languagesOf counts files by language for files with a grammar and by
// extension for the rest. Languages come parsed first, then by size.
func languagesOf(files []walk.File) []mapLanguage {
	counts := map[mapLanguage]int{}
	for _, f := range files {
		l := mapLanguage{Name: f.Lang, Tier: output.TierParsed}
		if f.Lang == "" {
			l.Name, l.Tier = cmp.Or(path.Ext(f.Path), "(none)"), output.TierText
		}
		counts[l]++
	}
	out := make([]mapLanguage, 0, len(counts))
	for l, n := range counts {
		l.Files = n
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b mapLanguage) int {
		return cmp.Or(strings.Compare(a.Tier, b.Tier), cmp.Compare(b.Files, a.Files), strings.Compare(a.Name, b.Name))
	})
	return out
}

// readManifests reads and decodes the manifests at paths.
func readManifests(s *session, paths []string) ([]detect.Manifest, error) {
	var out []detect.Manifest
	for _, p := range paths {
		data, reason, err := s.loadWalked(p, false)
		if err != nil {
			return nil, err
		}
		if reason == "" {
			out = append(out, detect.Read(p, data))
		}
	}
	return out, nil
}

func moduleList(manifests []detect.Manifest) []graph.Module {
	var mods []graph.Module
	for _, m := range manifests {
		if m.Module != nil {
			mods = append(mods, *m.Module)
		}
	}
	return mods
}

// entryPoints collects the entry points of the file set from the signals in
// paths, in the text of files and in manifests. A file is listed once, under
// the first signal that names it.
func (r mapRequest) entryPoints(ctx context.Context, s *session, files []walk.File, facts map[string]*fileFacts, manifests []detect.Manifest) ([]mapEntry, int, error) {
	type found struct {
		path   string
		line   int
		reason string
	}
	var all []found
	for _, rule := range detect.Rules {
		var candidates []walk.File
		for _, f := range files {
			if rule.Applies(f.Path, f.Lang) && !ignoredByBuild(facts[f.Path]) && (rule.Symbol == "" || facts[f.Path] != nil && facts[f.Path].defines[rule.Symbol]) {
				candidates = append(candidates, f)
			}
		}
		var needles []string
		if rule.Needle != "" {
			needles = []string{rule.Needle}
		}
		hits, _, err := scan.Inspect(ctx, s.fsys, candidates, scan.Matcher{Needles: needles},
			func(_ walk.File, data []byte) int { return rule.Line(data) })
		if err != nil {
			return nil, 0, err
		}
		for _, h := range hits {
			if h.Value > 0 {
				all = append(all, found{h.File.Path, h.Value, rule.Reason})
			}
		}
	}
	known := make(map[string]bool, len(files))
	for _, f := range files {
		known[f.Path] = true
		if reason := detect.PathEntry(f.Path); reason != "" {
			all = append(all, found{f.Path, 0, reason})
		}
	}
	for _, m := range manifests {
		for _, t := range m.Targets {
			if i := slices.IndexFunc(t.Candidates, func(p string) bool { return known[p] }); i >= 0 {
				all = append(all, found{t.Candidates[i], 0, t.Reason})
			}
		}
	}
	var cmdDirs []string
	cmdFile := map[string]string{}
	for _, f := range files {
		dir := detect.CmdDir(f.Path)
		if dir == "" || detect.IsTest(f.Path) || slices.ContainsFunc(all, func(e found) bool { return strings.HasPrefix(e.path, dir+"/") }) {
			continue
		}
		cur, ok := cmdFile[dir]
		if !ok {
			cmdDirs = append(cmdDirs, dir)
		}
		if !ok || !isMainFile(cur) && isMainFile(f.Path) {
			cmdFile[dir] = f.Path
		}
	}
	for _, dir := range cmdDirs {
		all = append(all, found{cmdFile[dir], 0, "cmd/<name>"})
	}
	var out []mapEntry
	other := 0
	seen := map[string]bool{}
	for _, e := range all {
		if seen[e.path] {
			continue
		}
		seen[e.path] = true
		if detect.IsAuxiliary(e.path) {
			other++
		} else {
			out = append(out, mapEntry{lineRefOf(e.path, e.line), e.reason})
		}
	}
	return out, other, nil
}

// isMainFile reports whether p is named main, whatever its extension.
func isMainFile(p string) bool {
	base := path.Base(p)
	return strings.TrimSuffix(base, path.Ext(base)) == "main"
}

// lineRefOf is the ref of a line, or of the file when there is no line.
func lineRefOf(p string, line int) string {
	if line == 0 {
		return p
	}
	return lineRef(p, line, line)
}

// tree lists the directories down to the depth of the call, each with the
// files below it and its best symbols. Directories come in tree order.
func (r mapRequest) tree(files []walk.File, facts map[string]*fileFacts) []mapDir {
	type dir struct {
		files int
		sites []rank.Site
	}
	dirs := map[string]*dir{}
	for _, f := range files {
		segs := strings.Split(f.Path, "/")
		for level := 1; level <= min(r.depth, len(segs)-1); level++ {
			p := strings.Join(segs[:level], "/")
			d := dirs[p]
			if d == nil {
				d = &dir{}
				dirs[p] = d
			}
			d.files++
			if ft := facts[f.Path]; ft != nil {
				for i := range ft.top {
					d.sites = append(d.sites, rank.Site{Path: f.Path, Symbol: &ft.top[i]})
				}
			}
		}
	}
	out := make([]mapDir, 0, len(dirs))
	for p, d := range dirs {
		slices.SortFunc(d.sites, rank.Best)
		var names []string
		for _, site := range d.sites {
			if len(names) < topSymbols && !slices.Contains(names, site.Symbol.Name) {
				names = append(names, site.Symbol.Name)
			}
		}
		out = append(out, mapDir{Path: p, Files: d.files, Symbols: nonNil(names), level: strings.Count(p, "/") + 1})
	}
	slices.SortFunc(out, func(a, b mapDir) int {
		return slices.Compare(strings.Split(a.Path, "/"), strings.Split(b.Path, "/"))
	})
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// rankFiles orders files by PageRank over their imports and returns the best.
// A file that imports and is imported by no file in the set has no rank to
// speak of and is left out.
func rankFiles(files []walk.File, facts []*fileFacts, mods []graph.Module) []mapTop {
	nodes := make([]graph.Node, len(files))
	for i, f := range files {
		nodes[i] = graph.Node{Path: f.Path, Lang: f.Lang, Imports: facts[i].imports}
	}
	edges := graph.Edges(nodes, mods)
	linked := make([]bool, len(files))
	for i, out := range edges {
		linked[i] = linked[i] || len(out) > 0
		for _, j := range out {
			linked[j] = true
		}
	}
	score := graph.Rank(edges)
	var order []int
	for i := range files {
		if linked[i] {
			order = append(order, i)
		}
	}
	slices.SortFunc(order, func(a, b int) int {
		return cmp.Or(
			cmp.Compare(graph.Quantize(score[b]), graph.Quantize(score[a])),
			cmp.Compare(boolInt(rank.Lower(files[a].Path)), boolInt(rank.Lower(files[b].Path))),
			strings.Compare(files[a].Path, files[b].Path),
		)
	})
	out := make([]mapTop, 0, min(len(order), maxTopFiles))
	for _, i := range order[:min(len(order), maxTopFiles)] {
		out = append(out, mapTop{Path: files[i].Path, Symbols: nonNil(facts[i].names()), partial: facts[i].partial})
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (r mapRequest) inputFlags() map[string]any {
	m := r.opts.flags(map[string]any{"depth": r.depth})
	r.filters.flags(m)
	return m
}

// carry lists the flags a continuation repeats, apart from the common ones.
func (r mapRequest) carry() []string {
	args := r.filters.carry()
	if r.depth != defaultMapDepth {
		args = append(args, "--depth", strconv.Itoa(r.depth))
	}
	return args
}
