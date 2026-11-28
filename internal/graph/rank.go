package graph

import "math"

const (
	damping    = 0.85
	iterations = 50
)

// Rank returns the PageRank of each node, where out[i] lists the nodes node i
// links to. It runs a fixed number of iterations in node order, so the same
// graph always gives the same scores. The scores sum to 1.
func Rank(out [][]int) []float64 {
	n := len(out)
	if n == 0 {
		return nil
	}
	score := make([]float64, n)
	next := make([]float64, n)
	for i := range score {
		score[i] = 1 / float64(n)
	}
	for range iterations {
		dangling := 0.0
		for i := range next {
			next[i] = 0
		}
		for i, links := range out {
			if len(links) == 0 {
				dangling += score[i]
				continue
			}
			share := score[i] / float64(len(links))
			for _, j := range links {
				next[j] += share
			}
		}
		base := (1-damping)/float64(n) + damping*dangling/float64(n)
		for i := range next {
			next[i] = base + damping*next[i]
		}
		score, next = next, score
	}
	return score
}

// Quantize rounds a score so that scores equal up to floating point noise
// compare equal, whatever the processor does with fused multiply-add.
func Quantize(score float64) int64 { return int64(math.Round(score * 1e9)) }
