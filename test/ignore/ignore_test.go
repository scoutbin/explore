package ignore_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/scoutbin/explore/internal/ignore"
)

type probe struct {
	path  string
	isDir bool
	want  bool
}

func f(path string, want bool) probe { return probe{path, false, want} }
func d(path string, want bool) probe { return probe{path, true, want} }

func TestPatterns(t *testing.T) {
	testcases := []struct {
		name     string
		patterns string
		probes   []probe
	}{
		{"plain name matches at any depth", "foo", []probe{
			f("foo", true), f("a/foo", true), f("a/b/foo", true), d("a/foo", true),
			f("foobar", false), f("afoo", false),
		}},
		{"directory contents follow an ignored directory", "foo", []probe{
			f("foo/bar", true), f("a/foo/b/c", true),
		}},
		{"trailing slash matches directories only", "foo/", []probe{
			d("foo", true), d("a/foo", true), f("foo", false), f("a/foo", false), f("foo/x", true),
		}},
		{"leading slash anchors to the base", "/foo", []probe{
			f("foo", true), d("foo", true), f("a/foo", false), f("foo/x", true),
		}},
		{"a slash inside anchors the pattern", "a/b", []probe{
			f("a/b", true), f("x/a/b", false), f("a/x/b", false), f("a/b/c", true),
		}},
		{"anchored directory only", "/build/", []probe{
			d("build", true), f("build", false), d("src/build", false),
		}},
		{"star does not cross a slash", "a*c", []probe{
			f("abc", true), f("ac", true), f("a/c", false), f("x/abbc", true), f("abcd", false),
		}},
		{"star in an anchored path stays in its segment", "src/*.go", []probe{
			f("src/a.go", true), f("src/a/b.go", false), f("x/src/a.go", false),
		}},
		{"question mark matches one non-slash byte", "?.txt", []probe{
			f("a.txt", true), f(".txt", false), f("ab.txt", false),
		}},
		{"star matches a leading dot", "*.log", []probe{
			f(".log", true), f(".a.log", true),
		}},
		{"character class", "[abc].txt", []probe{
			f("a.txt", true), f("c.txt", true), f("d.txt", false),
		}},
		{"character range", "file[0-9]", []probe{
			f("file5", true), f("filea", false), f("file55", false),
		}},
		{"negated class with bang", "[!a-c]x", []probe{
			f("dx", true), f("ax", false),
		}},
		{"negated class with caret", "[^a-c]x", []probe{
			f("dx", true), f("ax", false),
		}},
		{"closing bracket first is a member", "[]a]x", []probe{
			f("]x", true), f("ax", true), f("bx", false),
		}},
		{"unterminated class matches nothing", "[ab", []probe{
			f("a", false), f("[ab", false),
		}},
		{"leading double star", "**/foo", []probe{
			f("foo", true), f("a/foo", true), f("a/b/foo", true), f("foo/x", true), f("a/foobar", false),
		}},
		{"leading double star with a path", "**/foo/bar", []probe{
			f("foo/bar", true), f("x/foo/bar", true), f("x/y/foo/bar", true), f("foo/baz", false), f("x/bar", false),
		}},
		{"trailing double star matches the inside only", "abc/**", []probe{
			f("abc/x", true), f("abc/x/y", true), d("abc/x", true), d("abc", false), f("abc", false), f("z/abc/x", false),
		}},
		{"middle double star matches zero or more directories", "a/**/b", []probe{
			f("a/b", true), f("a/x/b", true), f("a/x/y/b", true), f("b", false), f("x/a/b", false), f("a/x/c", false),
		}},
		{"double star glued to a name is a star", "a**b", []probe{
			f("ab", true), f("axxb", true), f("a/b", false),
		}},
		{"only double star", "**", []probe{
			f("a", true), f("a/b", true),
		}},
		{"several double stars", "**/a/**/b/**", []probe{
			f("a/b/c", true), f("x/a/y/b/z", true), f("a/b", false), f("a/c/b", false),
		}},
		{"comment", "#foo", []probe{
			f("#foo", false), f("foo", false),
		}},
		{"escaped hash", `\#foo`, []probe{
			f("#foo", true), f("foo", false),
		}},
		{"escaped bang", `\!foo`, []probe{
			f("!foo", true), f("foo", false),
		}},
		{"escaped star", `\*`, []probe{
			f("*", true), f("a", false),
		}},
		{"escaped question mark and bracket", `a\?\[b`, []probe{
			f("a?[b", true), f("axxb", false),
		}},
		{"blank lines and a lone slash are ignored", "\n\n/\n", []probe{
			f("a", false), d("a", false),
		}},
		{"trailing spaces are dropped", "foo   ", []probe{
			f("foo", true), f("foo   ", false),
		}},
		{"escaped trailing space is kept", `foo\ `, []probe{
			f("foo ", true), f("foo", false),
		}},
		{"escaped backslash then spaces are dropped", `foo\\  `, []probe{
			f(`foo\`, true), f(`foo\ `, false),
		}},
		{"leading spaces are kept", "  foo", []probe{
			f("  foo", true), f("foo", false),
		}},
		{"tab is not trimmed", "foo\t", []probe{
			f("foo\t", true), f("foo", false),
		}},
		{"carriage return line endings", "foo\r\nbar/\r\n", []probe{
			f("foo", true), d("bar", true), f("foo\r", false),
		}},
		{"byte order mark", "\xef\xbb\xbffoo\n", []probe{
			f("foo", true),
		}},
		{"negation re-includes", "*.log\n!keep.log", []probe{
			f("a.log", true), f("keep.log", false), f("x/keep.log", false),
		}},
		{"last match wins", "!keep.log\n*.log", []probe{
			f("keep.log", true),
		}},
		{"ignore again after negation", "*.log\n!a.log\na.log", []probe{
			f("a.log", true),
		}},
		{"negation alone matches nothing", "!foo", []probe{
			f("foo", false),
		}},
		{"negated directory only pattern", "*\n!*/\n!*.go", []probe{
			d("sub", false), f("a.go", false), f("sub/a.go", false), f("a.txt", true),
		}},
		{"cannot re-include below an ignored directory", "build/\n!build/keep.txt", []probe{
			d("build", true), f("build/keep.txt", true), f("build/other", true),
		}},
		{"can re-include when only the contents are ignored", "build/*\n!build/keep.txt", []probe{
			f("build/keep.txt", false), f("build/other", true),
		}},
		{"re-include a directory under a globbed parent", "/*\n!/src\n/src/*\n!/src/keep", []probe{
			d("src", false), f("src/a", true), f("src/keep", false), d("other", true),
		}},
		{"invalid trailing backslash matches nothing", `foo\`, []probe{
			f("foo", false), f(`foo\`, false),
		}},
		{"many stars stay fast", "*a*a*a*a*a*a*a*a*a*a*a*a*b", []probe{
			f("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false),
		}},
		{"non-ASCII names", "ü*", []probe{
			f("über", true), f("uber", false),
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			rules := ignore.Parse("", []byte(tc.patterns))
			for _, p := range tc.probes {
				if got := rules.Ignored(p.path, p.isDir); got != p.want {
					t.Errorf("Ignored(%q, dir=%v) = %v, want %v", p.path, p.isDir, got, p.want)
				}
			}
		})
	}
}

func TestMatchIsSelfOnly(t *testing.T) {
	stack := ignore.Stack{ignore.Parse("", []byte("build/\n"))}
	testcases := []struct {
		path  string
		isDir bool
		match bool
		deep  bool
	}{
		{"build", true, true, true},
		{"build/a.txt", false, false, true},
		{"src/a.txt", false, false, false},
	}
	for _, tc := range testcases {
		if got := stack.Match(tc.path, tc.isDir); got != tc.match {
			t.Errorf("Match(%q) = %v, want %v", tc.path, got, tc.match)
		}
		if got := stack.Ignored(tc.path, tc.isDir); got != tc.deep {
			t.Errorf("Ignored(%q) = %v, want %v", tc.path, got, tc.deep)
		}
	}
}

func TestStack(t *testing.T) {
	testcases := []struct {
		name   string
		stack  ignore.Stack
		probes []probe
	}{
		{"rules apply below their directory only", ignore.Stack{
			ignore.Parse("sub", []byte("*.tmp\n/root.txt\nx/")),
		}, []probe{
			f("sub/a.tmp", true), f("sub/deep/a.tmp", true), f("a.tmp", false), f("other/a.tmp", false),
			f("sub/root.txt", true), f("sub/deep/root.txt", false),
			d("sub/x", true), d("sub/y/x", true), d("x", false), f("sub", false), f("subx/a.tmp", false),
		}},
		{"a deeper file overrides a higher one", ignore.Stack{
			ignore.Parse("", []byte("*.log")),
			ignore.Parse("sub", []byte("!*.log")),
		}, []probe{
			f("a.log", true), f("sub/a.log", false), f("sub/deep/a.log", false), f("other/a.log", true),
		}},
		{"the later file wins regardless of depth", ignore.Stack{
			ignore.Parse("sub", []byte("*.log")),
			ignore.Parse("", []byte("!*.log")),
		}, []probe{
			f("sub/a.log", false), f("a.log", false),
		}},
		{"exclude has the lowest precedence", ignore.Stack{
			ignore.Parse("", []byte("secret\nother")),
			ignore.Parse("", []byte("!secret")),
		}, []probe{
			f("secret", false), f("other", true),
		}},
		{"nested rules cannot re-include below an ignored directory of a parent", ignore.Stack{
			ignore.Parse("", []byte("vendor/")),
			ignore.Parse("vendor", []byte("!keep")),
		}, []probe{
			f("vendor/keep", true),
		}},
		{"base with nested directories", ignore.Stack{
			ignore.Parse("a/b", []byte("c")),
		}, []probe{
			f("a/b/c", true), f("a/b/x/c", true), f("a/c", false), f("a/b", false), d("a/b", false),
		}},
		{"empty stack", nil, []probe{
			f("a", false),
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			for _, p := range tc.probes {
				if got := tc.stack.Ignored(p.path, p.isDir); got != p.want {
					t.Errorf("Ignored(%q, dir=%v) = %v, want %v", p.path, p.isDir, got, p.want)
				}
			}
		})
	}
}

func TestLoad(t *testing.T) {
	tmp := t.TempDir()
	good := filepath.Join(tmp, "good")
	big := filepath.Join(tmp, "big")
	link := filepath.Join(tmp, "link")
	for path, content := range map[string][]byte{good: []byte("a\n"), big: make([]byte, 1<<20+1)} {
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}

	testcases := []struct {
		name    string
		path    string
		ignored bool
		wantErr bool
	}{
		{name: "file", path: good, ignored: true},
		{name: "missing file has no rules", path: filepath.Join(tmp, "missing")},
		{name: "too large", path: big, wantErr: true},
		{name: "symlink", path: link, wantErr: true},
		{name: "directory", path: tmp, wantErr: true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			rules, err := ignore.Load(tc.path, "")
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if err == nil && rules.Ignored("a", false) != tc.ignored {
				t.Errorf("Ignored(a) = %v, want %v", !tc.ignored, tc.ignored)
			}
		})
	}
}
