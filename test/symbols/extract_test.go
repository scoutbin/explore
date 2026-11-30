package symbols_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/symbols"
)

func withTags(t testing.TB, id, tags string) lang.Language {
	t.Helper()
	l, ok := lang.ByID(id)
	if !ok {
		t.Fatalf("unknown language %s", id)
	}
	l.Tags = []byte(tags)
	return l
}

func TestExported(t *testing.T) {
	testcases := []struct {
		name string
		lang string
		tags string
		src  string
		want map[string]bool
	}{
		{"rust pub", "rust", `(function_item name: (identifier) @name) @definition.function`,
			"pub fn a() {}\nfn b() {}\npub(crate) fn c() {}\nfn pub_d() {}\n",
			map[string]bool{"a": true, "b": false, "c": true, "pub_d": false}},
		{"java modifiers", "java", `(method_declaration name: (identifier) @name) @definition.method`,
			"class A { public void a() {} void b() {} protected void c() {} private void d() {} }",
			map[string]bool{"a": true, "b": false, "c": true, "d": false}},
		{"java interface members", "java", `
(interface_declaration name: (identifier) @name) @definition.interface
(method_declaration name: (identifier) @name) @definition.method`,
			"interface I { void a(); }",
			map[string]bool{"I": false, "a": true}},
		{"csharp modifiers", "csharp", `(method_declaration name: (identifier) @name) @definition.method`,
			"class A { public void A1() {} void B() {} internal void C() {} }",
			map[string]bool{"A1": true, "B": false, "C": false}},
		{"bash exports all", "bash", `(function_definition name: (word) @name) @definition.function`,
			"a() { :; }\n_b() { :; }\n",
			map[string]bool{"a": true, "_b": true}},
		{"typescript export statements", "typescript", `
(function_declaration name: (identifier) @name) @definition.function
(export_statement declaration: (function_declaration) @_export_decl)
(export_statement (export_clause (export_specifier name: (identifier) @_export_name)))
`, "export function a() {}\nfunction b() {}\nfunction c() {}\nexport { c };\nfunction d() { function e() {} }\n",
			map[string]bool{"a": true, "b": false, "c": true, "d": false, "e": false}},
		{"go case", "go", `(function_declaration name: (identifier) @name) @definition.function`,
			"package p\nfunc A() {}\nfunc a() {}\n",
			map[string]bool{"A": true, "a": false}},
	}
	rt := newRuntime(t)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			f := extract(t, rt, withTags(t, tc.lang, tc.tags), []byte(tc.src))
			got := map[string]bool{}
			for _, s := range f.Symbols {
				got[s.Name] = s.Exported
			}
			if len(got) != len(tc.want) {
				t.Fatalf("symbols = %v, want %v", got, tc.want)
			}
			for name, want := range tc.want {
				if g, ok := got[name]; !ok || g != want {
					t.Errorf("%s exported = %v (found %v), want %v", name, g, ok, want)
				}
			}
		})
	}
}

func TestCuts(t *testing.T) {
	rt := newRuntime(t)
	l := withTags(t, "go", `(function_declaration name: (identifier) @name body: (block) @body) @definition.function`)
	long := strings.Repeat("a", 300)
	src := "package p\n\n// " + strings.Repeat("d", 600) + "\nfunc F(" + long + " int) {\n}\n"
	f := extract(t, rt, l, []byte(src))
	if len(f.Symbols) != 1 {
		t.Fatalf("symbols = %d", len(f.Symbols))
	}
	s := f.Symbols[0]
	if len(s.Signature) > symbols.MaxSignature {
		t.Errorf("signature is %d bytes, want at most %d", len(s.Signature), symbols.MaxSignature)
	}
	if len(s.Doc) == 0 || len(s.Doc) > symbols.MaxDoc {
		t.Errorf("doc is %d bytes, want 1 to %d", len(s.Doc), symbols.MaxDoc)
	}
}

func TestOtherKind(t *testing.T) {
	l := withTags(t, "go", `(function_declaration name: (identifier) @name) @definition.macro`)
	f := extract(t, newRuntime(t), l, []byte("package p\nfunc F() {}\n"))
	if len(f.Symbols) != 1 || f.Symbols[0].Kind != symbols.Other || f.Symbols[0].Tag != "macro" {
		t.Fatalf("symbols = %+v", f.Symbols)
	}
}

func TestPartialFileKeepsValidSymbols(t *testing.T) {
	const query = `(function_declaration name: (identifier) @name) @definition.function`
	l := withTags(t, "go", query)
	rt := newRuntime(t)
	clean := extract(t, rt, l, []byte("package p\nfunc A() {}\n"))
	if clean.Partial {
		t.Error("clean file is partial")
	}
	f := extract(t, rt, l, []byte("package p\nfunc A() {}\nfunc B( {\nfunc C() {}\n"))
	if !f.Partial {
		t.Error("file with a syntax error is not partial")
	}
	if len(f.Symbols) == 0 || f.Symbols[0].Name != "A" {
		t.Errorf("symbols = %+v, want A kept", f.Symbols)
	}
}

func TestContainerAndOrder(t *testing.T) {
	l := withTags(t, "python", `
(class_definition name: (identifier) @name) @definition.class
(function_definition name: (identifier) @name) @definition.function
`)
	src := []byte("class A:\n    def m(self):\n        def inner(): pass\n\ndef f(): pass\n")
	rt := newRuntime(t)
	f := extract(t, rt, l, src)
	if again := extract(t, rt, l, src); render(again) != render(f) {
		t.Error("two extractions of the same file differ")
	}
	var got []string
	for _, s := range f.Symbols {
		got = append(got, s.Container+"/"+s.Name)
	}
	want := []string{"/A", "A/m", "m/inner", "/f"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("symbols = %v, want %v", got, want)
	}
}

