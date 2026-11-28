package wasm

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// glueVersion is the version of the explore_* entry points the loader expects.
const glueVersion = 5

var (
	// ErrBroken wraps the first failure of an instance. After a trap, timeout or
	// memory-cap failure the instance state is unknown, so every later call fails
	// and the caller must discard it.
	ErrBroken = errors.New("wasm instance is broken")
	errClosed = fmt.Errorf("%w: closed", ErrBroken)
)

// Instance is one core with one grammar loaded. It is not safe for concurrent use.
type Instance struct {
	mods     []api.Module // in creation order, closed in reverse
	compiled []wazero.CompiledModule
	mem      api.Memory
	fn       glue
	lang     uint32
	cancel   uint32 // address of the word that stops a running parse or query
	broken   error

	parseTimeout time.Duration // zero means Parse is bounded only by its ctx

	captures buffer // reusable output buffer for Captures
	nodes    buffer // reusable output buffer for Nodes

	queries     map[string]*Query // by source, see CachedQuery
	symbolNames map[uint32]string // see SymbolName
}

// buffer is an allocation in the guest that holds records, which a host call
// fills.
type buffer struct{ ptr, cap uint32 }

type glue struct {
	version, cancelWord, abiMin, abiMax, languageABI   api.Function
	alloc, free, tableGrow                             api.Function
	parse, hasError, treeNodes, symbolName, treeDelete api.Function
	queryNew, queryDelete, queryRun                    api.Function
	queryCaptureCount, queryCaptureName                api.Function
	queryPatternCount, queryPatternStart               api.Function
	queryPredicateSteps                                api.Function
	queryStringCount, queryString                      api.Function
}

// Point is a row and a column counted in bytes.
type Point struct{ Row, Col uint32 }

// Capture is one captured node of one query match.
type Capture struct {
	Match     uint32 // index of the match within the run, shared by its captures
	Pattern   uint32
	Index     uint32 // capture index, see Query.CaptureName
	StartByte uint32
	EndByte   uint32
	Start     Point
	End       Point
}

// Node is one node of a tree, in the pre-order of a walk. Depth is 0 for the root.
type Node struct {
	Symbol     uint32 // see SymbolName
	Named      bool
	Depth      uint32
	Start, End uint32 // bytes
}

const (
	captureWords = 9 // uint32 fields of one record written by explore_query_run
	captureBytes = captureWords * 4
	nodeWords    = 5 // uint32 fields of one record written by explore_tree_nodes
	nodeBytes    = nodeWords * 4
	initialCaps  = 256
)

// QueryErrorType is the tree-sitter query error code.
type QueryErrorType uint32

// QueryErrorPredicate is reported by explore for a text predicate that is malformed or
// has a regular expression RE2 cannot compile. The offset is the start of its pattern.
const QueryErrorPredicate QueryErrorType = 7

var queryErrorNames = [...]string{"none", "syntax", "node type", "field", "capture", "structure", "language", "predicate"}

func (t QueryErrorType) String() string {
	if int(t) < len(queryErrorNames) {
		return queryErrorNames[t]
	}
	return fmt.Sprintf("error %d", uint32(t))
}

// QueryError reports where and why a query failed to compile.
type QueryError struct {
	Offset uint32
	Type   QueryErrorType
	Detail string // set for QueryErrorPredicate
}

func (e *QueryError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("query %s error at byte %d: %s", e.Type, e.Offset, e.Detail)
	}
	return fmt.Sprintf("query %s error at byte %d", e.Type, e.Offset)
}

// Tree is a parsed file. It keeps src, which the caller must not change, to evaluate
// the text predicates of queries.
type Tree struct {
	inst *Instance
	ptr  uint32
	src  []byte
}

type Query struct {
	inst       *Instance
	ptr        uint32
	names      []string
	predicates [][]predicate // by pattern; nil when the query has no text predicates
}

// CaptureName returns the name of the capture with the given index.
func (q *Query) CaptureName(index uint32) string { return q.names[index] }

