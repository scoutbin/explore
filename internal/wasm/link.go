package wasm

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// Link instantiates core, then links the side module to it following the
// WebAssembly dynamic-linking convention, and returns the pair as one instance.
// symbol is the side module's grammar export, such as tree_sitter_go.
//
// The side module gets its data from the core allocator and its functions get
// table slots appended to the core table. env functions come from core exports,
// and a shim module supplies the globals and re-exports the core memory, table and
// stack pointer. GOT.mem imports resolve to core data exports, and GOT.func
// imports to core function exports, which the shim places in fresh table slots.
// A GOT import of a symbol the side module defines itself is not supported: the
// symbol does not exist before the side module is instantiated and wasm offers no
// way to fill the table afterwards without host support. Such an import is
// reported as unresolved. Needed modules (dylink.0) are not supported either.
func Link(ctx context.Context, rt *Runtime, core, side []byte, symbol string) (*Instance, error) {
	info, err := parseSide(side)
	if err != nil {
		return nil, fmt.Errorf("link %s: %w", symbol, err)
	}
	if info.memAlign > 16 || info.tableAlign > 16 {
		return nil, fmt.Errorf("link %s: alignment 2^%d is unsupported", symbol, max(info.memAlign, info.tableAlign))
	}
	coreModule, err := rt.compile(ctx, core)
	if err != nil {
		return nil, fmt.Errorf("compile core: %w", err)
	}
	sideModule, err := rt.compile(ctx, side)
	if err != nil {
		return nil, fmt.Errorf("compile %s: %w", symbol, err)
	}
	inst, err := newInstance(ctx, rt, coreModule)
	if err != nil {
		return nil, err
	}
	if err := inst.link(ctx, rt, coreModule, sideModule, info, symbol); err != nil {
		return nil, errors.Join(fmt.Errorf("link %s: %w", symbol, err), inst.Close(ctx))
	}
	return inst, nil
}

func (i *Instance) link(ctx context.Context, rt *Runtime, coreModule, sideModule wazero.CompiledModule, info sideInfo, symbol string) error {
	core := i.mods[0]
	env, got, err := resolveImports(info.imports, coreModule, core)
	if err != nil {
		return err
	}

	// A fresh heap is zeroed, so the side module's uninitialised data starts at zero.
	memBase, err := i.call(ctx, i.fn.alloc, uint64(max(info.memSize, 1)), 1<<info.memAlign)
	if err != nil {
		return err
	}
	if memBase == 0 {
		return errors.New("out of memory for module data")
	}

	tableAlign := uint64(1) << info.tableAlign
	grow := uint64(info.tableSize) + tableAlign - 1 + uint64(len(got.funcs))
	if grow > math.MaxInt32 {
		return errors.New("table size is too large")
	}
	old, err := i.call(ctx, i.fn.tableGrow, grow)
	if err != nil {
		return err
	}
	if int32(old) < 0 {
		return errors.New("cannot grow the function table")
	}
	tableBase := (uint64(old) + tableAlign - 1) &^ (tableAlign - 1)
	got.slotBase = uint32(tableBase) + info.tableSize

	env.globals = []shimGlobal{
		{name: "__memory_base", value: uint32(memBase)},
		{name: "__table_base", value: uint32(tableBase)},
	}
	envModule, err := i.instantiateShim(ctx, rt, env)
	if err != nil {
		return err
	}
	modules := map[string]api.Module{"env": envModule}
	if len(got.funcs)+len(got.globals) > 0 {
		gotModule, err := i.instantiateShim(ctx, rt, got)
		if err != nil {
			return err
		}
		modules["GOT.mem"], modules["GOT.func"] = gotModule, gotModule
	}

	resolve := experimental.WithImportResolver(ctx, func(name string) api.Module { return modules[name] })
	side, err := rt.rt.InstantiateModule(resolve, sideModule, wazero.NewModuleConfig().WithName("").WithStartFunctions())
	if err != nil {
		return fmt.Errorf("instantiate: %w", err)
	}
	i.mods = append(i.mods, side)

	for _, hook := range []string{"__wasm_apply_data_relocs", "__wasm_call_ctors"} {
		if f := side.ExportedFunction(hook); f != nil {
			if _, err := i.call(ctx, f); err != nil {
				return fmt.Errorf("%s: %w", hook, err)
			}
		}
	}
	return i.setLanguage(ctx, symbol, side.ExportedFunction(symbol))
}

// instantiateShim builds, compiles and instantiates s against the core. The
// instance owns both modules.
func (i *Instance) instantiateShim(ctx context.Context, rt *Runtime, s shim) (api.Module, error) {
	compiled, err := rt.rt.CompileModule(ctx, s.encode())
	if err != nil {
		return nil, fmt.Errorf("compile shim: %w", err)
	}
	i.compiled = append(i.compiled, compiled)
	core := i.mods[0]
	resolve := experimental.WithImportResolver(ctx, func(name string) api.Module {
		if name == "core" {
			return core
		}
		return nil
	})
	mod, err := rt.rt.InstantiateModule(resolve, compiled, wazero.NewModuleConfig().WithName("").WithStartFunctions())
	if err != nil {
		return nil, fmt.Errorf("instantiate shim: %w", err)
	}
	i.mods = append(i.mods, mod)
	return mod, nil
}

// resolveImports sorts the side module's imports into what the env shim and the
// GOT shim must provide. Every import that neither can provide is an error naming
// the module and field.
func resolveImports(imports []importEntry, coreModule wazero.CompiledModule, core api.Module) (env, got shim, err error) {
	funcs := coreModule.ExportedFunctions()
	memory := coreModule.ExportedMemories()["memory"]
	if memory == nil {
		return env, got, errors.New("core exports no memory")
	}
	env = shim{exportFuncs: true, table: true, stack: true, memory: &shimMemory{min: memory.Min()}}
	env.memory.max, env.memory.hasMax = memory.Max()
	got.slots = true

	seen := map[string]bool{}
	for _, imp := range imports {
		key := imp.module + "." + imp.name
		def, isFunc := funcs[imp.name]
		var handled bool
		switch {
		case imp.module == "env" && imp.kind == kindFunc && isFunc:
			if !seen[key] {
				env.funcs = append(env.funcs, shimFuncOf(imp.name, def))
			}
			handled = true
		case imp.module == "env" && imp.kind == kindGlobal:
			handled = imp.name == "__memory_base" || imp.name == "__table_base" || imp.name == "__stack_pointer"
		case imp.module == "env" && imp.kind == kindMemory:
			handled = imp.name == "memory"
		case imp.module == "env" && imp.kind == kindTable:
			handled = imp.name == "__indirect_function_table"
		case imp.module == "GOT.func" && imp.kind == kindGlobal && isFunc:
			if !seen[key] {
				got.funcs = append(got.funcs, shimFuncOf(imp.name, def))
			}
			handled = true
		case imp.module == "GOT.mem" && imp.kind == kindGlobal && !isFunc:
			if g := core.ExportedGlobal(imp.name); g != nil {
				if !seen[key] {
					got.globals = append(got.globals, shimGlobal{name: imp.name, value: uint32(g.Get()), mutable: true})
				}
				handled = true
			}
		}
		if !handled {
			return env, got, fmt.Errorf("unresolved import %s", key)
		}
		seen[key] = true
	}
	return env, got, nil
}

func shimFuncOf(name string, def api.FunctionDefinition) shimFunc {
	return shimFunc{name: name, params: def.ParamTypes(), results: def.ResultTypes()}
}
