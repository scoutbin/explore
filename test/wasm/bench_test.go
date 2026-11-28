package wasm_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/tetratelabs/wazero"

	"github.com/scoutbin/explore/internal/lang/bash"
	"github.com/scoutbin/explore/internal/lang/core"
	"github.com/scoutbin/explore/internal/lang/csharp"
	"github.com/scoutbin/explore/internal/lang/golang"
	"github.com/scoutbin/explore/internal/lang/java"
	"github.com/scoutbin/explore/internal/lang/javascript"
	"github.com/scoutbin/explore/internal/lang/python"
	"github.com/scoutbin/explore/internal/lang/rust"
	"github.com/scoutbin/explore/internal/lang/typescript"
	"github.com/scoutbin/explore/internal/wasm"
)

const (
	inputBytes  = 100 << 10
	memoryCycle = 1000
)

// repeatFrom marks where a sample's repeatable part starts: a Go package clause is
// only valid once, at the top of a file.
var repeatFrom = map[string]string{"go": "// Pi is"}

type opener func(ctx context.Context, rt *wasm.Runtime) (*wasm.Instance, error)

// opens returns a function that opens one instance of lang, with the modules read up front.
func opens(b testing.TB, lang string) opener {
	b.Helper()
	coreModule, side := gunzip(b, core.Wasm), sideModule(b, lang)
	return func(ctx context.Context, rt *wasm.Runtime) (*wasm.Instance, error) {
		return wasm.Link(ctx, rt, coreModule, side, shipped[lang].symbol)
	}
}

// input repeats a language's oracle sample until it is about inputBytes long.
func input(b testing.TB, lang string) []byte {
	b.Helper()
	sample, _, _ := fixture(b, lang)
	unit := sample
	if marker, ok := repeatFrom[lang]; ok {
		unit = sample[bytes.Index(sample, []byte(marker)):]
	}
	out := append([]byte(nil), sample...)
	for len(out) < inputBytes {
		out = append(out, '\n')
		out = append(out, unit...)
	}
	return out
}

// workload holds what one scan of a file needs: an instance, a query and the source.
type workload struct {
	inst  *wasm.Instance
	query *wasm.Query
	src   []byte
}

func newWorkload(ctx context.Context, b *testing.B, open opener, rt *wasm.Runtime, lang string) workload {
	b.Helper()
	inst, err := open(ctx, rt)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { inst.Close(context.Background()) })
	_, tags, _ := fixture(b, lang)
	query, err := inst.NewQuery(ctx, tags)
	if err != nil {
		b.Fatal(err)
	}
	return workload{inst, query, input(b, lang)}
}

func (w workload) parse(ctx context.Context, b *testing.B) *wasm.Tree {
	tree, err := w.inst.Parse(ctx, w.src)
	if err != nil {
		b.Fatal(err)
	}
	return tree
}

func (w workload) captures(ctx context.Context, b *testing.B, tree *wasm.Tree) {
	if _, err := w.inst.Captures(ctx, tree, w.query); err != nil {
		b.Fatal(err)
	}
}

// run is a parse, a query run and the cleanup.
func (w workload) run(ctx context.Context, b *testing.B) {
	tree := w.parse(ctx, b)
	w.captures(ctx, b, tree)
	if err := tree.Close(ctx); err != nil {
		b.Fatal(err)
	}
}

// BenchmarkCompile is a cold compile with no cache. "linked" is the core plus the side module.
func BenchmarkCompile(b *testing.B) {
	testcases := []struct {
		name    string
		modules func(b testing.TB, lang string) [][]byte
	}{
		{"core", func(b testing.TB, _ string) [][]byte { return [][]byte{gunzip(b, core.Wasm)} }},
		{"side", func(b testing.TB, lang string) [][]byte { return [][]byte{sideModule(b, lang)} }},
		{"linked", func(b testing.TB, lang string) [][]byte {
			return [][]byte{gunzip(b, core.Wasm), sideModule(b, lang)}
		}},
	}
	ctx := context.Background()
	for _, tc := range testcases {
		for _, lang := range langs {
			if tc.name == "core" && lang != langs[0] {
				continue
			}
			b.Run(tc.name+"/"+lang, func(b *testing.B) {
				modules := tc.modules(b, lang)
				b.ReportAllocs()
				for b.Loop() {
					rt := wazero.NewRuntime(ctx)
					for _, m := range modules {
						if _, err := rt.CompileModule(ctx, m); err != nil {
							b.Fatal(err)
						}
					}
					rt.Close(ctx)
				}
			})
		}
	}
}

// BenchmarkInstantiate is the cost of one pool member when the modules are already compiled.
func BenchmarkInstantiate(b *testing.B) {
	ctx := context.Background()
	for _, lang := range langs {
		b.Run(lang, func(b *testing.B) {
			open := opens(b, lang)
			rt := newRuntime(b)
			warm, err := open(ctx, rt)
			if err != nil {
				b.Fatal(err)
			}
			defer warm.Close(ctx)
			b.ReportAllocs()
			for b.Loop() {
				inst, err := open(ctx, rt)
				if err != nil {
					b.Fatal(err)
				}
				b.StopTimer()
				inst.Close(ctx)
				b.StartTimer()
			}
		})
	}
}

// BenchmarkThroughput is a parse and a query run together, as one scan of a file does it.
func BenchmarkThroughput(b *testing.B) {
	for _, lang := range langs {
		b.Run(lang, func(b *testing.B) {
			ctx := context.Background()
			w := newWorkload(ctx, b, opens(b, lang), newRuntime(b), lang)
			w.run(ctx, b)
			b.SetBytes(int64(len(w.src)))
			b.ReportAllocs()
			for b.Loop() {
				w.run(ctx, b)
			}
		})
	}
}

