package lang_test

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/lang/bash"
	"github.com/scoutbin/explore/internal/lang/core"
	"github.com/scoutbin/explore/internal/lang/csharp"
	"github.com/scoutbin/explore/internal/lang/golang"
	"github.com/scoutbin/explore/internal/lang/java"
	"github.com/scoutbin/explore/internal/lang/javascript"
	"github.com/scoutbin/explore/internal/lang/python"
	"github.com/scoutbin/explore/internal/lang/rust"
	"github.com/scoutbin/explore/internal/lang/typescript"
)

const (
	lockPath = "../../scripts/grammars/grammars.lock"
	langDir  = "../../internal/lang"
)

// lockedHashes maps "core" and every grammar name in the lock to the hash of its embedded file.
func lockedHashes(t *testing.T) map[string]string {
	t.Helper()
	f, err := os.Open(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	hashes := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 0 || fields[0] == "tool" || fields[0] == "tags-base" || strings.HasPrefix(fields[0], "#") {
			continue
		}
		hashes[fields[0]] = fields[len(fields)-1]
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return hashes
}

func TestEmbeddedModulesMatchLock(t *testing.T) {
	testcases := []struct {
		name string
		wasm []byte
	}{
		{"core", core.Wasm},
		{golang.ID, golang.Wasm},
		{python.ID, python.Wasm},
		{bash.ID, bash.Wasm},
		{typescript.ID, typescript.Wasm},
		{rust.ID, rust.Wasm},
		{javascript.ID, javascript.Wasm},
		{java.ID, java.Wasm},
		{csharp.ID, csharp.Wasm},
	}
	locked := lockedHashes(t)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			want, ok := locked[tc.name]
			if !ok {
				t.Fatalf("%s is not in grammars.lock", tc.name)
			}
			sum := sha256.Sum256(tc.wasm)
			if got := hex.EncodeToString(sum[:]); got != want {
				t.Fatalf("sha256 = %s, grammars.lock has %s", got, want)
			}
		})
	}

	var names []string
	for _, tc := range testcases {
		names = append(names, tc.name)
	}
	for name := range locked {
		if !slices.Contains(names, name) {
			t.Errorf("grammars.lock lists %s, which has no lang package under test", name)
		}
	}
	entries, err := os.ReadDir(langDir)
	if err != nil {
		t.Fatal(err)
	}
	packages := 0
	for _, e := range entries {
		if e.IsDir() {
			packages++
		}
	}
	if packages != len(testcases) {
		t.Errorf("%s has %d packages, want %d", langDir, packages, len(testcases))
	}
}
