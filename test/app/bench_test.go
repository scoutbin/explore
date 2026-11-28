package app_test

import (
	"fmt"
	"os"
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
	dir := generatedTree(b)
	args := []string{"outline", "pkg"}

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
