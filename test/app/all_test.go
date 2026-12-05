package app_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// allCommands are calls whose default limit or budget cuts the output of a
// repository of many files. explicit is the same call with caps far above what
// it prints.
var allCommands = []struct {
	name     string
	args     []string
	explicit []string
}{
	{"find", []string{"find", "handle"}, []string{"--limit", "1000", "--budget", "100000"}},
	{"refs", []string{"refs", "Target"}, []string{"--limit", "1000", "--budget", "100000"}},
	{"similar", []string{"similar", "d00/h.go#Handle00"}, []string{"--limit", "1000", "--budget", "100000"}},
	{"outline", []string{"outline", ".", "--depth", "2"}, []string{"--budget", "100000"}},
	{"map", []string{"map"}, []string{"--budget", "100000"}},
	{"show", nil, []string{"--budget", "100000"}},
}

func TestAllLiftsTheCaps(t *testing.T) {
	many, selectors := manyFiles(300)
	dir := fixture(t, many)
	s := schema(t)
	for _, tc := range allCommands {
		args := tc.args
		if tc.name == "show" {
			args = append([]string{"show"}, selectors...)
		}
		t.Run(tc.name, func(t *testing.T) {
			capped := run(t, dir, args...)
			if !strings.Contains(capped.stderr, " more: ") {
				t.Fatalf("the default caps cut nothing, so the test proves nothing:\n%s", capped.stderr)
			}
			all := run(t, dir, append(slices.Clone(args), "--all")...)
			again := run(t, dir, append(slices.Clone(args), "--all")...)
			want := run(t, dir, slices.Concat(args, tc.explicit)...)
			if all.code != 0 || all != again || all.stdout != want.stdout || all.stdout == capped.stdout {
				t.Fatalf("--all differs from the explicit caps or between runs:\n%+v\nwant\n%s", all, want.stdout)
			}
			if strings.Contains(all.stderr, " more: ") {
				t.Errorf("--all omitted results:\n%s", all.stderr)
			}

			js := run(t, dir, append(slices.Clone(args), "--all", "--json")...)
			wantJS := run(t, dir, slices.Concat(args, tc.explicit, []string{"--json"})...)
			validate(t, s, js.stdout)
			doc := parse(t, js.stdout)
			if doc.Omitted != nil || doc.Budget.Limit != 0 || !slices.EqualFunc(doc.Results, parse(t, wantJS.stdout).Results, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) }) {
				t.Fatalf("--all --json: omitted %+v, limit %d, results differ from the explicit caps", doc.Omitted, doc.Budget.Limit)
			}
		})
	}
}

func TestAllConflictsWithTheCaps(t *testing.T) {
	testcases := []struct {
		args []string
		want string
	}{
		{[]string{"find", "x", "--all", "--limit", "5"}, "--all cannot be combined with --limit"},
		{[]string{"find", "x", "--all", "--budget", "500"}, "--all cannot be combined with --budget"},
		{[]string{"refs", "x", "--all", "--limit", "5"}, "--all cannot be combined with --limit"},
		{[]string{"similar", "a.go#Add", "--all", "--limit", "5"}, "--all cannot be combined with --limit"},
		{[]string{"map", "--all", "--budget", "500"}, "--all cannot be combined with --budget"},
		{[]string{"outline", ".", "--all", "--budget", "500"}, "--all cannot be combined with --budget"},
		{[]string{"show", "a.go", "--all", "--budget", "500"}, "--all cannot be combined with --budget"},
		{[]string{"--all", "--limit", "5", "x"}, "--all cannot be combined with --limit"},
		{[]string{"find", "x", "--all", "--budget", "500", "--json"}, "--all cannot be combined with --budget"},
	}
	dir := fixture(t, nil)
	for _, tc := range testcases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			got := run(t, dir, tc.args...)
			if got.code != 2 || !strings.Contains(got.stderr, tc.want) {
				t.Fatalf("%+v, want exit 2 and %q", got, tc.want)
			}
		})
	}
}

func TestAllKeepsOffset(t *testing.T) {
	many, _ := manyFiles(300)
	dir := fixture(t, many)
	testcases := [][]string{{"refs", "Target"}, {"find", "handle"}}
	for _, args := range testcases {
		t.Run(args[0], func(t *testing.T) {
			all := run(t, dir, append(slices.Clone(args), "--all")...)
			rest := run(t, dir, append(slices.Clone(args), "--all", "--offset", "30")...)
			lines := strings.SplitAfter(all.stdout, "\n")
			if rest.code != 0 || len(lines) < 60 || rest.stdout != strings.Join(lines[30:], "") || strings.Contains(rest.stderr, " more: ") {
				t.Fatalf("--all --offset 30 is not the tail of --all:\n%+v", rest)
			}
		})
	}
}
