package walk_test

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/scoutbin/explore/internal/root"
	"github.com/scoutbin/explore/internal/walk"
)

// recorder remembers every name the walk asks the file system about.
type recorder struct {
	walk.FS
	mu     sync.Mutex
	names  []string
	opened []string
}

func (r *recorder) note(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.names = append(r.names, name)
}

func (r *recorder) Open(name string) (fs.File, error) {
	r.note(name)
	r.mu.Lock()
	r.opened = append(r.opened, name)
	r.mu.Unlock()
	return r.FS.Open(name)
}
func (r *recorder) ReadDir(name string) ([]fs.DirEntry, error) {
	r.note(name)
	return r.FS.ReadDir(name)
}
func (r *recorder) Stat(name string) (fs.FileInfo, error) { r.note(name); return r.FS.Stat(name) }
func (r *recorder) Resolve(name string) (string, error)   { r.note(name); return r.FS.Resolve(name) }

func (r *recorder) touched(path string) bool {
	return slices.ContainsFunc(r.names, func(n string) bool { return n == path || strings.HasPrefix(n, path+"/") })
}

type fixture struct {
	files map[string]string
	// links maps a link path to its target. {outside} is a directory beside the root.
	links map[string]string
}

func (f fixture) build(t *testing.T) (rootDir, outside string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rootDir, outside = filepath.Join(base, "repo"), filepath.Join(base, "outside")
	for _, d := range []string{rootDir, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	for p, content := range f.files {
		full := filepath.Join(rootDir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for p, target := range f.links {
		full := filepath.Join(rootDir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		target = strings.ReplaceAll(target, "{outside}", outside)
		if err := os.Symlink(target, full); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	return rootDir, outside
}

func run(t *testing.T, fx fixture, o walk.Options) (walk.Result, *recorder, error) {
	t.Helper()
	dir, _ := fx.build(t)
	r, err := root.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	osfs, err := walk.NewOSFS(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { osfs.Close() })
	rec := &recorder{FS: osfs}
	res, err := walk.Walk(r, rec, o)
	return res, rec, err
}

func paths(files []walk.File) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Path
	}
	return out
}

// Credential-like names are built here so no fixture is a literal secret file.
var (
	envFile  = "." + "env"
	pemFile  = "server." + "pem"
	awsDir   = "." + "aws"
	sshDir   = "." + "ssh"
	hideFile = "." + "exploreignore"
)

func TestWalk(t *testing.T) {
	bigFile := strings.Repeat("a\n", 600_000)
	longLine := "var a = '" + strings.Repeat("x", 5000) + "';\n"
	utf16 := "\xff\xfeh\x00i\x00"

	mixed := fixture{
		files: map[string]string{
			".gitignore":            "ignored/\n*.log\n",
			"a.go":                  "package a\n",
			"b.md":                  "# title\n",
			"c.png":                 "not really a png",
			"d.dat":                 "a\x00b",
			"big.txt":               bigFile,
			"u16.txt":               utf16,
			"min.js":                longLine,
			"ignored/x.go":          "package x\n",
			"y.log":                 "log\n",
			"node_modules/p/i.js":   "x\n",
			"dist/o.js":             "x\n",
			"sub/.git":              "gitdir: ../.git/modules/sub\n",
			"sub/s.go":              "package s\n",
			envFile:                 "TOKEN=1\n",
			sshDir + "/config":      "Host\n",
			hideFile:                "secret.txt\n",
			"secret.txt":            "s\n",
			"scripts/run":           "#!/usr/bin/env bash\necho hi\n",
			"nested/deeper/code.go": "package d\n",
		},
		links: map[string]string{
			"link.go":   "a.go",
			"out.txt":   "{outside}/secret.txt",
			"dirlink":   "nested",
			"dangling":  "missing.txt",
			"to-secret": "secret.txt",
		},
	}

	testcases := []struct {
		name      string
		fx        fixture
		opts      walk.Options
		want      []string
		cov       walk.Coverage
		untouched []string
		wantErr   bool
	}{
		{
			name: "mixed fixture",
			fx:   mixed,
			want: []string{".gitignore", "a.go", "b.md", "link.go", "nested/deeper/code.go", "scripts/run"},
			cov: walk.Coverage{
				Scanned:     6,
				Skipped:     walk.Skipped{Size: 1, LongLines: 1, Encoding: 1},
				NotSearched: walk.NotSearched{Ignored: 2, Dependency: 2, NestedRepo: 1},
			},
			untouched: []string{envFile, sshDir, "secret.txt", hideFile},
		},
		{
			name: "scope naming a dependency directory",
			fx:   mixed,
			opts: walk.Options{Scope: []string{"node_modules/p"}},
			want: []string{"node_modules/p/i.js"},
			cov:  walk.Coverage{Scanned: 1},
		},
		{
			name: "scope naming an ignored directory",
			fx:   mixed,
			opts: walk.Options{Scope: []string{"ignored"}},
			want: []string{"ignored/x.go"},
			cov:  walk.Coverage{Scanned: 1},
		},
		{
			name: "scope naming an ignored file",
			fx:   mixed,
			opts: walk.Options{Scope: []string{"y.log"}},
			want: []string{"y.log"},
			cov:  walk.Coverage{Scanned: 1},
		},
		{
			name: "scope naming a nested repository",
			fx:   mixed,
			opts: walk.Options{Scope: []string{"sub"}},
			want: []string{"sub/s.go"},
			cov:  walk.Coverage{Scanned: 1},
		},
		{
			name: "scope paths together with the root",
			fx:   mixed,
			opts: walk.Options{Scope: []string{"", "dist", "node_modules/p"}},
			want: []string{".gitignore", "a.go", "b.md", "dist/o.js", "link.go", "nested/deeper/code.go", "node_modules/p/i.js", "scripts/run"},
			cov: walk.Coverage{
				Scanned:     8,
				Skipped:     walk.Skipped{Size: 1, LongLines: 1, Encoding: 1},
				NotSearched: walk.NotSearched{Ignored: 2, Dependency: 2, NestedRepo: 1},
			},
		},
		{
			name: "include does not admit ignored or dependency paths",
			fx:   mixed,
			opts: walk.Options{Include: []string{"*.go", "*.js", "*.log", "*.md"}},
			want: []string{"a.go", "b.md", "link.go", "nested/deeper/code.go"},
			cov: walk.Coverage{
				Scanned:     4,
				Skipped:     walk.Skipped{LongLines: 1},
				NotSearched: walk.NotSearched{Ignored: 2, Dependency: 2, NestedRepo: 1},
			},
		},
		{
			name: "exclude prunes before counting",
			fx:   mixed,
			opts: walk.Options{Exclude: []string{"*.md", "nested/", "dist/", "ignored/", "sub/", "node_modules/", "*.log"}},
			want: []string{".gitignore", "a.go", "link.go", "scripts/run"},
			cov: walk.Coverage{
				Scanned: 4,
				Skipped: walk.Skipped{Size: 1, LongLines: 1, Encoding: 1},
			},
		},
		{
			name: "a negation cannot reveal ignored paths by default",
			fx: fixture{files: map[string]string{
				".gitignore": "*.out\n!keep.out\n",
				"a.txt":      "a\n",
				"keep.out":   "k\n",
				"drop.out":   "d\n",
			}},
			want: []string{".gitignore", "a.txt", "keep.out"},
			cov:  walk.Coverage{Scanned: 3, NotSearched: walk.NotSearched{Ignored: 1}},
		},
		{
			name: "info exclude then gitignore then ignore, last match wins",
			fx: fixture{files: map[string]string{
				".gitignore": "*.gen\n",
				".ignore":    "!b.gen\n",
				"a.gen":      "a\n",
				"b.gen":      "b\n",
			}},
			want: []string{".gitignore", ".ignore", "b.gen"},
			cov:  walk.Coverage{Scanned: 3, NotSearched: walk.NotSearched{Ignored: 1}},
		},
		{
			name: "exploreignore cannot be undone by a bang line or a nested file",
			fx: fixture{files: map[string]string{
				hideFile:                  "*.sec\n" + envFile + "\n!" + envFile + "\nprivate/\n!private/ok.txt\n",
				"sub/" + hideFile:         "!x.sec\n!" + pemFile + "\n",
				"sub/x.sec":               "x\n",
				"sub/" + pemFile:          "x\n",
				"root.sec":                "r\n",
				envFile:                   "A=1\n",
				"private/ok.txt":          "ok\n",
				"private/deep/also.txt":   "also\n",
				"sub/visible.txt":         "v\n",
				"visible.txt":             "v\n",
				"nested/" + envFile:       "A=1\n",
				"nested/other.sec":        "x\n",
				"nested/deep/" + pemFile:  "x\n",
				"nested/deep/visible.txt": "v\n",
			}},
			want:      []string{"nested/deep/visible.txt", "sub/visible.txt", "visible.txt"},
			cov:       walk.Coverage{Scanned: 3},
			untouched: []string{"sub/x.sec", "sub/" + pemFile, "root.sec", envFile, "private", "nested/" + envFile, "nested/other.sec", "nested/deep/" + pemFile, hideFile, "sub/" + hideFile},
		},
		{
			name: "scope naming a hidden path gives nothing",
			fx: fixture{files: map[string]string{
				hideFile:         "hide/\n",
				"hide/a.txt":     "a\n",
				awsDir + "/a":    "a\n",
				pemFile:          "x\n",
				"keep/ok.txt":    "ok\n",
				"hide/sub/b.txt": "b\n",
			}},
			opts:      walk.Options{Scope: []string{"hide", "hide/sub/b.txt", awsDir, pemFile, awsDir + "/a"}},
			want:      nil,
			cov:       walk.Coverage{},
			untouched: []string{"hide", awsDir, pemFile},
		},
		{
			name: "hidden directories are not listed or read",
			fx: fixture{files: map[string]string{
				awsDir + "/config":       "x\n",
				awsDir + "/sub/deep.txt": "x\n",
				"a.txt":                  "a\n",
			}},
			want:      []string{"a.txt"},
			cov:       walk.Coverage{Scanned: 1},
			untouched: []string{awsDir},
		},
		{
			name: "symlinks: file inside is listed under the link, outside is not followed, hidden target is not read",
			fx: fixture{
				files: map[string]string{
					"real/code.go":   "package r\n",
					envFile:          "T=1\n",
					hideFile:         "hid/\n",
					"hid/inside.txt": "x\n",
				},
				links: map[string]string{
					"alias.go":           "real/code.go",
					"zz/deep/alias.go":   "../../real/code.go",
					"outside.txt":        "{outside}/secret.txt",
					"to-env":             envFile,
					"to-hid":             "hid/inside.txt",
					"to-real-dir":        "real",
					"loop-a":             "loop-b",
					"loop-b":             "loop-a",
					"missing":            "nowhere",
					"real/outside-alias": "../../outside/secret.txt",
				},
			},
			want:      []string{"alias.go", "real/code.go", "zz/deep/alias.go"},
			cov:       walk.Coverage{Scanned: 3},
			untouched: []string{envFile, "hid/inside.txt", "hid"},
		},
		{
			name: "scope naming a symlinked file lists it under its resolved path",
			fx: fixture{
				files: map[string]string{"real/code.go": "package r\n"},
				links: map[string]string{"alias.go": "real/code.go"},
			},
			opts: walk.Options{Scope: []string{"real/code.go"}},
			want: []string{"real/code.go"},
			cov:  walk.Coverage{Scanned: 1},
		},
		{
			name: "byte order of paths",
			fx: fixture{files: map[string]string{
				"a.txt": "x\n", "a/b.txt": "x\n", "a-b.txt": "x\n", "a0.txt": "x\n", "B.txt": "x\n", "a/a/c.txt": "x\n", "a/a.txt": "x\n",
			}},
			want: []string{"B.txt", "a-b.txt", "a.txt", "a/a.txt", "a/a/c.txt", "a/b.txt", "a0.txt"},
			cov:  walk.Coverage{Scanned: 7},
		},
		{
			name: "languages and text tier",
			fx: fixture{files: map[string]string{
				"a.go": "package a\n", "b.yaml": "k: v\n", "run": "#!/bin/sh\necho\n", "plain": "text\n",
			}},
			want: []string{"a.go", "b.yaml", "plain", "run"},
			cov:  walk.Coverage{Scanned: 4},
		},
		{
			name: "file cap is reached",
			fx: fixture{files: map[string]string{
				"a": "x\n", "b": "x\n", "c": "x\n", "d": "x\n", "e": "x\n",
			}},
			opts: walk.Options{MaxFiles: 3},
			want: []string{"a", "b", "c"},
			cov:  walk.Coverage{Scanned: 3, Truncated: true},
		},
		{
			name: "file cap is met exactly",
			fx:   fixture{files: map[string]string{"a": "x\n", "b": "x\n", "c": "x\n"}},
			opts: walk.Options{MaxFiles: 3},
			want: []string{"a", "b", "c"},
			cov:  walk.Coverage{Scanned: 3},
		},
		{
			name: "a symlinked ignore file fails the walk",
			fx: fixture{
				files: map[string]string{"real-ignore": "*\n", "a.txt": "a\n"},
				links: map[string]string{".gitignore": "real-ignore"},
			},
			wantErr: true,
		},
		{
			name:    "a scope outside the root fails the walk",
			fx:      fixture{files: map[string]string{"a.txt": "a\n"}},
			opts:    walk.Options{Scope: []string{"../outside"}},
			wantErr: true,
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			res, rec, err := run(t, tc.fx, tc.opts)
			if tc.wantErr {
				if err == nil {
					t.Fatal("want an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := paths(res.Files); !slices.Equal(got, tc.want) {
				t.Errorf("files\n got  %q\n want %q", got, tc.want)
			}
			if res.Coverage != tc.cov {
				t.Errorf("coverage\n got  %+v\n want %+v", res.Coverage, tc.cov)
			}
			for _, p := range tc.untouched {
				if rec.touched(p) {
					t.Errorf("%s was touched: %q", p, rec.names)
				}
			}
		})
	}
}

func TestFileFields(t *testing.T) {
	fx := fixture{files: map[string]string{"a.go": "package a\n", "run": "#!/usr/bin/env python3\n", "n.txt": "hello"}}
	res, _, err := run(t, fx, walk.Options{})
	if err != nil {
		t.Fatal(err)
	}
	testcases := []struct {
		path, lang string
		size       int64
	}{
		{"a.go", "go", 10},
		{"n.txt", "", 5},
		{"run", "python", 23},
	}
	for i, tc := range testcases {
		f := res.Files[i]
		if f.Path != tc.path || f.Lang != tc.lang || f.Size != tc.size {
			t.Errorf("%s: got path %q lang %q size %d", tc.path, f.Path, f.Lang, f.Size)
		}
		if f.ModTime == 0 {
			t.Errorf("%s: no modification time", tc.path)
		}
	}
}

func TestDeterministic(t *testing.T) {
	files := map[string]string{}
	for _, d := range []string{"a", "b", "a.b", "a-b", "c/d", "c/e/f"} {
		for _, n := range []string{"1.txt", "2.go", "10.md"} {
			files[d+"/"+n] = "x\n"
		}
	}
	fx := fixture{files: files}
	first, _, err := run(t, fx, walk.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.IsSortedFunc(first.Files, func(a, b walk.File) int { return strings.Compare(a.Path, b.Path) }) {
		t.Fatalf("not in byte order: %q", paths(first.Files))
	}
	for range 3 {
		again, _, err := run(t, fx, walk.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(paths(first.Files), paths(again.Files)) {
			t.Fatalf("order changed:\n%q\n%q", paths(first.Files), paths(again.Files))
		}
	}
}

// The file cap and the skip counts follow the order of the walk, however the
// files are shared between workers.
func TestInspectionFollowsWalkOrder(t *testing.T) {
	const dirs, perDir = 10, 40
	files := map[string]string{}
	var order []string
	kind := map[string]string{}
	for d := range dirs {
		for f := range perDir {
			p := fmt.Sprintf("d%d/f%02d.txt", d, f)
			order = append(order, p)
			switch f % 10 {
			case 0:
				files[p], kind[p] = "\xff\xfeh\x00i\x00", "encoding"
			case 1:
				files[p], kind[p] = "a\x00b", "binary"
			default:
				files[p], kind[p] = "text\n", "text"
			}
		}
	}
	testcases := []struct {
		name string
		max  int
	}{
		{name: "everything", max: 0},
		{name: "cap inside a directory", max: 90},
		{name: "cap on a directory boundary", max: 2 * perDir},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			res, _, err := run(t, fixture{files: files}, walk.Options{MaxFiles: tc.max})
			if err != nil {
				t.Fatal(err)
			}
			walked := order
			if tc.max != 0 {
				walked = order[:tc.max]
			}
			var want []string
			encoding := 0
			for _, p := range walked {
				switch f := p[len(p)-6 : len(p)-4]; f[1] {
				case '0':
					encoding++
				case '1':
				default:
					want = append(want, p)
				}
			}
			if !slices.Equal(paths(res.Files), want) {
				t.Errorf("files\n got  %q\n want %q", paths(res.Files), want)
			}
			if res.Coverage.Skipped != (walk.Skipped{Encoding: encoding}) || res.Coverage.Truncated != (tc.max != 0 && tc.max < len(order)) {
				t.Errorf("coverage %+v, want %d skipped for encoding", res.Coverage, encoding)
			}
		})
	}
}

func TestKnownFilesAreNotRead(t *testing.T) {
	fx := fixture{files: map[string]string{
		"known.txt":     "known\n",
		"other.txt":     "other\n",
		"sub/known.go":  "package s\n",
		"pic.png":       "not really a png",
		envFile:         "T=1\n",
		"changed.txt":   "changed\n",
		"toolarge.txt":  strings.Repeat("a\n", 600_000),
		"nonutf8.txt":   "\xff\xfeh\x00i\x00",
		"known.dat":     "a\x00b",
		"known-long.js": "var a = '" + strings.Repeat("x", 5000) + "';\n",
		"sub/other.txt": "other\n",
	}}
	type verdict struct {
		v    walk.Verdict
		lang string
	}
	knowns := map[string]verdict{
		"known.txt":     {walk.Listed, ""},
		"sub/known.go":  {walk.Listed, "go"},
		"toolarge.txt":  {walk.Listed, ""},
		"nonutf8.txt":   {walk.NotUTF8, ""},
		"known.dat":     {walk.Binary, ""},
		"known-long.js": {walk.LongLines, ""},
	}
	var mu sync.Mutex
	var asked []string
	known := func(f walk.File) (walk.Verdict, string, bool) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, f.Path)
		k, ok := knowns[f.Path]
		return k.v, k.lang, ok
	}
	res, rec, err := run(t, fx, walk.Options{Known: known})
	if err != nil {
		t.Fatal(err)
	}
	var langs []string
	for _, f := range res.Files {
		langs = append(langs, f.Path+"="+f.Lang)
	}
	want := []string{"changed.txt=", "known.txt=", "other.txt=", "sub/known.go=go", "sub/other.txt="}
	if !slices.Equal(langs, want) {
		t.Errorf("files\n got  %q\n want %q", langs, want)
	}
	if res.Coverage.Skipped != (walk.Skipped{Size: 1, Encoding: 1, LongLines: 1}) {
		t.Errorf("skipped %+v: a file too large is judged by its size, whatever is known, and the others as they are known", res.Coverage.Skipped)
	}
	for _, p := range []string{"pic.png", envFile} {
		if slices.Contains(asked, p) {
			t.Errorf("Known was asked about %s", p)
		}
	}
	opened := func(name string) bool {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		return slices.Contains(rec.opened, name)
	}
	for name, want := range map[string]bool{
		"known.txt": false, "sub/known.go": false, "nonutf8.txt": false, "known.dat": false, "known-long.js": false,
		"other.txt": true, "sub/other.txt": true, "changed.txt": true,
	} {
		if opened(name) != want {
			t.Errorf("%s opened = %v, want %v", name, !want, want)
		}
	}
}

func TestJudgedHasEveryFileThatWasLookedAt(t *testing.T) {
	fx := fixture{files: map[string]string{
		"a.go":       "package a\n",
		"b.dat":      "a\x00b",
		"c.png":      "not really a png",
		"d.txt":      "\xff\xfeh\x00i\x00",
		"e.js":       "var a = '" + strings.Repeat("x", 5000) + "';\n",
		"f.txt":      strings.Repeat("a\n", 600_000),
		"ignored/g":  "x\n",
		".gitignore": "ignored/\n",
		envFile:      "T=1\n",
	}}
	res, _, err := run(t, fx, walk.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]walk.Verdict{}
	for _, j := range res.Judged {
		got[j.File.Path] = j.Verdict
		if j.File.ModTime == 0 || j.File.Size == 0 {
			t.Errorf("%s has no stat: %+v", j.File.Path, j.File)
		}
	}
	want := map[string]walk.Verdict{
		".gitignore": walk.Listed, "a.go": walk.Listed, "b.dat": walk.Binary, "c.png": walk.Binary,
		"d.txt": walk.NotUTF8, "e.js": walk.LongLines, "f.txt": walk.TooBig,
	}
	if !maps.Equal(got, want) {
		t.Errorf("judged\n got  %v\n want %v", got, want)
	}
}

// Directories are built on several goroutines, yet the files, their walk order,
// the counts and the cut at the cap are those of a sequential walk.
func TestParallelWalkKeepsWalkOrder(t *testing.T) {
	files := map[string]string{".gitignore": "skipped/\n"}
	for i := range 12 {
		for j := range 6 {
			dir := fmt.Sprintf("d%02d/s%d", i, j)
			files[dir+"/a.txt"] = "x\n"
			files[dir+"/b.go"] = "package b\n"
		}
		files[fmt.Sprintf("d%02d/skipped/x.txt", i)] = "x\n"
		files[fmt.Sprintf("d%02d/node_modules/x.js", i)] = "x\n"
	}
	fx := fixture{files: files}
	for _, max := range []int{0, 1, 37, 100} {
		var first walk.Result
		var firstJudged []string
		for i := range 5 {
			got, _, err := run(t, fx, walk.Options{MaxFiles: max})
			if err != nil {
				t.Fatal(err)
			}
			var judged []string
			for _, j := range got.Judged {
				judged = append(judged, fmt.Sprint(j.File.Path, ":", j.Verdict))
			}
			if i == 0 {
				first, firstJudged = got, judged
				continue
			}
			if !slices.Equal(paths(first.Files), paths(got.Files)) || first.Coverage != got.Coverage ||
				!slices.Equal(firstJudged, judged) {
				t.Fatalf("max %d: run %d differs from the first", max, i)
			}
		}
		if max > 0 && (len(first.Files) != max || !first.Coverage.Truncated) {
			t.Fatalf("max %d: got %d files, truncated %v", max, len(first.Files), first.Coverage.Truncated)
		}
		if max == 37 && (first.Files[0].Path != ".gitignore" || first.Files[36].Path != "d02/s5/b.go") {
			t.Fatalf("the cap did not cut in walk order: %q", paths(first.Files))
		}
	}
}
