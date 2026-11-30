package graph

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"
)

// Packages is the import graph between the directories of a file set. A
// directory holding parsed files of a language the graph reads is a package,
// and an import that resolves to another directory of the set is an edge.
type Packages struct {
	// Dirs are the packages in path order, "." for the root.
	Dirs []string
	// Out holds, for each package, the sorted indexes of the packages it imports.
	Out [][]int
	// sure is Out without the edges that only constrained files make.
	sure [][]int
	// Langs are the languages the packages are written in, in name order.
	Langs []string
	// Internal counts the imports that name something inside the file set, and
	// Resolved those of them that were resolved to a package.
	Internal, Resolved int
	// Dependencies are the packages from outside the set that the packages
	// import, most used first. It is empty when the set is the standard library.
	Dependencies []Dependency
}

// Cycle is one import cycle: Path lists package indexes and ends where it
// starts, Size is the number of packages that import each other around it.
type Cycle struct {
	Path []int
	Size int
}

var packageLangs = []string{"go", "javascript", "python", "typescript"}

// PackageLang reports whether the graph of packages reads imports of lang.
func PackageLang(lang string) bool { return slices.Contains(packageLangs, lang) }

// assetExts are the extensions of files that scripts import and that are not
// source, so that such an import does not count as one that failed to resolve.
var assetExts = []string{
	".css", ".scss", ".sass", ".less", ".json", ".svg", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico",
	".woff", ".woff2", ".ttf", ".html", ".md", ".txt", ".yaml", ".yml", ".wasm", ".node",
}

// NewPackages links the packages of nodes. Nodes of other languages are
// ignored.
func NewPackages(nodes []Node, mods []Module) *Packages {
	var src []Node
	dirs, langs, pyDirs := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, n := range nodes {
		if !PackageLang(n.Lang) {
			continue
		}
		src = append(src, n)
		dirs[path.Dir(n.Path)] = true
		langs[n.Lang] = true
		if n.Lang == "python" {
			for d := path.Dir(n.Path); !pyDirs[d]; d = path.Dir(d) {
				pyDirs[d] = true
				if d == "." {
					break
				}
			}
		}
	}
	p := &Packages{Dirs: slices.Sorted(maps.Keys(dirs)), Langs: slices.Sorted(maps.Keys(langs))}
	p.Out = make([][]int, len(p.Dirs))
	p.sure = make([][]int, len(p.Dirs))
	pos := make(map[string]int, len(p.Dirs))
	for i, d := range p.Dirs {
		pos[d] = i
	}
	x := newIndex(src, mods)
	x.pyDirs, x.std = pyDirs, true
	users := map[string]map[int]bool{}
	for _, n := range src {
		from := pos[path.Dir(n.Path)]
		for _, spec := range n.Imports {
			if !x.internal(n.Lang, spec) {
				if name := x.dependency(n.Lang, spec); name != "" && !x.stdlib() {
					if users[name] == nil {
						users[name] = map[int]bool{}
					}
					users[name][from] = true
				}
				continue
			}
			p.Internal++
			dir, ok := x.packageDir(n.Lang, n.Path, spec)
			if !ok {
				continue
			}
			p.Resolved++
			if to := pos[dir]; to != from {
				p.Out[from] = append(p.Out[from], to)
				if !n.Constrained {
					p.sure[from] = append(p.sure[from], to)
				}
			}
		}
	}
	for name, from := range users {
		p.Dependencies = append(p.Dependencies, Dependency{name, len(from)})
	}
	sortDependencies(p.Dependencies)
	for i := range p.Out {
		slices.Sort(p.Out[i])
		p.Out[i] = slices.Compact(p.Out[i])
		slices.Sort(p.sure[i])
		p.sure[i] = slices.Compact(p.sure[i])
	}
	return p
}

// stdlib reports whether the set holds the standard library, whose imports
// are all of the set.
func (x *index) stdlib() bool {
	return slices.ContainsFunc(x.mods, func(m Module) bool { return m.Kind == "go" && m.Name == stdModule })
}

// Edges is the number of imports between packages.
func (p *Packages) Edges() int {
	n := 0
	for _, out := range p.Out {
		n += len(out)
	}
	return n
}

// FanIn is, for each package, the number of packages that import it.
func (p *Packages) FanIn() []int {
	in := make([]int, len(p.Dirs))
	for _, out := range p.Out {
		for _, to := range out {
			in[to]++
		}
	}
	return in
}

// Cycles returns one shortest cycle through the first package of every group
// of packages that import each other, ordered by that package. Only imports of
// files without a build constraint count: a constrained file may be left out of
// the build that the rest of the cycle is in.
func (p *Packages) Cycles() []Cycle {
	var out []Cycle
	for _, comp := range p.components(p.sure) {
		out = append(out, Cycle{Path: p.cycleThrough(p.sure, comp), Size: len(comp)})
	}
	return out
}

