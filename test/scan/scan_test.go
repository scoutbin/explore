package scan_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/lex"
	"github.com/scoutbin/explore/internal/scan"
	"github.com/scoutbin/explore/internal/walk"
)

func summary(res scan.Result) []string {
	var out []string
	for _, f := range res.Files {
		for _, h := range f.Hits {
			out = append(out, fmt.Sprintf("%s:%d", f.Path, h.Line))
		}
	}
	return out
}

func TestSearchLiteral(t *testing.T) {
	files := map[string]string{
		"a.txt":     "nothing\nGet the Token here\nTOKEN\n",
		"b.txt":     "token one\r\ntoken two\r\n\r\ntoken three",
		"bom.txt":   "\xef\xbb\xbftoken first\n",
		"lone.txt":  "a\rtoken\n",
		"other.txt": "no match\n",
		"deep/c.md": "a token\n",
	}
	testcases := []struct {
		name  string
		query string
		want  []string
	}{
		{"lower-case query ignores case", "token", []string{"a.txt:2", "a.txt:3", "b.txt:1", "b.txt:2", "b.txt:4", "bom.txt:1", "deep/c.md:1", "lone.txt:1"}},
		{"upper-case letter makes it exact", "Token", []string{"a.txt:2"}},
		{"all caps", "TOKEN", []string{"a.txt:3"}},
		{"spans no lines", "one\r", nil},
		{"punctuation is literal", "(", nil},
	}
	fsys, walked, _ := repo(t, files)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			m, err := scan.Literal(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			res, err := scan.Search(context.Background(), fsys, walked, m)
			if err != nil {
				t.Fatal(err)
			}
			if got := summary(res); !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	if _, err := scan.Literal(""); err == nil {
		t.Fatal("empty text accepted")
	}
}

func TestSearchRegex(t *testing.T) {
	fsys, walked, _ := repo(t, map[string]string{"a.txt": "Error: boom\nerror: bang\nok\n"})
	testcases := []struct {
		name    string
		pattern string
		want    []string
	}{
		{"own case rules", `error`, []string{"a.txt:2"}},
		{"explicit fold", `(?i)error`, []string{"a.txt:1", "a.txt:2"}},
		{"anchored per line", `^ok$`, []string{"a.txt:3"}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := scan.Search(context.Background(), fsys, walked, scan.Regex(regexp.MustCompile(tc.pattern)))
			if err != nil {
				t.Fatal(err)
			}
			if got := summary(res); !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTerms(t *testing.T) {
	file := strings.Join([]string{
		"func NewUserSession() {}",      // 1
		"user_session := token",         // 2
		"the session of a user",         // 3
		"sessions",                      // 4
		"user session admin",            // 5
		"nothing here",                  // 6
		"INTERNAL/USER-SESSION.GO",      // 7
		"usersession is one word",       // 8
		"UserSessionToken user-session", // 9
	}, "\n")
	fsys, walked, _ := repo(t, map[string]string{"x.go": file})
	testcases := []struct {
		name  string
		query string
		want  map[int]uint64
		// prefix is the terms held only as the start of a token, by line.
		prefix map[int]uint64
	}{
		{"split identifiers match", "user session", map[int]uint64{1: 3, 2: 3, 3: 3, 4: 2, 5: 3, 7: 3, 8: 1, 9: 3}, map[int]uint64{8: 1}},
		{"single term reports its bit", "token", map[int]uint64{2: 1, 9: 1}, nil},
		{"phrase needs adjacency", `"user session"`, map[int]uint64{1: 1, 2: 1, 5: 1, 7: 1, 9: 1}, nil},
		{"phrase and word", `"user session" token`, map[int]uint64{1: 1, 2: 3, 5: 1, 7: 1, 9: 3}, nil},
		{"exclusion drops the line", "user session -admin", map[int]uint64{1: 3, 2: 3, 3: 3, 4: 2, 7: 3, 8: 1, 9: 3}, map[int]uint64{8: 1}},
		{"a token is not matched inside", "session", map[int]uint64{1: 1, 2: 1, 3: 1, 4: 1, 5: 1, 7: 1, 9: 1}, nil},
		{"start of a token matches", "sess", map[int]uint64{1: 1, 2: 1, 3: 1, 4: 1, 5: 1, 7: 1, 9: 1}, map[int]uint64{1: 1, 2: 1, 3: 1, 4: 1, 5: 1, 7: 1, 9: 1}},
		{"term of two letters is whole-token only", "se", map[int]uint64{}, nil},
		{"last word of a phrase may be a prefix", `"user sess"`, map[int]uint64{1: 1, 2: 1, 5: 1, 7: 1, 9: 1}, map[int]uint64{1: 1, 2: 1, 5: 1, 7: 1, 9: 1}},
		{"first word of a phrase is whole-token", `"use session"`, map[int]uint64{}, nil},
		{"exclusion is whole-token", "session -sess", map[int]uint64{1: 1, 2: 1, 3: 1, 4: 1, 5: 1, 7: 1, 9: 1}, nil},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			q, err := lex.Parse(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			res, err := scan.Search(context.Background(), fsys, walked, scan.Terms(q))
			if err != nil {
				t.Fatal(err)
			}
			got, prefix := map[int]uint64{}, map[int]uint64{}
			for _, f := range res.Files {
				for _, h := range f.Hits {
					got[h.Line] = h.Terms
					if h.Prefix != 0 {
						prefix[h.Line] = h.Prefix
					}
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			if len(prefix) != len(tc.prefix) || (len(prefix) > 0 && !reflect.DeepEqual(prefix, tc.prefix)) {
				t.Fatalf("prefix-only terms %v, want %v", prefix, tc.prefix)
			}
		})
	}
}

// The raw-byte pass must select every file the line search would hit, whatever
// the case or the identifier style the text uses.
func TestCandidatesAreASupersetOfHits(t *testing.T) {
	files := map[string]string{
		"camel.go":  "type UserSessionStore struct{}\n",
		"snake.py":  "def user_sessions(): pass\n",
		"shout.txt": "USER_SESSION\n",
		"stem.txt":  "Servers and parsing and parsed\n",
		"turkish":   "İstanbul\n",
		"digits.js": "const base64Encode = 1\n",
		"plain.md":  "nothing relevant\n",
		"empty.txt": "",
	}
	queries := []string{"user session", "sessions", "server", "parser", "istanbul", "base 64", `"user session"`, "encode", "x -y z", "sess", "stor", "pars", "enco", "base", "ist", `"user sess"`}
	fsys, walked, _ := repo(t, files)
	for _, query := range queries {
		t.Run(query, func(t *testing.T) {
			q, err := lex.Parse(query)
			if err != nil {
				t.Skip(err)
			}
			m := scan.Terms(q)
			cands, _, err := scan.Candidates(context.Background(), fsys, walked, m.Needles)
			if err != nil {
				t.Fatal(err)
			}
			m.Needles = nil
			res, err := scan.Search(context.Background(), fsys, walked, m)
			if err != nil {
				t.Fatal(err)
			}
			var have []string
			for _, f := range cands {
				have = append(have, f.Path)
			}
			for _, f := range res.Files {
				if !slices.Contains(have, f.Path) {
					t.Fatalf("%s has a hit but is not a candidate; candidates %q", f.Path, have)
				}
			}
		})
	}
}

func TestOrderDoesNotDependOnWorkers(t *testing.T) {
	files := map[string]string{}
	for i := range 300 {
		files[fmt.Sprintf("d%d/f%03d.txt", i%7, i)] = lines(i%5+1, "needle") + "x\n" + lines(i%3, "Needle")
	}
	fsys, walked, _ := repo(t, files)
	m, _ := scan.Literal("needle")
	var first []string
	for _, procs := range []int{1, 2, 16} {
		prev := runtime.GOMAXPROCS(procs)
		res, err := scan.Search(context.Background(), fsys, walked, m)
		runtime.GOMAXPROCS(prev)
		if err != nil {
			t.Fatal(err)
		}
		got := summary(res)
		if first == nil {
			first = got
			if len(got) == 0 {
				t.Fatal("no hits")
			}
		}
		if !slices.Equal(got, first) {
			t.Fatalf("GOMAXPROCS=%d changed the order", procs)
		}
	}
	paths := make([]string, 0, len(walked))
	var seen []string
	for _, f := range walked {
		paths = append(paths, f.Path)
	}
	res, _ := scan.Search(context.Background(), fsys, walked, m)
	for _, f := range res.Files {
		seen = append(seen, f.Path)
	}
	if !slices.Equal(seen, paths) {
		t.Fatal("files are not in the order given")
	}
}

func TestHitCaps(t *testing.T) {
	m, _ := scan.Literal("x")
	filesOf := func(n, lines int) map[string]string {
		out := map[string]string{}
		for i := range n {
			out[fmt.Sprintf("f%03d.txt", i)] = strings.Repeat("x\n", lines)
		}
		return out
	}
	perFile := scan.MaxHits / scan.MaxFileHits
	testcases := []struct {
		name      string
		files     map[string]string
		wantHits  int
		wantFiles int
		truncated bool
	}{
		{"under both caps", filesOf(3, 5), 15, 3, false},
		{"one file over the file cap", filesOf(1, scan.MaxFileHits+3), scan.MaxFileHits, 1, true},
		{"exactly the total cap", filesOf(perFile, scan.MaxFileHits), scan.MaxHits, perFile, false},
		{"one hit over the total cap", func() map[string]string {
			f := filesOf(perFile, scan.MaxFileHits)
			f["z.txt"] = "x\n"
			return f
		}(), scan.MaxHits, perFile, true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			fsys, walked, _ := repo(t, tc.files)
			res, err := scan.Search(context.Background(), fsys, walked, m)
			if err != nil {
				t.Fatal(err)
			}
			total := 0
			for _, f := range res.Files {
				total += len(f.Hits)
			}
			if total != tc.wantHits || len(res.Files) != tc.wantFiles || res.Truncated != tc.truncated {
				t.Fatalf("hits=%d files=%d truncated=%v, want %d %d %v", total, len(res.Files), res.Truncated, tc.wantHits, tc.wantFiles, tc.truncated)
			}
		})
	}
}

func TestFilesThatChangedAfterTheWalk(t *testing.T) {
	long := strings.Repeat("a", 5000) + " needle\n"
	files := map[string]string{
		"big.txt": "needle\n", "utf16.txt": "needle\n", "long.txt": "needle\n",
		"binary.txt": "needle\n", "gone.txt": "needle\n", "same.txt": "needle\n",
	}
	fsys, walked, dir := repo(t, files)
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("big.txt", []byte(strings.Repeat("needle\n", 200_000)))
	write("utf16.txt", []byte{0xff, 0xfe, 'n', 0, 'e', 0})
	write("long.txt", []byte(long))
	write("binary.txt", []byte("needle\x00\n"))
	if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	m, _ := scan.Literal("needle")
	res, err := scan.Search(context.Background(), fsys, walked, m)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary(res); !slices.Equal(got, []string{"same.txt:1"}) {
		t.Fatalf("hits %q", got)
	}
	if want := (walk.Skipped{Size: 1, Encoding: 1, LongLines: 1, Gone: 2}); res.Skipped != want {
		t.Fatalf("skipped %+v, want %+v", res.Skipped, want)
	}
}

type failing struct {
	fs.FS
	name string
}

func (f failing) Open(name string) (fs.File, error) {
	if name == f.name {
		return nil, errors.New("disk on fire")
	}
	return f.FS.Open(name)
}

func TestReadErrorEndsTheSearch(t *testing.T) {
	fsys, walked, _ := repo(t, map[string]string{"a.txt": "x\n", "b.txt": "x\n"})
	m, _ := scan.Literal("x")
	if _, err := scan.Search(context.Background(), failing{fsys, "b.txt"}, walked, m); err == nil || !strings.Contains(err.Error(), "disk on fire") {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := scan.Candidates(context.Background(), failing{fsys, "a.txt"}, walked, []string{"x"}); err == nil {
		t.Fatal("candidates ignored a read error")
	}
}

func TestCancelledContext(t *testing.T) {
	fsys, walked, _ := repo(t, map[string]string{"a.txt": "x\n"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m, _ := scan.Literal("x")
	if _, err := scan.Search(ctx, fsys, walked, m); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func BenchmarkSearch(b *testing.B) {
	files := map[string]string{}
	line := "func (s *Server) handleRequest(ctx context.Context, req *Request) (*Response, error) {\n"
	for i := range 2000 {
		body := strings.Repeat(line, 200)
		if i%20 == 0 {
			body += "// parse the session token here\n"
		}
		files[fmt.Sprintf("pkg%02d/file%04d.go", i%40, i)] = body
	}
	fsys, walked, _ := repo(b, files)
	var bytes int64
	for _, f := range walked {
		bytes += f.Size
	}
	for _, tc := range []struct {
		name  string
		match func() scan.Matcher
	}{
		{"literal", func() scan.Matcher { m, _ := scan.Literal("session token"); return m }},
		{"regex", func() scan.Matcher { return scan.Regex(regexp.MustCompile(`session\s+token`)) }},
		{"terms", func() scan.Matcher { q, _ := lex.Parse("session token"); return scan.Terms(q) }},
	} {
		b.Run(tc.name, func(b *testing.B) {
			m := tc.match()
			b.SetBytes(bytes)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := scan.Search(context.Background(), fsys, walked, m); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestInspectWorksOnEveryFileWithANeedle(t *testing.T) {
	files := map[string]string{
		"a.txt": "alpha\nbeta\nalpha beta\n",
		"b.txt": "gamma\n",
		"c.txt": "Beta only once\n",
	}
	fsys, walked, _ := repo(t, files)
	m, err := scan.Literal("alpha")
	if err != nil {
		t.Fatal(err)
	}
	m.Needles = []string{"alpha", "beta"}
	type seen struct {
		hits  []int
		bytes int
	}
	got, res, err := scan.Inspect(context.Background(), fsys, walked, m, func(_ walk.File, data []byte) int { return len(data) })
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]seen{
		"a.txt": {[]int{1, 3}, len(files["a.txt"])},
		"c.txt": {nil, len(files["c.txt"])},
	}
	have := map[string]seen{}
	for _, f := range got {
		var lines []int
		for _, h := range f.Hits {
			lines = append(lines, h.Line)
		}
		have[f.File.Path] = seen{lines, f.Value}
	}
	if !reflect.DeepEqual(have, want) {
		t.Fatalf("inspected %v, want %v", have, want)
	}
	if res.Files != nil || res.Truncated {
		t.Fatalf("result %+v", res)
	}
}

func TestInspectWithoutLineMatcherFindsNoHits(t *testing.T) {
	fsys, walked, _ := repo(t, map[string]string{"a.txt": "one\n", "b.txt": "two\n"})
	got, _, err := scan.Inspect(context.Background(), fsys, walked, scan.Matcher{Needles: []string{"one"}}, func(f walk.File, _ []byte) string { return f.Path })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].File.Path != "a.txt" || got[0].Value != "a.txt" || got[0].Hits != nil {
		t.Fatalf("got %+v", got)
	}
}

// Matching only the lines that hold a needle gives the hits of matching every
// line, whatever the case, the identifier style or the alphabet of the text.
func TestNeedleLinesGiveTheHitsOfEveryLine(t *testing.T) {
	file := strings.Join([]string{
		"func NewUserSession() {}",
		"user_session := token",
		"USER-SESSION and Sessions",
		"İstanbul and istanbul",
		"nothing here",
		"base64Encode(x)",
		"the user",
		"",
	}, "\n")
	fsys, walked, _ := repo(t, map[string]string{"x.go": file})
	testcases := []string{"user session", "sessions", "istanbul", "base 64", `"user session"`, "user -session", "sess", "token"}
	for _, query := range testcases {
		t.Run(query, func(t *testing.T) {
			q, err := lex.Parse(query)
			if err != nil {
				t.Fatal(err)
			}
			filtered, err := scan.Search(context.Background(), fsys, walked, scan.Terms(q))
			if err != nil {
				t.Fatal(err)
			}
			every := scan.Terms(q)
			every.Needles = nil
			all, err := scan.Search(context.Background(), fsys, walked, every)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(filtered.Files, all.Files) {
				t.Fatalf("filtered %v, every line %v", filtered.Files, all.Files)
			}
		})
	}
}
