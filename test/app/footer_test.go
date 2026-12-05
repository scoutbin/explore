package app_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Results are the only thing on stdout: the omitted line and the coverage line
// of a text call are on stderr, and the fold markers of show are content.
func TestTextFootersAreOnStderr(t *testing.T) {
	many40, selectors40 := manyFiles(40)
	testcases := []struct {
		name        string
		files       files
		args        []string
		wantMore    bool
		wantScanned bool
	}{
		{"find", findFiles, []string{"find", "store", "--limit", "2"}, true, true},
		{"find on the last page", findFiles, []string{"find", "store", "--offset", "8"}, false, true},
		{"find files", pathFiles, []string{"find", "--files", "route", "--limit", "1"}, true, true},
		{"refs", refsFiles, []string{"refs", "Open", "--limit", "1"}, true, true},
		{"similar", similarFiles, []string{"similar", "--lang", "go", "return a + b", "--limit", "1"}, true, true},
		{"map", mapFiles, []string{"map", "--budget", "250"}, true, true},
		{"outline", routeFiles(), []string{"outline", ".", "--depth", "3", "--budget", "100"}, true, false},
		{"show", many40, append([]string{"show", "--budget", "100"}, selectors40...), true, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, fixture(t, tc.files), tc.args...)
			if got.code != 0 {
				t.Fatalf("%+v", got)
			}
			for line := range strings.Lines(got.stdout) {
				if strings.HasPrefix(line, "-- scanned ") || strings.HasPrefix(line, "-- ") && strings.Contains(line, " more: ") {
					t.Errorf("footer on stdout: %q", line)
				}
			}
			if more := strings.Contains(got.stderr, " more: "); more != tc.wantMore {
				t.Errorf("omitted line on stderr = %v, want %v:\n%s", more, tc.wantMore, got.stderr)
			}
			if scanned := strings.Contains(got.stderr, "-- scanned "); scanned != tc.wantScanned {
				t.Errorf("coverage line on stderr = %v, want %v:\n%s", scanned, tc.wantScanned, got.stderr)
			}
			if tc.wantMore && tc.wantScanned && strings.Index(got.stderr, " more: ") > strings.Index(got.stderr, "-- scanned ") {
				t.Errorf("the omitted line must come before the coverage line:\n%s", got.stderr)
			}
		})
	}
}

func TestShowFoldMarkersStayOnStdout(t *testing.T) {
	got := run(t, showFixture(t), "show", "big.py#Big", "--budget", "400")
	if got.code != 0 || !foldLine.MatchString(got.stdout) || strings.Contains(got.stderr, "folded") {
		t.Fatalf("%+v", got)
	}
}

// manyFiles is n small files that each define a handler and call Target, and
// the selectors of the first ones.
func manyFiles(n int) (files, []string) {
	fs := files{}
	var selectors []string
	for i := range n {
		name := fmt.Sprintf("d%02d/h.go", i)
		fs[name] = fmt.Sprintf("package h\n\nfunc Handle%02d() {\n\tTarget()\n}\n\nfunc Target() {}\n", i)
		selectors = append(selectors, name)
	}
	return fs, selectors
}

// What a call echoes about its flags, such as --root and --no-cache in the
// command that continues it, never changes the results that fit the budget.
func TestStdoutDoesNotDependOnTheEchoedFlags(t *testing.T) {
	many, selectors := manyFiles(40)
	testcases := []struct {
		name  string
		files files
		args  []string
	}{
		{"find", many, []string{"find", "handle", "--limit", "40"}},
		{"refs", many, []string{"refs", "Target", "--limit", "40"}},
		{"similar", many, []string{"similar", "d00/h.go#Handle00", "--limit", "40"}},
		{"outline", many, []string{"outline", "."}},
		{"map", mapFiles, []string{"map"}},
		{"show", many, append([]string{"show"}, selectors...)},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixture(t, tc.files)
			distinct := map[string]bool{}
			for _, budget := range []int{100, 110, 130, 160, 200, 260, 330, 400, 600} {
				b := []string{"--budget", strconv.Itoa(budget)}
				plain := run(t, dir, slices.Concat(tc.args, b)...)
				echoed := run(t, dir, slices.Concat(tc.args, b, []string{"--root", dir, "--no-cache"})...)
				if plain.code != echoed.code || plain.stdout != echoed.stdout {
					t.Fatalf("budget %d: stdout differs with --root and --no-cache\nplain:\n%s\nechoed:\n%s", budget, plain.stdout, echoed.stdout)
				}
				withinBudget(t, plain.stdout, budget)
				distinct[plain.stdout] = true
			}
			if len(distinct) < 2 {
				t.Fatalf("the budgets never changed the output, so the test proves nothing")
			}
		})
	}
}
