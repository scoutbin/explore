package cache_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/cache"
	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/shape"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/walk"
)

const build = "test-build"

var old = time.Now().Add(-time.Hour).UnixNano()

func goLang(t testing.TB) lang.Language {
	t.Helper()
	l, ok := lang.ByID("go")
	if !ok {
		t.Fatal("no go language")
	}
	return l
}

func open(t testing.TB, dir, build string) *cache.Cache {
	t.Helper()
	c, err := cache.Open(cache.Config{Dir: dir, Root: "/repo", Build: build})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// sample has every kind of item the cache stores.
func sample() symbols.File {
	return symbols.File{
		Symbols: []symbols.Symbol{
			{Kind: symbols.Class, Name: "Store", Signature: "struct", Spaced: true, Exported: true, Doc: "Store keeps sessions.", StartLine: 3, EndLine: 9, BodyLine: 3},
			{Kind: symbols.Method, Name: "Open", Container: "Store", StartLine: 11, EndLine: 16, BodyLine: 11, Shape: shape.Shape{Size: 9, Whole: 1 << 60, Grams: []uint32{3, 70000, 1 << 31}}},
			{Kind: symbols.Function, Name: "tiny", StartLine: 18, EndLine: 18, Shape: shape.Shape{Size: 2, Whole: 7}},
			{Kind: symbols.Other, Tag: "macro", Name: "open", Container: "Store", StartLine: 5, EndLine: 5},
		},
		References: []symbols.Reference{{Kind: "call", Name: "open", Line: 12}},
		Imports:    []symbols.Import{{Path: "fmt", Line: 1}},
		Partial:    true,
		Build:      symbols.BuildTagged,
	}
}

func file(path string) walk.File {
	return walk.File{Path: path, Lang: "go", Size: 100, ModTime: old, Inode: 7, Ctime: old}
}

// files lists the regular files below dir.
func files(t testing.TB, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// entries lists the parse entries below dir.
func entries(t testing.TB, dir string) []string {
	t.Helper()
	return files(t, filepath.Join(dir, "parse"))
}

func write(t testing.TB, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
