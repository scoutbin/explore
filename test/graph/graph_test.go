package graph_test

import (
	"math"
	"slices"
	"testing"

	"github.com/scoutbin/explore/internal/graph"
)

// edgesOf returns the resolved imports as "from > to" lines.
func edgesOf(nodes []graph.Node, mods []graph.Module) []string {
	var out []string
	for i, tos := range graph.Edges(nodes, mods) {
		for _, j := range tos {
			out = append(out, nodes[i].Path+" > "+nodes[j].Path)
		}
	}
	return out
}

func node(path, lang string, imports ...string) graph.Node {
	return graph.Node{Path: path, Lang: lang, Imports: imports}
}

func TestEdges(t *testing.T) {
	testcases := []struct {
		name  string
		nodes []graph.Node
		mods  []graph.Module
		want  []string
	}{
		{
			name: "go package is every non-test file of its directory",
			nodes: []graph.Node{
				node("main.go", "go", "example.com/m/pkg", "fmt", "example.com/other/pkg"),
				node("pkg/a.go", "go"), node("pkg/b.go", "go"), node("pkg/b_test.go", "go"),
			},
			mods: []graph.Module{{Kind: "go", Name: "example.com/m"}},
			want: []string{"main.go > pkg/a.go", "main.go > pkg/b.go"},
		},
		{
			name: "go module in a subdirectory and the module root package",
			nodes: []graph.Node{
				node("svc/cmd/main.go", "go", "example.com/svc", "example.com/svc/lib"),
				node("svc/root.go", "go"), node("svc/lib/l.go", "go"),
			},
			mods: []graph.Module{{Kind: "go", Name: "example.com/svc", Dir: "svc"}},
			want: []string{"svc/cmd/main.go > svc/root.go", "svc/cmd/main.go > svc/lib/l.go"},
		},
		{
			name: "go import of itself and twice is dropped",
			nodes: []graph.Node{
				node("a.go", "go", "example.com/m", "example.com/m"),
				node("b.go", "go", "example.com/m"),
			},
			mods: []graph.Module{{Kind: "go", Name: "example.com/m"}},
			want: []string{"a.go > b.go", "b.go > a.go"},
		},
		{
			name: "script relative imports find extensions, indexes and emitted sources",
			nodes: []graph.Node{
				node("src/app.ts", "typescript", "./util", "./lib", "./gen.js", "../top", "react"),
				node("src/util.ts", "typescript"), node("src/lib/index.ts", "typescript"),
				node("src/gen.ts", "typescript"), node("top.js", "javascript"),
			},
			want: []string{"src/app.ts > src/gen.ts", "src/app.ts > src/lib/index.ts", "src/app.ts > src/util.ts", "src/app.ts > top.js"},
		},
		{
			name: "script workspace package by name, main and subpath",
			nodes: []graph.Node{
				node("app/index.js", "javascript", "@org/lib", "@org/lib/util", "@org/none"),
				node("lib/src/main.js", "javascript"), node("lib/util.js", "javascript"),
			},
			mods: []graph.Module{{Kind: "node", Name: "@org/lib", Dir: "lib", Main: "src/main.js"}},
			want: []string{"app/index.js > lib/src/main.js", "app/index.js > lib/util.js"},
		},
		{
			name: "python absolute, relative and src layout",
			nodes: []graph.Node{
				node("pkg/cli.py", "python", "pkg.core", ".helpers", "..up", "os"),
				node("pkg/core.py", "python"), node("pkg/helpers.py", "python"), node("up.py", "python"),
				node("src/lib/__init__.py", "python"), node("tool.py", "python", "lib"),
			},
			want: []string{"pkg/cli.py > pkg/core.py", "pkg/cli.py > pkg/helpers.py", "pkg/cli.py > up.py", "tool.py > src/lib/__init__.py"},
		},
		{
			name: "rust crate, self, super and workspace crates",
			nodes: []graph.Node{
				node("c/src/lib.rs", "rust", "crate::a::Item", "self::none"),
				node("c/src/a.rs", "rust", "super::b"),
				node("c/src/b.rs", "rust", "other::thing"),
				node("o/src/lib.rs", "rust"),
			},
			mods: []graph.Module{{Kind: "rust", Name: "c", Dir: "c"}, {Kind: "rust", Name: "other", Dir: "o"}},
			want: []string{"c/src/lib.rs > c/src/a.rs", "c/src/a.rs > c/src/b.rs", "c/src/b.rs > o/src/lib.rs"},
		},
		{
			name: "java class by path, trailing member dropped",
			nodes: []graph.Node{
				node("src/main/java/com/x/App.java", "java", "com.x.util.Strings", "com.x.util.Strings.join", "java.util.List"),
				node("src/main/java/com/x/util/Strings.java", "java"),
			},
			want: []string{"src/main/java/com/x/App.java > src/main/java/com/x/util/Strings.java"},
		},
		{
			name: "shell source next to the script and from the root, never expanded words",
			nodes: []graph.Node{
				node("scripts/run.sh", "bash", "lib.sh", "scripts/lib.sh", "$DIR/x.sh", "/etc/profile", "~/x.sh"),
				node("scripts/lib.sh", "bash"),
			},
			want: []string{"scripts/run.sh > scripts/lib.sh"},
		},
		{
			name: "imports of a language with no rules resolve to nothing",
			nodes: []graph.Node{
				node("A.cs", "csharp", "B"), node("B.cs", "csharp"),
			},
		},
		{
			name: "an import cannot leave the file set",
			nodes: []graph.Node{
				node("src/a.ts", "typescript", "../../../etc/passwd", "./../../x"),
			},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := edgesOf(tc.nodes, tc.mods)
			slices.Sort(got)
			want := slices.Clone(tc.want)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("got  %q\nwant %q", got, want)
			}
		})
	}
}

func TestRank(t *testing.T) {
	testcases := []struct {
		name string
		out  [][]int
		// order lists the nodes from the highest rank down.
		order []int
	}{
		{"most linked first", [][]int{{2}, {2}, {}}, []int{2}},
		{"rank flows through links", [][]int{{1}, {2}, {3}, {}}, []int{3, 2, 1, 0}},
		{"cycle is level", [][]int{{1}, {2}, {0}}, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			score := graph.Rank(tc.out)
			sum := 0.0
			for _, s := range score {
				sum += s
			}
			if math.Abs(sum-1) > 1e-9 {
				t.Errorf("scores sum to %v, want 1", sum)
			}
			for i := 1; i < len(tc.order); i++ {
				if score[tc.order[i-1]] <= score[tc.order[i]] {
					t.Errorf("node %d does not rank above node %d: %v", tc.order[i-1], tc.order[i], score)
				}
			}
			if len(tc.order) == 1 {
				for i, s := range score {
					if i != tc.order[0] && s >= score[tc.order[0]] {
						t.Errorf("node %d does not rank above node %d: %v", tc.order[0], i, score)
					}
				}
			}
			if tc.order == nil && graph.Quantize(score[0]) != graph.Quantize(score[1]) {
				t.Errorf("a cycle is not level: %v", score)
			}
		})
	}
	if graph.Rank(nil) != nil {
		t.Error("an empty graph has scores")
	}
}

func TestRankIsRepeatable(t *testing.T) {
	out := [][]int{{1, 2}, {2}, {0, 3}, {}, {3}}
	first := graph.Rank(out)
	if again := graph.Rank(out); !slices.Equal(first, again) {
		t.Fatalf("ranks differ between runs: %v %v", first, again)
	}
}
