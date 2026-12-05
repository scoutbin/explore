package app_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/app"
	"github.com/scoutbin/spine"
	"github.com/scoutbin/spine/term"
)

// A stderr that is not a terminal gets no progress, however long the call
// runs: the clock jumps a minute at every reading.
func TestProgressIsNotWrittenToAPipe(t *testing.T) {
	dir := fixture(t, nil)
	cacheDir := filepath.Join(t.TempDir(), "explore")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var stdout bytes.Buffer
	now := time.Unix(0, 0)
	deps := app.Deps{
		Getwd: func() (string, error) { return dir, nil }, Home: "/nonexistent-home", CacheDir: cacheDir, Build: testBuild,
		Now: func() time.Time { now = now.Add(time.Minute); return now },
	}
	for _, args := range [][]string{{"cache"}, {"cache", "clear"}, {"map"}} {
		env := spine.Env{Stdout: &stdout, Stderr: w, Detect: func(bool, bool) term.Mode { return term.Mode{} }}
		env.OnUsageError = app.OnUsageError(env)
		if code := app.Run(spine.MustLoad([]byte(manifest)), env, deps, args); code != 0 {
			t.Fatalf("%v exited %d", args, code)
		}
	}
	w.Close()
	var stderr bytes.Buffer
	if _, err := stderr.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stderr.String(), "\r") || strings.Contains(stderr.String(), "explore:") {
		t.Errorf("stderr got a progress line: %q", stderr.String())
	}
}
