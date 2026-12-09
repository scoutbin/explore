package app_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/app"
)

func skippedParse(t *testing.T, stdout string) int {
	t.Helper()
	var doc struct {
		Coverage struct {
			Skipped map[string]int `json:"skipped"`
		} `json:"coverage"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Coverage.Skipped["parse"]
}

// slowGo is a source that takes the parser far longer than the tick of the
// coarsest clock, so that a 1ns limit is reached on every platform. It names
// Store, so that refs, which only parses files with the name, parses it too.
func slowGo() string {
	var b strings.Builder
	b.WriteString("package slow\n\nvar Store int\n")
	for i := 0; b.Len() < 256<<10; i++ {
		fmt.Fprintf(&b, "func F%d(a, b int) int { return a + b*%d }\n", i, i)
	}
	return b.String()
}

func TestParsesThatHitTheTimeLimitAreRetried(t *testing.T) {
	dir := fixture(t, files{"slow.go": slowGo()})
	deps := func(first, retry time.Duration) app.Deps {
		return app.Deps{
			Getwd: func() (string, error) { return dir, nil }, Home: "/nonexistent-home",
			ParseTimeout: first, RetryTimeout: retry,
		}
	}
	commands := [][]string{
		{"find", "Store", "--json"},
		{"find", "Strore", "--json"},
		{"refs", "Store", "--json"},
		{"map", "--json"},
	}
	for _, args := range commands {
		t.Run(args[0]+" "+args[1], func(t *testing.T) {
			want := runWith(t, deps(0, 0), args...)
			if want.code != 0 && want.code != 1 {
				t.Fatalf("baseline exit %d: %+v", want.code, want)
			}
			retried := runWith(t, deps(time.Nanosecond, 0), args...)
			if retried != want {
				t.Errorf("retried run differs:\n got %+v\nwant %+v", retried, want)
			}
			stuck := runWith(t, deps(time.Nanosecond, time.Nanosecond), args...)
			if stuck.code != 0 && stuck.code != 1 {
				t.Fatalf("exit %d: %+v", stuck.code, stuck)
			}
			if got, base := skippedParse(t, stuck.stdout), skippedParse(t, want.stdout); got <= base {
				t.Errorf("skipped parse = %d with both limits at 1ns, want more than %d", got, base)
			}
		})
	}
}

func TestRetriedParseIsCached(t *testing.T) {
	dir := fixture(t, nil)
	cache := filepath.Join(t.TempDir(), "explore")
	call := func(first, retry time.Duration) result {
		return runWith(t, app.Deps{
			Getwd: func() (string, error) { return dir, nil }, Home: "/nonexistent-home",
			CacheDir: cache, Build: testBuild, ParseTimeout: first, RetryTimeout: retry,
		}, "find", "Store", "--json")
	}
	first := call(time.Nanosecond, 0)
	if skippedParse(t, first.stdout) != skippedParse(t, call(0, 0).stdout) {
		t.Fatal("the retry did not parse the files")
	}
	// Nothing can be parsed within 1ns, so only the cache can give the symbols.
	if again := call(time.Nanosecond, time.Nanosecond); again != first {
		t.Errorf("the retried parses were not cached:\n got %+v\nwant %+v", again, first)
	}
}
