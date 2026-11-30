// Package graph links files by their imports and ranks them with PageRank.
// Resolution reads nothing: it maps an import onto the file paths a walk
// found, so an import that names no known file is ignored.
package graph

import (
	"path"
	"slices"
	"strings"
)

// Module is a package a manifest declares: the name imports use and the
// directory the package lives in.
type Module struct {
	// Kind is the language the manifest belongs to: go, node, rust or python.
	Kind string
	Name string
	// Dir is root-relative and slash-separated, "" for the root.
	Dir string
	// Main is the entry file of a node package, relative to Dir.
	Main string
	// Requires are the modules a Go module requires.
	Requires []string
}

// Node is a parsed file with the imports it declares. Constrained marks a file
// that a build constraint limits to some builds.
type Node struct {
	Path        string
	Lang        string
	Imports     []string
	Constrained bool
}

var (
	scriptExts   = []string{".ts", ".mts", ".cts", ".js", ".mjs", ".cjs", ".jsx"}
	emittedExts  = []string{".js", ".mjs", ".cjs", ".jsx"}
	scriptSuffix = slices.Concat([]string{""}, scriptExts, indexOf(scriptExts))
	pySuffix     = []string{".py", ".pyi", "/__init__.py"}
	rustSuffix   = []string{".rs", "/mod.rs"}
)

func indexOf(exts []string) []string {
	out := make([]string, len(exts))
	for i, e := range exts {
		out[i] = "/index" + e
	}
	return out
}

// index answers whether a path is a node, and finds nodes by package.
type index struct {
	files  map[string]bool
	goDirs map[string][]string
	java   map[string]string
	mods   []Module
	pyRoot []string
	// pyDirs are the directories that hold Python files, and their parents.
	pyDirs map[string]bool
	// std makes the packages of the module "std" resolve without its name.
	std bool
}

func newIndex(nodes []Node, mods []Module) *index {
	x := &index{files: map[string]bool{}, goDirs: map[string][]string{}, java: map[string]string{}}
	for _, n := range nodes {
		x.files[n.Path] = true
		switch path.Ext(n.Path) {
		case ".go":
			if !strings.HasSuffix(n.Path, "_test.go") {
				dir := path.Dir(n.Path)
				x.goDirs[dir] = append(x.goDirs[dir], n.Path)
			}
		case ".java":
			for p := n.Path; ; {
				if _, taken := x.java[p]; !taken {
					x.java[p] = n.Path
				}
				_, rest, ok := strings.Cut(p, "/")
				if !ok {
					break
				}
				p = rest
			}
		}
	}
	x.mods = slices.Clone(mods)
	slices.SortFunc(x.mods, func(a, b Module) int {
		if c := len(b.Name) - len(a.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Dir, b.Dir)
	})
	roots := []string{"", "src"}
	for _, m := range mods {
		if m.Kind == "python" {
			roots = append(roots, m.Dir, path.Join(m.Dir, "src"))
		}
	}
	slices.Sort(roots)
	x.pyRoot = slices.Compact(roots)
	return x
}

// Edges returns, for each node, the sorted indexes of the nodes it imports.
// Imports that resolve to no node, to the node itself or to a node twice are
// dropped.
func Edges(nodes []Node, mods []Module) [][]int {
	x := newIndex(nodes, mods)
	pos := make(map[string]int, len(nodes))
	for i, n := range nodes {
		pos[n.Path] = i
	}
	out := make([][]int, len(nodes))
	for i, n := range nodes {
		for _, spec := range n.Imports {
			for _, to := range x.resolve(n.Lang, n.Path, spec) {
				if j := pos[to]; j != i {
					out[i] = append(out[i], j)
				}
			}
		}
		slices.Sort(out[i])
		out[i] = slices.Compact(out[i])
	}
	return out
}

func (x *index) resolve(lang, from, spec string) []string {
	switch lang {
	case "go":
		return x.goPackage(spec)
	case "typescript", "javascript":
		return x.script(from, spec)
	case "python":
		return x.python(from, spec)
	case "rust":
		return x.rust(from, spec)
	case "java":
		return x.javaClass(spec)
	case "bash":
		return x.shell(from, spec)
	}
	return nil
}

// firstOf returns the first of base joined with each suffix that is a node.
func (x *index) firstOf(base string, suffixes ...string) []string {
	for _, s := range suffixes {
		if x.files[base+s] {
			return []string{base + s}
		}
	}
	return nil
}

// stdModule is the name of the module of the Go standard library, whose
// packages are imported without the module name. Only the graph of packages
// resolves them that way, because linking every file of the standard library
// costs the file ranking about 80 ms.
const stdModule = "std"