// newInstance instantiates the core and runs its initializer.
func newInstance(ctx context.Context, rt *Runtime, compiled wazero.CompiledModule) (*Instance, error) {
	mod, err := rt.rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName("").WithStartFunctions())
	if err != nil {
		return nil, fmt.Errorf("instantiate core: %w", err)
	}
	i := &Instance{mods: []api.Module{mod}, mem: mod.Memory()}
	if err := i.bind(ctx, mod); err != nil {
		return nil, errors.Join(err, i.Close(ctx))
	}
	return i, nil
}

func (i *Instance) bind(ctx context.Context, mod api.Module) error {
	if i.mem == nil {
		return errors.New("core exports no memory")
	}
	var missing []string
	lookup := func(name string) api.Function {
		f := mod.ExportedFunction(name)
		if f == nil {
			missing = append(missing, name)
		}
		return f
	}
	initialize := lookup("_initialize")
	i.fn = glue{
		version: lookup("explore_glue_version"), cancelWord: lookup("explore_cancel_word"), abiMin: lookup("explore_abi_min"), abiMax: lookup("explore_abi_max"),
		languageABI: lookup("explore_language_abi"), tableGrow: lookup("explore_table_grow"), alloc: lookup("explore_alloc"), free: lookup("explore_free"),
		parse: lookup("explore_parse"), hasError: lookup("explore_tree_has_error"), treeNodes: lookup("explore_tree_nodes"), symbolName: lookup("explore_symbol_name"), treeDelete: lookup("explore_tree_delete"),
		queryNew: lookup("explore_query_new"), queryDelete: lookup("explore_query_delete"), queryRun: lookup("explore_query_run"),
		queryCaptureCount: lookup("explore_query_capture_count"), queryCaptureName: lookup("explore_query_capture_name"),
		queryPatternCount: lookup("explore_query_pattern_count"), queryPatternStart: lookup("explore_query_pattern_start"),
		queryPredicateSteps: lookup("explore_query_predicate_steps"),
		queryStringCount:    lookup("explore_query_string_count"), queryString: lookup("explore_query_string"),
	}
	if len(missing) > 0 {
		return fmt.Errorf("core lacks exports %v", missing)
	}
	if _, err := i.call(ctx, initialize); err != nil {
		return err
	}
	v, err := i.call(ctx, i.fn.version)
	if err != nil {
		return err
	}
	if v != glueVersion {
		return fmt.Errorf("core glue version %d, loader expects %d", v, glueVersion)
	}
	addr, err := i.call(ctx, i.fn.cancelWord)
	if err != nil {
		return err
	}
	i.cancel = uint32(addr)
	return nil
}

// setLanguage stores the grammar returned by its tree_sitter_<lang> function and
// checks that the core can load it.
func (i *Instance) setLanguage(ctx context.Context, name string, constructor api.Function) error {
	if constructor == nil {
		return fmt.Errorf("grammar module does not export %s", name)
	}
	ptr, err := i.call(ctx, constructor)
	if err != nil {
		return err
	}
	if ptr == 0 {
		return fmt.Errorf("%s returned no language", name)
	}
	abi, err := i.call(ctx, i.fn.languageABI, ptr)
	if err != nil {
		return err
	}
	lo, err := i.call(ctx, i.fn.abiMin)
	if err != nil {
		return err
	}
	hi, err := i.call(ctx, i.fn.abiMax)
	if err != nil {
		return err
	}
	if int32(abi) < int32(lo) || int32(abi) > int32(hi) {
		return fmt.Errorf("grammar ABI version %d is outside the supported range %d-%d", int32(abi), int32(lo), int32(hi))
	}
	i.lang = uint32(ptr)
	return nil
}

// call runs f and returns its first result. Any failure breaks the instance.
func (i *Instance) call(ctx context.Context, f api.Function, args ...uint64) (uint64, error) {
	if i.broken != nil {
		return 0, i.broken
	}
	res, err := f.Call(ctx, args...)
	if err != nil {
		return 0, i.fail(err)
	}
	if len(res) == 0 {
		return 0, nil
	}
	return res[0], nil
}

