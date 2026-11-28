package wasm_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/lang/bash"
	"github.com/scoutbin/explore/internal/lang/core"
	"github.com/scoutbin/explore/internal/lang/csharp"
	"github.com/scoutbin/explore/internal/lang/golang"
	"github.com/scoutbin/explore/internal/lang/java"
	"github.com/scoutbin/explore/internal/lang/javascript"
	"github.com/scoutbin/explore/internal/lang/python"
	"github.com/scoutbin/explore/internal/lang/rust"
	"github.com/scoutbin/explore/internal/lang/typescript"
	"github.com/scoutbin/explore/internal/wasm"
)

const oracleDir = "../testdata/oracle"

var langs = []string{"go", "python", "bash", "typescript", "javascript", "rust", "java", "csharp"}

var shipped = map[string][]byte{
	"go":         golang.Wasm,
	"python":     python.Wasm,
	"bash":       bash.Wasm,
	"typescript": typescript.Wasm,
	"csharp":     csharp.Wasm,
	"java":       java.Wasm,
	"rust":       rust.Wasm,
	"javascript": javascript.Wasm,
}

// symbols names the grammar export of a language whose export name differs from its ID.
var symbols = map[string]string{"csharp": "c_sharp"}

func symbol(lang string) string {
	if s, ok := symbols[lang]; ok {
		return s
	}
	return lang
}

// link opens a fresh instance of lang: the shipped core with the shipped grammar linked to it.
func link(ctx context.Context, t testing.TB, rt *wasm.Runtime, lang string) (*wasm.Instance, error) {
	return wasm.Link(ctx, rt, gunzip(t, core.Wasm), sideModule(t, lang), symbol(lang))
}

