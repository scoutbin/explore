package detect_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/scoutbin/explore/internal/detect"
)

func TestKinds(t *testing.T) {
	testcases := []struct {
		path     string
		manifest bool
		build    bool
	}{
		{"go.mod", true, false},
		{"sub/package.json", true, false},
		{"requirements-dev.txt", true, false},
		{"app/App.csproj", true, false},
		{"all.sln", true, false},
		{"build.gradle.kts", true, false},
		{"go.sum", false, false},
		{"requirements.md", false, false},
		{"Dockerfile", false, true},
		{"docker/Dockerfile.prod", false, true},
		{"Makefile", false, true},
		{"justfile", false, true},
		{".github/workflows/ci.yml", false, true},
		{".github/workflows/ci.yaml", false, false},
		{".github/workflows/sub/ci.yml", false, false},
		{"docs/ci.yml", false, false},
	}
	for _, tc := range testcases {
		t.Run(tc.path, func(t *testing.T) {
			if got := detect.IsManifest(tc.path); got != tc.manifest {
				t.Errorf("IsManifest = %v", got)
			}
			if got := detect.IsBuild(tc.path); got != tc.build {
				t.Errorf("IsBuild = %v", got)
			}
		})
	}
}

func TestTests(t *testing.T) {
	paths := []string{
		"a_test.go", "pkg/b_test.go", "web/x.test.ts", "web/y.spec.js", "py/test_a.py", "py/b_test.py",
		"test/data.txt", "test/sub/a_test.go", "tests/t.txt", "web/__tests__/z.js",
		"app/src/test/java/T.java", "app/src/main/M.java", "latest/notes.md", "contest.go",
		"src/x_test.rs", "bin/run_test", "lib/test_util.rb", "src/UserTest.java", "tools/SmokeTest",
		"src/UserTests.cs", "tools/SmokeTests", "spec/user.rb", "specs/a.rb",
	}
	want := []string{
		"*_test.go 3", "*.test.* 1", "*.spec.* 1", "test_*.py 1", "*_test.py 1",
		"*_test.* 1", "*_test 1", "test_* 1", "*Test.* 1", "*Test 1", "*Tests.* 1", "*Tests 1",
		"src/test/ 1", "test/ 1", "tests/ 1", "__tests__/ 1", "spec/ 1", "specs/ 1",
	}
	if got := groups(detect.Tests(paths)); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if got := detect.Tests([]string{"main.go"}); got != nil {
		t.Fatalf("a repository without tests has groups: %v", got)
	}
}

func groups(gs []detect.TestGroup) []string {
	var out []string
	for _, g := range gs {
		out = append(out, fmt.Sprintf("%s %d", g.Pattern, g.Files))
	}
	return out
}

func TestPathEntries(t *testing.T) {
	testcases := []struct {
		path   string
		reason string
		cmdDir string
	}{
		{"src/main.rs", "src/main.rs", ""},
		{"c/src/main.rs", "src/main.rs", ""},
		{"lib/main.rs", "", ""},
		{"src/bin/tool.rs", "src/bin", ""},
		{"src/bin/tool.go", "", ""},
		{"pkg/__main__.py", "__main__.py", ""},
		{"cmd/tool/main.go", "", "cmd/tool"},
		{"svc/cmd/tool/sub/x.go", "", "svc/cmd/tool"},
		{"cmd/main.go", "", ""},
	}
	for _, tc := range testcases {
		t.Run(tc.path, func(t *testing.T) {
			if got := detect.PathEntry(tc.path); got != tc.reason {
				t.Errorf("PathEntry = %q, want %q", got, tc.reason)
			}
			if got := detect.CmdDir(tc.path); got != tc.cmdDir {
				t.Errorf("CmdDir = %q, want %q", got, tc.cmdDir)
			}
		})
	}
}

func ruleOf(t *testing.T, reason string) detect.Rule {
	t.Helper()
	for _, r := range detect.Rules {
		if r.Reason == reason {
			return r
		}
	}
	t.Fatalf("no rule %q", reason)
	return detect.Rule{}
}

func TestRules(t *testing.T) {
	testcases := []struct {
		reason string
		text   string
		want   int
	}{
		{"package main", "package main\n\nfunc main() {}\n", 3},
		{"package main", "// doc\npackage main\n\nimport \"os\"\n\nfunc main() {\n}\n", 6},
		{"package main", "package lib\n\nfunc main() {}\n", 0},
		{"package main", "package main\n\nfunc (t T) main() {}\n", 0},
		{"__main__ block", "def f(): pass\n\nif __name__ == '__main__':\n    f()\n", 3},
		{"__main__ block", "    if __name__ == \"__main__\":\n", 0},
		{"__main__ block", "# if __name__ == \"__main__\":\n", 0},
		{"static void main", "class A {\n  public static void main(String[] a) {}\n}\n", 2},
		{"static void main", "class A {\n  void main() {}\n}\n", 0},
		{"static Main", "class P {\n  static int Main(string[] a) => 0;\n}\n", 2},
		{"static Main", "class P {\n  int Main() => 0;\n}\n", 0},
		{"shebang", "#!/bin/sh\necho\n", 1},
		{"shebang", "\n#!/bin/sh\n", 0},
		{"shebang", "echo '#!'\n", 0},
	}
	for i, tc := range testcases {
		t.Run(fmt.Sprint(i, " ", tc.reason), func(t *testing.T) {
			if got := ruleOf(t, tc.reason).Line([]byte(tc.text)); got != tc.want {
				t.Fatalf("Line = %d, want %d for %q", got, tc.want, tc.text)
			}
		})
	}
}

