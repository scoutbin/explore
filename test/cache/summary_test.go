package cache_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/walk"
)

func TestSummaryFollowsStat(t *testing.T) {
	testcases := []struct {
		name    string
		kept    func(*walk.File)
		change  func(*walk.File)
		corrupt func(dir string)
		hit     bool
	}{
		{name: "unchanged", hit: true},
		{name: "mtime", change: func(f *walk.File) { f.ModTime++ }},
		{name: "size", change: func(f *walk.File) { f.Size++ }},
		{name: "inode", change: func(f *walk.File) { f.Inode++ }},
		{name: "ctime", change: func(f *walk.File) { f.Ctime++ }},
		{name: "other path", change: func(f *walk.File) { f.Path = "other.go" }},
		{name: "edited just now", kept: func(f *walk.File) { f.ModTime = time.Now().UnixNano() }},
		{name: "corrupt file", corrupt: func(dir string) {
			for _, p := range files(t, filepath.Join(dir, "roots")) {
				if strings.HasSuffix(p, "-summaries") {
					data, err := os.ReadFile(p)
					if err != nil {
						t.Fatal(err)
					}
					data[len(data)-6] ^= 0xff
					write(t, p, data)
				}
			}
		}},
	}
	bits := bytes.Repeat([]byte{0xa5}, 32)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			f := file("a.go")
			if tc.kept != nil {
				tc.kept(&f)
			}
			c := open(t, dir, build)
			c.Keep(f, bits)
			c.Close()
			if tc.change != nil {
				tc.change(&f)
			}
			if tc.corrupt != nil {
				tc.corrupt(dir)
			}
			got, ok := open(t, dir, build).Summary(f)
			if ok != tc.hit || ok && !bytes.Equal(got, bits) {
				t.Fatalf("summary %x, %v, want hit %v", got, ok, tc.hit)
			}
		})
	}
}

// A root whose summaries fill their budget still keeps the summaries of later
// calls: old ones, which may be of files long gone, give way.
func TestFullSummariesMakeRoom(t *testing.T) {
	dir := t.TempDir()
	bits := bytes.Repeat([]byte{0xa5}, 32<<10)
	c := open(t, dir, build)
	for i := range 1100 {
		c.Keep(file(fmt.Sprintf("old/%d.go", i)), bits)
	}
	c.Close()

	// Enough new summaries to be worth rewriting the stored ones for.
	fresh := file("new/0.go")
	c = open(t, dir, build)
	for i := range 100 {
		c.Keep(file(fmt.Sprintf("new/%d.go", i)), bits)
	}
	c.Close()

	if _, ok := open(t, dir, build).Summary(fresh); !ok {
		t.Fatal("a full set of summaries kept out a new one")
	}
}

// A call that keeps a summary, without looking any up, leaves the summaries of
// earlier calls in place.
func TestKeepAddsToEarlierSummaries(t *testing.T) {
	dir := t.TempDir()
	bits := bytes.Repeat([]byte{0xa5}, 32)
	first, second := file("a.go"), file("b.go")
	for _, f := range []walk.File{first, second} {
		c := open(t, dir, build)
		c.Keep(f, bits)
		c.Close()
	}
	c := open(t, dir, build)
	for _, f := range []walk.File{first, second} {
		if _, ok := c.Summary(f); !ok {
			t.Errorf("no summary of %s", f.Path)
		}
	}
}
