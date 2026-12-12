package cache

import (
	"maps"
	"math"

	"github.com/scoutbin/explore/internal/walk"
)

const (
	summaryMagic = "exs1"
	// maxSummary bounds one summary.
	maxSummary = 32 << 10
	// maxSummaryBytes bounds the summaries of one root, so that they stay
	// within what a cache file may hold. Beyond it, files go without one.
	maxSummaryBytes = maxFileBytes / 2
	// minSummaryEntry is the smallest encoded entry: a path, four numbers and
	// the length of the summary.
	minSummaryEntry = 6
)

// summary is the summary of the text of a file when its stat was the stamp.
type summary struct {
	stamp
	bits []byte
}

// summaries maps the paths of one root to the summary of their text.
type summaries map[string]summary

func (m summaries) encode() []byte {
	var w writer
	w.uvarint(uint64(len(m)))
	for p, s := range m {
		w.str(p)
		w.varint(s.size)
		w.varint(s.mtime)
		w.uvarint(s.inode)
		w.varint(s.ctime)
		w.uvarint(uint64(len(s.bits)))
		w.b = append(w.b, s.bits...)
	}
	return seal(summaryMagic, w.b)
}

func decodeSummaries(data []byte) (summaries, error) {
	payload, err := unseal(summaryMagic, data)
	if err != nil {
		return nil, err
	}
	r := reader{b: payload}
	n := r.count(minSummaryEntry)
	if n > maxManifestEntries {
		return nil, errCorrupt
	}
	m := make(summaries, n)
	for range n {
		p := r.str(maxPath)
		s := summary{stamp: stamp{size: r.varint(), mtime: r.varint(), inode: r.uvarint(math.MaxUint64), ctime: r.varint()}}
		s.bits = r.bytes(int(r.uvarint(maxSummary)))
		m[p] = s
	}
	if err := r.done(); err != nil {
		return nil, err
	}
	return m, nil
}

// Summary returns the summary of the text of f that Keep kept, in this call
// or an earlier one, when the stat of f is the one it had then.
func (c *Cache) Summary(f walk.File) ([]byte, bool) {
	if c == nil {
		return nil, false
	}
	loaded := c.summaries()
	c.mu.Lock()
	s, ok := c.freshSums[f.Path]
	c.mu.Unlock()
	if !ok {
		s, ok = loaded[f.Path]
	}
	if !ok || s.stamp != stampOf(f) {
		return nil, false
	}
	return s.bits, true
}

// Keep keeps the summary of the text of f, whose stat must have been taken
// before the text was read.
func (c *Cache) Keep(f walk.File, bits []byte) {
	if c == nil || len(bits) > maxSummary {
		return
	}
	c.summaries() // Close writes these too, and cannot load them under the lock
	c.mu.Lock()
	defer c.mu.Unlock()
	size := summarySize(f.Path, bits)
	if old, ok := c.freshSums[f.Path]; ok {
		size -= summarySize(f.Path, old.bits)
	}
	if c.freshSumBytes+size > maxSummaryBytes {
		return
	}
	c.freshSumBytes += size
	c.freshSums[f.Path] = summary{stamp: stampOf(f), bits: bits}
}

func summarySize(path string, bits []byte) int64 { return int64(len(path) + len(bits)) }

func (c *Cache) summaries() summaries {
	c.sumOnce.Do(func() {
		if data, ok := c.read(c.summaryPath()); ok {
			c.loadedSums, _ = decodeSummaries(data)
		}
		for p, s := range c.loadedSums {
			c.loadedSumBytes += summarySize(p, s.bits)
		}
	})
	return c.loadedSums
}

// worthWriting reports whether summaries of size bytes, kept by this call, are
// worth rewriting the loaded ones of loaded bytes for. A few files left out are
// read by the next search, which costs less than rewriting all the summaries.
func (s summaries) worthWriting(size, loaded int64) bool {
	return len(s) > 0 && size*16 >= loaded
}

// writeSummaries writes the summaries kept by this call over the loaded ones,
// leaving out those of files changed too recently to be told apart by stat.
// When together they are over the caps, only this call's are written, so that
// summaries of files long gone cannot crowd out new ones.
func (c *Cache) writeSummaries() {
	merged := make(summaries, len(c.loadedSums)+len(c.freshSums))
	maps.Copy(merged, c.loadedSums)
	maps.Copy(merged, c.freshSums)
	var size int64
	for p, s := range merged {
		size += summarySize(p, s.bits)
	}
	if len(merged) > maxManifestEntries || size > maxSummaryBytes {
		merged = c.freshSums
	}
	cutoff := c.start.Add(-racyWindow).UnixNano()
	for p, s := range merged {
		if s.mtime > cutoff {
			delete(merged, p)
		}
	}
	data := merged.encode()
	if writeAtomic(c.summaryPath(), data) == nil {
		c.written += int64(len(data))
	}
}

func (c *Cache) summaryPath() string {
	return c.manifestPath() + "-summaries"
}