// BenchmarkParse is the parse alone, to show how much of the throughput it takes.
func BenchmarkParse(b *testing.B) {
	for _, lang := range langs {
		b.Run(lang, func(b *testing.B) {
			ctx := context.Background()
			w := newWorkload(ctx, b, opens(b, lang), newRuntime(b), lang)
			b.SetBytes(int64(len(w.src)))
			b.ReportAllocs()
			for b.Loop() {
				if err := w.parse(ctx, b).Close(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkQuery is the query run alone, on a tree parsed once.
func BenchmarkQuery(b *testing.B) {
	for _, lang := range langs {
		b.Run(lang, func(b *testing.B) {
			ctx := context.Background()
			w := newWorkload(ctx, b, opens(b, lang), newRuntime(b), lang)
			tree := w.parse(ctx, b)
			defer tree.Close(ctx)
			b.SetBytes(int64(len(w.src)))
			b.ReportAllocs()
			for b.Loop() {
				w.captures(ctx, b, tree)
			}
		})
	}
}

// BenchmarkContextOverhead compares a context that can never end with one that can, which
// arms the cancel word for every parse and query run.
func BenchmarkContextOverhead(b *testing.B) {
	testcases := []struct {
		name string
		ctx  func(b *testing.B) context.Context
	}{
		{"uncancellable", func(*testing.B) context.Context { return context.Background() }},
		{"cancellable", func(b *testing.B) context.Context { return b.Context() }},
	}
	for _, lang := range langs {
		for _, tc := range testcases {
			b.Run(lang+"/"+tc.name, func(b *testing.B) {
				ctx := tc.ctx(b)
				w := newWorkload(ctx, b, opens(b, lang), newRuntime(b), lang)
				w.run(ctx, b)
				b.SetBytes(int64(len(w.src)))
				for b.Loop() {
					w.run(ctx, b)
				}
			})
		}
	}
}

// BenchmarkMemory runs memoryCycle parse, query and delete cycles on one instance and
// reports the linear memory size before, after 100 and after all cycles.
func BenchmarkMemory(b *testing.B) {
	for _, lang := range langs {
		b.Run(lang, func(b *testing.B) {
			ctx := context.Background()
			open := opens(b, lang)
			_, tags, _ := fixture(b, lang)
			src := input(b, lang)
			for b.Loop() {
				inst, err := open(ctx, newRuntime(b))
				if err != nil {
					b.Fatal(err)
				}
				pages := map[int]uint32{0: inst.MemoryPages()}
				for cycle := 1; cycle <= memoryCycle; cycle++ {
					tree, err := inst.Parse(ctx, src)
					if err != nil {
						b.Fatal(err)
					}
					query, err := inst.NewQuery(ctx, tags)
					if err != nil {
						b.Fatal(err)
					}
					if _, err := inst.Captures(ctx, tree, query); err != nil {
						b.Fatal(err)
					}
					if err := errJoin(tree.Close(ctx), query.Close(ctx)); err != nil {
						b.Fatal(err)
					}
					if cycle == 1 || cycle == 100 || cycle == memoryCycle {
						pages[cycle] = inst.MemoryPages()
					}
				}
				b.ReportMetric(float64(pages[0]), "pages@0")
				b.ReportMetric(float64(pages[1]), "pages@1")
				b.ReportMetric(float64(pages[100]), "pages@100")
				b.ReportMetric(float64(pages[memoryCycle]), "pages@1000")
				inst.Close(ctx)
			}
		})
	}
}

func errJoin(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// BenchmarkGunzip is the time to unpack the core and the shipped grammars.
func BenchmarkGunzip(b *testing.B) {
	archives := [][]byte{core.Wasm, golang.Wasm, python.Wasm, bash.Wasm, typescript.Wasm, javascript.Wasm, rust.Wasm, java.Wasm, csharp.Wasm}
	var compressed, raw int
	for _, a := range archives {
		compressed += len(a)
		raw += len(gunzip(b, a))
	}
	b.ReportMetric(float64(compressed), "compressed-bytes")
	b.ReportMetric(float64(raw), "raw-bytes")
	b.SetBytes(int64(raw))
	b.ReportAllocs()
	for b.Loop() {
		for _, a := range archives {
			gunzip(b, a)
		}
	}
}

// BenchmarkCompilationCache is a fresh runtime that links the core and one grammar, without a cache and
// with a directory cache that an earlier runtime filled.
func BenchmarkCompilationCache(b *testing.B) {
	ctx := context.Background()
	for _, lang := range langs {
		b.Run(lang+"/cold", func(b *testing.B) {
			open := opens(b, lang)
			b.ReportAllocs()
			for b.Loop() {
				rt := wasm.NewRuntime(ctx)
				inst, err := open(ctx, rt)
				if err != nil {
					b.Fatal(err)
				}
				inst.Close(ctx)
				rt.Close(ctx)
			}
		})
		b.Run(lang+"/dir-cache", func(b *testing.B) {
			open := opens(b, lang)
			dir := b.TempDir()
			fresh := func() {
				cache, err := wazero.NewCompilationCacheWithDir(dir)
				if err != nil {
					b.Fatal(err)
				}
				rt := wasm.NewRuntime(ctx, wasm.WithCompilationCache(cache))
				inst, err := open(ctx, rt)
				if err != nil {
					b.Fatal(err)
				}
				inst.Close(ctx)
				rt.Close(ctx)
				cache.Close(ctx)
			}
			fresh()
			b.ReportAllocs()
			for b.Loop() {
				fresh()
			}
		})
	}
}
