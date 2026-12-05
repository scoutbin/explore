package output_test

import (
	"os"
	"testing"

	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/test/testutil"
)

const schemaPath = "../../schema/explore-1.schema.json"

func compile(t *testing.T) *testutil.Schema {
	t.Helper()
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	s, err := testutil.CompileSchema(data)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const (
	envelope = `"schema":"explore/1","input":{"flags":{}},"coverage":{"scanned":3,"skipped":{"size":1},"notSearched":{"ignored":2}},"budget":{"limit":1000,"used":120}`
	cut      = `"omitted":{"count":2,"refs":["a.go:1-2"],"next":"explore find x --offset 3"},`
)

func TestSchemaDocuments(t *testing.T) {
	testcases := []struct {
		name  string
		doc   string
		valid bool
	}{
		{"error document", string(output.ErrorDocument(output.CodeUsage, "bad")), true},
		{"error code outside the list", `{"schema":"explore/1","error":{"code":"nope","message":"x"}}`, false},
		{"error document with extra field", `{"schema":"explore/1","error":{"code":"usage","message":"x","hint":"y"}}`, false},
		{"find with an unknown top-level field", `{` + envelope + `,"command":"find","results":[{"ref":"a.go:1-2","path":"a.go","line":1,"end":2,"tier":"parsed","match":"symbol","symbol":{"name":"F","kind":"function","exported":true},"preview":"func F()"}],` + cut + `"x":1}`, false},
		{"find with omitted", `{` + envelope + `,"command":"find","results":[{"ref":"a.go:1-2","path":"a.go","line":1,"end":2,"tier":"text","match":"content","preview":"x"}],` + cut[:len(cut)-1] + `}`, true},
		{"find with unknown match", `{` + envelope + `,"command":"find","results":[{"ref":"a.go:1","path":"a.go","line":1,"end":1,"tier":"text","match":"magic","preview":"x"}]}`, false},
		{"find --files", `{` + envelope + `,"command":"find","results":[{"ref":"a.go","path":"a.go","tier":"parsed","lang":"go","size":120},{"ref":"n.md","path":"n.md","tier":"text","size":0}]}`, true},
		{"find --files result with a line", `{` + envelope + `,"command":"find","results":[{"ref":"a.go","path":"a.go","line":1,"tier":"parsed","size":1}]}`, false},
		{"find --files result without a size", `{` + envelope + `,"command":"find","results":[{"ref":"a.go","path":"a.go","tier":"parsed"}]}`, false},
		{"find --files result with a partial tier", `{` + envelope + `,"command":"find","results":[{"ref":"a.go","path":"a.go","tier":"partial","size":1}]}`, false},
		{"refs", `{` + envelope + `,"command":"refs","results":[{"ref":"a.go:1","path":"a.go","line":1,"end":1,"tier":"parsed","match":"token","enclosing":{"name":"F","kind":"function","exported":false},"preview":"F()"}]}`, true},
		{"similar", `{` + envelope + `,"command":"similar","results":[{"ref":"a.go:1-2","path":"a.go","line":1,"end":2,"tier":"parsed","match":"identical","score":100,"symbol":{"name":"F","kind":"function","exported":true}}]}`, true},
		{"similar with a score past 100", `{` + envelope + `,"command":"similar","results":[{"ref":"a.go:1-2","path":"a.go","line":1,"end":2,"tier":"parsed","match":"similar","score":101,"symbol":{"name":"F","kind":"function","exported":true}}]}`, false},
		{"similar without a score", `{` + envelope + `,"command":"similar","results":[{"ref":"a.go:1-2","path":"a.go","line":1,"end":2,"tier":"parsed","match":"similar","symbol":{"name":"F","kind":"function","exported":true}}]}`, false},
		{"similar with a text tier", `{` + envelope + `,"command":"similar","results":[{"ref":"a.go:1-2","path":"a.go","line":1,"end":2,"tier":"text","match":"similar","score":80,"symbol":{"name":"F","kind":"function","exported":true}}]}`, false},
		{"outline of a file and a directory", `{` + envelope + `,"command":"outline","results":[{"path":"a.go","tier":"partial","symbols":[{"ref":"a.go:1-9","line":1,"end":9,"name":"T","kind":"type","exported":true,"children":[{"ref":"a.go:2-2","line":2,"end":2,"name":"X","container":"T","kind":"field","exported":true}]}]},{"path":"sub","files":4}]}`, true},
		{"outline symbol without a ref", `{` + envelope + `,"command":"outline","results":[{"path":"a.go","tier":"parsed","symbols":[{"line":1,"end":9,"name":"T","kind":"type","exported":true}]}]}`, false},
		{"show", `{` + envelope + `,"command":"show","results":[{"ref":"a.go:1-9","path":"a.go","line":1,"end":9,"tier":"parsed","symbol":{"name":"F","kind":"function","signature":"()","exported":true},"lines":[{"n":1,"text":"func F() {"},{"n":9,"text":"}"}],"folded":[{"line":2,"end":8,"next":"explore show a.go:2-8"}],"also":["b.go:1-2"],"alsoMore":3}]}`, true},
		{"show with a fold command that is not explore", `{` + envelope + `,"command":"show","results":[{"ref":"a.go:1-9","path":"a.go","line":1,"end":9,"tier":"parsed","lines":[],"folded":[{"line":2,"end":8,"next":"cat a.go"}]}]}`, false},
		{"map", `{` + envelope + `,"command":"map","results":[{"languages":[{"name":"go","tier":"parsed","files":2}],"manifests":["go.mod"],"build":[],"entryPoints":[{"ref":"main.go:3-5","reason":"package main"}],"tests":[{"pattern":"*_test.go","files":1}],"tree":[{"path":".","files":2,"symbols":["main"]}],"topFiles":[{"path":"main.go","symbols":["main"]}]}]}`, true},
		{"plugin list", `{"schema":"explore/1","command":"plugin","input":{"flags":{}},"results":[{"name":"kotlin","version":"0.1.0","kind":"language","extensions":[".kt"],"filenames":[],"status":"ok"}]}`, true},
		{"plugin test", `{"schema":"explore/1","command":"plugin","input":{"flags":{}},"results":[{"fixture":"sample.kt","pass":false,"diff":"- a\n+ b"}]}`, true},
		{"plugin add", `{"schema":"explore/1","command":"plugin","input":{"flags":{}},"results":[{"name":"kotlin","path":"/p","action":"added"}]}`, true},
		{"plugin document with a budget", `{` + envelope + `,"command":"plugin","results":[]}`, false},
		{"cache info", `{"schema":"explore/1","command":"cache","input":{"flags":{}},"results":[{"path":"/c","bytes":1,"limit":2,"modules":3,"files":4,"secure":true}]}`, true},
		{"cache clear", `{"schema":"explore/1","command":"cache","input":{"flags":{}},"results":[{"path":"/c","freed":10}]}`, true},
		{"cache info of an insecure directory", `{"schema":"explore/1","command":"cache","input":{"flags":{}},"results":[{"path":"/c","bytes":0,"limit":2,"modules":0,"files":0,"secure":false}]}`, true},
		{"cache info without secure", `{"schema":"explore/1","command":"cache","input":{"flags":{}},"results":[{"path":"/c","bytes":1,"limit":2,"modules":3,"files":4}]}`, false},
		{"cache result with the fields of both shapes", `{"schema":"explore/1","command":"cache","input":{"flags":{}},"results":[{"path":"/c","bytes":1,"limit":2,"modules":3,"files":4,"secure":true,"freed":5}]}`, false},
		{"cache info with negative bytes", `{"schema":"explore/1","command":"cache","input":{"flags":{}},"results":[{"path":"/c","bytes":-1,"limit":2,"modules":3,"files":4,"secure":true}]}`, false},
		{"cache document with a budget", `{` + envelope + `,"command":"cache","results":[{"path":"/c","freed":10}]}`, false},
		{"unknown command", `{` + envelope + `,"command":"explode","results":[]}`, false},
		{"budget below the minimum", `{"schema":"explore/1","command":"show","input":{"flags":{}},"results":[],"coverage":{"scanned":0,"skipped":{},"notSearched":{}},"budget":{"limit":99,"used":1}}`, false},
		{"budget of a call with --all", `{"schema":"explore/1","command":"show","input":{"flags":{}},"results":[],"coverage":{"scanned":0,"skipped":{},"notSearched":{}},"budget":{"limit":0,"used":1}}`, true},
		{"fractional line", `{` + envelope + `,"command":"show","results":[{"ref":"a:1","path":"a","line":1.5,"end":2,"tier":"text","lines":[]}]}`, false},
	}
	s := compile(t)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			err := s.Validate([]byte(tc.doc))
			if tc.valid && err != nil {
				t.Fatalf("want valid, got %v", err)
			}
			if !tc.valid && err == nil {
				t.Fatal("want invalid, got none")
			}
		})
	}
}

func TestCompileSchemaRejectsUnsupportedKeywords(t *testing.T) {
	s, err := testutil.CompileSchema([]byte(`{"type":"object","allOf":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate([]byte(`{}`)); err == nil {
		t.Fatal("a keyword the validator does not implement must fail, not pass silently")
	}
}
