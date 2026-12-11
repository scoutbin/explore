package app_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const benchFiles = 2000

// generatedTree writes a repository of benchFiles Go files in one directory.
func generatedTree(b *testing.B) string {
	b.Helper()
	dir := b.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	pkg := filepath.Join(dir, "pkg")
	if err := os.Mkdir(pkg, 0o755); err != nil {
		b.Fatal(err)
	}
	for i := range benchFiles {
		var src strings.Builder
		fmt.Fprintf(&src, "package pkg\n\nimport \"fmt\"\n\n// T%[1]d holds state.\ntype T%[1]d struct {\n\tname string\n}\n\n", i)
		for j := range 12 {
			fmt.Fprintf(&src, "// Method%[2]d does work.\nfunc (t *T%[1]d) Method%[2]d(n int) string {\n\treturn fmt.Sprint(t.name, n)\n}\n\n", i, j)
		}
		if err := os.WriteFile(filepath.Join(pkg, fmt.Sprintf("f%d.go", i)), []byte(src.String()), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	age(b, dir)
	return dir
}

func BenchmarkOutlineDirectory(b *testing.B) {
	benchColdWarm(b, generatedTree(b), "outline", "pkg")
}

// benchColdWarm times a call on an empty cache and on a cache the call itself
// has filled.
func benchColdWarm(b *testing.B, dir string, args ...string) {
	b.Helper()
	b.Run("cold", func(b *testing.B) {
		for range b.N {
			b.StopTimer()
			cacheDir, err := os.MkdirTemp("", "explore-bench-cache")
			if err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
			runCached(b, dir, cacheDir, testBuild, args...)
			b.StopTimer()
			os.RemoveAll(cacheDir)
		}
	})
	b.Run("warm", func(b *testing.B) {
		cacheDir := b.TempDir()
		// The second call reads every file the first wrote. On some systems a
		// file scanner makes that first read slow, which is not a warm call.
		runCached(b, dir, cacheDir, testBuild, args...)
		runCached(b, dir, cacheDir, testBuild, args...)
		b.ResetTimer()
		for range b.N {
			runCached(b, dir, cacheDir, testBuild, args...)
		}
	})
}

// BenchmarkOutlineFile is the outline of one file the parse cache has not
// seen, which needs a compiled grammar: compiled in memory with --no-cache, and
// loaded from the compiled code a first call stored.
func BenchmarkOutlineFile(b *testing.B) {
	dir := b.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	src := filepath.Join(dir, "a.go")
	write := func(n int) {
		if err := os.WriteFile(src, fmt.Appendf(nil, "package a\n\nfunc F%d() {}\n", n), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	age(b, dir)
	for _, tc := range []struct {
		name  string
		extra []string
	}{{"no-cache", []string{"--no-cache"}}, {"compiled-cache", nil}} {
		b.Run(tc.name, func(b *testing.B) {
			cacheDir := b.TempDir()
			args := append([]string{"outline", "a.go"}, tc.extra...)
			write(-1)
			runCached(b, dir, cacheDir, testBuild, args...)
			b.ResetTimer()
			for i := range b.N {
				b.StopTimer()
				write(i)
				b.StartTimer()
				runCached(b, dir, cacheDir, testBuild, args...)
			}
		})
	}
}

const mapBenchFiles = 10000

// generatedModule writes a Go module of mapBenchFiles files in 100 packages,
// each importing the next, so that map has an import graph to rank.
func generatedModule(b *testing.B) string {
	b.Helper()
	dir := b.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	write(".git/HEAD", "ref: refs/heads/main\n")
	write("go.mod", "module example.com/bench\n\ngo 1.22\n")
	perPackage := mapBenchFiles / 100
	for i := range mapBenchFiles {
		pkg, n := i/perPackage, i%perPackage
		var src strings.Builder
		fmt.Fprintf(&src, "package p%d\n\nimport _ \"example.com/bench/area%d/p%d\"\n\n", pkg, (pkg+1)%100/10, (pkg+1)%100)
		fmt.Fprintf(&src, "// T%[1]d holds state.\ntype T%[1]d struct{ name string }\n\n", n)
		for j := range 6 {
			fmt.Fprintf(&src, "func (t *T%[1]d) Method%[2]d(n int) int { return n }\n\n", n, j)
		}
		fmt.Fprintf(&src, "func %s() {}\n", uniqueName(i))
		write(fmt.Sprintf("area%d/p%d/f%d.go", pkg/10, pkg, n), src.String())
	}
	age(b, dir)
	return dir
}

// uniqueName is a lowercase, letters-only identifier that is one query token
// and belongs to file i alone.
func uniqueName(i int) string {
	name := []byte("uq")
	for range 4 {
		name = append(name, byte('a'+i%26))
		i /= 26
	}
	return string(name)
}

func BenchmarkMap(b *testing.B) {
	benchColdWarm(b, generatedModule(b), "map")
}

// BenchmarkSearch is find and refs over the 10,000 files of generatedModule.
// find-common asks for a name every file defines, so it parses them all.
func BenchmarkSearch(b *testing.B) {
	dir := generatedModule(b)
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"find", []string{"find", uniqueName(1234)}},
		{"find-common", []string{"find", "Method3"}},
		{"find-text", []string{"find", "--text", "return n"}},
		{"refs", []string{"refs", uniqueName(1234)}},
	} {
		b.Run(tc.name, func(b *testing.B) { benchColdWarm(b, dir, tc.args...) })
	}
}

// BenchmarkOutlineGenerated is the outline of one file of generatedModule.
func BenchmarkOutlineGenerated(b *testing.B) {
	benchColdWarm(b, generatedModule(b), "outline", "area3/p37/f5.go")
}

// BenchmarkOutlinePopulatedCache is a warm outline of one file of
// generatedModule on a cache that holds the parse results of all its files,
// which a call that writes nothing must not walk.
func BenchmarkOutlinePopulatedCache(b *testing.B) {
	dir, cacheDir := generatedModule(b), b.TempDir()
	runCached(b, dir, cacheDir, testBuild, "map")
	runCached(b, dir, cacheDir, testBuild, "outline", "area3/p37/f5.go")
	b.ResetTimer()
	for range b.N {
		runCached(b, dir, cacheDir, testBuild, "outline", "area3/p37/f5.go")
	}
}

// BenchmarkGoroot runs the commands on the Go standard library, 12,000 files,
// where it is installed.
func BenchmarkGoroot(b *testing.B) {
	goroot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		b.Skipf("go env GOROOT: %v", err)
	}
	src := filepath.Join(strings.TrimSpace(string(goroot)), "src")
	if _, err := os.Stat(src); err != nil {
		b.Skipf("no Go source at %s", src)
	}
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"map", []string{"map"}},
		{"find", []string{"find", "ParseDuration"}},
		{"find-text", []string{"find", "--text", "connection reset by peer"}},
		{"refs", []string{"refs", "ParseDuration"}},
	} {
		b.Run(tc.name, func(b *testing.B) { benchColdWarm(b, src, append(tc.args, "--root", src)...) })
	}
}
