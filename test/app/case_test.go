package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skipCaseSensitive skips the test on a file system where two spellings of a
// name are two files.
func skipCaseSensitive(t *testing.T, dir string) {
	t.Helper()
	probe := filepath.Join(dir, "case-probe")
	if err := os.WriteFile(probe, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(probe)
	if _, err := os.Lstat(filepath.Join(dir, "CASE-PROBE")); err != nil {
		t.Skip("file system is case-sensitive")
	}
}

func TestCaseVariantsKeepHiddenPathsHidden(t *testing.T) {
	dir := fixture(t, files{
		".exploreignore":   "secrets/\n",
		"secrets/conf.txt": "password hunter2\n",
		"pub/Open.go":      "package pub\n\nfunc Open() {}\n",
	})
	skipCaseSensitive(t, dir)
	testcases := []struct {
		name string
		args []string
	}{
		{"show file", []string{"show", "Secrets/conf.txt"}},
		{"show file upper case", []string{"show", "SECRETS/CONF.TXT"}},
		{"show line selector", []string{"show", "Secrets/conf.txt:1"}},
		{"show symbol selector", []string{"show", "Secrets/conf.txt#password"}},
		{"show absolute", []string{"show", filepath.Join(dir, "SECRETS", "conf.txt")}},
		{"find text in scope", []string{"find", "--text", "hunter2", "Secrets"}},
		{"find text in file scope", []string{"find", "--text", "hunter2", "Secrets/conf.txt"}},
		{"find files in scope", []string{"find", "--files", "conf", "Secrets"}},
		{"outline directory", []string{"outline", "Secrets"}},
		{"refs in scope", []string{"refs", "hunter2", "Secrets"}},
		{"similar selector", []string{"similar", "Secrets/conf.txt#password"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := run(t, dir, tc.args...)
			if strings.Contains(r.stdout+r.stderr, "hunter2") || strings.Contains(r.stdout, "conf.txt") {
				t.Fatalf("hidden content reachable: %+v", r)
			}
			if r.code == 0 {
				t.Fatalf("exit code 0 for a hidden path: %+v", r)
			}
		})
	}
}

func TestCaseVariantsPrintOnDiskSpelling(t *testing.T) {
	parent := t.TempDir()
	skipCaseSensitive(t, parent)
	dir := filepath.Join(parent, "MixedRepo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := fixture(t, files{"Pkg/Rank/Rank.go": "package rank\n\nfunc Rank() {}\n"})
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	testcases := []struct {
		name string
		args []string
		want string
	}{
		{"find files scope", []string{"find", "--files", "rank", "PKG/RANK", "--root", "mixedrepo"}, "Pkg/Rank/Rank.go"},
		{"show file", []string{"show", "pkg/rank/RANK.GO:1", "--root", "mixedrepo"}, "Pkg/Rank/Rank.go"},
		{"root", []string{"map", "--root", "mixedrepo"}, "MixedRepo:"},
		{"root absolute", []string{"map", "--root", filepath.Join(parent, "MIXEDREPO")}, "MixedRepo:"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := run(t, parent, tc.args...)
			if r.code != 0 || !strings.Contains(r.stdout, tc.want) {
				t.Fatalf("want %q in %+v", tc.want, r)
			}
			for _, bad := range []string{"PKG", "RANK/", "pkg/", "mixedrepo", "MIXEDREPO"} {
				if strings.Contains(r.stdout, bad) {
					t.Fatalf("typed spelling %q printed: %s", bad, r.stdout)
				}
			}
		})
	}
}