// callInterruptible is call for guest code that can run long. When ctx ends, it sets the
// cancel word the guest polls, and the instance breaks. The runtime itself does not watch
// ctx: that makes every compiled loop and call slower by a factor of 3 to 4.
func (i *Instance) callInterruptible(ctx context.Context, f api.Function, args ...uint64) (uint64, error) {
	if ctx.Done() == nil {
		return i.call(ctx, f, args...)
	}
	if i.broken != nil {
		return 0, i.broken
	}
	if err := ctx.Err(); err != nil {
		return 0, i.fail(err)
	}
	stop := context.AfterFunc(ctx, func() { i.mem.WriteUint32Le(i.cancel, 1) })
	res, err := i.call(ctx, f, args...)
	if !stop() && err == nil {
		err = i.fail(ctx.Err())
	}
	return res, err
}

func (i *Instance) fail(err error) error {
	i.broken = fmt.Errorf("%w: %w", ErrBroken, err)
	return i.broken
}

// put copies b to a new allocation, with room for extra bytes in front of it.
// It returns the start of the allocation.
func (i *Instance) put(ctx context.Context, b []byte, extra uint32) (uint32, error) {
	if uint64(len(b))+uint64(extra) >= math.MaxUint32 {
		return 0, i.fail(errors.New("input too large"))
	}
	ptr, err := i.call(ctx, i.fn.alloc, uint64(max(uint32(len(b))+extra, 1)), 8)
	if err != nil {
		return 0, err
	}
	if ptr == 0 {
		return 0, i.fail(errors.New("out of memory"))
	}
	if !i.mem.Write(uint32(ptr)+extra, b) {
		return 0, i.fail(errors.New("allocation outside memory"))
	}
	return uint32(ptr), nil
}

func (i *Instance) free(ctx context.Context, ptr uint32) error {
	_, err := i.call(ctx, i.fn.free, uint64(ptr))
	return err
}

func (i *Instance) read(ptr, n uint32) ([]byte, error) {
	b, ok := i.mem.Read(ptr, n)
	if !ok {
		return nil, i.fail(errors.New("read outside memory"))
	}
	return b, nil
}

// Parse parses src and returns the syntax tree. Close it when done. An instance from a
// Pool also gives up after the pool's parse timeout.
func (i *Instance) Parse(ctx context.Context, src []byte) (*Tree, error) {
	ptr, err := i.put(ctx, src, 0)
	if err != nil {
		return nil, err
	}
	if i.parseTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, i.parseTimeout)
		defer cancel()
	}
	tree, err := i.callInterruptible(ctx, i.fn.parse, uint64(i.lang), uint64(ptr), uint64(len(src)))
	if err != nil {
		return nil, err
	}
	if err := i.free(ctx, ptr); err != nil {
		return nil, err
	}
	if tree == 0 {
		return nil, i.fail(errors.New("parse failed"))
	}
	return &Tree{inst: i, ptr: uint32(tree), src: src}, nil
}

func (i *Instance) HasError(ctx context.Context, t *Tree) (bool, error) {
	v, err := i.call(ctx, i.fn.hasError, uint64(t.ptr))
	return v != 0, err
}

// NewQuery compiles a tags-style query for the loaded grammar. A query the grammar
// rejects, or one with an invalid text predicate, returns a *QueryError and leaves the
// instance usable. Captures evaluates the text predicates #eq?, #not-eq?, #match?,
// #not-match?, #any-of? and #not-any-of?, with an any- variant of the first four.
// Directives, which end in !, are ignored.
func (i *Instance) NewQuery(ctx context.Context, src string) (*Query, error) {
	// The first 8 bytes of the allocation receive the error offset and type.
	ptr, err := i.put(ctx, []byte(src), 8)
	if err != nil {
		return nil, err
	}
	q, err := i.call(ctx, i.fn.queryNew, uint64(i.lang), uint64(ptr+8), uint64(len(src)), uint64(ptr), uint64(ptr+4))
	if err != nil {
		return nil, err
	}
	if q == 0 {
		fields, err := i.read(ptr, 8)
		if err != nil {
			return nil, err
		}
		qerr := &QueryError{Offset: binary.LittleEndian.Uint32(fields), Type: QueryErrorType(binary.LittleEndian.Uint32(fields[4:]))}
		if err := i.free(ctx, ptr); err != nil {
			return nil, err
		}
		return nil, qerr
	}
	query := &Query{inst: i, ptr: uint32(q)}
	if err := i.loadCaptureNames(ctx, query, ptr); err != nil {
		return nil, err
	}
	if err := i.loadPredicates(ctx, query, ptr); err != nil {
		return nil, errors.Join(err, i.free(ctx, ptr), query.Close(ctx))
	}
	return query, i.free(ctx, ptr)
}

