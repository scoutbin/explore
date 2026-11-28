package symbols_test

import (
	"context"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/lang/core"
	"github.com/scoutbin/explore/internal/shape"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/wasm"
)

// shapesOf returns the shape of every callable symbol of src by name.
func shapesOf(t *testing.T, rt *wasm.Runtime, id, src string) map[string]shape.Shape {
	t.Helper()
	l, _ := lang.ByID(id)
	out := map[string]shape.Shape{}
	for _, s := range extract(t, rt, l, []byte(src)).Symbols {
		if s.Kind.Callable() {
			out[s.Name] = s.Shape
		}
	}
	return out
}

func TestBodyShape(t *testing.T) {
	testcases := []struct {
		name string
		lang string
		src  string
		// same lists pairs of functions with one shape, differ pairs of functions with two.
		same, differ [][2]string
		empty        []string
	}{
		{
			name: "go",
			lang: "go",
			src: `package p

// Add adds.
func Add(x, y int) int { return x + y }

func sumTwo(p, q int) int {
	// a comment changes nothing
	return p + q
}

func sub(x, y int) int { return x - y }

func twice(x int) int { return x + x }

func (s *S) Plus(a, b int) int { return a + b }

func declared(x int) int

func empty() {}
`,
			same:   [][2]string{{"Add", "sumTwo"}, {"Add", "Plus"}},
			differ: [][2]string{{"Add", "sub"}, {"Add", "twice"}},
			empty:  []string{"declared", "empty"},
		},
		{
			name: "python",
			lang: "python",
			src: `def add(x, y):
    return x + y

def total(first, second):
    # a comment changes nothing
    return first + second

def sub(x, y):
    return x - y

def twice(x):
    return x + x
`,
			same:   [][2]string{{"add", "total"}},
			differ: [][2]string{{"add", "sub"}, {"add", "twice"}},
		},
		{
			name: "typescript",
			lang: "typescript",
			src: `function add(x: number, y: number): number { return x + y; }
function total(a: number, b: number): number { return a + b; }
function sub(x: number, y: number): number { return x - y; }
`,
			same:   [][2]string{{"add", "total"}},
			differ: [][2]string{{"add", "sub"}},
		},
	}
	rt := newRuntime(t)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := shapesOf(t, rt, tc.lang, tc.src)
			for _, p := range tc.same {
				a, b := got[p[0]], got[p[1]]
				if a.Size == 0 || a.Whole != b.Whole || a.Size != b.Size {
					t.Errorf("%s and %s: %+v and %+v, want one shape", p[0], p[1], a, b)
				}
			}
			for _, p := range tc.differ {
				if a, b := got[p[0]], got[p[1]]; a.Whole == b.Whole {
					t.Errorf("%s and %s have one shape: %+v", p[0], p[1], a)
				}
			}
			for _, name := range tc.empty {
				if s, ok := got[name]; !ok || s.Size != 0 {
					t.Errorf("%s: %+v, %v, want a symbol without a shape", name, s, ok)
				}
			}
		})
	}
}

func TestSnippetShape(t *testing.T) {
	testcases := []struct {
		name string
		lang string
		src  string
		// want is a function of the same shape.
		fixture string
		want    string
		ok      bool
	}{
		{"function", "go", "package p\nfunc F(a, b int) int { return a + b }", "package p\nfunc Add(x, y int) int { return x + y }", "Add", true},
		{"statements are not a function", "go", "package p\nreturn a + b", "", "", false},
		{"syntax error", "go", "package p\nfunc F( { return }", "", "", false},
		{"no function", "go", "package p\nvar x = 1", "", "", false},
		{"python function", "python", "def f(p, q):\n    return p + q\n", "def add(x, y):\n    return x + y\n", "add", true},
	}
	rt := newRuntime(t)
	ctx := context.Background()
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			l, _ := lang.ByID(tc.lang)
			pool := wasm.NewPool(rt, wasm.NewModule(core.Wasm), wasm.NewModule(l.Wasm), l.Symbol)
			defer pool.Close(ctx)
			inst, err := pool.Get(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Put(ctx, inst)
			got, ok, err := symbols.Snippet(ctx, inst, l, []byte(tc.src))
			if err != nil || ok != tc.ok {
				t.Fatalf("ok = %v, %v, want %v", ok, err, tc.ok)
			}
			if !ok {
				return
			}
			if want := shapesOf(t, rt, tc.lang, tc.fixture)[tc.want]; got.Whole != want.Whole || got.Size != want.Size {
				t.Fatalf("snippet %+v, function %+v, want one shape", got, want)
			}
		})
	}
}

func TestBodyShapeOfAHugeFunction(t *testing.T) {
	rt := newRuntime(t)
	body := strings.Repeat("\tx = f(x, 1)\n", 20000)
	got := shapesOf(t, rt, "go", "package p\n\nfunc big(x int) int {\n"+body+"\treturn x\n}\n\nfunc small(x int) int {\n"+body[:len(body)/2]+"\treturn x\n}\n")
	if got["big"].Size <= got["small"].Size || got["small"].Size < 100000 || len(got["big"].Grams) > shape.MaxGrams {
		t.Fatalf("big %d tokens with %d grams, small %d tokens", got["big"].Size, len(got["big"].Grams), got["small"].Size)
	}
}
