package walk_test

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/scoutbin/explore/internal/root"
	"github.com/scoutbin/explore/internal/walk"
)

func openOSFS(t *testing.T, fx fixture) *walk.OSFS {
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
	return osfs
}

func TestOSFSOpenStaysInsideRoot(t *testing.T) {
	fx := fixture{
		files: map[string]string{
			"a/b/real.go": "package b\n",
			"c/x.go":      "package c\n",
		},
		links: map[string]string{
			"a/b/same-dir":      "real.go",
			"a/b/sibling":       "../../c/x.go",
			"a/b/outside-file":  "{outside}/secret.txt",
			"a/b/outside-dir":   "{outside}",
			"a/b/up-and-out":    "../../../outside/secret.txt",
			"top-link":          "c/x.go",
			"a/via-link-to-c":   "../c",
			"a/via-link-to-out": "{outside}",
		},
	}
	testcases := []struct {
		name string
		path string
		want string
	}{
		{name: "file in a nested directory", path: "a/b/real.go", want: "package b\n"},
		{name: "file in the root", path: "top-link", want: "package c\n"},
		{name: "link in the same directory", path: "a/b/same-dir", want: "package b\n"},
		{name: "link to a sibling directory inside the root", path: "a/b/sibling", want: "package c\n"},
		{name: "directory link inside the root", path: "a/via-link-to-c/x.go", want: "package c\n"},
		{name: "link to a file outside the root", path: "a/b/outside-file"},
		{name: "link to a directory outside the root", path: "a/b/outside-dir/secret.txt"},
		{name: "link climbing out of the root", path: "a/b/up-and-out"},
		{name: "directory link leaving the root", path: "a/via-link-to-out/secret.txt"},
		{name: "dot dot path", path: "a/../../outside/secret.txt"},
		{name: "missing file", path: "a/b/missing.go"},
	}
	osfs := openOSFS(t, fx)
	for _, tc := range testcases {
		t.Run(tc.name+" stat", func(t *testing.T) {
			info, err := osfs.Stat(tc.path)
			if (err == nil) != (tc.want != "") {
				t.Fatalf("stat %v, %v, want a result: %v", info, err, tc.want != "")
			}
		})
		t.Run(tc.name, func(t *testing.T) {
			f, err := osfs.Open(tc.path)
			if tc.want == "" {
				if err == nil {
					f.Close()
					t.Fatal("want an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			got, err := io.ReadAll(f)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("content %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOSFSOpenManyDirectoriesAtOnce(t *testing.T) {
	const dirs = 300
	files := map[string]string{}
	for i := range dirs {
		files[fmt.Sprintf("d%d/e/f.txt", i)] = fmt.Sprintf("content %d\n", i)
	}
	osfs := openOSFS(t, fixture{files: files})
	var wg sync.WaitGroup
	errs := make(chan error, dirs*3)
	for round := range 3 {
		for i := range dirs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				f, err := osfs.Open(fmt.Sprintf("d%d/e/f.txt", (i*7+round)%dirs))
				if err != nil {
					errs <- err
					return
				}
				defer f.Close()
				if b, err := io.ReadAll(f); err != nil || !strings.HasPrefix(string(b), "content ") {
					errs <- fmt.Errorf("read %q: %v", b, err)
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if _, err := osfs.Open("d0/e/missing"); err == nil {
		t.Fatal("want an error")
	} else if !strings.Contains(err.Error(), "d0/e/missing") {
		t.Fatalf("error %q should name the path", err)
	}
}
