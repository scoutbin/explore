package hidden_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/scoutbin/explore/internal/hidden"
)

func TestBuiltin(t *testing.T) {
	testcases := []struct {
		name    string
		hidden  []string
		visible []string
	}{
		{"env files",
			[]string{".env", "a/.env", ".env.local", ".env.production", ".env.example.bak", ".env.", "a/b/.env.ci"},
			[]string{".environment", "env", "x.env", ".env.example", ".env.sample", ".env.template", "a/.env.example"}},
		{"keys and keystores",
			[]string{"a.pem", "server.key", "a/b/c.p12", "c.pfx", "c.jks", "c.keystore", "vault.kdbx", ".pem", "key.PEM"},
			[]string{"pem", "key", "a.pem.txt", "a.keys", "keystore", "a.jks.md", "monkey"}},
		{"ssh private keys",
			[]string{"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "home/id_rsa"},
			[]string{"id_rsa.pub", "id_ed25519.pub", "id_rsa2", "my_id_rsa", "id_rs"}},
		{"registry and login credentials",
			[]string{".npmrc", ".yarnrc.yml", ".pypirc", ".netrc", ".git-credentials", ".htpasswd", "pkg/.npmrc"},
			[]string{".yarnrc", ".yarnrc.yaml", "npmrc", ".npmrc.bak", ".htaccess", ".gitignore"}},
		{"cloud credentials",
			[]string{"credentials", "credentials.json", "service-account.json", "service-account-prod.json", "service-accounts.json", "a/service-account-x.json"},
			[]string{"credentials.go", "credentials.yaml", "my-credentials", "service-account", "service-account.yaml", "service.json"}},
		{"terraform state and variables",
			[]string{"terraform.tfstate", "terraform.tfstate.backup", "prod.tfvars", "a/b/x.tfstate", ".tfvars"},
			[]string{"main.tf", "x.tfstate.old", "x.tfvars.example", "tfstate"}},
		{"credential directories",
			[]string{".ssh/config", ".ssh/known_hosts", "a/.gnupg/pubring.kbx", ".aws/config", ".kube/config", ".docker/config.json", "a/b/.ssh/deep/er/f"},
			[]string{"ssh/config", "my.ssh/config", ".sshd/config", "aws/config", ".docker-compose/a"}},
	}
	var set hidden.Set
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			for _, p := range tc.hidden {
				if !set.Hidden(p, false) {
					t.Errorf("%q is visible, want hidden", p)
				}
			}
			for _, p := range tc.visible {
				if set.Hidden(p, false) {
					t.Errorf("%q is hidden, want visible", p)
				}
			}
		})
	}
}

func TestBuiltinMatching(t *testing.T) {
	testcases := []struct {
		name  string
		rel   string
		isDir bool
		want  bool
	}{
		{"upper case env", ".ENV", false, true},
		{"mixed case env variant", ".Env.Local", false, true},
		{"example in other case stays visible", ".ENV.EXAMPLE", false, false},
		{"upper case suffix", "KEY.PEM", false, true},
		{"upper case ssh key", "ID_RSA", false, true},
		{"mixed case credentials", "Credentials.JSON", false, true},
		{"mixed case service account", "Service-Account-X.Json", false, true},
		{"mixed case terraform", "A.TfState", false, true},
		{"upper case credential directory", ".SSH/config", false, true},
		{"mixed case credential directory", "a/.Aws/credentials", false, true},
		{"credential directory itself", ".ssh", true, true},
		{"nested credential directory itself", "a/.kube", true, true},
		{"file named like a credential directory", ".ssh", false, true},
		{"directory named like a credential file is code", "src/credentials", true, false},
		{"directory with a key suffix is not a file", "certs.pem", true, false},
		{"file below a directory with a key suffix", "certs.pem/readme.md", false, false},
		{"directory named env", ".env", true, false},
		{"trailing slash does not hide a credential", ".env/", false, true},
		{"dot segments do not hide a credential", "./a/../.env", false, true},
		{"double slash does not hide a credential", "a//.env", false, true},
		{"the root", "", true, false},
	}
	var set hidden.Set
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := set.Hidden(tc.rel, tc.isDir); got != tc.want {
				t.Errorf("Hidden(%q, dir=%v) = %v, want %v", tc.rel, tc.isDir, got, tc.want)
			}
		})
	}
}

