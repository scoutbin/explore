// Package wasm runs tree-sitter grammars inside wazero: a core module with the
// tree-sitter API and one side module per grammar, linked at load time.
package wasm

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/tetratelabs/wazero"
)

const defaultMemoryPages = 4096 // 256 MiB

type config struct {
	memoryPages uint32
	cacheDir    string
}

// Option configures a Runtime.
type Option func(*config)

// WithMemoryLimitPages caps the linear memory of every instance, in 64 KiB pages.
func WithMemoryLimitPages(pages uint32) Option {
	return func(c *config) { c.memoryPages = pages }
}

// WithCompilationCacheDir makes the runtime keep compiled code in dir, which
// must be private to the current user: the code is loaded and run as it is. A
// directory that cannot be used leaves the runtime compiling in memory.
func WithCompilationCacheDir(dir string) Option {
	return func(c *config) { c.cacheDir = dir }
}

// Runtime owns the compiled modules shared by its instances. It has no host
// modules and no WASI, so guest code can only touch its own memory.
type Runtime struct {
	rt       wazero.Runtime
	cache    wazero.CompilationCache
	cacheDir string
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
	r := &Runtime{compiled: map[[sha256.Size]byte]wazero.CompiledModule{}}
	if c.cacheDir != "" {
		if cache, err := wazero.NewCompilationCacheWithDir(c.cacheDir); err == nil {
			r.cache, r.cacheDir = cache, c.cacheDir
			cfg = cfg.WithCompilationCache(cache)
		}
	}
	r.rt = wazero.NewRuntimeWithConfig(ctx, cfg)
	return r
}

func (r *Runtime) Close(ctx context.Context) error {
	err := r.rt.Close(ctx)
	if r.cache != nil {
		return errors.Join(err, r.cache.Close(ctx))
	}
	return err
}

// compile returns the compiled form of module, compiling each distinct module once.
func (r *Runtime) compile(ctx context.Context, module []byte) (wazero.CompiledModule, error) {
	key := sha256.Sum256(module)
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.compiled[key]; ok {
		return c, nil
	}
	c, err := r.build(ctx, module)
	if err != nil {
		return nil, err
	}
	r.compiled[key] = c
	return c, nil
}

// build compiles module, through the cache when there is one. When that fails
// the cache is made again and the compile is tried once more, because wazero
// reports a file it cannot read, or a directory that is gone, as a failure
// instead of compiling and replacing it.
func (r *Runtime) build(ctx context.Context, module []byte) (wazero.CompiledModule, error) {
	c, err := r.rt.CompileModule(ctx, module)
	if err != nil && r.cache != nil {
		r.resetCache(ctx)
		c, err = r.rt.CompileModule(ctx, module)
	}
	return c, err
}

// resetCache removes the compiled code files and makes the directories wazero
// writes into again, which it makes only when the cache is created.
func (r *Runtime) resetCache(ctx context.Context) {
	filepath.WalkDir(r.cacheDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			os.Remove(p)
		}
		return nil
	})
	if c, err := wazero.NewCompilationCacheWithDir(r.cacheDir); err == nil {
		c.Close(ctx)
	}
}
