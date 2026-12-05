package app_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/app"
)

// changes are the ways a.go can differ at read time from when the walk listed
// it: skipped is the reason it is counted under, and vanishes says it is in no
// count.
var changes = []struct {
	name     string
	apply    func(path string) error
	skipped  string
	vanishes bool
}{
	{"removed", os.Remove, "", true},
	{"became binary", func(p string) error { return os.WriteFile(p, []byte("package a\x00\n"), 0o644) }, "", true},
	{"became too big", func(p string) error {
		return os.WriteFile(p, []byte("package a\n// "+strings.Repeat("x\n// ", 400_000)), 0o644)
	}, "size", false},
	{"became non-UTF-8", func(p string) error { return os.WriteFile(p, []byte("package a\n// caf\xe9\n"), 0o644) }, "encoding", false},
	{"got long lines", func(p string) error {
		return os.WriteFile(p, []byte("package a\n// "+strings.Repeat("x", 5000)+"\n"), 0o644)
	}, "long-lines", false},
}

func TestFilesChangingDuringACallAreCountedNotFatal(t *testing.T) {
	commands := []struct {
		args    []string
		fileSet int
	}{
		{[]string{"find", "Store"}, 5},
		{[]string{"find", "Strore"}, 5},
		{[]string{"refs", "NewStore"}, 5},
		{[]string{"map"}, 5},
		{[]string{"similar", "--lang", "go", "return &Store{db: db}"}, 4},
	}
	s := schema(t)
	for _, ch := range changes {
		for _, cmd := range commands {
			t.Run(ch.name+"/"+strings.Join(cmd.args, " "), func(t *testing.T) {
				dir := fixture(t, nil)
				target := filepath.Join(dir, "a.go")
				deps := app.Deps{
					Getwd: func() (string, error) { return dir, nil }, Home: "/nonexistent-home",
					Walked: func() {
						if err := ch.apply(target); err != nil && !os.IsNotExist(err) {
							t.Error(err)
						}
					},
				}
				got := runWith(t, deps, append(cmd.args, "--json")...)
				if got.code != 0 && got.code != 1 {
					t.Fatalf("code %d, stderr %q", got.code, got.stderr)
				}
				validate(t, s, got.stdout)
				if strings.Contains(got.stdout, `"a.go"`) {
					t.Fatalf("a.go is in the results:\n%s", got.stdout)
				}
				var doc struct {
					Coverage struct {
						Scanned int            `json:"scanned"`
						Skipped map[string]int `json:"skipped"`
					} `json:"coverage"`
				}
				if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
					t.Fatal(err)
				}
				total := doc.Coverage.Scanned
				for _, n := range doc.Coverage.Skipped {
					total += n
				}
				want := cmd.fileSet
				if ch.vanishes {
					want--
				}
				if total != want || (ch.skipped != "" && doc.Coverage.Skipped[ch.skipped] != 1) {
					t.Fatalf("coverage %+v, want %d files in all", doc.Coverage, want)
				}
			})
		}
	}
}

func TestCacheBuildCountsFilesChangingDuringTheCall(t *testing.T) {
	for _, ch := range changes {
		t.Run(ch.name, func(t *testing.T) {
			dir := fixture(t, nil)
			deps := app.Deps{
				Getwd: func() (string, error) { return dir, nil }, Home: "/nonexistent-home",
				CacheDir: t.TempDir(), Build: "test",
				Walked: func() {
					if err := ch.apply(filepath.Join(dir, "a.go")); err != nil && !os.IsNotExist(err) {
						t.Error(err)
					}
				},
			}
			got := runWith(t, deps, "cache", "--json")
			if got.code != 0 {
				t.Fatalf("code %d, stderr %q", got.code, got.stderr)
			}
			var doc struct {
				Results []struct {
					Files   int            `json:"files"`
					Text    int            `json:"text"`
					Parsed  int            `json:"parsed"`
					Cached  int            `json:"cached"`
					Skipped map[string]int `json:"skipped"`
				} `json:"results"`
			}
			if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil || len(doc.Results) != 1 {
				t.Fatalf("%v: %s", err, got.stdout)
			}
			r := doc.Results[0]
			if r.Parsed+r.Cached+r.Skipped["parse"] != r.Files-r.Text {
				t.Fatalf("parsed + cached + skipped.parse != files - text: %+v", r)
			}
		})
	}
}
