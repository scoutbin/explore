package app_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// packagesJSON is the packages object of a map result as the tests read it.
type packagesJSON struct {
	Count    int      `json:"count"`
	Edges    int      `json:"edges"`
	Imports  int      `json:"imports"`
	Resolved int      `json:"resolved"`
	Partial  bool     `json:"partial"`
	Langs    []string `json:"languages"`
	Core     []struct {
		Path       string `json:"path"`
		ImportedBy int    `json:"importedBy"`
	} `json:"core"`
	Cycles []struct {
		Path []string `json:"path"`
		Size int      `json:"size"`
	} `json:"cycles"`
	Entries struct {
		Count    int      `json:"count"`
		Examples []string `json:"examples"`
	} `json:"entries"`
	Leaves struct {
		Count    int      `json:"count"`
		Examples []string `json:"examples"`
	} `json:"leaves"`
	Dependencies *struct {
		Count int `json:"count"`
		Top   []struct {
			Name     string `json:"name"`
			Packages int    `json:"packages"`
		} `json:"top"`
	} `json:"dependencies"`
	Untested struct {
		Count int `json:"count"`
		Top   []struct {
			Path       string `json:"path"`
			ImportedBy int    `json:"importedBy"`
		} `json:"top"`
	} `json:"untested"`
}

func (p packagesJSON) core() []string {
	var out []string
	for _, c := range p.Core {
		out = append(out, fmt.Sprintf("%s %d", c.Path, c.ImportedBy))
	}
	return out
}

func (p packagesJSON) cycles() []string {
	var out []string
	for _, c := range p.Cycles {
		out = append(out, fmt.Sprintf("%s (%d)", strings.Join(c.Path, " -> "), c.Size))
	}
	return out
}

// repo writes files into a new directory with a git root and nothing else.
func repo(t *testing.T, content files) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, ".git/HEAD", "ref: refs/heads/main\n")
	for p, c := range content {
		write(t, dir, p, c)
	}
	return dir
}

func goPkg(name string, imports ...string) string {
	var b strings.Builder
	b.WriteString("package " + name + "\n\n")
	for _, i := range imports {
		b.WriteString("import _ \"" + i + "\"\n")
	}
	return b.String()
}

