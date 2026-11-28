package wasm

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"
	"time"
)

// DefaultParseTimeout is the time limit of one parse.
const DefaultParseTimeout = 2 * time.Second

// ErrPoolClosed is returned by Get after Close.
var ErrPoolClosed = errors.New("wasm pool is closed")

// Module is an embedded, gzipped WebAssembly module that is decompressed on first use.
// Share one Module between the pools that need it, such as the core.
type Module struct {
	gz   []byte
	once sync.Once
	raw  []byte
	err  error
}

func NewModule(gz []byte) *Module { return &Module{gz: gz} }

func (m *Module) bytes() ([]byte, error) {
	m.once.Do(func() {
		r, err := gzip.NewReader(bytes.NewReader(m.gz))
		if err != nil {
			m.err = err
			return
		}
		m.raw, m.err = io.ReadAll(r)
	})
	return m.raw, m.err
}

type poolConfig struct {
	max          int
	parseTimeout time.Duration
	onCompile    func(symbol string)
}

// PoolOption configures a Pool.
type PoolOption func(*poolConfig)

// WithMaxInstances caps the instances of the pool, idle and in use. The default is
// runtime.NumCPU().
func WithMaxInstances(n int) PoolOption {
	return func(c *poolConfig) { c.max = n }
}

// WithParseTimeout sets the time limit of one parse. The default is DefaultParseTimeout.
func WithParseTimeout(d time.Duration) PoolOption {
	return func(c *poolConfig) { c.parseTimeout = d }
}

// WithCompileHook calls f with the grammar symbol when the pool first compiles its
// modules.
func WithCompileHook(f func(symbol string)) PoolOption {
	return func(c *poolConfig) { c.onCompile = f }
}

// Pool hands out instances of one grammar. The modules are compiled on the first Get,
// once, and a compile failure is returned by every later Get.
type Pool struct {
	rt           *Runtime
	core, side   *Module
	symbol       string
	parseTimeout time.Duration
	onCompile    func(string)

	compile sync.Once
	rawCore []byte
	rawSide []byte
	err     error

	slots chan struct{} // one token per instance in use
	mu    sync.Mutex
	idle  []*Instance
	done  bool
}

// NewPool returns a pool of instances of the grammar in side, which exports symbol, on
// top of core.
func NewPool(rt *Runtime, core, side *Module, symbol string, opts ...PoolOption) *Pool {
	c := poolConfig{max: runtime.NumCPU(), parseTimeout: DefaultParseTimeout}
	for _, opt := range opts {
		opt(&c)
	}
	return &Pool{
		rt: rt, core: core, side: side, symbol: symbol,
		parseTimeout: c.parseTimeout,
		onCompile:    c.onCompile,
		slots:        make(chan struct{}, max(c.max, 1)),
	}
}

func (p *Pool) prepare(ctx context.Context) error {
	p.compile.Do(func() {
		if p.onCompile != nil {
			p.onCompile(p.symbol)
		}
		// The result is cached for every caller, so it must not depend on this caller's ctx.
		ctx := context.WithoutCancel(ctx)
		if p.rawCore, p.err = p.core.bytes(); p.err != nil {
			p.err = fmt.Errorf("core: %w", p.err)
			return
		}
		if p.rawSide, p.err = p.side.bytes(); p.err != nil {
			p.err = fmt.Errorf("%s: %w", p.symbol, p.err)
			return
		}
		if _, p.err = p.rt.compile(ctx, p.rawCore); p.err != nil {
			p.err = fmt.Errorf("compile core: %w", p.err)
			return
		}
		if _, p.err = p.rt.compile(ctx, p.rawSide); p.err != nil {
			p.err = fmt.Errorf("compile %s: %w", p.symbol, p.err)
		}
	})
	return p.err
}

// Get returns an idle instance or links a new one. At the cap it waits for a Put or
// for ctx to end. Give every instance back with Put.
func (p *Pool) Get(ctx context.Context) (*Instance, error) {
	if err := p.prepare(ctx); err != nil {
		return nil, err
	}
	select {
	case p.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	p.mu.Lock()
	if p.done {
		p.mu.Unlock()
		<-p.slots
		return nil, ErrPoolClosed
	}
	if n := len(p.idle); n > 0 {
		inst := p.idle[n-1]
		p.idle = p.idle[:n-1]
		p.mu.Unlock()
		return inst, nil
	}
	p.mu.Unlock()
	inst, err := Link(ctx, p.rt, p.rawCore, p.rawSide, p.symbol)
	if err != nil {
		<-p.slots
		return nil, err
	}
	inst.parseTimeout = p.parseTimeout
	return inst, nil
}

// Put gives inst back. A broken instance, or any instance of a closed pool, is closed
// instead of kept.
func (p *Pool) Put(ctx context.Context, inst *Instance) {
	p.mu.Lock()
	keep := inst.broken == nil && !p.done
	if keep {
		p.idle = append(p.idle, inst)
	}
	p.mu.Unlock()
	if !keep {
		inst.Close(ctx)
	}
	<-p.slots
}

// Close closes the idle instances. Instances in use are closed when they are put back.
func (p *Pool) Close(ctx context.Context) error {
	p.mu.Lock()
	idle := p.idle
	p.idle, p.done = nil, true
	p.mu.Unlock()
	var errs []error
	for _, inst := range idle {
		errs = append(errs, inst.Close(ctx))
	}
	return errors.Join(errs...)
}
