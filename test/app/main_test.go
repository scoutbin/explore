package app_test

import (
	"os"
	"runtime/debug"
	"testing"
)

// Each call opens a wasm runtime that reserves linear memory for every parallel
// instance of a grammar. The runtimes of finished calls are garbage, but the
// default collector pacing lets them pile up to gigabytes in one test binary. A
// memory limit makes the collector reclaim them first.
func TestMain(m *testing.M) {
	debug.SetMemoryLimit(1 << 30)
	os.Exit(m.Run())
}