func TestMapPackages(t *testing.T) {
	const mod = "example.com/m/"
	testcases := []struct {
		name  string
		files files
		want  packagesJSON
		core  []string
		cycle []string
	}{
		{
			name: "go module with a cycle and a shared package",
			files: files{
				"go.mod":      "module example.com/m\n\ngo 1.22\n",
				"a/a.go":      goPkg("a", mod+"b", mod+"util", "fmt"),
				"b/b.go":      goPkg("b", mod+"a", mod+"util"),
				"c/c.go":      goPkg("c", mod+"util", "github.com/other/dep"),
				"util/u.go":   goPkg("util"),
				"cmd/x/m.go":  goPkg("main", mod+"a"),
				"a/a_test.go": goPkg("a", mod+"c"),
			},
			want:  packagesJSON{Count: 5, Edges: 6, Imports: 6, Resolved: 6, Langs: []string{"go"}},
			core:  []string{"util 3", "a 2", "b 1"},
			cycle: []string{"a -> b -> a (2)"},
		},
		{
			name: "javascript relative imports with extension and index resolution",
			files: files{
				"app/index.js":      "import { a } from './lib/a'\nimport b from './lib/b.js'\nimport './style.css'\nimport r from 'react'\n",
				"app/lib/a.js":      "import u from '../../util'\nexport const a = 1\n",
				"app/lib/b.js":      "export default 1\n",
				"util/index.js":     "export default 1\n",
				"app/lib/a.test.js": "import x from '../../other'\n",
			},
			want: packagesJSON{Count: 3, Edges: 2, Imports: 3, Resolved: 3, Langs: []string{"javascript"}},
			core: []string{"app/lib 1", "util 1"},
		},
		{
			name: "python packages by absolute and relative import",
			files: files{
				"core/__init__.py": "",
				"core/db.py":       "from . import models\nimport os\n",
				"core/models.py":   "from ..util import helper\n",
				"util/helper.py":   "import core.db\n",
				"cli.py":           "import core.db.Thing\nfrom util import helper\nimport requests\n",
			},
			want:  packagesJSON{Count: 3, Edges: 4, Imports: 5, Resolved: 5, Langs: []string{"python"}},
			core:  []string{"core 2", "util 2"},
			cycle: []string{"core -> util -> core (2)"},
		},
		{
			name: "imports that do not resolve lower the share and mark layers partial",
			files: files{
				"go.mod": "module example.com/m\n",
				"a/a.go": goPkg("a", mod+"b", mod+"gone1", mod+"gone2", mod+"gone3"),
				"b/b.go": goPkg("b"),
			},
			want: packagesJSON{Count: 2, Edges: 1, Imports: 4, Resolved: 1, Partial: true, Langs: []string{"go"}},
			core: []string{"b 1"},
		},
		{
			name: "testdata, test directories and fixtures are not packages",
			files: files{
				"go.mod":            "module example.com/m\n",
				"a/a.go":            goPkg("a", mod+"b"),
				"b/b.go":            goPkg("b"),
				"b/testdata/t/t.go": goPkg("t", mod+"a"),
				"test/it.go":        goPkg("it", mod+"a"),
			},
			want: packagesJSON{Count: 2, Edges: 1, Imports: 1, Resolved: 1, Langs: []string{"go"}},
			core: []string{"b 1"},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := repo(t, tc.files)
			age(t, dir)
			exec := cachedMap(t, dir)
			p := mapOf(t, exec).Packages
			if p == nil {
				t.Fatal("no packages in the map")
			}
			if p.Count != tc.want.Count || p.Edges != tc.want.Edges || p.Imports != tc.want.Imports ||
				p.Resolved != tc.want.Resolved || p.Partial != tc.want.Partial || !slices.Equal(p.Langs, tc.want.Langs) {
				t.Errorf("got %+v\nwant %+v", *p, tc.want)
			}
			if got := p.core(); !slices.Equal(got, tc.core) {
				t.Errorf("core %q, want %q", got, tc.core)
			}
			if got := p.cycles(); !slices.Equal(got, tc.cycle) {
				t.Errorf("cycles %q, want %q", got, tc.cycle)
			}
			validate(t, schema(t), exec("map", "--json", "--budget", "100000").stdout)
			text := exec("map").stdout
			marker := "cycles: none"
			if tc.want.Partial {
				marker = "layers (partial): "
			} else if len(tc.cycle) > 0 {
				marker = "cycle: " + tc.cycle[0][:strings.LastIndex(tc.cycle[0], " (")]
			}
			if !strings.Contains(text, "\npackages:\n") || !strings.Contains(text, marker) {
				t.Errorf("text lacks %q:\n%s", marker, text)
			}
		})
	}
}

func TestMapPackagesLayers(t *testing.T) {
	m := mapOf(t, cachedMap(t, repo(t, files{
		"go.mod":      "module example.com/m\n",
		"cmd/a/a.go":  goPkg("main", "example.com/m/svc", "example.com/m/lib"),
		"cmd/b/b.go":  goPkg("main", "example.com/m/lib"),
		"svc/s.go":    goPkg("svc", "example.com/m/lib", "example.com/m/leaf"),
		"lib/l.go":    goPkg("lib", "example.com/m/leaf"),
		"leaf/f.go":   goPkg("leaf"),
		"island/i.go": goPkg("island"),
	})))
	p := m.Packages
	if p.Entries.Count != 2 || !slices.Equal(p.Entries.Examples, []string{"cmd/a", "cmd/b"}) ||
		p.Leaves.Count != 1 || !slices.Equal(p.Leaves.Examples, []string{"leaf"}) {
		t.Fatalf("entries %+v, leaves %+v", p.Entries, p.Leaves)
	}
}

func TestMapOmitsPackagesWithoutInternalImports(t *testing.T) {
	m := mapOf(t, cachedMap(t, repo(t, files{
		"go.mod": "module example.com/m\n",
		"a/a.go": goPkg("a", "fmt", "github.com/other/dep"),
		"b/b.go": goPkg("b"),
		"r.rs":   "use std::fmt;\n",
	})))
	if m.Packages != nil {
		t.Fatalf("got packages %+v", *m.Packages)
	}
}

