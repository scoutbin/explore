package app_test

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

// routeFiles are the fixture of the calls without a command name: a file
// named like a command and the hidden secret/ directory of fixture.
func routeFiles() files {
	f := maps.Clone(refsFiles)
	f["map"] = "plain text\n"
	f["cache"] = "plain text\n"
	return f
}

func TestRouteEqualsTheExplicitCommand(t *testing.T) {
	dir := fixture(t, routeFiles())
	testcases := []struct {
		name     string
		args     []string
		explicit []string
	}{
		{"no arguments", nil, []string{"map"}},
		{"a file", []string{"a.go"}, []string{"outline", "a.go"}},
		{"a directory", []string{"sub"}, []string{"outline", "sub"}},
		{"a file named like a command, with ./", []string{"./map"}, []string{"outline", "./map"}},
		{"a file named like the cache command, with ./", []string{"./cache"}, []string{"outline", "./cache"}},
		{"a symbol", []string{"a.go#NewStore"}, []string{"refs", "NewStore"}},
		{"a member", []string{"a.go#Store.Open"}, []string{"refs", "Store.Open"}},
		{"a line that defines a symbol", []string{"a.go:8"}, []string{"refs", "NewStore"}},
		{"a line inside a member", []string{"a.go:13"}, []string{"refs", "Store.Open"}},
		{"a word", []string{"Store"}, []string{"find", "Store"}},
		{"--files with a word that names a file", []string{"--files", "a.go"}, []string{"find", "--files", "a.go"}},
		{"--files with a word that names a directory", []string{"--files", "sub"}, []string{"find", "--files", "sub"}},
		{"--files with several words", []string{"--files", "sub", "deep"}, []string{"find", "--files", "sub deep"}},
		{"several words", []string{"store", "open"}, []string{"find", "store open"}},
		{"a missing path", []string{"nope/a.go"}, []string{"find", "nope/a.go"}},
		{"a symbol of a missing path", []string{"nope.go#Store"}, []string{"find", "nope.go#Store"}},
		{"a hidden directory", []string{"secret"}, []string{"find", "secret"}},
		{"a hidden file", []string{"secret/hidden.go"}, []string{"find", "secret/hidden.go"}},
		{"a symbol of a hidden file", []string{"secret/hidden.go#Hidden"}, []string{"find", "secret/hidden.go#Hidden"}},
		{"a line of a hidden file", []string{"secret/hidden.go:3"}, []string{"find", "secret/hidden.go:3"}},
		{"a range of a hidden file", []string{"secret/hidden.go:1-2"}, []string{"find", "secret/hidden.go:1-2"}},
		{"a command name after --", []string{"--", "map"}, []string{"find", "map"}},
		{"a file after --", []string{"--", "a.go"}, []string{"find", "a.go"}},
		{"a flag-like word after --", []string{"--", "-x", "open"}, []string{"find", "--", "-x open"}},
		{"a flag of map", []string{"--depth", "1", "--lang", "go"}, []string{"map", "--depth", "1", "--lang", "go"}},
		{"a flag of outline", []string{"--offset", "1", "--budget", "300", "a.go"}, []string{"outline", "--offset", "1", "--budget", "300", "a.go"}},
		{"a flag of refs", []string{"--limit", "1", "a.go#Store"}, []string{"refs", "--limit", "1", "Store"}},
		{"flags of find", []string{"--text", "--context", "0", "--include", "*.go", "--include", "*.txt", "Open"}, []string{"find", "--text", "--context", "0", "--include", "*.go", "--include", "*.txt", "Open"}},
		{"the format of every route", []string{"--json", "a.go:12"}, []string{"refs", "--json", "Store.Open"}},
		{"the root", []string{"--root", dir, "--no-cache", "sub"}, []string{"outline", "--root", dir, "--no-cache", "sub"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, tc.args...)
			want := run(t, dir, tc.explicit...)
			if got != want {
				t.Fatalf("routed %+v\nexplicit %+v", got, want)
			}
			if got.code == 2 {
				t.Fatalf("a usage error: %+v", got)
			}
		})
	}
}

func TestRouteNamesTheRoutedCommand(t *testing.T) {
	dir := fixture(t, routeFiles())
	testcases := []struct {
		args    []string
		command string
	}{
		{nil, "map"},
		{[]string{"sub"}, "outline"},
		{[]string{"a.go#Store"}, "refs"},
		{[]string{"a.go:5"}, "refs"},
		{[]string{"Store"}, "find"},
		{[]string{"--files", "sub"}, "find"},
	}
	for _, tc := range testcases {
		t.Run(tc.command, func(t *testing.T) {
			got := run(t, dir, append([]string{"--json"}, tc.args...)...)
			var doc struct{ Command string }
			if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil || doc.Command != tc.command {
				t.Fatalf("command = %q, want %q (%v)\n%s", doc.Command, tc.command, err, got.stdout)
			}
		})
	}
}

