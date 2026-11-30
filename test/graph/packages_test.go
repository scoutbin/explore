package graph_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/scoutbin/explore/internal/graph"
)

// packageEdges returns the edges between packages as "from > to" lines.
func packageEdges(p *graph.Packages) []string {
	var out []string
	for i, tos := range p.Out {
		for _, j := range tos {
			out = append(out, p.Dirs[i]+" > "+p.Dirs[j])
		}
	}
	return out
}

func TestPackages(t *testing.T) {
	goMod := []graph.Module{{Kind: "go", Name: "example.com/m"}}
	testcases := []struct {
		name     string
		nodes    []graph.Node
		mods     []graph.Module
		edges    []string
		internal int
		resolved int
		dirs     []string
		langs    []string
	}{
		{
			name: "go imports of files of one package are one edge and a self import is none",
			nodes: []graph.Node{
				node("a/x.go", "go", "example.com/m/b", "example.com/m/a", "fmt"),
				node("a/y.go", "go", "example.com/m/b"),
				node("b/b.go", "go", "github.com/other/dep"),
			},
			mods: goMod, edges: []string{"a > b"}, internal: 3, resolved: 3, dirs: []string{"a", "b"}, langs: []string{"go"},
		},
		{
			name: "go import of a missing package of the module is unresolved",
			nodes: []graph.Node{
				node("a.go", "go", "example.com/m/gone", "example.com/m/sub"),
				node("sub/s.go", "go"),
			},
			mods: goMod, edges: []string{". > sub"}, internal: 2, resolved: 1, dirs: []string{".", "sub"}, langs: []string{"go"},
		},
		{
			name: "go module in a subdirectory is the nearest one by name",
			nodes: []graph.Node{
				node("svc/main.go", "go", "example.com/svc/lib", "example.com/m/top"),
				node("svc/lib/l.go", "go"), node("top/t.go", "go"),
			},
			mods:  []graph.Module{{Kind: "go", Name: "example.com/m"}, {Kind: "go", Name: "example.com/svc", Dir: "svc"}},
			edges: []string{"svc > svc/lib", "svc > top"}, internal: 2, resolved: 2, dirs: []string{"svc", "svc/lib", "top"}, langs: []string{"go"},
		},
		{
			name: "standard library module resolves imports without its name",
			nodes: []graph.Node{
				node("fmt/f.go", "go", "io", "unsafe", "golang.org/x/dep", "C"),
				node("io/io.go", "go", "sync"), node("sync/s.go", "go"), node("unsafe/u.go", "go"),
			},
			mods:  []graph.Module{{Kind: "go", Name: "std"}},
			edges: []string{"fmt > io", "fmt > unsafe", "io > sync"}, internal: 3, resolved: 3, dirs: []string{"fmt", "io", "sync", "unsafe"}, langs: []string{"go"},
		},
		{
			name: "script relative imports resolve to directories, assets and packages do not count",
			nodes: []graph.Node{
				node("src/app.ts", "typescript", "./util", "../lib", "./style.css", "react", "./missing"),
				node("src/util.ts", "typescript", "./app"), node("lib/index.js", "javascript"),
			},
			edges: []string{"src > lib"}, internal: 4, resolved: 3, dirs: []string{"lib", "src"}, langs: []string{"javascript", "typescript"},
		},
		{
			name: "script workspace package by name",
			nodes: []graph.Node{
				node("app/index.js", "javascript", "@org/lib", "@org/other"),
				node("lib/index.js", "javascript"),
			},
			mods:  []graph.Module{{Kind: "node", Name: "@org/lib", Dir: "lib"}},
			edges: []string{"app > lib"}, internal: 1, resolved: 1, dirs: []string{"app", "lib"}, langs: []string{"javascript"},
		},
		{
			name: "python absolute and relative imports, a directory without init is a package",
			nodes: []graph.Node{
				node("pkg/cli.py", "python", "pkg.core", ".helpers", "..top", "ns.mod", "os", "pkg.core.Thing"),
				node("pkg/core.py", "python"), node("pkg/helpers.py", "python"), node("top.py", "python"),
				node("ns/mod.py", "python"),
			},
			edges: []string{"pkg > .", "pkg > ns"}, internal: 5, resolved: 5, dirs: []string{".", "ns", "pkg"}, langs: []string{"python"},
		},
		{
			name: "python import of a top-level name that is missing is external",
			nodes: []graph.Node{
				node("pkg/a.py", "python", "requests", "pkg.gone.deep", "gone"),
				node("pkg/b.py", "python"),
			},
			internal: 1, resolved: 1, dirs: []string{"pkg"}, langs: []string{"python"},
		},
		{
			name: "files of other languages are not packages",
			nodes: []graph.Node{
				node("a.rs", "rust", "crate::b"), node("b.rs", "rust"), node("x/Y.java", "java", "x.Z"),
			},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			p := graph.NewPackages(tc.nodes, tc.mods)
			got := packageEdges(p)
			slices.Sort(got)
			want := slices.Clone(tc.edges)
			slices.Sort(want)
			if !slices.Equal(got, want) || p.Internal != tc.internal || p.Resolved != tc.resolved ||
				!slices.Equal(p.Dirs, tc.dirs) || !slices.Equal(p.Langs, tc.langs) {
				t.Fatalf("got edges %q, %d of %d resolved, dirs %q, langs %q\nwant edges %q, %d of %d, dirs %q, langs %q",
					got, p.Resolved, p.Internal, p.Dirs, p.Langs, want, tc.resolved, tc.internal, tc.dirs, tc.langs)
			}
		})
	}
}

