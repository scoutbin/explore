package symbols_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/lang/core"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/wasm"
)

// extract runs the real grammar of l over src.
func extract(t testing.TB, rt *wasm.Runtime, l lang.Language, src []byte) symbols.File {
	t.Helper()
	ctx := context.Background()
	pool := wasm.NewPool(rt, wasm.NewModule(core.Wasm), wasm.NewModule(l.Wasm), l.Symbol)
	defer pool.Close(ctx)
	inst, err := pool.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Put(ctx, inst)
	f, err := symbols.Extract(ctx, inst, l, src)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func newRuntime(t testing.TB) *wasm.Runtime {
	t.Helper()
	rt := wasm.NewRuntime(context.Background())
	t.Cleanup(func() { rt.Close(context.Background()) })
	return rt
}

// render writes one line per symbol, reference and import, with every field the query
// decides, so a wrong capture shows up in the diff. A signature that follows
// whitespace in the source starts with a space.
func render(f symbols.File) string {
	var b strings.Builder
	fmt.Fprintf(&b, "partial: %v\n\nsymbols:\n", f.Partial)
	for _, s := range f.Symbols {
		kind := s.Kind.String()
		if s.Tag != "" {
			kind = s.Tag
		}
		name := s.Name
		if s.Container != "" {
			name = s.Container + "." + name
		}
		body := "-"
		if s.BodyLine > 0 {
			body = fmt.Sprint(s.BodyLine)
		}
		sig := s.Signature
		if s.Spaced {
			sig = " " + sig
		}
		fmt.Fprintf(&b, "%d-%d %s %s exported=%v body=%s sig=%q doc=%q\n", s.StartLine, s.EndLine, kind, name, s.Exported, body, sig, docPrefix(s.Doc))
	}
	b.WriteString("\nimports:\n")
	for _, i := range f.Imports {
		fmt.Fprintf(&b, "%d %s\n", i.Line, i.Path)
	}
	b.WriteString("\nrefs:\n")
	for _, r := range f.References {
		fmt.Fprintf(&b, "%d %s %s\n", r.Line, r.Kind, r.Name)
	}
	return b.String()
}

func docPrefix(doc string) string {
	const n = 48
	if r := []rune(doc); len(r) > n {
		return string(r[:n]) + "..."
	}
	return doc
}
