package root_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/scoutbin/explore/internal/root"
)

func mkdir(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func write(t *testing.T, path, content string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func real(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDetect(t *testing.T) {
	testcases := []struct {
		name string
		// setup builds the fixture under tmp and returns the start directory, the
		// home directory, the expected root and the expected info/exclude.
		setup func(t *testing.T, tmp string) (start, home, dir, exclude string)
	}{
		{"git directory from a subdirectory", func(t *testing.T, tmp string) (string, string, string, string) {
			repo := mkdir(t, tmp, "repo")
			mkdir(t, repo, ".git")
			return mkdir(t, repo, "a", "b"), mkdir(t, tmp, "home"), repo, filepath.Join(repo, ".git", "info", "exclude")
		}},
		{"git directory at the start", func(t *testing.T, tmp string) (string, string, string, string) {
			repo := mkdir(t, tmp, "repo")
			mkdir(t, repo, ".git")
			return repo, mkdir(t, tmp, "home"), repo, filepath.Join(repo, ".git", "info", "exclude")
		}},
		{"worktree reads the exclude of the common directory", func(t *testing.T, tmp string) (string, string, string, string) {
			main := mkdir(t, tmp, "main")
			wt := mkdir(t, main, ".git", "worktrees", "wt")
			write(t, filepath.Join(wt, "commondir"), "../..\n")
			tree := mkdir(t, tmp, "wt")
			write(t, filepath.Join(tree, ".git"), "gitdir: "+wt+"\n")
			return mkdir(t, tree, "src"), mkdir(t, tmp, "home"), tree, filepath.Join(main, ".git", "info", "exclude")
		}},
		{"worktree with relative gitdir", func(t *testing.T, tmp string) (string, string, string, string) {
			main := mkdir(t, tmp, "main")
			wt := mkdir(t, main, ".git", "worktrees", "wt")
			write(t, filepath.Join(wt, "commondir"), "../..\n")
			tree := mkdir(t, tmp, "wt")
			write(t, filepath.Join(tree, ".git"), "gitdir: ../main/.git/worktrees/wt\n")
			return tree, mkdir(t, tmp, "home"), tree, filepath.Join(main, ".git", "info", "exclude")
		}},
		{"submodule is its own root", func(t *testing.T, tmp string) (string, string, string, string) {
			super := mkdir(t, tmp, "super")
			mkdir(t, super, ".git", "modules", "sub")
			sub := mkdir(t, super, "sub")
			write(t, filepath.Join(sub, ".git"), "gitdir: ../.git/modules/sub\n")
			return mkdir(t, sub, "pkg"), mkdir(t, tmp, "home"), sub, filepath.Join(super, ".git", "modules", "sub", "info", "exclude")
		}},
		{"git file whose target is missing still marks the root", func(t *testing.T, tmp string) (string, string, string, string) {
			tree := mkdir(t, tmp, "tree")
			write(t, filepath.Join(tree, ".git"), "gitdir: ../gone\n")
			return tree, mkdir(t, tmp, "home"), tree, filepath.Join(tmp, "gone", "info", "exclude")
		}},
		{"git root in the home directory is allowed", func(t *testing.T, tmp string) (string, string, string, string) {
			home := mkdir(t, tmp, "home")
			mkdir(t, home, ".git")
			return mkdir(t, home, "x"), home, home, filepath.Join(home, ".git", "info", "exclude")
		}},
		{"no git uses the start directory", func(t *testing.T, tmp string) (string, string, string, string) {
			dir := mkdir(t, tmp, "plain", "sub")
			return dir, mkdir(t, tmp, "home"), dir, ""
		}},
		{"no git below home uses the start directory", func(t *testing.T, tmp string) (string, string, string, string) {
			home := mkdir(t, tmp, "home")
			dir := mkdir(t, home, "proj")
			return dir, home, dir, ""
		}},
		{"start reached through a symlink is evaluated", func(t *testing.T, tmp string) (string, string, string, string) {
			repo := mkdir(t, tmp, "repo")
			mkdir(t, repo, ".git")
			link := filepath.Join(tmp, "link")
			if err := os.Symlink(repo, link); err != nil {
				t.Fatal(err)
			}
			return link, mkdir(t, tmp, "home"), repo, filepath.Join(repo, ".git", "info", "exclude")
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			tmp := real(t, t.TempDir())
			start, home, dir, exclude := tc.setup(t, tmp)
			got, err := root.Detect(start, home)
			if err != nil {
				t.Fatal(err)
			}
			if got.Dir != dir || got.Exclude != exclude {
				t.Errorf("got {%s, %s}, want {%s, %s}", got.Dir, got.Exclude, dir, exclude)
			}
		})
	}
}

func TestDetectRefuses(t *testing.T) {
	testcases := []struct {
		name  string
		setup func(t *testing.T, tmp string) (start, home string)
	}{
		{"home directory", func(t *testing.T, tmp string) (string, string) {
			home := mkdir(t, tmp, "home")
			return home, home
		}},
		{"home reached through a symlink", func(t *testing.T, tmp string) (string, string) {
			home := mkdir(t, tmp, "home")
			link := filepath.Join(tmp, "homelink")
			if err := os.Symlink(home, link); err != nil {
				t.Fatal(err)
			}
			return home, link
		}},
		{"file system root", func(t *testing.T, tmp string) (string, string) {
			return string(filepath.Separator), ""
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			start, home := tc.setup(t, real(t, t.TempDir()))
			if _, err := root.Detect(start, home); !errors.Is(err, root.ErrNeedRoot) {
				t.Errorf("got %v, want ErrNeedRoot", err)
			}
		})
	}
}

func TestOpenAllowsHome(t *testing.T) {
	home := real(t, t.TempDir())
	got, err := root.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if got.Dir != home || got.Exclude != "" {
		t.Errorf("got %+v", got)
	}
}

func TestOpenErrors(t *testing.T) {
	tmp := real(t, t.TempDir())
	write(t, filepath.Join(tmp, "file"), "")
	bad := mkdir(t, tmp, "bad")
	write(t, filepath.Join(bad, ".git"), "not a gitdir line\n")
	for _, dir := range []string{filepath.Join(tmp, "missing"), filepath.Join(tmp, "file"), bad} {
		if _, err := root.Open(dir); err == nil {
			t.Errorf("Open(%s) succeeded", dir)
		}
	}
}

func TestResolve(t *testing.T) {
	tmp := real(t, t.TempDir())
	repo := mkdir(t, tmp, "repo")
	mkdir(t, repo, ".git")
	write(t, filepath.Join(repo, "src", "a.go"), "")
	mkdir(t, repo, "dir")
	outside := mkdir(t, tmp, "outside")
	write(t, filepath.Join(outside, "secret"), "")
	for link, target := range map[string]string{
		"inlink":     filepath.Join(repo, "src", "a.go"),
		"outlink":    outside,
		"outfile":    filepath.Join(outside, "secret"),
		"dir/up":     "../../outside",
		"dangling":   filepath.Join(outside, "nothing"),
		"indangling": "nothing",
	} {
		if err := os.Symlink(target, filepath.Join(repo, link)); err != nil {
			t.Fatal(err)
		}
	}
	r, err := root.Open(repo)
	if err != nil {
		t.Fatal(err)
	}

	testcases := []struct {
		name    string
		in      string
		want    string
		outside bool
		wantErr bool
	}{
		{name: "relative file", in: "src/a.go", want: "src/a.go"},
		{name: "relative with dot segments", in: "./src/../src/a.go", want: "src/a.go"},
		{name: "absolute inside", in: filepath.Join(repo, "src", "a.go"), want: "src/a.go"},
		{name: "the root", in: ".", want: ""},
		{name: "the root as absolute path", in: repo, want: ""},
		{name: "missing path inside", in: "src/new/b.go", want: "src/new/b.go"},
		{name: "symlink to a file inside", in: "inlink", want: "src/a.go"},
		{name: "parent escape", in: "../outside/secret", outside: true},
		{name: "deep parent escape", in: "src/../../outside", outside: true},
		{name: "absolute outside", in: filepath.Join(outside, "secret"), outside: true},
		{name: "symlink to a directory outside", in: "outlink", outside: true},
		{name: "file through a symlinked directory outside", in: "outlink/secret", outside: true},
		{name: "missing path through a symlinked directory outside", in: "outlink/new", outside: true},
		{name: "symlink to a file outside", in: "outfile", outside: true},
		{name: "relative symlink escaping from a subdirectory", in: "dir/up/secret", outside: true},
		{name: "dangling symlink", in: "dangling", wantErr: true},
		{name: "dangling symlink inside", in: "indangling", wantErr: true},
		{name: "file used as directory", in: "src/a.go/x", wantErr: true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := r.Resolve(tc.in)
			switch {
			case tc.outside:
				if !errors.Is(err, root.ErrOutside) {
					t.Errorf("got (%q, %v), want ErrOutside", got, err)
				}
			case tc.wantErr:
				if err == nil {
					t.Errorf("got (%q, %v), want an error", got, err)
				}
			default:
				if err != nil || got != tc.want {
					t.Errorf("got (%q, %v), want %q", got, err, tc.want)
				}
			}
		})
	}
}