func TestRoutePrintsTheExplicitCommandToContinue(t *testing.T) {
	testcases := []struct {
		args    []string
		files   files
		command string
	}{
		{[]string{"--limit", "1", "Store"}, routeFiles(), "find"},
		{[]string{"--limit", "1", "a.go#Store.Open"}, routeFiles(), "refs"},
		{[]string{"--budget", "100", "--depth", "3", "."}, routeFiles(), "outline"},
		{[]string{"--budget", "250"}, mapFiles, "map"},
	}
	for _, tc := range testcases {
		t.Run(tc.command, func(t *testing.T) {
			got := run(t, fixture(t, tc.files), tc.args...)
			next := mapTextNext(got.stderr)
			if next == "" {
				t.Fatalf("no continuation footer:\n%s", got.stdout)
			}
			if words := nextArgs(t, next); words[0] != tc.command {
				t.Errorf("next = %q, want it to start with explore %s", next, tc.command)
			}
		})
	}
}

func TestRouteUsageErrors(t *testing.T) {
	dir := fixture(t, routeFiles())
	s := schema(t)
	testcases := []struct {
		name string
		args []string
		want string
	}{
		{"a find flag on map", []string{"--limit", "5"}, "--limit does not apply to map"},
		{"a find flag on outline", []string{"--text", "a.go"}, "--text does not apply to outline"},
		{"a map flag on refs", []string{"--depth", "2", "a.go#Store"}, "--depth does not apply to refs"},
		{"a map flag on find", []string{"--depth", "2", "Store"}, "--depth does not apply to find"},
		{"a refs flag on map", []string{"--lang", "go", "--offset", "1"}, "--offset does not apply to map"},
		{"a line range", []string{"a.go:1-3"}, "explore show a.go:1-3"},
		{"a count range", []string{"a.go:2+2"}, "explore show a.go:2+2"},
		{"a regex", []string{"a.go:/Store/"}, "explore show a.go:/Store/"},
		{"an unknown flag", []string{"--nope"}, "unknown flag --nope"},
	}
	for _, tc := range testcases {
		for _, asJSON := range []bool{false, true} {
			name := tc.name
			args := tc.args
			if asJSON {
				name += " as JSON"
				args = append([]string{"--json"}, args...)
			}
			t.Run(name, func(t *testing.T) {
				got := run(t, dir, args...)
				if got.code != 2 || !strings.Contains(got.stderr, tc.want) {
					t.Fatalf("got %+v, want exit 2 with %q", got, tc.want)
				}
				if !asJSON {
					if got.stdout != "" {
						t.Errorf("stdout = %q, want nothing", got.stdout)
					}
					return
				}
				validate(t, s, got.stdout)
				var doc struct {
					Error struct{ Code, Message string }
				}
				if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil || doc.Error.Code != "usage" || !strings.Contains(doc.Error.Message, tc.want) {
					t.Errorf("error = %+v (%v)", doc.Error, err)
				}
			})
		}
	}
}

func TestRouteLineWithoutSymbolExitsOne(t *testing.T) {
	dir := fixture(t, routeFiles())
	testcases := []struct {
		name string
		arg  string
	}{
		{"before any symbol", "a.go:1"},
		{"a text file", "notes.txt:1"},
		{"past the end", "a.go:999"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, dir, tc.arg)
			if got.code != 1 || got.stdout != "" || !strings.HasPrefix(got.stderr, tc.arg+": ") {
				t.Fatalf("got %+v, want exit 1 with a reason on stderr", got)
			}
		})
	}
}

func TestRouteHiddenPathLeaksNothing(t *testing.T) {
	dir := fixture(t, routeFiles())
	for _, arg := range []string{"secret/hidden.go", "secret/hidden.go#Hidden", "secret/hidden.go:3", "secret/more"} {
		got := run(t, dir, "--json", arg)
		for _, leak := range []string{`"outline"`, `"refs"`, "Hidden()", "hidden text"} {
			if strings.Contains(got.stdout, leak) || strings.Contains(got.stderr, leak) {
				t.Errorf("%s leaks %q: %+v", arg, leak, got)
			}
		}
		if !strings.Contains(got.stdout, `"command":"find"`) {
			t.Errorf("%s is not a find: %s", arg, got.stdout)
		}
	}
}