// CachedQuery is NewQuery for a query that is used again on this instance, such as the
// tags query of its grammar: compiling takes longer than running it over a file. The
// instance owns the query, so the caller must not close it.
func (i *Instance) CachedQuery(ctx context.Context, src string) (*Query, error) {
	if q, ok := i.queries[src]; ok {
		return q, nil
	}
	q, err := i.NewQuery(ctx, src)
	if err != nil {
		return nil, err
	}
	if i.queries == nil {
		i.queries = map[string]*Query{}
	}
	i.queries[src] = q
	return q, nil
}

// loadCaptureNames reads the capture names, using the first word at scratch for lengths.
func (i *Instance) loadCaptureNames(ctx context.Context, q *Query, scratch uint32) error {
	n, err := i.call(ctx, i.fn.queryCaptureCount, uint64(q.ptr))
	if err != nil {
		return err
	}
	for id := range uint32(n) {
		name, err := i.call(ctx, i.fn.queryCaptureName, uint64(q.ptr), uint64(id), uint64(scratch))
		if err != nil {
			return err
		}
		length, err := i.read(scratch, 4)
		if err != nil {
			return err
		}
		text, err := i.read(uint32(name), binary.LittleEndian.Uint32(length))
		if err != nil {
			return err
		}
		q.names = append(q.names, string(text))
	}
	return nil
}

// Captures runs query over tree and returns every capture of every match in
// match order. Matches that fail a text predicate are left out, so match ids can skip.
func (i *Instance) Captures(ctx context.Context, t *Tree, q *Query) ([]Capture, error) {
	if t.inst != i || q.inst != i {
		return nil, errors.New("tree or query belongs to another instance")
	}
	raw, err := i.fill(ctx, &i.captures, captureBytes, initialCaps, func(out buffer) (uint64, error) {
		return i.callInterruptible(ctx, i.fn.queryRun, uint64(t.ptr), uint64(q.ptr), uint64(out.ptr), uint64(out.cap))
	})
	if err != nil {
		return nil, err
	}
	out := make([]Capture, len(raw)/captureBytes)
	for k := range out {
		w := raw[k*captureBytes:]
		f := func(j int) uint32 { return binary.LittleEndian.Uint32(w[j*4:]) }
		out[k] = Capture{
			Match: f(0), Pattern: f(1), Index: f(2), StartByte: f(3), EndByte: f(4),
			Start: Point{f(5), f(6)}, End: Point{f(7), f(8)},
		}
	}
	return q.filter(out, t.src), nil
}

// Nodes returns every node of the tree in pre-order, anonymous nodes included.
func (i *Instance) Nodes(ctx context.Context, t *Tree) ([]Node, error) {
	if t.inst != i {
		return nil, errors.New("tree belongs to another instance")
	}
	raw, err := i.fill(ctx, &i.nodes, nodeBytes, initialCaps, func(out buffer) (uint64, error) {
		return i.callInterruptible(ctx, i.fn.treeNodes, uint64(t.ptr), uint64(out.ptr), uint64(out.cap))
	})
	if err != nil {
		return nil, err
	}
	out := make([]Node, len(raw)/nodeBytes)
	for k := range out {
		w := raw[k*nodeBytes:]
		f := func(j int) uint32 { return binary.LittleEndian.Uint32(w[j*4:]) }
		out[k] = Node{Symbol: f(0), Named: f(1) != 0, Depth: f(2), Start: f(3), End: f(4)}
	}
	return out, nil
}

