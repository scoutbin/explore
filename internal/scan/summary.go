package scan

import (
	"bytes"
	"encoding/binary"
	"math/bits"
	"slices"
	"sync"

	"github.com/scoutbin/explore/internal/walk"
)

const (
	// maxSummaryBits is the size a summary is built at before it is folded.
	maxSummaryBits = 1 << 18
	// minSummaryBits is the smallest summary.
	minSummaryBits = 1 << 8
)

// Index keeps a summary of the text of each file, by which a search skips a
// file that cannot hold a needle without reading it. A summary must describe
// the text the file has, so it is only valid while the file is unchanged.
type Index interface {
	// Summary returns the summary kept for f, when f is unchanged since.
	Summary(f walk.File) ([]byte, bool)
	// Keep keeps the summary of the text of f.
	Keep(f walk.File, summary []byte)
}

var summarizers = sync.Pool{New: func() any { return new(worker) }}

// Summarize returns the summary of data that a search with an Index checks
// before it reads the file data is the text of.
func Summarize(data []byte) []byte {
	w := summarizers.Get().(*worker)
	defer summarizers.Put(w)
	return w.summarize(data)
}

// summarize returns the summary of data: a bit set of the lower-case trigrams
// of data, and of data without underscores and hyphens, so that it answers for
// needles and joined words alike. It is folded in half while at most one bit
// in eight is set, which leaves at most about a quarter set. Fuller summaries
// let through markedly more files that hold no needle.
func (w *worker) summarize(data []byte) []byte {
	// A text holds at most two trigrams per byte, so a set of eight bits per
	// byte starts at most a quarter full.
	size := max(minSummaryBits, min(maxSummaryBits, 1<<bits.Len(uint(8*len(data)))))
	if cap(w.bits) < size/8 {
		w.bits = make([]byte, maxSummaryBits/8)
	}
	set := w.bits[:size/8]
	clear(set)
	w.lower = appendLower(w.lower[:0], data)
	addTrigrams(set, w.lower)
	w.lower = slices.DeleteFunc(w.lower, func(c byte) bool { return c == '_' || c == '-' })
	addTrigrams(set, w.lower)
	for len(set)*8 > minSummaryBits && ones(set) <= len(set) {
		half := len(set) / 2
		for i := range half {
			set[i] |= set[half+i]
		}
		set = set[:half]
	}
	return bytes.Clone(set)
}

// mayHold reports whether text with summary s may hold one of needles, false
// only when it cannot. A needle shorter than a trigram may always be held.
func mayHold(s []byte, needles [][]byte) bool {
	n := uint32(len(s) * 8)
	if n == 0 || n&(n-1) != 0 {
		return true
	}
	for _, needle := range needles {
		held := true
		for i := 0; i+3 <= len(needle) && held; i++ {
			b := trigram(needle[i:]) & (n - 1)
			held = s[b/8]&(1<<(b%8)) != 0
		}
		if held {
			return true
		}
	}
	return false
}

func addTrigrams(set []byte, data []byte) {
	mask := uint32(len(set)*8 - 1)
	for i := 0; i+3 <= len(data); i++ {
		b := trigram(data[i:]) & mask
		set[b/8] |= 1 << (b % 8)
	}
}

// trigram is the bit of the trigram that starts p in a summary of
// maxSummaryBits. Its low bits are its bit in a smaller summary, which is
// what lets a summary fold.
func trigram(p []byte) uint32 {
	x := uint64(p[0])<<16 | uint64(p[1])<<8 | uint64(p[2])
	return uint32((x * 0x9E3779B97F4A7C15) >> (64 - bits.Len(maxSummaryBits-1)))
}

func ones(set []byte) int {
	n := 0
	for i := 0; i+8 <= len(set); i += 8 {
		n += bits.OnesCount64(binary.LittleEndian.Uint64(set[i:]))
	}
	return n
}
