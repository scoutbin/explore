// Package output renders explore's text and JSON output and keeps it within a
// token budget.
package output

import "fmt"

// MinBudget is the smallest budget a call accepts.
const MinBudget = 100

// Tokens estimates the tokens of n bytes of output.
func Tokens(n int) int { return (n + 3) / 4 }

// CheckBudget returns an error for a budget below MinBudget.
func CheckBudget(n int) error {
	if n < MinBudget {
		return fmt.Errorf("--budget must be at least %d, got %d", MinBudget, n)
	}
	return nil
}

// Fit returns how many of n results, taken in order, fit a budget of limit
// tokens. cost(k) is the size in bytes of the whole output with the first k
// results, footers and envelope included, so it must count the omitted footer
// whenever k < n. Filling stops at the first result that does not fit. ok is
// false when even the output without results exceeds the budget.
func Fit(n, limit int, cost func(k int) int) (k int, ok bool) {
	if Tokens(cost(0)) > limit {
		return 0, false
	}
	for k < n && Tokens(cost(k+1)) <= limit {
		k++
	}
	return k, true
}

// searchLimit bounds SmallestBudget, far above any output a call can print.
const searchLimit = 1 << 40

// SmallestBudget returns the least budget of at least MinBudget for which fits
// reports true. fits must be monotone: true at a budget means true at every
// larger one. It stops at searchLimit, so a fits that is never true ends the
// search instead of hanging it.
func SmallestBudget(fits func(budget int) bool) int {
	hi := MinBudget
	for hi < searchLimit && !fits(hi) {
		hi *= 2
	}
	if hi == MinBudget {
		return hi
	}
	lo := hi / 2
	for hi-lo > 1 {
		if mid := lo + (hi-lo)/2; fits(mid) {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}
