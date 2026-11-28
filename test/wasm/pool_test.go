package wasm_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/lang/core"
	"github.com/scoutbin/explore/internal/lang/golang"
	"github.com/scoutbin/explore/internal/lang/python"
	"github.com/scoutbin/explore/internal/wasm"
)

var goSource = []byte("package p\n\nfunc F() {}\n")

func goPool(t testing.TB, opts ...wasm.PoolOption) *wasm.Pool {
	t.Helper()
	p := wasm.NewPool(newRuntime(t), wasm.NewModule(core.Wasm), wasm.NewModule(golang.Wasm), golang.Symbol, opts...)
	t.Cleanup(func() { p.Close(context.Background()) })
	return p
}

func parseOnce(ctx context.Context, p *wasm.Pool) error {
	inst, err := p.Get(ctx)
	if err != nil {
		return err
	}
	defer p.Put(ctx, inst)
	tree, err := inst.Parse(ctx, goSource)
	if err != nil {
		return err
	}
	return tree.Close(ctx)
}

func TestPoolNeverExceedsCap(t *testing.T) {
	testcases := []struct {
		name       string
		max        int
		goroutines int
	}{
		{"single instance", 1, 6},
		{"fewer instances than callers", 3, 12},
		{"more instances than callers", 8, 4},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			p := goPool(t, wasm.WithMaxInstances(tc.max))
			var inUse, peak atomic.Int32
			var wg sync.WaitGroup
			errs := make(chan error, tc.goroutines)
			for range tc.goroutines {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for range 5 {
						inst, err := p.Get(ctx)
						if err != nil {
							errs <- err
							return
						}
						n := inUse.Add(1)
						for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
						}
						tree, err := inst.Parse(ctx, goSource)
						if err == nil {
							err = tree.Close(ctx)
						}
						inUse.Add(-1)
						p.Put(ctx, inst)
						if err != nil {
							errs <- err
							return
						}
					}
				}()
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				t.Error(err)
			}
			if got := int(peak.Load()); got > tc.max {
				t.Fatalf("peak instances in use = %d, want at most %d", got, tc.max)
			}
		})
	}
}

func TestPoolDiscardsBrokenInstance(t *testing.T) {
	ctx := context.Background()
	p := goPool(t, wasm.WithMaxInstances(1))
	broken, err := p.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := broken.Parse(cancelled, goSource); !errors.Is(err, wasm.ErrBroken) {
		t.Fatalf("parse with a cancelled ctx: err = %v, want ErrBroken", err)
	}
	p.Put(ctx, broken)

	next, err := p.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Put(ctx, next)
	if next == broken {
		t.Fatal("pool handed out a broken instance again")
	}
	if _, err := next.Parse(ctx, goSource); err != nil {
		t.Fatalf("replacement instance: %v", err)
	}
}

func TestPoolReusesHealthyInstance(t *testing.T) {
	ctx := context.Background()
	p := goPool(t)
	first, err := p.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p.Put(ctx, first)
	second, err := p.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Put(ctx, second)
	if first != second {
		t.Fatal("idle instance was not reused")
	}
}

func TestPoolGetBlocksAtCap(t *testing.T) {
	testcases := []struct {
		name    string
		release func(p *wasm.Pool, held *wasm.Instance, cancel context.CancelFunc)
		wantErr error
	}{
		{"ctx cancel", func(_ *wasm.Pool, _ *wasm.Instance, cancel context.CancelFunc) { cancel() }, context.Canceled},
		{"put frees a slot", func(p *wasm.Pool, held *wasm.Instance, _ context.CancelFunc) { p.Put(context.Background(), held) }, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			p := goPool(t, wasm.WithMaxInstances(1))
			held, err := p.Get(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			type result struct {
				inst *wasm.Instance
				err  error
			}
			got := make(chan result, 1)
			go func() {
				inst, err := p.Get(ctx)
				got <- result{inst, err}
			}()
			select {
			case <-got:
				t.Fatal("Get returned while the pool was at its cap")
			case <-time.After(100 * time.Millisecond):
			}
			tc.release(p, held, cancel)
			select {
			case r := <-got:
				if !errors.Is(r.err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", r.err, tc.wantErr)
				}
				if r.inst != nil {
					p.Put(context.Background(), r.inst)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("blocked Get did not return")
			}
			if tc.wantErr != nil {
				p.Put(context.Background(), held)
			}
		})
	}
}

func TestPoolParseTimeout(t *testing.T) {
	ctx := context.Background()
	p := goPool(t, wasm.WithParseTimeout(time.Nanosecond))
	inst, err := p.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Put(ctx, inst)
	if _, err := inst.Parse(ctx, goSource); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
}

func TestPoolCompilesLazilyOnce(t *testing.T) {
	ctx := context.Background()
	rt := newRuntime(t)
	var mu sync.Mutex
	var compiled []string
	hook := wasm.WithCompileHook(func(symbol string) {
		mu.Lock()
		defer mu.Unlock()
		compiled = append(compiled, symbol)
	})
	sharedCore := wasm.NewModule(core.Wasm)
	goPool := wasm.NewPool(rt, sharedCore, wasm.NewModule(golang.Wasm), golang.Symbol, hook)
	pyPool := wasm.NewPool(rt, sharedCore, wasm.NewModule(python.Wasm), python.Symbol, hook)
	defer goPool.Close(ctx)
	defer pyPool.Close(ctx)

	for range 3 {
		if err := parseOnce(ctx, goPool); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{golang.Symbol}; !slices.Equal(compiled, want) {
		t.Fatalf("compiled = %v, want %v: python was never requested", compiled, want)
	}
}

func TestPoolCachesCompileError(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	p := wasm.NewPool(newRuntime(t), wasm.NewModule(core.Wasm), wasm.NewModule([]byte("not gzip")), "tree_sitter_bad",
		wasm.WithCompileHook(func(string) { calls.Add(1) }))
	defer p.Close(ctx)

	var first error
	for i := range 3 {
		_, err := p.Get(ctx)
		if err == nil {
			t.Fatal("Get succeeded for a module that cannot be decompressed")
		}
		if i == 0 {
			first = err
		} else if err != first {
			t.Fatalf("err = %v, want the cached %v", err, first)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("compile attempts = %d, want 1", calls.Load())
	}
}

func TestPoolClosed(t *testing.T) {
	ctx := context.Background()
	p := goPool(t)
	inst, err := p.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Close(ctx); err != nil {
		t.Fatal(err)
	}
	p.Put(ctx, inst)
	if _, err := p.Get(ctx); !errors.Is(err, wasm.ErrPoolClosed) {
		t.Fatalf("err = %v, want ErrPoolClosed", err)
	}
	if _, err := inst.Parse(ctx, goSource); !errors.Is(err, wasm.ErrBroken) {
		t.Fatalf("instance put after Close: err = %v, want it closed", err)
	}
}
