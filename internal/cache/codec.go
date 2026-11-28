package cache

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"math"
)

var errCorrupt = errors.New("cache file is corrupt")

var crcTable = crc32.MakeTable(crc32.Castagnoli)

// seal returns magic, payload and the checksum of payload.
func seal(magic string, payload []byte) []byte {
	out := make([]byte, 0, len(magic)+len(payload)+4)
	out = append(out, magic...)
	out = append(out, payload...)
	return binary.LittleEndian.AppendUint32(out, crc32.Checksum(payload, crcTable))
}

// unseal checks the magic and the checksum and returns the payload.
func unseal(magic string, data []byte) ([]byte, error) {
	if len(data) < len(magic)+4 || string(data[:len(magic)]) != magic {
		return nil, errCorrupt
	}
	payload, sum := data[len(magic):len(data)-4], data[len(data)-4:]
	if crc32.Checksum(payload, crcTable) != binary.LittleEndian.Uint32(sum) {
		return nil, errCorrupt
	}
	return payload, nil
}

type writer struct{ b []byte }

func (w *writer) uvarint(n uint64) { w.b = binary.AppendUvarint(w.b, n) }
func (w *writer) varint(n int64)   { w.b = binary.AppendVarint(w.b, n) }

func (w *writer) str(s string) {
	w.uvarint(uint64(len(s)))
	w.b = append(w.b, s...)
}

func (w *writer) flag(v bool) {
	if v {
		w.b = append(w.b, 1)
	} else {
		w.b = append(w.b, 0)
	}
}

// reader decodes untrusted bytes. The first failure sticks, every read after it
// returns zero values, and every length is checked against the bytes left.
type reader struct {
	b   []byte
	err error
}

func (r *reader) fail() {
	r.err = errCorrupt
	r.b = nil
}

func (r *reader) uvarint(limit uint64) uint64 {
	n, size := binary.Uvarint(r.b)
	if size <= 0 || n > limit {
		r.fail()
		return 0
	}
	r.b = r.b[size:]
	return n
}

// line reads a 1-based line number, or 0 when zero is allowed.
func (r *reader) line() int { return int(r.uvarint(math.MaxInt32)) }

func (r *reader) varint() int64 {
	n, size := binary.Varint(r.b)
	if size <= 0 {
		r.fail()
		return 0
	}
	r.b = r.b[size:]
	return n
}

// count reads the length of a list whose items take at least minItem bytes.
func (r *reader) count(minItem int) int {
	n := r.uvarint(uint64(len(r.b)))
	if n > uint64(len(r.b)/minItem) {
		r.fail()
		return 0
	}
	return int(n)
}

func (r *reader) bytes(n int) []byte {
	if n > len(r.b) {
		r.fail()
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) str(limit int) string {
	n := r.uvarint(uint64(limit))
	return string(r.bytes(int(n)))
}

func (r *reader) flag() bool {
	b := r.bytes(1)
	if len(b) == 1 && b[0] > 1 {
		r.fail()
	}
	return len(b) == 1 && b[0] == 1
}

// done reports the first failure, or that bytes are left over.
func (r *reader) done() error {
	if r.err == nil && len(r.b) != 0 {
		return errCorrupt
	}
	return r.err
}