func TestMapPackagesFollowTheFiles(t *testing.T) {
	testcases := []struct {
		name   string
		change func(t *testing.T, dir string)
	}{
		{"import edited", func(t *testing.T, dir string) {
			write(t, dir, "b/b.go", goPkg("b", "example.com/m/a"))
		}},
		{"module renamed", func(t *testing.T, dir string) {
			write(t, dir, "go.mod", "module example.com/renamed\n")
		}},
		{"package removed", func(t *testing.T, dir string) {
			write(t, dir, "c/c.go", goPkg("c"))
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := repo(t, files{
				"go.mod": "module example.com/m\n",
				"a/a.go": goPkg("a", "example.com/m/b", "example.com/m/c"),
				"b/b.go": goPkg("b"),
				"c/c.go": goPkg("c", "example.com/m/b"),
			})
			age(t, dir)
			cacheDir := t.TempDir()
			first := runCached(t, dir, cacheDir, testBuild, "map")
			if again := runCached(t, dir, cacheDir, testBuild, "map"); again != first {
				t.Fatalf("memoized map differs:\n%+v\n%+v", again, first)
			}
			tc.change(t, dir)
			got := runCached(t, dir, cacheDir, testBuild, "map")
			if want := run(t, dir, "map"); got != want {
				t.Errorf("cached map differs from the uncached one:\n got %+v\nwant %+v", got, want)
			}
			if got == first {
				t.Error("map is the one before the change")
			}
		})
	}
}

