package shape_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/scoutbin/explore/internal/shape"
)

// seq is n distinct tokens.
func seq(n int) []uint32 {
	out := make([]uint32, n)
	for i := range out {
		out[i] = shape.Token('n', string(rune('a'+i%26))+string(rune('A'+i/26)))
	}
	return out
}

func TestOf(t *testing.T) {
	testcases := []struct {
		name      string
		tokens    []uint32
		size      int
		grams     int
		wantEmpty bool
	}{
		{"no tokens", nil, 0, 0, true},
		{"fewer tokens than a gram", seq(shape.K - 1), shape.K - 1, 0, false},
		{"one gram", seq(shape.K), shape.K, 1, false},
		{"a gram per position", seq(10), 10, 10 - shape.K + 1, false},
		{"repeated tokens share grams", slices.Repeat([]uint32{1}, 20), 20, 1, false},
		{"capped", seq(shape.MaxGrams*2 + 40), shape.MaxGrams*2 + 40, shape.MaxGrams, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			s := shape.Of(tc.tokens)
			if s.Size != tc.size || len(s.Grams) != tc.grams {
				t.Fatalf("size %d with %d grams, want %d with %d", s.Size, len(s.Grams), tc.size, tc.grams)
			}
			if tc.wantEmpty != reflect.DeepEqual(s, shape.Shape{}) {
				t.Fatalf("got %+v", s)
			}
			if !slices.IsSorted(s.Grams) || len(slices.Compact(slices.Clone(s.Grams))) != len(s.Grams) {
				t.Fatalf("grams are not distinct and ascending: %v", s.Grams)
			}
			if !reflect.DeepEqual(s, shape.Of(slices.Clone(tc.tokens))) {
				t.Fatal("the same tokens gave another shape")
			}
		})
	}
}

func TestWholeTellsOrderApart(t *testing.T) {
	a, b := shape.Of([]uint32{1, 2, 3, 4}), shape.Of([]uint32{1, 2, 4, 3})
	if a.Whole == b.Whole {
		t.Fatal("a reordered sequence has the same whole hash")
	}
}

func TestOverlap(t *testing.T) {
	query := shape.Of(seq(30))
	testcases := []struct {
		name       string
		candidate  shape.Shape
		held, want int
	}{
		{"itself", query, len(query.Grams), len(query.Grams)},
		{"nothing in common", shape.Of(slices.Repeat([]uint32{9}, 10)), 0, len(query.Grams)},
		{"a candidate that is a prefix of the query", shape.Of(seq(10)), 8, len(query.Grams)},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			held, judged := tc.candidate.Overlap(query)
			if held != tc.held || judged != tc.want {
				t.Fatalf("held %d of %d, want %d of %d", held, judged, tc.held, tc.want)
			}
		})
	}
}

func TestOverlapOfACappedCandidateJudgesASample(t *testing.T) {
	big := shape.Of(seq(shape.MaxGrams * 3))
	if len(big.Grams) != shape.MaxGrams {
		t.Fatalf("setup: %d grams", len(big.Grams))
	}
	query := shape.Of(seq(shape.MaxGrams * 2))
	held, judged := big.Overlap(query)
	if judged >= len(query.Grams) || judged == 0 {
		t.Fatalf("judged %d of %d grams, want a sample", judged, len(query.Grams))
	}
	if held != judged {
		t.Fatalf("the query lies inside the candidate, held %d of %d judged", held, judged)
	}
}

func TestTokenClassesDoNotCollide(t *testing.T) {
	if shape.Token('n', "x") == shape.Token('a', "x") {
		t.Fatal("a named and an anonymous token of one name share a hash")
	}
}
