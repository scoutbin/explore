// Package detect recognises the files that describe a repository: manifests,
// build files, tests and entry points. It works on paths and on text it is
// given, and never runs or interprets what it reads.
package detect

import (
	"cmp"
	"path"
	"slices"
	"strings"
)

var (
	manifestNames = []string{
		"go.mod", "package.json", "Cargo.toml", "pyproject.toml", "requirements*.txt",
		"pom.xml", "build.gradle", "build.gradle.kts", "*.csproj", "*.sln",
	}
	buildNames = []string{"Dockerfile*", "Makefile", "justfile"}
)

// IsManifest reports whether p is a package manifest.
func IsManifest(p string) bool { return matchesName(manifestNames, p) }

// auxiliaryDirs are directory names whose content is test input, vendored or
// generated rather than part of the project.
var auxiliaryDirs = []string{
	"testdata", "fixture", "fixtures", "vendor", "node_modules", "third_party",
}

// IsAuxiliary reports whether the file p sits in a directory that holds test
// input, vendored code or generator sources: testdata, a vendor or fixture
// directory, or a directory whose name starts with "_" or ".".
func IsAuxiliary(p string) bool {
	dir, _ := path.Split(p)
	for seg := range strings.SplitSeq(strings.TrimSuffix(dir, "/"), "/") {
		if seg != "" && (seg[0] == '_' && seg != "__tests__" || seg[0] == '.' || slices.Contains(auxiliaryDirs, seg)) {
			return true
		}
	}
	return false
}

// IsBuild reports whether p is a Dockerfile, Makefile, justfile or GitHub
// Actions workflow.
func IsBuild(p string) bool {
	if dir, base := path.Split(p); dir == ".github/workflows/" {
		return strings.HasSuffix(base, ".yml")
	}
	return matchesName(buildNames, p)
}

func matchesName(globs []string, p string) bool {
	base := path.Base(p)
	return slices.ContainsFunc(globs, func(g string) bool {
		ok, _ := path.Match(g, base)
		return ok
	})
}

// A test pattern is a file name glob or a directory path. File patterns come
// first, and src/test before test, so that a file is counted once under the
// most specific pattern.
var (
	testFiles = []string{"*_test.go", "*.test.*", "*.spec.*", "test_*.py", "*_test.py", "*_test.*", "*_test", "test_*", "*Test.*", "*Test", "*Tests.*", "*Tests"}
	testDirs  = []string{"src/test", "test", "tests", "__tests__", "spec", "specs"}
)

// TestGroup is a test pattern with the number of files that match it.
type TestGroup struct {
	Pattern string
	Files   int
}

// Tests groups the test files among paths by the pattern they match first.
// Groups come in pattern order, and patterns without files are left out.
func Tests(paths []string) []TestGroup {
	counts := map[string]int{}
	for _, p := range paths {
		if pattern := testPattern(p); pattern != "" {
			counts[pattern]++
		}
	}
	dirs := make([]string, len(testDirs))
	for i, d := range testDirs {
		dirs[i] = d + "/"
	}
	var out []TestGroup
	for _, pattern := range slices.Concat(testFiles, dirs) {
		if n := counts[pattern]; n > 0 {
			out = append(out, TestGroup{pattern, n})
		}
	}
	return out
}

// IsTest reports whether p is a test file or sits in a test directory.
func IsTest(p string) bool { return testPattern(p) != "" }

func testPattern(p string) string {
	base := path.Base(p)
	for _, g := range testFiles {
		if ok, _ := path.Match(g, base); ok {
			return g
		}
	}
	dirs := strings.Split(path.Dir(p), "/")
	for _, d := range testDirs {
		if containsRun(dirs, strings.Split(d, "/")) {
			return d + "/"
		}
	}
	return ""
}

// containsRun reports whether run appears in segs as consecutive elements.
func containsRun(segs, run []string) bool {
	for i := 0; i+len(run) <= len(segs); i++ {
		if slices.Equal(segs[i:i+len(run)], run) {
			return true
		}
	}
	return false
}

// TestScope says what the test file p covers: the package at Dir, or, for a
// file below a test directory, the packages whose path is Dir joined with Rel,
// where Rel is the path from the test directory to the file and "." for none.
// ok is false when p is not a test file.
func TestScope(p string) (dir, rel string, ok bool) {
	var segs []string
	if d := path.Dir(p); d != "." {
		segs = strings.Split(d, "/")
	}
	for i := range segs {
		for _, d := range testDirs {
			run := strings.Split(d, "/")
			if i+len(run) <= len(segs) && slices.Equal(segs[i:i+len(run)], run) {
				rel = path.Join(segs[i+len(run):]...)
				return cmp.Or(path.Join(segs[:i]...), "."), cmp.Or(rel, "."), true
			}
		}
	}
	if testPattern(p) == "" {
		return "", "", false
	}
	return path.Dir(p), ".", true
}