func gunzip(t testing.TB, b []byte) []byte {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sideModule(t testing.TB, lang string) []byte {
	t.Helper()
	return gunzip(t, shipped[lang])
}

func newRuntime(t testing.TB, opts ...wasm.Option) *wasm.Runtime {
	t.Helper()
	rt := wasm.NewRuntime(context.Background(), opts...)
	t.Cleanup(func() { rt.Close(context.Background()) })
	return rt
}

func fixture(t testing.TB, lang string) (sample []byte, tags string, expected []string) {
	t.Helper()
	dir := filepath.Join(oracleDir, lang)
	samples, err := filepath.Glob(filepath.Join(dir, "sample.*"))
	if err != nil || len(samples) != 1 {
		t.Fatalf("want one sample in %s, got %v (%v)", dir, samples, err)
	}
	read := func(p string) []byte {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	expected = strings.Split(strings.TrimSpace(string(read(filepath.Join(dir, "expected.txt")))), "\n")
	return read(samples[0]), string(read(filepath.Join(dir, "tags.scm"))), expected
}

func TestCapturesMatchTreeSitterCLI(t *testing.T) {
	rt := newRuntime(t)
	for _, lang := range langs {
		t.Run(lang, func(t *testing.T) {
			ctx := context.Background()
			sample, tags, expected := fixture(t, lang)
			inst, err := link(ctx, t, rt, lang)
			if err != nil {
				t.Fatal(err)
			}
			defer inst.Close(ctx)
			tree, err := inst.Parse(ctx, sample)
			if err != nil {
				t.Fatal(err)
			}
			defer tree.Close(ctx)
			query, err := inst.NewQuery(ctx, tags)
			if err != nil {
				t.Fatal(err)
			}
			defer query.Close(ctx)
			caps, err := inst.Captures(ctx, tree, query)
			if err != nil {
				t.Fatal(err)
			}
			got := make([]string, len(caps))
			for i, c := range caps {
				got[i] = fmt.Sprintf("%s %d %d %d:%d %d:%d", query.CaptureName(c.Index), c.StartByte, c.EndByte, c.Start.Row, c.Start.Col, c.End.Row, c.End.Col)
				if c.Match != 0 && i > 0 && c.Match < caps[i-1].Match {
					t.Fatalf("capture %d: match id %d goes backwards from %d", i, c.Match, caps[i-1].Match)
				}
			}
			for i := range max(len(got), len(expected)) {
				if i >= len(got) || i >= len(expected) || got[i] != expected[i] {
					t.Fatalf("capture %d differs (got %d, want %d captures):\n got  %q\n want %q", i, len(got), len(expected), at(got, i), at(expected, i))
				}
			}
		})
	}
}

func at(s []string, i int) string {
	if i < len(s) {
		return s[i]
	}
	return "<none>"
}

func TestMatchIDsGroupCaptures(t *testing.T) {
	ctx := context.Background()
	inst, err := link(ctx, t, newRuntime(t), "go")
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close(ctx)
	tree, err := inst.Parse(ctx, []byte("package p\n\nfunc F() {}\n\nfunc G() {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	query, err := inst.NewQuery(ctx, "(function_declaration name: (identifier) @name) @definition.function")
	if err != nil {
		t.Fatal(err)
	}
	caps, err := inst.Captures(ctx, tree, query)
	if err != nil {
		t.Fatal(err)
	}
	var ids []uint32
	for _, c := range caps {
		ids = append(ids, c.Match)
	}
	if fmt.Sprint(ids) != "[0 0 1 1]" {
		t.Fatalf("match ids = %v, want [0 0 1 1]", ids)
	}
}

func TestQueryErrorReportsOffsetAndType(t *testing.T) {
	testcases := []struct {
		name, query string
		want        wasm.QueryError
	}{
		{"unknown node type", "(function_declaration) (no_such_node)", wasm.QueryError{Offset: 24, Type: 2}},
		{"syntax", "(function_declaration", wasm.QueryError{Offset: 21, Type: 1}},
	}
	ctx := context.Background()
	inst, err := link(ctx, t, newRuntime(t), "go")
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close(ctx)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := inst.NewQuery(ctx, tc.query)
			var qerr *wasm.QueryError
			if !errors.As(err, &qerr) || *qerr != tc.want {
				t.Fatalf("err = %v, want %+v", err, tc.want)
			}
		})
	}
	if _, err := inst.Parse(ctx, []byte("package p")); err != nil {
		t.Fatalf("instance unusable after a query error: %v", err)
	}
}

// craftSide encodes a minimal side module: dylink.0 plus function or global imports.
func craftSide(needed []string, imports ...craftedImport) []byte {
	str := func(s string) []byte { return append([]byte{byte(len(s))}, s...) }
	section := func(id byte, payload []byte) []byte { return append([]byte{id, byte(len(payload))}, payload...) }

	dylink := str("dylink.0")
	dylink = append(dylink, 1, 4, 0, 0, 0, 0)
	if len(needed) > 0 {
		list := []byte{byte(len(needed))}
		for _, n := range needed {
			list = append(list, str(n)...)
		}
		dylink = append(dylink, 2, byte(len(list)))
		dylink = append(dylink, list...)
	}
	entries := []byte{byte(len(imports))}
	for _, imp := range imports {
		entries = append(entries, str(imp.module)...)
		entries = append(entries, str(imp.field)...)
		if imp.global {
			entries = append(entries, 3, 0x7f, 1)
		} else {
			entries = append(entries, 0, 0)
		}
	}
	out := []byte("\x00asm\x01\x00\x00\x00")
	out = append(out, section(0, dylink)...)
	out = append(out, section(1, []byte{1, 0x60, 0, 0})...)
	return append(out, section(2, entries)...)
}

type craftedImport struct {
	module, field string
	global        bool
}

func TestLinkRejectsUnlinkableSideModules(t *testing.T) {
	testcases := []struct {
		name    string
		needed  []string
		imports []craftedImport
		want    string
	}{
		{"unknown module", nil, []craftedImport{{module: "wasi_snapshot_preview1", field: "fd_write"}}, "wasi_snapshot_preview1.fd_write"},
		{"env function the core lacks", nil, []craftedImport{{module: "env", field: "no_such_function"}}, "env.no_such_function"},
		{"unknown env global", nil, []craftedImport{{module: "env", field: "no_such_global", global: true}}, "env.no_such_global"},
		{"GOT.func symbol the core lacks", nil, []craftedImport{{module: "GOT.func", field: "no_such_function", global: true}}, "GOT.func.no_such_function"},
		{"GOT.mem symbol the core lacks", nil, []craftedImport{{module: "GOT.mem", field: "no_such_data", global: true}}, "GOT.mem.no_such_data"},
		{"needed list", []string{"libother.so"}, nil, "needs 1 other modules"},
	}
	coreWasm := gunzip(t, core.Wasm)
	rt := newRuntime(t)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := wasm.Link(context.Background(), rt, coreWasm, craftSide(tc.needed, tc.imports...), "crafted")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestLinkPlacesGOTFuncInTable(t *testing.T) {
	// A core function taken by address resolves through a table slot.
	side := craftSide(nil, craftedImport{module: "GOT.func", field: "explore_glue_version", global: true})
	ctx := context.Background()
	_, err := wasm.Link(ctx, newRuntime(t), gunzip(t, core.Wasm), side, "crafted")
	if err == nil || !strings.Contains(err.Error(), "tree_sitter_crafted") {
		t.Fatalf("err = %v, want a link that got as far as the missing grammar export", err)
	}
}

func TestFailuresBreakOnlyTheInstance(t *testing.T) {
	testcases := []struct {
		name  string
		opts  []wasm.Option
		ctx   func() (context.Context, context.CancelFunc)
		input int
	}{
		{"cancelled context", nil, func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return ctx, cancel
		}, 1 << 20},
		{"deadline during parse", nil, func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), time.Millisecond)
		}, 4 << 20},
		{"memory cap", []wasm.Option{wasm.WithMemoryLimitPages(128)}, func() (context.Context, context.CancelFunc) {
			return context.Background(), func() {}
		}, 16 << 20},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			src := append([]byte("package p\n"), bytes.Repeat([]byte("var x = 1\n"), tc.input/10)...)
			inst, err := link(context.Background(), t, newRuntime(t, tc.opts...), "go")
			if err != nil {
				t.Fatal(err)
			}
			defer inst.Close(context.Background())
			ctx, cancel := tc.ctx()
			defer cancel()
			if _, err := inst.Parse(ctx, src); err == nil {
				t.Fatal("parse succeeded, want an error")
			}
			if _, err := inst.Parse(context.Background(), []byte("package p")); !errors.Is(err, wasm.ErrBroken) {
				t.Fatalf("later parse: err = %v, want ErrBroken", err)
			}

			fresh, err := link(context.Background(), t, newRuntime(t), "go")
			if err != nil {
				t.Fatal(err)
			}
			defer fresh.Close(context.Background())
			tree, err := fresh.Parse(context.Background(), []byte("package p\n"))
			if err != nil {
				t.Fatalf("fresh instance: %v", err)
			}
			if bad, err := fresh.HasError(context.Background(), tree); err != nil || bad {
				t.Fatalf("HasError = %v, %v", bad, err)
			}
		})
	}
}

func TestDeadlineStopsQueryRun(t *testing.T) {
	ctx := context.Background()
	inst, err := link(ctx, t, newRuntime(t), "go")
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close(ctx)
	src := append([]byte("package p\n"), bytes.Repeat([]byte("func F() {}\n"), 200_000)...)
	tree, err := inst.Parse(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	_, tags, _ := fixture(t, "go")
	query, err := inst.NewQuery(ctx, tags)
	if err != nil {
		t.Fatal(err)
	}
	late, cancel := context.WithTimeout(ctx, time.Millisecond)
	defer cancel()
	if caps, err := inst.Captures(late, tree, query); !errors.Is(err, wasm.ErrBroken) {
		t.Fatalf("got %d captures and err = %v, want ErrBroken", len(caps), err)
	}
	if _, err := inst.Parse(ctx, []byte("package p")); !errors.Is(err, wasm.ErrBroken) {
		t.Fatalf("later parse: err = %v, want ErrBroken", err)
	}
}
