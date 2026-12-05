package output_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/output"
)

func TestTokens(t *testing.T) {
	testcases := []struct{ bytes, want int }{
		{0, 0}, {1, 1}, {4, 1}, {5, 2}, {400, 100}, {401, 101},
	}
	for _, tc := range testcases {
		if got := output.Tokens(tc.bytes); got != tc.want {
			t.Errorf("Tokens(%d) = %d, want %d", tc.bytes, got, tc.want)
		}
	}
}

func TestCheckBudget(t *testing.T) {
	testcases := []struct {
		budget  int
		wantErr bool
	}{{-1, true}, {0, true}, {99, true}, {100, false}, {1500, false}}
	for _, tc := range testcases {
		if err := output.CheckBudget(tc.budget); (err != nil) != tc.wantErr {
			t.Errorf("CheckBudget(%d) = %v, wantErr %v", tc.budget, err, tc.wantErr)
		}
	}
}

func TestFit(t *testing.T) {
	// Results of 40, 40, 400 and 40 bytes, 20 bytes of envelope and a 60 byte
	// footer whenever something is left out.
	sizes := []int{40, 40, 400, 40}
	cost := func(k int) int {
		total := 20
		for _, s := range sizes[:k] {
			total += s
		}
		if k < len(sizes) {
			total += 60
		}
		return total
	}
	testcases := []struct {
		name   string
		limit  int
		n      int
		wantK  int
		wantOK bool
	}{
		{name: "everything fits", limit: 1000, n: 4, wantK: 4, wantOK: true},
		{name: "stops at the first result that does not fit", limit: 100, n: 4, wantK: 2, wantOK: true},
		{name: "a later small result is not pulled forward", limit: 135, n: 4, wantK: 2, wantOK: true},
		{name: "the footer is reserved", limit: 30, n: 4, wantK: 1, wantOK: true},
		{name: "nothing fits beside the footer", limit: 20, n: 4, wantK: 0, wantOK: true},
		{name: "not even the envelope fits", limit: 10, n: 4, wantOK: false},
		{name: "no results", limit: 10, n: 0, wantK: 0, wantOK: true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			c := cost
			if tc.n == 0 {
				c = func(int) int { return 20 }
			}
			k, ok := output.Fit(tc.n, tc.limit, c)
			if k != tc.wantK || ok != tc.wantOK {
				t.Fatalf("Fit = (%d, %v), want (%d, %v)", k, ok, tc.wantK, tc.wantOK)
			}
		})
	}
}

func TestQuoteAndCommand(t *testing.T) {
	testcases := []struct {
		args []string
		want string
	}{
		{nil, "explore"},
		{[]string{"outline", "internal/auth/session.go", "--offset", "3"}, "explore outline internal/auth/session.go --offset 3"},
		{[]string{"show", "a.go#Foo.Bar"}, "explore show 'a.go#Foo.Bar'"},
		{[]string{"show", "a b.go:1-3"}, "explore show 'a b.go:1-3'"},
		{[]string{"show", "it's.go"}, `explore show 'it'\''s.go'`},
		{[]string{"show", "a.go:/x:y/"}, "explore show a.go:/x:y/"},
		{[]string{"show", ""}, "explore show ''"},
		{[]string{"show", "$(x)", "a\nb", "naïve.go"}, "explore show '$(x)' 'a\nb' naïve.go"},
	}
	for _, tc := range testcases {
		if got := output.Command(tc.args...); got != tc.want {
			t.Errorf("Command(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestSymbolText(t *testing.T) {
	testcases := []struct {
		name      string
		sym       output.Symbol
		wantLabel string
		wantDecl  string
	}{
		{
			name:      "method with a bracketed signature",
			sym:       output.Symbol{Name: "NewSession", Kind: "method", Container: "Store", Signature: "(user User) (*Session, error)"},
			wantLabel: "method Store.NewSession", wantDecl: "method Store.NewSession(user User) (*Session, error)",
		},
		{
			name:      "signature that continues the name",
			sym:       output.Symbol{Name: "x", Kind: "variable", Signature: ": number = 3"},
			wantLabel: "variable x", wantDecl: "variable x: number = 3",
		},
		{
			name:      "signature after whitespace",
			sym:       output.Symbol{Name: "State", Kind: "type", Signature: "int", Spaced: true},
			wantLabel: "type State", wantDecl: "type State int",
		},
		{
			name:      "bracket after whitespace keeps the space",
			sym:       output.Symbol{Name: "syms", Kind: "field", Container: "source", Signature: "[]symbols.Symbol", Spaced: true},
			wantLabel: "field source.syms", wantDecl: "field source.syms []symbols.Symbol",
		},
		{
			name:      "type parameters follow the name",
			sym:       output.Symbol{Name: "Map", Kind: "function", Signature: "[T any](x T) T"},
			wantLabel: "function Map", wantDecl: "function Map[T any](x T) T",
		},
		{
			name:      "the tag replaces other",
			sym:       output.Symbol{Name: "Login", Kind: "other", Tag: "route"},
			wantLabel: "route Login", wantDecl: "route Login",
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.sym.Label(); got != tc.wantLabel {
				t.Errorf("Label = %q, want %q", got, tc.wantLabel)
			}
			if got := tc.sym.Declaration(); got != tc.wantDecl {
				t.Errorf("Declaration = %q, want %q", got, tc.wantDecl)
			}
		})
	}
}

func TestTextLines(t *testing.T) {
	testcases := []struct {
		name string
		got  string
		want string
	}{
		{"excerpt keeps tabs", output.Excerpt(42, "\tif x {"), "42\t\tif x {\n"},
		{"excerpt escapes controls", output.Excerpt(7, "a\x1b[31mb\r"), "7\ta\\x1b[31mb\\r\n"},
		{"omitted", output.OmittedLine(9, `explore find "x"`), "-- 9 more: explore find \"x\"\n"},
		{"omitted escapes the command", output.OmittedLine(1, "explore show 'a\x1bb'"), "-- 1 more: explore show 'a\\x1bb'\n"},
		{"fold", output.FoldLine(44, 86, "explore show a.go:44-86"), "-- folded 44-86: explore show a.go:44-86\n"},
		{"marker parsed", output.Marker(output.TierParsed), ""},
		{"marker partial", output.Marker(output.TierPartial), " [partial]"},
		{"marker text", output.Marker(output.TierText), " [text]"},
	}
	for _, tc := range testcases {
		if tc.got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, tc.got, tc.want)
		}
	}
}