func extend(t *testing.T, set hidden.Set, root, dir, content string) hidden.Set {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(dir))
	if err := os.MkdirAll(full, 0o755); err != nil {
		t.Fatal(err)
	}
	if content != "" {
		if err := os.WriteFile(filepath.Join(full, ".exploreignore"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	next, err := set.Extend(root, dir)
	if err != nil {
		t.Fatal(err)
	}
	return next
}

type probe struct {
	rel   string
	isDir bool
	want  bool
}

func TestExploreIgnore(t *testing.T) {
	testcases := []struct {
		name string
		// dirs lists the directories ("" for the root) a walk enters in order, files
		// maps a directory to its .exploreignore.
		dirs   []string
		files  map[string]string
		probes []probe
	}{
		{"root file hides by gitignore syntax", []string{""},
			map[string]string{"": "secrets/\n*.private\n/notes.txt\n# comment\n"},
			[]probe{
				{"secrets", true, true}, {"secrets/a.go", false, true}, {"a/secrets", true, true},
				{"x.private", false, true}, {"a/b/x.private", false, true},
				{"notes.txt", false, true}, {"a/notes.txt", false, false},
				{"secrets", false, false}, {"main.go", false, false},
			}},
		{"naming the path does not bring it back", []string{""},
			map[string]string{"": "legacy/\n"},
			[]probe{{"legacy/a.go", false, true}, {"legacy", true, true}}},
		{"a bang line undoes an earlier line of the same file", []string{""},
			map[string]string{"": "*.private\n!public.private\n"},
			[]probe{{"a.private", false, true}, {"public.private", false, false}}},
		{"a bang line cannot reveal a built-in path", []string{""},
			map[string]string{"": "!.env\n!*.pem\n!.ssh/\n!.ssh/config\n!id_rsa\n"},
			[]probe{
				{".env", false, true}, {"a/key.pem", false, true}, {".ssh/config", false, true}, {"id_rsa", false, true},
			}},
		{"a bang line cannot reveal a built-in path that the file also hides", []string{""},
			map[string]string{"": ".env\n!.env\n"},
			[]probe{{".env", false, true}}},
		{"a file below a directory a bang line re-includes still follows git rules", []string{""},
			map[string]string{"": "dir/*\n!dir/ok\n"},
			[]probe{{"dir/ok", false, false}, {"dir/no", false, true}}},
		{"a nested file applies to its directory only", []string{"", "sub"},
			map[string]string{"sub": "*.gen\n/local\n"},
			[]probe{
				{"sub/a.gen", false, true}, {"sub/deep/a.gen", false, true}, {"sub/local", false, true},
				{"sub/deep/local", false, false}, {"a.gen", false, false}, {"other/a.gen", false, false},
			}},
		{"a nested bang line cannot reveal what a parent hid", []string{"", "sub"},
			map[string]string{"": "*.private\nsub/hide/\n", "sub": "!*.private\n!hide/\n!hide/a\n"},
			[]probe{{"sub/a.private", false, true}, {"sub/hide", true, true}, {"sub/hide/a", false, true}}},
		{"a nested file adds to a parent", []string{"", "sub"},
			map[string]string{"": "a.txt\n", "sub": "b.txt\n"},
			[]probe{{"sub/a.txt", false, true}, {"sub/b.txt", false, true}, {"b.txt", false, false}}},
		{"three levels", []string{"", "a", "a/b"},
			map[string]string{"": "r\n", "a": "s\n", "a/b": "t\n"},
			[]probe{
				{"a/b/r", false, true}, {"a/b/s", false, true}, {"a/b/t", false, true},
				{"a/t", false, false}, {"t", false, false}, {"a/s", false, true}, {"s", false, false},
			}},
		{"directory without a file adds nothing", []string{"", "empty"},
			map[string]string{},
			[]probe{{"empty/a", false, false}}},
		{"the file itself is hidden", []string{""},
			map[string]string{"": "x\n"},
			[]probe{{".exploreignore", false, true}, {"a/.exploreignore", false, true}, {"a/.ExploreIgnore", false, true}}},
		{"patterns are case sensitive", []string{""},
			map[string]string{"": "Private/\n"},
			[]probe{{"Private", true, true}, {"private", true, false}}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			var set hidden.Set
			for _, dir := range tc.dirs {
				set = extend(t, set, root, dir, tc.files[dir])
			}
			for _, p := range tc.probes {
				if got := set.Hidden(p.rel, p.isDir); got != p.want {
					t.Errorf("Hidden(%q, dir=%v) = %v, want %v", p.rel, p.isDir, got, p.want)
				}
			}
		})
	}
}

func TestExtendDoesNotChangeTheParent(t *testing.T) {
	root := t.TempDir()
	parent := extend(t, hidden.Set{}, root, "", "a\n")
	one := extend(t, parent, root, "x", "b\n")
	two := extend(t, parent, root, "y", "c\n")
	if one.Hidden("x/c", false) || two.Hidden("y/b", false) || parent.Hidden("x/b", false) {
		t.Error("a set leaked rules of a sibling")
	}
	if !one.Hidden("x/b", false) || !two.Hidden("y/c", false) || !two.Hidden("y/a", false) {
		t.Error("a set lost its own rules")
	}
}

func TestExtendFailsClosed(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "elsewhere")
	if err := os.WriteFile(target, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, ".exploreignore")); err != nil {
		t.Fatal(err)
	}
	if _, err := (hidden.Set{}).Extend(root, ""); err == nil {
		t.Error("a symlinked .exploreignore was accepted")
	}
}

func TestCheck(t *testing.T) {
	testcases := []struct {
		name  string
		files map[string]string
		rel   string
		isDir bool
		want  bool
	}{
		{"built-in credential", nil, "a/id_rsa", false, true},
		{"plain file", map[string]string{".exploreignore": "x\n"}, "a/b.go", false, false},
		{"root file hides", map[string]string{".exploreignore": "*.private\n"}, "a/b.private", false, true},
		{"nested file hides below it", map[string]string{"a/.exploreignore": "b.go\n"}, "a/b.go", false, true},
		{"nested file does not hide beside it", map[string]string{"a/.exploreignore": "b.go\n"}, "c/b.go", false, false},
		{"a hidden ancestor wins over a nested bang line", map[string]string{".exploreignore": "a/\n", "a/.exploreignore": "!b.go\n"}, "a/b.go", false, true},
		{"the root", nil, "", true, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for name, content := range tc.files {
				full := filepath.Join(root, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := hidden.Check(root, tc.rel, tc.isDir)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("Check(%q, dir=%v) = %v, want %v", tc.rel, tc.isDir, got, tc.want)
			}
		})
	}
}
