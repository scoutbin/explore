package wasm_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/scoutbin/explore/internal/wasm"
)

func TestCompileSurvivesLosingTheCacheDirectory(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "code", "build")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	rt := newRuntime(t, wasm.WithCompilationCacheDir(dir))
	if err := os.RemoveAll(filepath.Dir(dir)); err != nil {
		t.Fatal(err)
	}
	inst, err := link(ctx, t, rt, "go")
	if err != nil {
		t.Fatalf("a runtime whose cache directory was removed must still compile: %v", err)
	}
	inst.Close(ctx)
}