func TestMapBuildConstraints(t *testing.T) {
	const mod = "example.com/m/"
	goMain := func(constraint string, imports ...string) string {
		return constraint + goPkg("main", imports...) + "\nfunc main() {}\n"
	}
	base := files{"go.mod": "module example.com/m\n", "cmd/x/main.go": goMain("")}
	with := func(extra files) files {
		out := files{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	testcases := []struct {
		name    string
		files   files
		edges   int
		cycles  []string
		entries []string
	}{
		{
			name: "a generator tagged ignore does not close a cycle or become an entry point",
			files: with(files{
				"a/a.go":   goPkg("a", mod+"b"),
				"b/b.go":   goPkg("b"),
				"b/gen.go": goMain("//go:build ignore\n\n", mod+"a"),
			}),
			edges:   1,
			entries: []string{"cmd/x/main.go"},
		},
		{
			name: "the legacy ignore constraint is read too",
			files: with(files{
				"a/a.go":   goPkg("a", mod+"b"),
				"b/b.go":   goPkg("b"),
				"b/gen.go": goMain("// +build ignore\n\n", mod+"a"),
			}),
			edges:   1,
			entries: []string{"cmd/x/main.go"},
		},
		{
			name: "a constraint comment not followed by a blank line is no constraint",
			files: with(files{
				"a/a.go": goPkg("a", mod+"b"),
				"b/b.go": goPkg("b", mod+"a"),
				"b/c.go": "//go:build ignore\npackage b\n",
			}),
			edges:   2,
			cycles:  []string{"a -> b -> a (2)"},
			entries: []string{"cmd/x/main.go"},
		},
		{
			name: "a cycle made through a file tagged for a system is not reported",
			files: with(files{
				"a/a.go": goPkg("a", mod+"b"),
				"b/b.go": "//go:build windows\n\n" + goPkg("b", mod+"a"),
			}),
			edges:   2,
			entries: []string{"cmd/x/main.go"},
		},
		{
			name: "a cycle made through a file named for a system is not reported",
			files: with(files{
				"a/a_linux.go":   goPkg("a", mod+"b"),
				"b/b_windows.go": goPkg("b", mod+"a"),
			}),
			edges:   2,
			entries: []string{"cmd/x/main.go"},
		},
		{
			name: "a cycle with an unconstrained file on every edge is reported",
			files: with(files{
				"a/a.go":       goPkg("a", mod+"b"),
				"b/b.go":       goPkg("b", mod+"a"),
				"b/b_linux.go": goPkg("b", mod+"a"),
			}),
			edges:   2,
			cycles:  []string{"a -> b -> a (2)"},
			entries: []string{"cmd/x/main.go"},
		},
		{
			name: "a javascript cycle is reported",
			files: files{
				"a/index.js": "import b from '../b'\n",
				"b/index.js": "import a from '../a'\n",
			},
			edges:  2,
			cycles: []string{"a -> b -> a (2)"},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			m := mapOf(t, cachedMap(t, repo(t, tc.files)))
			if m.Packages == nil {
				t.Fatal("no packages in the map")
			}
			if m.Packages.Edges != tc.edges {
				t.Errorf("edges %d, want %d", m.Packages.Edges, tc.edges)
			}
			if got := m.Packages.cycles(); !slices.Equal(got, tc.cycles) {
				t.Errorf("cycles %q, want %q", got, tc.cycles)
			}
			var got []string
			for _, e := range m.EntryPoints {
				got = append(got, e.Ref[:strings.LastIndex(e.Ref, ":")])
			}
			if !slices.Equal(got, tc.entries) {
				t.Errorf("entry points %q, want %q", got, tc.entries)
			}
		})
	}
}

func TestMapConventionalEntryPoint(t *testing.T) {
	testcases := []struct {
		name  string
		files files
		want  []string
	}{
		{"a test file is no entry point", files{"cmd/api/api_test.go": goPkg("main"), "cmd/api/x.go": goPkg("api")}, []string{"cmd/api/x.go cmd/<name>"}},
		{"a directory with only tests is none", files{"cmd/api/api_test.go": goPkg("main")}, nil},
		{"main wins over an earlier file", files{"cmd/t/a.go": goPkg("t"), "cmd/t/main.go": goPkg("t")}, []string{"cmd/t/main.go cmd/<name>"}},
		{"without main the first file is used", files{"cmd/t/b.go": goPkg("t"), "cmd/t/a.go": goPkg("t")}, []string{"cmd/t/a.go cmd/<name>"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			tc.files["go.mod"] = "module example.com/m\n"
			if got := mapOf(t, cachedMap(t, repo(t, tc.files))).entries(); !slices.Equal(got, tc.want) {
				t.Errorf("entry points %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMapUntestedPackages(t *testing.T) {
	const mod = "example.com/m/"
	goTree := files{
		"go.mod":    "module example.com/m\n",
		"a/a.go":    goPkg("a", mod+"util", mod+"b", mod+"c", mod+"d"),
		"b/b.go":    goPkg("b", mod+"util", mod+"c", mod+"d"),
		"c/c.go":    goPkg("c", mod+"util"),
		"d/d.go":    goPkg("d", mod+"util"),
		"util/u.go": goPkg("util"),
	}
	with := func(extra files) files {
		out := files{}
		for k, v := range goTree {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	testcases := []struct {
		name  string
		files files
		count int
		top   []string
	}{
		{"nothing is tested", goTree, 5, []string{"util 4", "c 2", "d 2", "b 1"}},
		{"a test file in the directory", with(files{"util/u_test.go": goPkg("util_test")}), 4, []string{"c 2", "d 2", "b 1"}},
		{"a mirrored test directory", with(files{"test/util/u_test.go": goPkg("util_test"), "test/c/c_test.go": goPkg("c_test")}), 3, []string{"d 2", "b 1"}},
		{"a mirrored tests directory below a parent", with(files{"x/tests/d/t.go": goPkg("t"), "tests/d/t.go": goPkg("t")}), 4, []string{"util 4", "c 2", "b 1"}},
		{"a test file of another language kind does not count", with(files{"util/u_test.txt": "x"}), 5, []string{"util 4", "c 2", "d 2", "b 1"}},
		{"everything tested", with(files{"util/u_test.go": goPkg("u"), "a/a_test.go": goPkg("a"), "b/b_test.go": goPkg("b"), "c/c_test.go": goPkg("c"), "d/d_test.go": goPkg("d")}), 0, nil},
		{"javascript and python layouts", files{
			"web/src/ui/a.js":              "import b from '../lib/b'\n",
			"web/src/lib/b.js":             "export default 1\n",
			"web/tests/ui/a.test.js":       "",
			"py/core/__init__.py":          "",
			"py/core/db.py":                "from . import models\n",
			"py/core/models.py":            "",
			"py/core/test_models.py":       "",
			"py/app/__init__.py":           "",
			"py/app/main.py":               "from core import db\n",
			"web/src/other/__tests__/z.js": "",
			"web/src/other/z.js":           "import b from '../lib/b'\n",
		}, 2, []string{"web/src/lib 2"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			p := mapOf(t, cachedMap(t, repo(t, tc.files))).Packages
			if p == nil {
				t.Fatal("no packages in the map")
			}
			var top []string
			for _, c := range p.Untested.Top {
				top = append(top, fmt.Sprintf("%s %d", c.Path, c.ImportedBy))
			}
			if p.Untested.Count != tc.count || !slices.Equal(top, tc.top) {
				t.Errorf("untested %d %q, want %d %q", p.Untested.Count, top, tc.count, tc.top)
			}
		})
	}
}

func TestMapDependencies(t *testing.T) {
	files := files{
		"go.mod": "module example.com/m\n\nrequire (\n\tgithub.com/a/b v1.0.0\n)\n",
		"a/a.go": goPkg("a", "example.com/m/b", "github.com/a/b/x", "fmt"),
		"b/b.go": goPkg("b", "github.com/a/b/y", "github.com/z/z"),
	}
	m := mapOf(t, cachedMap(t, repo(t, files)))
	var got []string
	for _, d := range m.Packages.Dependencies.Top {
		got = append(got, fmt.Sprintf("%s %d", d.Name, d.Packages))
	}
	if want := []string{"github.com/a/b 2", "github.com/z/z 1"}; !slices.Equal(got, want) || m.Packages.Dependencies.Count != 2 {
		t.Errorf("dependencies %q (%d), want %q", got, m.Packages.Dependencies.Count, want)
	}
	text := cachedMap(t, repo(t, files))("map").stdout
	if !strings.Contains(text, "  dependencies: 2; most used: github.com/a/b 2, github.com/z/z 1\n") {
		t.Errorf("text lacks the dependencies line:\n%s", text)
	}
}

func TestMapDuplicates(t *testing.T) {
	body := func(name, a, b string) string {
		return "func " + name + "(" + a + ", " + b + " int) int {\n\tx := " + a + " + " + b + "\n\ty := x * 2\n\tif y > 10 {\n\t\ty = y - 1\n\t}\n" +
			"\tfor i := 0; i < y; i++ {\n\t\tx += i\n\t}\n\treturn x + y\n}\n"
	}
	other := "func Other(a, b int) int {\n\tx := a + b\n\ty := x * 2\n\tif y > 10 {\n\t\ty = y - 1\n\t}\n\twhile := 0\n\tfor i := 0; i < y; i++ {\n\t\tx -= i\n\t\twhile++\n\t}\n\treturn x - y + while\n}\n"
	small := "func Get(a int) int { return a }\n"
	testcases := []struct {
		name   string
		files  files
		groups int
		funcs  int
		first  []string
	}{
		{"same structure under other names and files", files{"a/a.go": "package a\n\n" + body("One", "p", "q") + body("Two", "r", "s"), "b/b.go": "package b\n\n" + body("Three", "m", "n")}, 1, 3,
			[]string{"a/a.go#One", "a/a.go#Two", "b/b.go#Three"}},
		{"a different structure is no copy", files{"a/a.go": "package a\n\n" + body("One", "p", "q") + other}, 0, 0, nil},
		{"small bodies are not compared", files{"a/a.go": "package a\n\n" + small + strings.ReplaceAll(small, "Get", "Get2")}, 0, 0, nil},
		{"tests and auxiliary directories are left out", files{"a/a.go": "package a\n\n" + body("One", "p", "q"), "a/a_test.go": "package a\n\n" + body("T", "p", "q"), "a/testdata/x.go": "package x\n\n" + body("X", "p", "q")}, 0, 0, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			exec := cachedMap(t, repo(t, tc.files))
			d := mapOf(t, exec).Duplicates
			if tc.groups == 0 {
				if d != nil {
					t.Fatalf("unexpected duplicates %+v", *d)
				}
				return
			}
			if d == nil || d.Groups != tc.groups || d.Functions != tc.funcs || len(d.Largest) != 1 || !slices.Equal(d.Largest[0].Refs, tc.first) {
				t.Fatalf("got %+v, want %d groups, %d functions, refs %q", d, tc.groups, tc.funcs, tc.first)
			}
			want := "duplicates:\n  1 group, 3 functions\n  largest: " + strings.Join(tc.first, ", ") + " (3 copies)\n"
			if text := exec("map").stdout; !strings.Contains(text, want) {
				t.Errorf("text lacks %q:\n%s", want, text)
			}
		})
	}
}
