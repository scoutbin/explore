// Package wasm runs tree-sitter grammars inside wazero: a core module with the
// tree-sitter API and one side module per grammar, linked at load time.
package wasm

import (
	"context"
	"crypto/sha256"
	"sync"

	"github.com/tetratelabs/wazero"
)

const defaultMemoryPages = 4096 // 256 MiB

type config struct {
	memoryPages uint32
	cache       wazero.CompilationCache
}

// Option configures a Runtime.
type Option func(*config)

// WithMemoryLimitPages caps the linear memory of every instance, in 64 KiB pages.
func WithMemoryLimitPages(pages uint32) Option {
	return func(c *config) { c.memoryPages = pages }
}

// WithCompilationCache makes the runtime reuse compiled code through cache.
func WithCompilationCache(cache wazero.CompilationCache) Option {
	return func(c *config) { c.cache = cache }
}

// Runtime owns the compiled modules shared by its instances. It has no host
// modules and no WASI, so guest code can only touch its own memory.
type Runtime struct {
	rt       wazero.Runtime
	mu       sync.Mutex
	compiled map[[sha256.Size]byte]wazero.CompiledModule
}

func NewRuntime(ctx context.Context, opts ...Option) *Runtime {
	c := config{memoryPages: defaultMemoryPages}
	for _, opt := range opts {
		opt(&c)
	}
	// The memory buffer must never move: a goroutine writes the cancel word into it
	// while the guest runs, and a write to a stale buffer would be lost.
	cfg := wazero.NewRuntimeConfig().
		WithMemoryLimitPages(c.memoryPages).
		WithMemoryCapacityFromMax(true)
	if c.cache != nil {
		cfg = cfg.WithCompilationCache(c.cache)
	}
	return &Runtime{
		rt:       wazero.NewRuntimeWithConfig(ctx, cfg),
		compiled: map[[sha256.Size]byte]wazero.CompiledModule{},
	}
}

func (r *Runtime) Close(ctx context.Context) error { return r.rt.Close(ctx) }

// compile returns the compiled form of module, compiling each distinct module once.
func (r *Runtime) compile(ctx context.Context, module []byte) (wazero.CompiledModule, error) {
	key := sha256.Sum256(module)
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.compiled[key]; ok {
		return c, nil
	}
	c, err := r.rt.CompileModule(ctx, module)
	if err != nil {
		return nil, err
	}
	r.compiled[key] = c
	return c, nil
}
