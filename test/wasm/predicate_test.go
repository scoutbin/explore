package wasm_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/scoutbin/explore/internal/wasm"
)

const predicateSource = `package p

func Foo() {}

func bar() {}

func Baz() {}

func twice(x int) { x(x) }

func calls() { Foo(); bar(); bar() }

func pair(a, b int, c int) {}
`

func TestTextPredicates(t *testing.T) {
	const fn = `(function_declaration name: (identifier) @name)`
	testcases := []struct {
		name, query string
		want        []string
	}{
		{"eq", "(" + fn + ` (#eq? @name "bar"))`, []string{"bar"}},
		{"not-eq", "(" + fn + ` (#not-eq? @name "bar"))`, []string{"Foo", "Baz", "twice", "calls", "pair"}},
		{"match", "(" + fn + ` (#match? @name "^[A-Z]"))`, []string{"Foo", "Baz"}},
		{"not-match", "(" + fn + ` (#not-match? @name "^[A-Z]|s$"))`, []string{"bar", "twice", "pair"}},
		{"any-of", "(" + fn + ` (#any-of? @name "Foo" "Baz" "missing"))`, []string{"Foo", "Baz"}},
		{"not-any-of", "(" + fn + ` (#not-any-of? @name "Foo" "Baz" "bar" "twice"))`, []string{"calls", "pair"}},
		{"eq between captures", `(function_declaration name: (identifier) @name body: (block (statement_list (expression_statement (call_expression function: (identifier) @callee)))) (#eq? @name @callee))`, nil},
		{"eq between captures matches", `(function_declaration name: (identifier) @name
			parameters: (parameter_list (parameter_declaration name: (identifier) @param))
			body: (block (statement_list (expression_statement (call_expression function: (identifier) @callee))))
			(#eq? @param @callee))`, []string{"twice", "x", "x"}},
		{"every node must hold", `((call_expression function: (identifier) @callee) (#eq? @callee "bar"))`, []string{"bar", "bar"}},
		{"eq needs every node of a capture", `((parameter_declaration (identifier) @param . (identifier) @param) (#eq? @param "a"))`, nil},
		{"any-eq needs one node of a capture", `((parameter_declaration (identifier) @param . (identifier) @param) (#any-eq? @param "a"))`, []string{"a", "b"}},
		{"not-eq needs every node to differ", `((parameter_declaration (identifier) @param . (identifier) @param) (#not-eq? @param "b"))`, nil},
		{"any-not-eq needs one node to differ", `((parameter_declaration (identifier) @param . (identifier) @param) (#any-not-eq? @param "b"))`, []string{"a", "b"}},
		{"any-match needs one node to match", `((parameter_declaration (identifier) @param . (identifier) @param) (#any-match? @param "^b$"))`, []string{"a", "b"}},
		{"directives and unknown predicates are ignored", "(" + fn + ` (#set! priority 1) (#strip! @name "^b") (#made-up? @name "x"))`, []string{"Foo", "bar", "Baz", "twice", "calls", "pair"}},
	}
	ctx := context.Background()
	inst, err := link(ctx, t, newRuntime(t), "go")
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close(ctx)
	tree, err := inst.Parse(ctx, []byte(predicateSource))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close(ctx)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			query, err := inst.NewQuery(ctx, tc.query)
			if err != nil {
				t.Fatal(err)
			}
			defer query.Close(ctx)
			caps, err := inst.Captures(ctx, tree, query)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, c := range caps {
				if query.CaptureName(c.Index) == "name" || query.CaptureName(c.Index) == "callee" || query.CaptureName(c.Index) == "param" {
					got = append(got, predicateSource[c.StartByte:c.EndByte])
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("captured %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInvalidPredicatesAreQueryErrors(t *testing.T) {
	testcases := []struct {
		name, query string
	}{
		{"regex RE2 rejects", `((identifier) @a (#match? @a "(?<=x)y"))`},
		{"unclosed regex", `((identifier) @a (#match? @a "("))`},
		{"eq without an argument", `((identifier) @a (#eq? @a))`},
		{"eq with a string subject", `((identifier) @a (#eq? "x" @a))`},
		{"match with a capture pattern", `((identifier) @a (#match? @a @a))`},
		{"any-of with a capture value", `((identifier) @a (#any-of? @a @a))`},
	}
	ctx := context.Background()
	inst, err := link(ctx, t, newRuntime(t), "go")
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close(ctx)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := inst.NewQuery(ctx, "(package_clause) @ok\n"+tc.query)
			var qerr *wasm.QueryError
			if !errors.As(err, &qerr) || qerr.Type != wasm.QueryErrorPredicate || qerr.Offset != 21 {
				t.Fatalf("err = %v, want a predicate error at the second pattern", err)
			}
		})
	}
	if _, err := inst.NewQuery(ctx, "(package_clause) @ok"); err != nil {
		t.Fatalf("instance unusable after a predicate error: %v", err)
	}
}
