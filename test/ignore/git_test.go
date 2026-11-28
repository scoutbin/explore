package ignore_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/ignore"
)

// TestAgainstGit compares the engine with `git check-ignore` on a fixture tree.
func TestAgainstGit(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not on PATH")
	}
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(git, args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "HOME="+repo)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "core.ignorecase", "false")

	files := map[string]string{
		".git/info/exclude": "excluded.txt\n/only-root-exclude\n",
		".gitignore": strings.Join([]string{
			"# comment", "", "*.log", "!keep.log", "build/", "/rooted", "docs/**/*.tmp", "**/cache", "out/**",
			"trailing   ", `escaped\ `, `\#hash`, `\!bang`, "[ab]c", "[!ab]d", "?x", "a**z", "excluded.txt", "!only-root-exclude",
		}, "\n") + "\n",
		"sub/.gitignore":        "*.txt\n!keep.txt\n/local\nnested/\n",
		"sub/deep/.gitignore":   "!x.txt\n",
		"vendor/.gitignore":     "!keep\n",
		"top/.gitignore":        "/*\n!/src\n/src/*\n!/src/keep\n",
		"a.log":                 "",
		"keep.log":              "",
		"x/keep.log":            "",
		"x/y/a.log":             "",
		"build/o":               "",
		"x/build/o":             "",
		"rooted":                "",
		"x/rooted":              "",
		"docs/a.tmp":            "",
		"docs/p/q/a.tmp":        "",
		"other/a.tmp":           "",
		"cache/z":               "",
		"x/cache":               "",
		"out/a":                 "",
		"out/b/c":               "",
		"trailing":              "",
		"trailing   ":           "",
		"escaped ":              "",
		"#hash":                 "",
		"!bang":                 "",
		"ac":                    "",
		"cc":                    "",
		"bd":                    "",
		"cd":                    "",
		"zx":                    "",
		"zxx":                   "",
		"az":                    "",
		"a/z":                   "",
		"abbz":                  "",
		"excluded.txt":          "",
		"sub/excluded.txt":      "",
		"only-root-exclude":     "",
		"sub/only-root-exclude": "",
		"sub/a.txt":             "",
		"sub/keep.txt":          "",
		"sub/deep/a.txt":        "",
		"sub/deep/x.txt":        "",
		"sub/local":             "",
		"sub/x/local":           "",
		"sub/nested/f":          "",
		"sub/y/nested":          "",
		"a.txt":                 "",
		"vendor/keep":           "",
		"top/src/a":             "",
		"top/src/keep":          "",
		"top/other/f":           "",
	}
	for rel, content := range files {
		path := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var stack ignore.Stack
	exclude, err := ignore.Load(filepath.Join(repo, ".git", "info", "exclude"), "")
	if err != nil {
		t.Fatal(err)
	}
	stack = append(stack, exclude)
	type entry struct {
		rel   string
		isDir bool
	}
	var entries []entry
	err = filepath.WalkDir(repo, func(path string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(repo, path)
		rel = filepath.ToSlash(rel)
		if rel == ".git" {
			return fs.SkipDir
		}
		if rel == "." {
			return nil
		}
		entries = append(entries, entry{rel, de.IsDir()})
		if !de.IsDir() && de.Name() == ".gitignore" {
			base := strings.TrimPrefix(filepath.ToSlash(filepath.Dir(rel)), ".")
			rules, err := ignore.Load(path, base)
			if err != nil {
				return err
			}
			stack = append(stack, rules)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		cmd := exec.Command(git, "check-ignore", "-q", "--no-index", "--", e.rel)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "HOME="+repo)
		err := cmd.Run()
		var exit *exec.ExitError
		var want bool
		switch {
		case err == nil:
			want = true
		case errors.As(err, &exit) && exit.ExitCode() == 1:
			want = false
		default:
			t.Fatalf("git check-ignore %s: %v", e.rel, err)
		}
		if got := stack.Ignored(e.rel, e.isDir); got != want {
			t.Errorf("%s (dir=%v): got %v, git says %v", e.rel, e.isDir, got, want)
		}
	}
}
