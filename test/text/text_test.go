package text_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/scoutbin/explore/internal/text"
)

func utf16le(s string, withBOM bool) []byte {
	var out []byte
	if withBOM {
		out = append(out, 0xff, 0xfe)
	}
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

func lines(t *testing.T, data []byte) []string {
	t.Helper()
	idx := text.NewLines(data)
	var out []string
	for n := 1; n <= idx.Count(); n++ {
		l, ok := idx.Line(n)
		if !ok {
			t.Fatalf("line %d missing of %d", n, idx.Count())
		}
		out = append(out, string(l))
	}
	return out
}

func TestLines(t *testing.T) {
	testcases := []struct {
		name string
		in   string
		want []string
	}{
		{"empty", "", nil},
		{"one line without newline", "a", []string{"a"}},
		{"trailing newline adds no line", "a\nb\n", []string{"a", "b"}},
		{"no trailing newline counts", "a\nb", []string{"a", "b"}},
		{"blank lines", "\n\na", []string{"", "", "a"}},
		{"crlf", "a\r\nb\r\n", []string{"a", "b"}},
		{"mixed endings", "a\r\nb\nc", []string{"a", "b", "c"}},
		{"lone cr is content", "a\rb\n", []string{"a\rb"}},
		{"cr before cr lf", "a\r\r\nb", []string{"a\r", "b"}},
		{"bom stripped", "\xef\xbb\xbfa\nb", []string{"a", "b"}},
		{"only a newline", "\n", []string{""}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := lines(t, []byte(tc.in)); !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCRLFAndLFHaveTheSameLines(t *testing.T) {
	lf := "package a\n\nfunc F() {}\nvar x = 1"
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")
	if a, b := lines(t, []byte(lf)), lines(t, []byte(crlf)); !slices.Equal(a, b) {
		t.Fatalf("lf %q, crlf %q", a, b)
	}
}

func TestLineOutOfRange(t *testing.T) {
	idx := text.NewLines([]byte("a\nb"))
	for _, n := range []int{0, -1, 3} {
		if _, ok := idx.Line(n); ok {
			t.Errorf("Line(%d) reported a line", n)
		}
	}
}

func TestInspect(t *testing.T) {
	long := strings.Repeat("x", text.MaxLine)
	testcases := []struct {
		name string
		in   []byte
		want text.Verdict
	}{
		{"plain", []byte("hello\n"), text.Text},
		{"empty", nil, text.Text},
		{"utf-8 bom", []byte("\xef\xbb\xbfhello"), text.Text},
		{"multibyte", []byte("héllo 世界"), text.Text},
		{"nul byte", []byte("ab\x00cd"), text.Binary},
		{"nul after the head is text", append([]byte(strings.Repeat(strings.Repeat("a", 99)+"\n", 90)), 0), text.Text},
		{"nul in the head", append(append(bytes.Repeat([]byte("a"), 8000), 0), "tail"...), text.Binary},
		{"utf-16 le with bom", utf16le("hello", true), text.Encoding},
		{"utf-16 be with bom", append([]byte{0xfe, 0xff}, 0, 'h', 0, 'i'), text.Encoding},
		{"utf-16 without bom has nul", utf16le("hello", false), text.Binary},
		{"invalid utf-8", []byte("ab\xffcd"), text.Encoding},
		{"latin-1", []byte("caf\xe9"), text.Encoding},
		{"line at the limit", []byte(long + "\nok"), text.Text},
		{"line over the limit", []byte("ok\n" + long + "y\n"), text.LongLines},
		{"limit does not count crlf", []byte(long + "\r\n"), text.Text},
		{"long last line without newline", []byte("ok\n" + long + "y"), text.LongLines},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := text.Inspect(tc.in); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestBinaryName(t *testing.T) {
	testcases := []struct {
		name string
		want bool
	}{
		{"logo.png", true}, {"a/b/logo.PNG", true}, {"lib.so", true}, {"mod.wasm", true},
		{"font.woff2", true}, {"x.tar.gz", true}, {"main.go", false}, {"png", false},
		{"icon.svg", false}, {"README", false}, {".png", true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := text.BinaryName(tc.name); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestEscape(t *testing.T) {
	testcases := []struct {
		name, in, want string
	}{
		{"plain", "hello world", "hello world"},
		{"tab kept", "a\tb", "a\tb"},
		{"escape sequence", "\x1b[31mred\x1b[0m", `\x1b[31mred\x1b[0m`},
		{"carriage return", "a\rb", `a\rb`},
		{"newline in a name", "a\nb", `a\nb`},
		{"nul", "a\x00b", `a\x00b`},
		{"delete", "a\x7fb", `a\x7fb`},
		{"c1 control", "a\u009bb", `a\u009bb`},
		{"bidi override", "a\u202eb", "a\\u202eb"},
		{"line separator", "a\u2028b", "a\\u2028b"},
		{"invalid byte", "a\xffb", `a\xffb`},
		{"unicode kept", "héllo 世界", "héllo 世界"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := text.Escape(tc.in); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCut(t *testing.T) {
	short := strings.Repeat("a", text.ShowLine)
	testcases := []struct {
		name string
		in   string
		want string
	}{
		{"at the limit", short, short},
		{"over the limit", short + "b", short + text.CutMark},
		{"not inside a character", strings.Repeat("a", text.ShowLine-1) + "世界", strings.Repeat("a", text.ShowLine-1) + text.CutMark},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(text.Cut([]byte(tc.in))); got != tc.want {
				t.Fatalf("got %d bytes, want %d", len(got), len(tc.want))
			}
		})
	}
}

func TestLineCountAgreesWithLines(t *testing.T) {
	testcases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"\xef\xbb\xbf", 0},
		{"a", 1},
		{"a\n", 1},
		{"a\nb", 2},
		{"\n", 1},
		{"\n\n", 2},
		{"a\r\nb\r\n", 2},
		{"\xef\xbb\xbfa\nb\n", 2},
		{"a\rb\n", 1},
	}
	for _, tc := range testcases {
		got, indexed := text.LineCount([]byte(tc.in)), text.NewLines([]byte(tc.in)).Count()
		if got != tc.want || got != indexed {
			t.Errorf("LineCount(%q) = %d, NewLines counts %d, want %d", tc.in, got, indexed, tc.want)
		}
	}
}
