package lang_test

import (
	"testing"

	"github.com/scoutbin/explore/internal/lang"
)

func TestFingerprintDistinguishesBuiltins(t *testing.T) {
	seen := map[[32]byte]string{}
	for _, l := range lang.Builtins() {
		fp := l.Fingerprint()
		if other, ok := seen[fp]; ok {
			t.Errorf("%s and %s share a fingerprint", l.ID, other)
		}
		seen[fp] = l.ID
	}
}

func TestFingerprintTracksParseInputs(t *testing.T) {
	base, ok := lang.ByID("go")
	if !ok {
		t.Fatal("go is not a built-in language")
	}
	testcases := []struct {
		name   string
		mutate func(l *lang.Language)
		same   bool
	}{
		{"unchanged", func(*lang.Language) {}, true},
		{"extensions", func(l *lang.Language) { l.Extensions = append(l.Extensions, ".x") }, true},
		{"id", func(l *lang.Language) { l.ID += "x" }, false},
		{"grammar", func(l *lang.Language) { l.Wasm = append(append([]byte{}, l.Wasm...), 0) }, false},
		{"tags", func(l *lang.Language) { l.Tags = append(append([]byte{}, l.Tags...), '\n') }, false},
		{"boundary", func(l *lang.Language) {
			l.Tags = append(append([]byte{}, l.Wasm[len(l.Wasm)-1]), l.Tags...)
			l.Wasm = l.Wasm[:len(l.Wasm)-1]
		}, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			l := base
			tc.mutate(&l)
			if got := l.Fingerprint() == base.Fingerprint(); got != tc.same {
				t.Errorf("same fingerprint = %v, want %v", got, tc.same)
			}
		})
	}
}