func TestCoverageLine(t *testing.T) {
	testcases := []struct {
		name string
		cov  output.Coverage
		want string
	}{
		{"plain", output.Coverage{Scanned: 1}, "-- scanned 1 file\n"},
		{
			"one skip reason and explicit-only paths",
			output.Coverage{Scanned: 4812, Skipped: output.Skipped{Size: 3}, NotSearched: output.NotSearched{Ignored: 2, Dependency: 1}},
			"-- scanned 4,812 files; skipped 3 (size); not searched: ignored, dependency paths (name a path to include one)\n",
		},
		{
			"several skip reasons",
			output.Coverage{Scanned: 10, Skipped: output.Skipped{Size: 3, Encoding: 2}},
			"-- scanned 10 files; skipped 5 (3 size, 2 encoding)\n",
		},
		{
			"truncated walk",
			output.Coverage{Scanned: 1_000_000, Truncated: true, NotSearched: output.NotSearched{NestedRepo: 1}},
			"-- scanned 1,000,000 files; stopped at the file limit; not searched: nested-repo paths (name a path to include one)\n",
		},
	}
	for _, tc := range testcases {
		if got := output.CoverageLine(tc.cov); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDocumentBudget(t *testing.T) {
	input := output.Input{Scope: []string{"a.go"}, Flags: map[string]any{"budget": 100}}
	omitted := &output.Omitted{Count: 3, Refs: []string{"a.go:1-2"}, Next: "explore outline a.go --offset 4"}
	// Sweeping the result size crosses every digit boundary of budget.used.
	for size := 0; size < 700; size++ {
		raw, err := output.Raw(strings.Repeat("x", size))
		if err != nil {
			t.Fatal(err)
		}
		doc := output.Doc{Command: "outline", Input: input, Results: []json.RawMessage{raw}, Omitted: omitted, Limit: 200}
		out, err := doc.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		var parsed struct{ Budget struct{ Limit, Used int } }
		if err := json.Unmarshal(out, &parsed); err != nil {
			t.Fatal(err)
		}
		// The echo of the call is not counted: the same document without it
		// has the same budget.used, and that is the tokens of the document itself.
		bareDoc := doc
		bareDoc.Input = output.Input{}
		bareDoc.Omitted = &output.Omitted{Count: omitted.Count, Refs: omitted.Refs}
		bare, err := bareDoc.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if want := output.Tokens(len(bare)); parsed.Budget.Used != want {
			t.Fatalf("size %d: used = %d, want the tokens of the document without its echo, %d", size, parsed.Budget.Used, want)
		}
		over, err := output.Doc{Command: "outline", Input: input, Omitted: omitted, Limit: 200}.Overhead()
		if err != nil {
			t.Fatal(err)
		}
		if want := over + len(raw); len(bare) > want {
			t.Fatalf("size %d: document is %d bytes, overhead plus result is %d", size, len(bare), want)
		}
	}
}

func TestDocumentOmittedRefsAreAnArray(t *testing.T) {
	doc := output.Doc{Command: "show", Input: output.Input{Flags: map[string]any{}}, Omitted: &output.Omitted{Count: 1, Next: "explore show a.go"}, Limit: 100}
	out, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"refs":[]`) {
		t.Fatalf("an omitted block with no refs must write an empty array: %s", out)
	}
}

func TestDocumentWritesContentUnescaped(t *testing.T) {
	raw, err := output.Raw(map[string]string{"text": "if a < b && c > d {"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"text":"if a < b && c > d {"}`; string(raw) != want {
		t.Fatalf("got %s, want %s", raw, want)
	}
}

func TestErrorDocument(t *testing.T) {
	got := string(output.ErrorDocument(output.CodePath, `no such path: "x"`))
	want := `{"schema":"explore/1","error":{"code":"path","message":"no such path: \"x\""}}` + "\n"
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
