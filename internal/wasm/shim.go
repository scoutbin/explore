package wasm

import (
	"encoding/binary"

	"github.com/tetratelabs/wazero/api"
)

// shim describes a tiny wasm module that gives a side module what a host module
// cannot: globals, and the core's memory, table and functions under the names the
// side module imports. Everything the shim imports comes from module "core".
type shim struct {
	funcs       []shimFunc
	exportFuncs bool        // re-export the imported functions under their own names
	memory      *shimMemory // re-export the core memory as "memory"
	table       bool        // re-export the core table as "__indirect_function_table"
	stack       bool        // re-export the core "__stack_pointer"
	globals     []shimGlobal
	// slots places funcs[i] in table slot slotBase+i and exports a mutable global
	// named after it holding that slot, which is what a GOT.func import expects.
	slots    bool
	slotBase uint32
}

type shimFunc struct {
	name            string
	params, results []api.ValueType
}

type shimMemory struct {
	min, max uint32
	hasMax   bool
}

type shimGlobal struct {
	name    string
	value   uint32
	mutable bool
}

const (
	typeI32  = 0x7f
	typeFunc = 0x60
	typeRef  = 0x70 // funcref
)

func appendName(b []byte, s string) []byte {
	return append(binary.AppendUvarint(b, uint64(len(s))), s...)
}

func appendSigned(b []byte, v int32) []byte {
	for {
		c := byte(v) & 0x7f
		v >>= 7
		if (v == 0 && c&0x40 == 0) || (v == -1 && c&0x40 != 0) {
			return append(b, c)
		}
		b = append(b, c|0x80)
	}
}

func appendSection(b []byte, id byte, payload []byte) []byte {
	b = append(b, id)
	b = binary.AppendUvarint(b, uint64(len(payload)))
	return append(b, payload...)
}

func appendVec(b []byte, n int) []byte { return binary.AppendUvarint(b, uint64(n)) }

func appendValueTypes(b []byte, ts []api.ValueType) []byte {
	b = appendVec(b, len(ts))
	for _, t := range ts {
		b = append(b, t)
	}
	return b
}

func appendConst(b []byte, v uint32) []byte {
	b = append(b, 0x41) // i32.const
	b = appendSigned(b, int32(v))
	return append(b, 0x0b)
}

// encode returns the wasm binary of the shim.
func (s shim) encode() []byte {
	var types, imports, defs, exports, elem []byte
	var nImports, nExports, nGlobalImports int

	for i, f := range s.funcs {
		types = append(types, typeFunc)
		types = appendValueTypes(types, f.params)
		types = appendValueTypes(types, f.results)
		imports = appendName(appendName(imports, "core"), f.name)
		imports = append(imports, kindFunc)
		imports = appendVec(imports, i) // each function has its own type
		nImports++
		if s.exportFuncs {
			exports = append(appendName(exports, f.name), kindFunc)
			exports = appendVec(exports, i)
			nExports++
		}
	}
	if s.table || s.slots {
		imports = appendName(appendName(imports, "core"), "__indirect_function_table")
		imports = append(imports, kindTable, typeRef, 0, 0)
		nImports++
	}
	if s.table {
		exports = append(appendName(exports, "__indirect_function_table"), kindTable, 0)
		nExports++
	}
	if s.memory != nil {
		imports = appendName(appendName(imports, "core"), "memory")
		if m := s.memory; m.hasMax {
			imports = append(imports, kindMemory, 1)
			imports = appendVec(appendVec(imports, int(m.min)), int(m.max))
		} else {
			imports = appendVec(append(imports, kindMemory, 0), int(m.min))
		}
		exports = append(appendName(exports, "memory"), kindMemory, 0)
		nImports++
		nExports++
	}
	if s.stack {
		imports = appendName(appendName(imports, "core"), "__stack_pointer")
		imports = append(imports, kindGlobal, typeI32, 1)
		exports = append(appendName(exports, "__stack_pointer"), kindGlobal, 0)
		nImports++
		nExports++
		nGlobalImports++
	}
	globals := s.globals
	if s.slots {
		for i, f := range s.funcs {
			globals = append(globals, shimGlobal{name: f.name, value: s.slotBase + uint32(i), mutable: true})
		}
	}
	for i, g := range globals {
		mut := byte(0)
		if g.mutable {
			mut = 1
		}
		defs = appendConst(append(defs, typeI32, mut), g.value)
		exports = append(appendName(exports, g.name), kindGlobal)
		exports = appendVec(exports, nGlobalImports+i)
		nExports++
	}
	if s.slots && len(s.funcs) > 0 {
		elem = appendConst(append(elem, 0), s.slotBase) // active segment in table 0
		elem = appendVec(elem, len(s.funcs))
		for i := range s.funcs {
			elem = appendVec(elem, i)
		}
	}

	out := []byte("\x00asm\x01\x00\x00\x00")
	out = appendSection(out, 1, append(appendVec(nil, len(s.funcs)), types...))
	out = appendSection(out, 2, append(appendVec(nil, nImports), imports...))
	out = appendSection(out, 6, append(appendVec(nil, len(globals)), defs...))
	out = appendSection(out, 7, append(appendVec(nil, nExports), exports...))
	if elem != nil {
		out = appendSection(out, 9, append(appendVec(nil, 1), elem...))
	}
	return out
}