// SymbolName is the name of a node type of the loaded grammar: the kind of a
// named node, the text of an anonymous one.
func (i *Instance) SymbolName(ctx context.Context, symbol uint32) (string, error) {
	if name, ok := i.symbolNames[symbol]; ok {
		return name, nil
	}
	ptr, err := i.call(ctx, i.fn.alloc, 4, 4)
	if err != nil {
		return "", err
	}
	if ptr == 0 {
		return "", i.fail(errors.New("out of memory"))
	}
	text, err := i.call(ctx, i.fn.symbolName, uint64(i.lang), uint64(symbol), ptr)
	if err != nil {
		return "", err
	}
	length, err := i.read(uint32(ptr), 4)
	if err != nil {
		return "", err
	}
	raw, err := i.read(uint32(text), binary.LittleEndian.Uint32(length))
	if err != nil {
		return "", err
	}
	name := string(raw)
	if err := i.free(ctx, uint32(ptr)); err != nil {
		return "", err
	}
	if i.symbolNames == nil {
		i.symbolNames = map[uint32]string{}
	}
	i.symbolNames[symbol] = name
	return name, nil
}

// fill runs a host call that writes records of size bytes into buf and returns
// how many it wrote, or minus how many it needs when buf is too small. It
// grows buf and runs the call again as needed, and returns the bytes written.
func (i *Instance) fill(ctx context.Context, buf *buffer, size, initial uint32, run func(buffer) (uint64, error)) ([]byte, error) {
	for {
		if buf.cap == 0 {
			if err := i.grow(ctx, buf, initial, size); err != nil {
				return nil, err
			}
		}
		r, err := run(*buf)
		if err != nil {
			return nil, err
		}
		n := int32(r)
		switch {
		case n == math.MinInt32+1:
			return nil, i.fail(errors.New("run cancelled"))
		case n == math.MinInt32:
			return nil, i.fail(errors.New("cursor allocation failed"))
		case n < 0:
			if err := i.grow(ctx, buf, uint32(-n), size); err != nil {
				return nil, err
			}
			continue
		}
		return i.read(buf.ptr, uint32(n)*size)
	}
}

func (i *Instance) grow(ctx context.Context, buf *buffer, records, size uint32) error {
	if buf.cap != 0 {
		if err := i.free(ctx, buf.ptr); err != nil {
			return err
		}
		buf.cap = 0
	}
	if uint64(records)*uint64(size) >= math.MaxUint32 {
		return i.fail(errors.New("too many records"))
	}
	ptr, err := i.call(ctx, i.fn.alloc, uint64(records)*uint64(size), 4)
	if err != nil {
		return err
	}
	if ptr == 0 {
		return i.fail(errors.New("out of memory"))
	}
	*buf = buffer{uint32(ptr), records}
	return nil
}

func (t *Tree) Close(ctx context.Context) error {
	return t.inst.release(ctx, t.inst.fn.treeDelete, &t.ptr)
}

func (q *Query) Close(ctx context.Context) error {
	return q.inst.release(ctx, q.inst.fn.queryDelete, &q.ptr)
}

// release deletes a handle once. A broken instance has nothing left to release.
func (i *Instance) release(ctx context.Context, f api.Function, ptr *uint32) error {
	p := *ptr
	*ptr = 0
	if p == 0 || i.broken != nil {
		return nil
	}
	_, err := i.call(ctx, f, uint64(p))
	return err
}

// MemoryPages returns the size of the linear memory in 64 KiB pages.
func (i *Instance) MemoryPages() uint32 { return i.mem.Size() >> 16 }

// Close releases the instance. Calls after Close return ErrBroken.
func (i *Instance) Close(ctx context.Context) error {
	i.broken = errClosed
	var errs []error
	for n := len(i.mods) - 1; n >= 0; n-- {
		errs = append(errs, i.mods[n].Close(ctx))
	}
	for _, c := range i.compiled {
		errs = append(errs, c.Close(ctx))
	}
	i.mods, i.compiled, i.queries = nil, nil, nil
	return errors.Join(errs...)
}