func TestFallbackSignatureSkipsSiblingNames(t *testing.T) {
	testcases := []struct {
		name string
		tags string
		src  string
		want map[string]string
	}{
		{"const list", `(const_spec (identifier) @name) @definition.constant`,
			"package p\nconst a, B = 1, 2\n",
			map[string]string{"a": "= 1, 2", "B": "= 1, 2"}},
		{"struct fields", `(field_declaration name: (field_identifier) @name) @definition.field`,
			"package p\ntype S struct {\n\tName, ID string\n\tX, Y, Z int\n}\n",
			map[string]string{"Name": "string", "ID": "string", "X": "int", "Y": "int", "Z": "int"}},
		{"single name keeps its value list", `(const_spec (identifier) @name) @definition.constant`,
			"package p\nconst c = 1, 2\n",
			map[string]string{"c": "= 1, 2"}},
	}
	rt := newRuntime(t)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			f := extract(t, rt, withTags(t, "go", tc.tags), []byte(tc.src))
			got := map[string]string{}
			for _, s := range f.Symbols {
				got[s.Name] = s.Signature
			}
			for name, want := range tc.want {
				if got[name] != want {
					t.Errorf("%s signature = %q, want %q", name, got[name], want)
				}
			}
		})
	}
}

func TestSignatureGap(t *testing.T) {
	type sig struct {
		text   string
		spaced bool
	}
	testcases := []struct {
		name string
		lang string
		tags string
		src  string
		want map[string]sig
	}{
		{"go aligned field", "go", `(field_declaration name: (field_identifier) @name) @definition.field`,
			"package p\ntype S struct {\n\tsyms  []int\n\tid  string\n}\n",
			map[string]sig{"syms": {"[]int", true}, "id": {"string", true}}},
		{"go generic function", "go", `(function_declaration name: (identifier) @name body: (block) @body) @definition.function`,
			"package p\nfunc Map[T any](x T) T { return x }\nfunc Plain (x int) {}\n",
			map[string]sig{"Map": {"[T any](x T) T", false}, "Plain": {"(x int)", true}}},
		{"go method", "go", `(method_declaration name: (field_identifier) @name body: (block) @body) @definition.method`,
			"package p\nfunc (s *S) Open() error { return nil }\n",
			map[string]sig{"Open": {"() error", false}}},
		{"go types with brackets", "go", `(type_spec name: (type_identifier) @name) @definition.type`,
			"package p\ntype Pair[K comparable, V any] struct{}\ntype List []int\n",
			map[string]sig{"Pair": {"[K comparable, V any] struct{}", false}, "List": {"[]int", true}}},
		{"typescript generic function", "typescript", `(function_declaration name: (identifier) @name body: (statement_block) @body) @definition.function`,
			"function id<T>(x: T): T { return x }\nfunction spaced <T>(x: T) {}\n",
			map[string]sig{"id": {"<T>(x: T): T", false}, "spaced": {"<T>(x: T)", true}}},
		{"typescript type alias", "typescript", `(type_alias_declaration name: (type_identifier) @name) @definition.type`,
			"type Box<T> = T[];\ntype Xs  = number[];\n",
			map[string]sig{"Box": {"<T> = T[];", false}, "Xs": {"= number[];", true}}},
		{"rust generic function", "rust", `(function_item name: (identifier) @name body: (block) @body) @definition.function`,
			"fn id<T>(x: T) -> T { x }\nfn spaced <T>(x: T) {}\n",
			map[string]sig{"id": {"<T>(x: T) -> T", false}, "spaced": {"<T>(x: T)", true}}},
	}
	rt := newRuntime(t)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			f := extract(t, rt, withTags(t, tc.lang, tc.tags), []byte(tc.src))
			got := map[string]sig{}
			for _, s := range f.Symbols {
				got[s.Name] = sig{s.Signature, s.Spaced}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("signatures = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGoBuildConstraint(t *testing.T) {
	testcases := []struct {
		name string
		lang string
		src  string
		want symbols.Build
	}{
		{"none", "go", "package p\n", symbols.BuildAll},
		{"ignore", "go", "//go:build ignore\n\npackage p\n", symbols.BuildIgnored},
		{"ignore after a license comment", "go", "// Copyright.\n\n//go:build ignore\n\npackage p\n", symbols.BuildIgnored},
		{"legacy ignore", "go", "// +build ignore\n\npackage p\n", symbols.BuildIgnored},
		{"go:build wins over the legacy line", "go", "//go:build linux\n// +build ignore\n\npackage p\n", symbols.BuildTagged},
		{"system", "go", "//go:build linux\n\npackage p\n", symbols.BuildTagged},
		{"ignore with another tag", "go", "//go:build ignore && linux\n\npackage p\n", symbols.BuildTagged},
		{"negated ignore", "go", "//go:build !ignore\n\npackage p\n", symbols.BuildTagged},
		{"legacy alternatives", "go", "// +build ignore linux\n\npackage p\n", symbols.BuildTagged},
		{"no blank line before the package clause", "go", "//go:build ignore\npackage p\n", symbols.BuildAll},
		{"after the package clause", "go", "package p\n\n//go:build ignore\n\nvar x int\n", symbols.BuildAll},
		{"other languages carry none", "python", "#go:build ignore\n\nimport os\n", symbols.BuildAll},
	}
	rt := newRuntime(t)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			l, ok := lang.ByID(tc.lang)
			if !ok {
				t.Fatalf("unknown language %s", tc.lang)
			}
			if got := extract(t, rt, l, []byte(tc.src)).Build; got != tc.want {
				t.Errorf("build = %d, want %d", got, tc.want)
			}
		})
	}
}
