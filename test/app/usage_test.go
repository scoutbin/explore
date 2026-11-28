package app_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseLevelUsageErrors(t *testing.T) {
	s := schema(t)
	testcases := []struct {
		name string
		args []string
		json bool
	}{
		{"unknown flag", []string{"outline", "a.go", "--nope"}, false},
		{"unknown flag with json", []string{"outline", "a.go", "--nope", "--json"}, true},
		{"missing argument with json first", []string{"--json", "show"}, true},
		{"unknown flag on a routed call with json", []string{"frobnicate", "--nope", "--json"}, true},
		{"json after the end of flags is not the flag", []string{"outline", "--nope", "--", "--json"}, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, t.TempDir(), tc.args...)
			if got.code != 2 {
				t.Fatalf("code = %d, want 2\n%s%s", got.code, got.stdout, got.stderr)
			}
			if !strings.HasPrefix(got.stderr, "error: ") {
				t.Errorf("stderr = %q, want an error line", got.stderr)
			}
			if !tc.json {
				if got.stdout != "" {
					t.Errorf("stdout = %q, want nothing without --json", got.stdout)
				}
				return
			}
			validate(t, s, got.stdout)
			var doc struct {
				Error struct{ Code, Message string }
			}
			if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
				t.Fatal(err)
			}
			if doc.Error.Code != "usage" || !strings.Contains(got.stderr, doc.Error.Message) {
				t.Errorf("error = %+v, stderr = %q", doc.Error, got.stderr)
			}
		})
	}
}
