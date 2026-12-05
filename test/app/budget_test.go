package app_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var needsBudget = regexp.MustCompile(`--budget (\d+) is too small .*, it needs at least (\d+)\n`)

// wide is a file whose one symbol, and the one line that shows it, is too long
// for the smallest budget.
var wide = files{"wide.go": "package w\n\nfunc " + strings.Repeat("A", 500) + "() { Target() }\n\nfunc Target() {}\n"}

// longExts is text files of extensions so long that the summary line alone is
// longer than the smallest budget.
func longExts() files {
	f := files{}
	for i := range 10 {
		f["f."+strings.Repeat("x", 100)+strconv.Itoa(i)] = "text\n"
	}
	return f
}

// TestTooSmallBudgetNamesTheSmallestThatFits checks that the budget named by
// the error is exact: the same call succeeds with it and fails with one less.
func TestTooSmallBudgetNamesTheSmallestThatFits(t *testing.T) {
	testcases := []struct {
		name string
		dir  func(t *testing.T) string
		args []string
	}{
		{"find text", func(t *testing.T) string { return fixture(t, wide) }, []string{"find", "AAAA"}},
		{"find json", func(t *testing.T) string { return fixture(t, wide) }, []string{"find", "AAAA", "--json"}},
		{"refs text", func(t *testing.T) string { return fixture(t, wide) }, []string{"refs", "Target"}},
		{"refs json", func(t *testing.T) string { return fixture(t, wide) }, []string{"refs", "Target", "--json"}},
		{"outline text", func(t *testing.T) string { return fixture(t, wide) }, []string{"outline", "wide.go"}},
		{"outline json", func(t *testing.T) string { return fixture(t, wide) }, []string{"outline", "wide.go", "--json"}},
		{"show text", func(t *testing.T) string { return fixture(t, files{"wide.txt": strings.Repeat("A", 2000) + "\n"}) }, []string{"show", "wide.txt"}},
		{"show json", func(t *testing.T) string { return fixture(t, files{"wide.txt": strings.Repeat("A", 2000) + "\n"}) }, []string{"show", "wide.txt", "--json"}},
		{"map text", func(t *testing.T) string { return fixture(t, longExts()) }, []string{"map"}},
		{"map json", func(t *testing.T) string { return fixture(t, mapFiles) }, []string{"map", "--json"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := tc.dir(t)
			with := func(budget int) result {
				return run(t, dir, append(append([]string{}, tc.args...), "--budget", strconv.Itoa(budget))...)
			}
			got := with(100)
			m := needsBudget.FindStringSubmatch(got.stderr)
			if got.code != 2 || m == nil {
				t.Fatalf("want a too small error naming a budget: %+v", got)
			}
			need, _ := strconv.Atoi(m[2])
			if need <= 100 {
				t.Fatalf("budget 100 failed but %d is named", need)
			}
			if fit := with(need); fit.code > 1 {
				t.Errorf("--budget %d: %+v", need, fit)
			}
			if short := with(need - 1); short.code != 2 || !needsBudget.MatchString(short.stderr) {
				t.Errorf("--budget %d: %+v", need-1, short)
			}
		})
	}
}