func TestRuleApplies(t *testing.T) {
	testcases := []struct {
		reason string
		path   string
		lang   string
		want   bool
	}{
		{"package main", "x/main.go", "go", true},
		{"package main", "x/main.py", "python", false},
		{"shebang", "bin/tool", "", true},
		{"shebang", "web/scripts/run", "bash", true},
		{"shebang", "src/tool", "bash", false},
		{"shebang", "bin/sub/tool", "", false},
	}
	for _, tc := range testcases {
		t.Run(tc.reason+" "+tc.path, func(t *testing.T) {
			if got := ruleOf(t, tc.reason).Applies(tc.path, tc.lang); got != tc.want {
				t.Fatalf("Applies = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRead(t *testing.T) {
	testcases := []struct {
		name    string
		path    string
		data    string
		module  string
		targets []string
	}{
		{"go.mod", "svc/go.mod", "// c\nmodule example.com/svc\n\ngo 1.22\n", "go example.com/svc svc", nil},
		{"go.mod quoted", "go.mod", "module \"example.com/q\"\n", "go example.com/q ", nil},
		{"go.mod without module", "go.mod", "go 1.22\n", "", nil},
		{
			"package.json", "web/package.json", `{"name":"web","main":"src/i.js","bin":{"b":"bin/b.js","a":"bin/a.js"}}`,
			"node web web", []string{"package.json main [web/src/i.js]", "package.json bin [web/bin/a.js]", "package.json bin [web/bin/b.js]"},
		},
		{"package.json string bin", "package.json", `{"name":"x","bin":"cli.js"}`, "node x ", []string{"package.json bin [cli.js]"}},
		{"package.json invalid", "package.json", `{"name":`, "", nil},
		{"package.json without name", "package.json", `{"private":true}`, "", nil},
		{
			"Cargo.toml", "rs/Cargo.toml", "[package]\nname = \"crate-x\"\n\n[[bin]]\nname = \"t\"\npath = \"src/t.rs\"\n\n[dependencies]\nname = \"ignored\"\n",
			"rust crate_x rs", []string{"Cargo.toml [[bin]] [rs/src/t.rs]"},
		},
		{
			"pyproject.toml", "py/pyproject.toml", "[project]\nname = \"p\"\n\n[project.scripts]\ncli = \"pkg.cli:main\"\n",
			"python  py", []string{"pyproject.toml [project.scripts] [py/pkg/cli.py py/pkg/cli/__init__.py py/src/pkg/cli.py py/src/pkg/cli/__init__.py]"},
		},
		{"other file", "Makefile", "module x\n", "", nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			m := detect.Read(tc.path, []byte(tc.data))
			module := ""
			if m.Module != nil {
				module = fmt.Sprintf("%s %s %s", m.Module.Kind, m.Module.Name, m.Module.Dir)
			}
			if module != tc.module {
				t.Errorf("module %q, want %q", module, tc.module)
			}
			var targets []string
			for _, target := range m.Targets {
				targets = append(targets, fmt.Sprintf("%s %v", target.Reason, target.Candidates))
			}
			if !slices.Equal(targets, tc.targets) {
				t.Errorf("targets %q, want %q", targets, tc.targets)
			}
		})
	}
}

func TestIsPlatformFile(t *testing.T) {
	testcases := []struct {
		path string
		want bool
	}{
		{"a/file_linux.go", true},
		{"a/file_linux_arm64.go", true},
		{"a/file_arm64.go", true},
		{"a/file_windows_test.go", true},
		{"a/linux.go", false},
		{"a/file_unix.go", false},
		{"a/file.go", false},
		{"a/my_file.go", false},
	}
	for _, tc := range testcases {
		t.Run(tc.path, func(t *testing.T) {
			if got := detect.IsPlatformFile(tc.path); got != tc.want {
				t.Errorf("IsPlatformFile(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

func TestTestScope(t *testing.T) {
	testcases := []struct {
		path, dir, rel string
		ok             bool
	}{
		{"a/b/x_test.go", "a/b", ".", true},
		{"x_test.go", ".", ".", true},
		{"a/web.spec.ts", "a", ".", true},
		{"test/app/x_test.go", ".", "app", true},
		{"web/tests/ui/deep/a.js", "web", "ui/deep", true},
		{"a/__tests__/z.js", "a", ".", true},
		{"tests/test_x.py", ".", ".", true},
		{"src/test/java/A.java", ".", "java", true},
		{"a/b/x.go", "", "", false},
		{"a/contest/x.go", "", "", false},
	}
	for _, tc := range testcases {
		t.Run(tc.path, func(t *testing.T) {
			dir, rel, ok := detect.TestScope(tc.path)
			if dir != tc.dir || rel != tc.rel || ok != tc.ok {
				t.Errorf("TestScope(%q) = %q, %q, %v, want %q, %q, %v", tc.path, dir, rel, ok, tc.dir, tc.rel, tc.ok)
			}
		})
	}
}

func TestReadGoModRequires(t *testing.T) {
	testcases := []struct {
		name string
		data string
		want []string
	}{
		{"block", "module m\n\nrequire (\n\tgithub.com/a/b v1.0.0\n\tgolang.org/x/net v0.1.0 // indirect\n)\n", []string{"github.com/a/b", "golang.org/x/net"}},
		{"single line", "module m\nrequire github.com/a/b v1.0.0\n", []string{"github.com/a/b"}},
		{"replace and exclude are not requires", "module m\n\nreplace (\n\tgithub.com/a/b => ../b\n)\nexclude github.com/c/d v1.0.0\n", nil},
		{"commented out", "module m\n// require github.com/a/b v1\n", nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			m := detect.Read("go.mod", []byte(tc.data))
			if m.Module == nil || m.Module.Name != "m" || !slices.Equal(m.Module.Requires, tc.want) {
				t.Errorf("got %+v, want name m and requires %q", m.Module, tc.want)
			}
		})
	}
}