// components returns the strongly connected components of more than one
// package, each in order, ordered by their first package (Tarjan).
func (p *Packages) components(adj [][]int) [][]int {
	n := len(p.Dirs)
	order, low := make([]int, n), make([]int, n)
	onStack := make([]bool, n)
	var stack []int
	var out [][]int
	next := 0
	var visit func(v int)
	visit = func(v int) {
		next++
		order[v], low[v] = next, next
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range adj[v] {
			switch {
			case order[w] == 0:
				visit(w)
				low[v] = min(low[v], low[w])
			case onStack[w]:
				low[v] = min(low[v], order[w])
			}
		}
		if low[v] != order[v] {
			return
		}
		i := len(stack) - 1
		for stack[i] != v {
			i--
		}
		comp := slices.Clone(stack[i:])
		stack = stack[:i]
		for _, w := range comp {
			onStack[w] = false
		}
		if len(comp) > 1 {
			slices.Sort(comp)
			out = append(out, comp)
		}
	}
	for v := range n {
		if order[v] == 0 {
			visit(v)
		}
	}
	slices.SortFunc(out, func(a, b []int) int { return cmp.Compare(a[0], b[0]) })
	return out
}

// cycleThrough is the shortest path from the first package of comp around the
// component and back to it.
func (p *Packages) cycleThrough(adj [][]int, comp []int) []int {
	start := comp[0]
	prev := map[int]int{start: start}
	queue := []int{start}
	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		for _, w := range adj[v] {
			if w == start {
				cycle := []int{start}
				for u := v; u != start; u = prev[u] {
					cycle = append(cycle, u)
				}
				cycle = append(cycle, start)
				slices.Reverse(cycle)
				return cycle
			}
			if _, seen := prev[w]; !seen && slices.Contains(comp, w) {
				prev[w] = v
				queue = append(queue, w)
			}
		}
	}
	return nil
}

// internal reports whether the import spec of a file in lang names something
// that should be in the file set: a package of a known module, a relative path,
// a package of the workspace, or a top-level Python package found in the set. An
// import of the standard library or of a dependency is not internal.
func (x *index) internal(lang, spec string) bool {
	switch lang {
	case "go":
		for _, m := range x.mods {
			switch {
			case m.Kind != "go":
			case m.Name == stdModule:
				first, _, _ := strings.Cut(spec, "/")
				if !strings.Contains(first, ".") && spec != "C" {
					return true
				}
			case spec == m.Name || strings.HasPrefix(spec, m.Name+"/"):
				return true
			}
		}
	case "typescript", "javascript":
		if isRelative(spec) {
			return !slices.Contains(assetExts, path.Ext(spec))
		}
		return slices.ContainsFunc(x.mods, func(m Module) bool {
			return m.Kind == "node" && (spec == m.Name || strings.HasPrefix(spec, m.Name+"/"))
		})
	case "python":
		if strings.HasPrefix(spec, ".") {
			return true
		}
		top, _, _ := strings.Cut(spec, ".")
		for _, root := range x.pyRoot {
			if base := path.Join(root, top); x.pyDirs[base] || x.files[base+".py"] || x.files[base+".pyi"] {
				return true
			}
		}
	}
	return false
}

func isRelative(spec string) bool {
	return spec == "." || spec == ".." || strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../")
}

// packageDir resolves an internal import to the directory of the package it
// names.
func (x *index) packageDir(lang, from, spec string) (string, bool) {
	var files []string
	switch lang {
	case "go":
		files = x.goPackage(spec)
	case "typescript", "javascript":
		files = x.script(from, spec)
	case "python":
		return x.pythonDir(from, spec)
	}
	if len(files) == 0 {
		return "", false
	}
	return path.Dir(files[0]), true
}

// pythonDir resolves a module to the directory that holds it. A directory
// without __init__.py is a package, and an import that names something inside
// a module resolves to the longest prefix that is one.
func (x *index) pythonDir(from, spec string) (string, bool) {
	rest := strings.TrimLeft(spec, ".")
	dots := len(spec) - len(rest)
	roots := x.pyRoot
	if dots > 0 {
		base := path.Dir(from)
		for range dots - 1 {
			base = path.Dir(base)
		}
		if rest == "" {
			return base, x.pyDirs[base]
		}
		roots = []string{base}
	}
	segs := strings.Split(rest, ".")
	for _, root := range roots {
		for n := len(segs); n > 0; n-- {
			base := path.Join(append([]string{root}, segs[:n]...)...)
			if found := x.firstOf(base, pySuffix...); found != nil {
				return path.Dir(found[0]), true
			}
			if x.pyDirs[base] {
				return base, true
			}
		}
	}
	return "", false
}
