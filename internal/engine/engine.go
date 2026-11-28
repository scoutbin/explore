// Package engine parses files with the embedded grammars. It owns one wasm
// runtime and a pool per language, created when the language is first used.
package engine

import (
	"context"
	"errors"
	"sync"

	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/lang/core"
	"github.com/scoutbin/explore/internal/shape"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/wasm"
)

// Engine extracts the symbols of files. It is safe for concurrent use.
type Engine struct {
	rt   *wasm.Runtime
	core *wasm.Module

	mu    sync.Mutex
	pools map[string]*wasm.Pool
}

// New returns an engine. Close it when done. A compiledDir keeps compiled
// grammars between calls and must be private to the current user. Empty means
// compile in memory.
func New(ctx context.Context, compiledDir string) *Engine {
	var opts []wasm.Option
	if compiledDir != "" {
		opts = append(opts, wasm.WithCompilationCacheDir(compiledDir))
	}
	return &Engine{
		rt:    wasm.NewRuntime(ctx, opts...),
		core:  wasm.NewModule(core.Wasm),
		pools: map[string]*wasm.Pool{},
	}
}

// Extract parses src as language l. An error means the file could not be
// parsed, for example because it hit the time or memory limit.
func (e *Engine) Extract(ctx context.Context, l lang.Language, src []byte) (symbols.File, error) {
	pool := e.pool(l)
	inst, err := pool.Get(ctx)
	if err != nil {
		return symbols.File{}, err
	}
	defer pool.Put(ctx, inst)
	return symbols.Extract(ctx, inst, l, src)
}

// Snippet parses src as language l and returns its shape, see symbols.Snippet.
func (e *Engine) Snippet(ctx context.Context, l lang.Language, src []byte) (shape.Shape, bool, error) {
	pool := e.pool(l)
	inst, err := pool.Get(ctx)
	if err != nil {
		return shape.Shape{}, false, err
	}
	defer pool.Put(ctx, inst)
	return symbols.Snippet(ctx, inst, l, src)
}

func (e *Engine) pool(l lang.Language) *wasm.Pool {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, ok := e.pools[l.ID]
	if !ok {
		p = wasm.NewPool(e.rt, e.core, wasm.NewModule(l.Wasm), l.Symbol)
		e.pools[l.ID] = p
	}
	return p
}

// Close releases every pool and the runtime.
func (e *Engine) Close(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var errs []error
	for _, p := range e.pools {
		errs = append(errs, p.Close(ctx))
	}
	errs = append(errs, e.rt.Close(ctx))
	return errors.Join(errs...)
}
