// Package shape fingerprints the structure of code. A function body is
// reduced to a sequence of tokens that ignores names, and the fingerprint is
// the hashes of the runs of K tokens in it, so that two bodies of the same
// structure have the same fingerprint, whatever their names.
package shape

import (
	"slices"
)

const (
	// K is the number of tokens in a gram. It is the largest length at which the
	// smallest useful body, a statement of about five tokens such as `a + b`,
	// still has more than one gram, and short enough that a gram of two bodies
	// that differ in one operator only breaks the few grams that hold it.
	K = 3
	// MaxGrams bounds the grams kept per body, which bounds the size of a cache
	// entry. A body with more keeps the smallest hashes, a uniform sample of
	// its grams.
	MaxGrams = 64
)

// Shape is the fingerprint of one body. The zero Shape is that of a body with
// no tokens.
type Shape struct {
	// Size is the number of tokens of the body.
	Size int
	// Whole is the hash of the whole token sequence.
	Whole uint64
	// Grams are the distinct hashes of the runs of K tokens in ascending order,
	// at most MaxGrams of them.
	Grams []uint32
}

// Of is the shape of a token sequence, whose tokens are hashes.
func Of(tokens []uint32) Shape {
	if len(tokens) == 0 {
		return Shape{}
	}
	s := Shape{Size: len(tokens), Whole: fnv64(tokens)}
	if len(tokens) < K {
		return s
	}
	grams := make([]uint32, 0, len(tokens)-K+1)
	for i := 0; i+K <= len(tokens); i++ {
		grams = append(grams, fnv32(tokens[i:i+K]))
	}
	slices.Sort(grams)
	grams = slices.Compact(grams)
	s.Grams = grams[:min(len(grams), MaxGrams)]
	return s
}

// Overlap compares the grams of q with those of s. judged is how many grams of
// q s can speak for, and held how many of those it has. A body that kept all
// its grams speaks for all of them. One that was cut at MaxGrams speaks only
// for the grams at or below its largest kept hash, which is a sample of q
// that has the same share of the grams s holds as q has as a whole.
func (s Shape) Overlap(q Shape) (held, judged int) {
	limit := ^uint32(0)
	if len(s.Grams) == MaxGrams {
		limit = s.Grams[MaxGrams-1]
	}
	for _, g := range q.Grams {
		if g > limit {
			break
		}
		judged++
		if _, ok := slices.BinarySearch(s.Grams, g); ok {
			held++
		}
	}
	return held, judged
}

func fnv32(tokens []uint32) uint32 {
	h := uint32(2166136261)
	for _, t := range tokens {
		for range 4 {
			h = (h ^ t&0xff) * 16777619
			t >>= 8
		}
	}
	return h
}

func fnv64(tokens []uint32) uint64 {
	h := uint64(14695981039346656037)
	for _, t := range tokens {
		for range 4 {
			h = (h ^ uint64(t&0xff)) * 1099511628211
			t >>= 8
		}
	}
	return h
}

// Token is the hash of a token that is named by a string, such as the kind of a
// node. Kinds of different classes never share a token, because class is part
// of the hash.
func Token(class byte, name string) uint32 {
	h := uint32(2166136261)
	h = (h ^ uint32(class)) * 16777619
	for i := 0; i < len(name); i++ {
		h = (h ^ uint32(name[i])) * 16777619
	}
	return h
}
