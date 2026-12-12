package scan_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/cache"
	"github.com/scoutbin/explore/internal/lex"
	"github.com/scoutbin/explore/internal/root"
	"github.com/scoutbin/explore/internal/scan"
	"github.com/scoutbin/explore/internal/walk"
)

// opens records the files a search opens.
type opens struct {
	fs.FS
	mu    sync.Mutex
	names []string
}

func (o *opens) Open(name string) (fs.File, error) {
	o.mu.Lock()
	o.names = append(o.names, name)
	o.mu.Unlock()
	return o.FS.Open(name)
}

func TestIndexSkipsOnlyFilesWithoutANeedle(t *testing.T) {
	files := map[string]string{
		"alpha.txt": "the alpha release\n",
		"gamma.txt": "Gamma Ray burst\n",
		"camel.go":  "func ReadFile() {}\n",
		"snake.py":  "def read_file(): pass\n",
		"kebab.css": ".read-file { }\n",
		"plain.md":  "nothing relevant here\n",
	}
	testcases := []struct {
		name   string
		query  string
		terms  bool
		edit   map[string]string
		opened []string
	}{
		{"literal in one file", "gamma ray", false, nil, []string{"gamma.txt"}},
		{"no file holds it", "nowhere at all", false, nil, nil},
		{"words run together", "readfile", true, nil, []string{"camel.go", "kebab.css", "snake.py"}},
		{"words apart", "read file", true, nil, []string{"camel.go", "kebab.css", "snake.py"}},
		{"a file edited since is read", "gamma ray", false, map[string]string{"plain.md": "gamma ray\n"}, []string{"gamma.txt", "plain.md"}},
	}
	// A search keeps summaries for the next call; a walk that reads the files
	// keeps them for the search in the same call.
	keptBy := []struct {
		name string
		walk bool
	}{
		{"an earlier search", false},
		{"the walk", true},
	}
	for _, by := range keptBy {
		for _, tc := range testcases {
			t.Run(by.name+"/"+tc.name, func(t *testing.T) {
				testIndex(t, files, by.walk, tc.query, tc.terms, tc.edit, tc.opened)
			})
		}
	}
}

func testIndex(t *testing.T, files map[string]string, byWalk bool, query string, terms bool, edit map[string]string, opened []string) {
	t.Helper()
	dir, cacheDir := oldRepo(t, files)
	if !byWalk {
		index(t, dir, cacheDir)
	}
	for p, content := range edit {
		writeOld(t, filepath.Join(dir, p), content)
	}
	fsys, walked, c := walkWithCache(t, dir, cacheDir, byWalk)
	defer c.Close()
	m, err := scan.Literal(query)
	if terms {
		q, perr := lex.Parse(query)
		if perr != nil {
			t.Fatal(perr)
		}
		m = scan.Terms(q)
	}
	if err != nil {
		t.Fatal(err)
	}
	want, err := scan.Search(context.Background(), fsys, walked, m)
	if err != nil {
		t.Fatal(err)
	}
	m.Index = c
	counted := &opens{FS: fsys}
	got, err := scan.Search(context.Background(), counted, walked, m)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("with the index %+v, without %+v", got, want)
	}
	slices.Sort(counted.names)
	if !slices.Equal(counted.names, opened) {
		t.Fatalf("opened %q, want %q", counted.names, opened)
	}
}

// oldRepo writes files, edited long enough ago to be trusted by stat.
func oldRepo(t *testing.T, files map[string]string) (dir, cacheDir string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for p, content := range files {
		writeOld(t, filepath.Join(dir, p), content)
	}
	return dir, t.TempDir()
}

// index searches the files once with a cache, which keeps their summaries.
func index(t *testing.T, dir, cacheDir string) {
	t.Helper()
	fsys, walked, c := walkWithCache(t, dir, cacheDir, false)
	m, _ := scan.Literal("anything")
	m.Index = c
	if _, err := scan.Search(context.Background(), fsys, walked, m); err != nil {
		t.Fatal(err)
	}
	c.Close()
}

func writeOld(t *testing.T, path, content string) {
	t.Helper()
	past := time.Now().Add(-time.Hour)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
}

// walkWithCache walks dir and opens its cache. With keep, the walk keeps the
// summary of each file it reads.
func walkWithCache(t *testing.T, dir, cacheDir string, keep bool) (*walk.OSFS, []walk.File, *cache.Cache) {
	t.Helper()
	c, err := cache.Open(cache.Config{Dir: cacheDir, Root: dir, Build: "test"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := root.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := walk.NewOSFS(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fsys.Close() })
	var o walk.Options
	if keep {
		o.Read = func(f walk.File, data []byte) { c.Keep(f, scan.Summarize(data)) }
	}
	res, err := walk.Walk(r, fsys, o)
	if err != nil {
		t.Fatal(err)
	}
	return fsys, res.Files, c
}