func (x *index) goPackage(spec string) []string {
	for _, m := range x.mods {
		switch {
		case m.Kind != "go":
		case m.Name == stdModule:
			if files := x.goDirs[path.Join(m.Dir, spec)]; x.std && files != nil {
				return files
			}
		case spec == m.Name || strings.HasPrefix(spec, m.Name+"/"):
			return x.goDirs[path.Clean(path.Join(m.Dir, strings.TrimPrefix(strings.TrimPrefix(spec, m.Name), "/")))]
		}
	}
	return nil
}

func (x *index) script(from, spec string) []string {
	if spec == "." || spec == ".." || strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		return x.scriptFile(path.Join(path.Dir(from), spec))
	}
	for _, m := range x.mods {
		switch {
		case m.Kind != "node":
		case spec == m.Name && m.Main != "":
			return x.scriptFile(path.Join(m.Dir, m.Main))
		case spec == m.Name:
			if found := x.scriptFile(path.Join(m.Dir, "index")); found != nil {
				return found
			}
			return x.scriptFile(path.Join(m.Dir, "src/index"))
		case strings.HasPrefix(spec, m.Name+"/"):
			return x.scriptFile(path.Join(m.Dir, strings.TrimPrefix(spec, m.Name+"/")))
		}
	}
	return nil
}

// scriptFile finds the file base names the way a bundler does: as written,
// with an extension, as a directory index, and for a .js import in TypeScript
// the source it was emitted from.
func (x *index) scriptFile(base string) []string {
	if found := x.firstOf(base, scriptSuffix...); found != nil {
		return found
	}
	if ext := path.Ext(base); slices.Contains(emittedExts, ext) {
		return x.firstOf(strings.TrimSuffix(base, ext), scriptExts...)
	}
	return nil
}

func (x *index) python(from, spec string) []string {
	rest := strings.TrimLeft(spec, ".")
	dots := len(spec) - len(rest)
	rest = strings.ReplaceAll(rest, ".", "/")
	if dots > 0 {
		base := path.Dir(from)
		for range dots - 1 {
			base = path.Dir(base)
		}
		return x.firstOf(path.Join(base, rest), pySuffix...)
	}
	for _, root := range x.pyRoot {
		if found := x.firstOf(path.Join(root, rest), pySuffix...); found != nil {
			return found
		}
	}
	return nil
}

func (x *index) rust(from, spec string) []string {
	segs := strings.Split(spec, "::")
	crate, ok := x.crateOf(from)
	if !ok {
		return nil
	}
	var base string
	switch first := segs[0]; first {
	case "crate":
		base, segs = path.Join(crate.Dir, "src"), segs[1:]
	case "self", "super":
		base = moduleDir(from)
		for ; len(segs) > 0 && segs[0] == "super"; segs = segs[1:] {
			base = path.Dir(base)
		}
		if len(segs) > 0 && segs[0] == "self" {
			segs = segs[1:]
		}
	default:
		i := slices.IndexFunc(x.mods, func(m Module) bool { return m.Kind == "rust" && m.Name == first })
		if i < 0 {
			return nil
		}
		base, segs = path.Join(x.mods[i].Dir, "src"), segs[1:]
	}
	for n := len(segs); n > 0; n-- {
		if found := x.firstOf(path.Join(append([]string{base}, segs[:n]...)...), rustSuffix...); found != nil {
			return found
		}
	}
	return x.firstOf(base, "/lib.rs", "/main.rs")
}

// crateOf is the rust package whose directory holds the file, the innermost
// one when they nest.
func (x *index) crateOf(file string) (Module, bool) {
	var best Module
	found := false
	for _, m := range x.mods {
		inside := m.Dir == "" || strings.HasPrefix(file, m.Dir+"/")
		if m.Kind == "rust" && inside && (!found || len(m.Dir) > len(best.Dir)) {
			best, found = m, true
		}
	}
	return best, found
}

// moduleDir is the directory that holds the child modules of a rust file.
func moduleDir(file string) string {
	stem := strings.TrimSuffix(path.Base(file), ".rs")
	if stem == "mod" || stem == "lib" || stem == "main" {
		return path.Dir(file)
	}
	return path.Join(path.Dir(file), stem)
}

// javaClass resolves an import by the path of its class, dropping up to two
// trailing names for nested classes and static members.
func (x *index) javaClass(spec string) []string {
	segs := strings.Split(spec, ".")
	for n := len(segs); n >= max(1, len(segs)-2); n-- {
		if p, ok := x.java[strings.Join(segs[:n], "/")+".java"]; ok {
			return []string{p}
		}
	}
	return nil
}

// shell resolves a sourced file next to the script, then from the root. A
// word that needs the shell to expand it has no known path.
func (x *index) shell(from, spec string) []string {
	if strings.ContainsAny(spec, "$`~*?") || strings.HasPrefix(spec, "/") {
		return nil
	}
	if found := x.firstOf(path.Join(path.Dir(from), spec), ""); found != nil {
		return found
	}
	return x.firstOf(path.Clean(spec), "")
}
