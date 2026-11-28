package wasm

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// sideInfo is what the linker needs from a side module: the dylink.0 memory and
// table requirements and the list of imports.
type sideInfo struct {
	memSize, memAlign     uint32 // alignments are log2
	tableSize, tableAlign uint32
	imports               []importEntry
}

const (
	kindFunc   = 0
	kindTable  = 1
	kindMemory = 2
	kindGlobal = 3
)

type importEntry struct {
	module, name string
	kind         byte
}

var errTruncated = errors.New("truncated module")

// reader decodes wasm primitives and keeps the first error.
type reader struct {
	b   []byte
	err error
}

func (r *reader) fail() { r.err, r.b = errTruncated, nil }

func (r *reader) byte() byte {
	if len(r.b) == 0 {
		r.fail()
		return 0
	}
	v := r.b[0]
	r.b = r.b[1:]
	return v
}

func (r *reader) uleb() uint32 {
	v, n := binary.Uvarint(r.b)
	if n <= 0 || v > 1<<32-1 {
		r.fail()
		return 0
	}
	r.b = r.b[n:]
	return uint32(v)
}

func (r *reader) bytes() []byte {
	n := r.uleb()
	if uint64(n) > uint64(len(r.b)) {
		r.fail()
		return nil
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}

func (r *reader) limits() {
	flags := r.byte()
	r.uleb()
	if flags&1 != 0 {
		r.uleb()
	}
}

// parseSide reads the dylink.0 section and the import section of a side module.
// Subsections of dylink.0 other than memory info and needed (export and import
// flags, unknown ones) only annotate symbols, so they are skipped.
func parseSide(module []byte) (sideInfo, error) {
	var info sideInfo
	if len(module) < 8 || string(module[:4]) != "\x00asm" || binary.LittleEndian.Uint32(module[4:]) != 1 {
		return info, errors.New("not a wasm module")
	}
	hasDylink := false
	r := &reader{b: module[8:]}
	for len(r.b) > 0 && r.err == nil {
		id := r.byte()
		section := &reader{b: r.bytes()}
		if r.err != nil {
			break
		}
		switch id {
		case 0:
			if string(section.bytes()) != "dylink.0" {
				continue
			}
			hasDylink = true
			info.parseDylink(section)
		case 2:
			info.parseImports(section)
		}
		if section.err != nil {
			return info, section.err
		}
	}
	if r.err != nil {
		return info, r.err
	}
	if !hasDylink {
		return info, errors.New("not a side module: no dylink.0 section")
	}
	return info, nil
}

func (info *sideInfo) parseDylink(s *reader) {
	haveMem := false
	for len(s.b) > 0 && s.err == nil {
		id := s.byte()
		sub := &reader{b: s.bytes()}
		if s.err != nil {
			return
		}
		switch id {
		case 1:
			info.memSize, info.memAlign, info.tableSize, info.tableAlign = sub.uleb(), sub.uleb(), sub.uleb(), sub.uleb()
			haveMem = true
		case 2:
			if n := sub.uleb(); n > 0 && sub.err == nil {
				s.err = fmt.Errorf("side module needs %d other modules, which is not supported", n)
				return
			}
		}
		if sub.err != nil {
			s.err = sub.err
			return
		}
	}
	if !haveMem && s.err == nil {
		s.err = errors.New("dylink.0 has no memory info")
	}
}

func (info *sideInfo) parseImports(s *reader) {
	for n := s.uleb(); n > 0 && s.err == nil; n-- {
		e := importEntry{module: string(s.bytes()), name: string(s.bytes()), kind: s.byte()}
		switch e.kind {
		case kindFunc:
			s.uleb()
		case kindTable:
			s.byte()
			s.limits()
		case kindMemory:
			s.limits()
		case kindGlobal:
			s.byte()
			s.byte()
		default:
			s.err = fmt.Errorf("import %s.%s has unsupported kind %d", e.module, e.name, e.kind)
			return
		}
		info.imports = append(info.imports, e)
	}
}