func TestPackageCyclesAndFanIn(t *testing.T) {
	goMod := []graph.Module{{Kind: "go", Name: "m"}}
	testcases := []struct {
		name   string
		edges  map[string][]string
		cycles []string
		fanIn  map[string]int
	}{
		{
			name:  "acyclic graph has no cycle",
			edges: map[string][]string{"a": {"b", "c"}, "b": {"c"}, "c": nil},
			fanIn: map[string]int{"a": 0, "b": 1, "c": 2},
		},
		{
			name:   "two packages importing each other",
			edges:  map[string][]string{"a": {"b"}, "b": {"a"}},
			cycles: []string{"a b a 2"},
			fanIn:  map[string]int{"a": 1, "b": 1},
		},
		{
			name:   "the shortest cycle through the first package of a larger group, and a second group",
			edges:  map[string][]string{"a": {"b", "d"}, "b": {"c"}, "c": {"a", "d"}, "d": {"b"}, "x": {"y"}, "y": {"x"}, "z": {"a"}},
			cycles: []string{"a b c a 4", "x y x 2"},
			fanIn:  map[string]int{"a": 2, "b": 2, "c": 1, "d": 2, "x": 1, "y": 1, "z": 0},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var nodes []graph.Node
			for dir, tos := range tc.edges {
				var imports []string
				for _, to := range tos {
					imports = append(imports, "m/"+to)
				}
				nodes = append(nodes, node(dir+"/f.go", "go", imports...))
			}
			p := graph.NewPackages(nodes, goMod)
			var cycles []string
			for _, c := range p.Cycles() {
				line := ""
				for _, i := range c.Path {
					line += p.Dirs[i] + " "
				}
				cycles = append(cycles, fmt.Sprintf("%s%d", line, c.Size))
			}
			if !slices.Equal(cycles, tc.cycles) {
				t.Errorf("cycles %q, want %q", cycles, tc.cycles)
			}
			for i, n := range p.FanIn() {
				if n != tc.fanIn[p.Dirs[i]] {
					t.Errorf("fan-in of %s is %d, want %d", p.Dirs[i], n, tc.fanIn[p.Dirs[i]])
				}
			}
		})
	}
}

func TestPackageCyclesIgnoreConstrainedEdges(t *testing.T) {
	goMod := []graph.Module{{Kind: "go", Name: "m"}}
	constrained := func(path string, imports ...string) graph.Node {
		n := node(path, "go", imports...)
		n.Constrained = true
		return n
	}
	testcases := []struct {
		name       string
		nodes      []graph.Node
		cycles     int
		edges      int
		fanInOfOne int
	}{
		{"constrained file on one edge", []graph.Node{node("a/a.go", "go", "m/b"), constrained("b/b.go", "m/a")}, 0, 2, 1},
		{"constrained files on every edge", []graph.Node{constrained("a/a.go", "m/b"), constrained("b/b.go", "m/a")}, 0, 2, 1},
		{"an unconstrained file beside a constrained one",
			[]graph.Node{node("a/a.go", "go", "m/b"), node("b/b.go", "go", "m/a"), constrained("b/b_linux.go", "m/a")}, 1, 2, 1},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			p := graph.NewPackages(tc.nodes, goMod)
			if got := len(p.Cycles()); got != tc.cycles {
				t.Errorf("cycles = %d, want %d", got, tc.cycles)
			}
			if p.Edges() != tc.edges || p.FanIn()[0] != tc.fanInOfOne {
				t.Errorf("edges = %d, fan-in of a = %d, want %d and %d", p.Edges(), p.FanIn()[0], tc.edges, tc.fanInOfOne)
			}
		})
	}
}

func TestPackageDependencies(t *testing.T) {
	goMod := graph.Module{Kind: "go", Name: "m", Requires: []string{"github.com/a/b", "github.com/a/b/v2", "golang.org/x/net"}}
	testcases := []struct {
		name  string
		nodes []graph.Node
		mods  []graph.Module
		want  []string
	}{
		{
			name: "go modules by longest require, each counted once per package, standard library left out",
			nodes: []graph.Node{
				node("x/a.go", "go", "github.com/a/b/pkg", "github.com/a/b/v2/pkg", "fmt", "m/y", "github.com/n/o/p/q"),
				node("x/b.go", "go", "github.com/a/b", "golang.org/x/net/http2"),
				node("y/y.go", "go", "github.com/a/b/sub", "golang.org/x/net/html"),
			},
			mods: []graph.Module{goMod},
			want: []string{"github.com/a/b 2", "golang.org/x/net 2", "github.com/a/b/v2 1", "github.com/n/o 1"},
		},
		{
			name: "javascript scoped and bare names, relative paths and built-ins left out",
			nodes: []graph.Node{
				node("a/i.js", "javascript", "react", "react/jsx-runtime", "@scope/pkg/deep", "./b", "node:fs", "fs/promises", "@/alias", "#int"),
				node("b/i.ts", "typescript", "react", "path"),
			},
			want: []string{"react 2", "@scope/pkg 1"},
		},
		{
			name: "python top-level names, standard library and relative imports left out",
			nodes: []graph.Node{
				node("p/a.py", "python", "requests.adapters", "os.path", "json", "__future__", ".local", "numpy"),
				node("q/b.py", "python", "requests", "pkg.mod"),
				node("pkg/mod.py", "python"),
			},
			want: []string{"requests 2", "numpy 1"},
		},
		{
			name:  "the standard library has none",
			nodes: []graph.Node{node("fmt/f.go", "go", "io", "golang.org/x/sys/cpu"), node("io/io.go", "go")},
			mods:  []graph.Module{{Kind: "go", Name: "std"}},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, d := range graph.NewPackages(tc.nodes, tc.mods).Dependencies {
				got = append(got, fmt.Sprintf("%s %d", d.Name, d.Packages))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("dependencies %q, want %q", got, tc.want)
			}
		})
	}
}
