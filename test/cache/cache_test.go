package cache_test

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/cache"
	"github.com/scoutbin/explore/internal/walk"
	"github.com/scoutbin/syntax/lang"
	"github.com/scoutbin/syntax/shape"
	"github.com/scoutbin/syntax/symbols"
)

func TestRoundTrip(t *testing.T) {
	testcases := []struct {
		name string
		in   symbols.File
	}{
		{"every item", sample()},
		{"empty file", symbols.File{}},
		{"no symbols", symbols.File{Imports: []symbols.Import{{Path: "os", Line: 2}}}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			c := open(t, t.TempDir(), build)
			d := cache.Sum([]byte(tc.name))
			c.Put(goLang(t), d, tc.in)
			got, ok := c.Get(goLang(t), d)
			if !ok || !reflect.DeepEqual(got, tc.in) {
				t.Fatalf("got %+v, %v, want %+v", got, ok, tc.in)
			}
		})
	}
}

func TestLookupFollowsStat(t *testing.T) {
	testcases := []struct {
		name   string
		change func(*walk.File)
		hit    bool
	}{
		{"unchanged", func(*walk.File) {}, true},
		{"mtime", func(f *walk.File) { f.ModTime++ }, false},
		{"size", func(f *walk.File) { f.Size++ }, false},
		{"inode", func(f *walk.File) { f.Inode++ }, false},
		{"ctime", func(f *walk.File) { f.Ctime++ }, false},
		{"other path", func(f *walk.File) { f.Path = "other.go" }, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			c := open(t, dir, build)
			f, d := file("a.go"), cache.Sum([]byte("content"))
			c.Put(goLang(t), d, sample())
			c.Remember(f, d)
			c.Close()

			tc.change(&f)
			_, ok := open(t, dir, build).Lookup(goLang(t), f)
			if ok != tc.hit {
				t.Fatalf("hit = %v, want %v", ok, tc.hit)
			}
		})
	}
}

func TestKnownFollowsStat(t *testing.T) {
	testcases := []struct {
		name   string
		change func(*walk.File)
		hit    bool
	}{
		{"unchanged", func(*walk.File) {}, true},
		{"mtime", func(f *walk.File) { f.ModTime++ }, false},
		{"size", func(f *walk.File) { f.Size++ }, false},
		{"inode", func(f *walk.File) { f.Inode++ }, false},
		{"ctime", func(f *walk.File) { f.Ctime++ }, false},
		{"other path", func(f *walk.File) { f.Path = "other.go" }, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			c := open(t, dir, build)
			f := file("a.go")
			c.Learn([]walk.Judged{{File: f, Verdict: walk.Listed}})
			c.Close()

			tc.change(&f)
			c = open(t, dir, build)
			v, lang, ok := c.Known(f)
			if ok != tc.hit || (ok && (v != walk.Listed || lang != "go")) {
				t.Fatalf("known = %v, %q, %v, want a hit: %v", v, lang, ok, tc.hit)
			}
			if _, ok := c.Lookup(goLang(t), f); ok {
				t.Fatal("a file that was never parsed has no result")
			}
		})
	}
}

func TestKnownKeepsTheVerdictOfARejectedFile(t *testing.T) {
	dir := t.TempDir()
	c := open(t, dir, build)
	verdicts := []walk.Verdict{walk.Listed, walk.Binary, walk.TooBig, walk.NotUTF8, walk.LongLines}
	var judged []walk.Judged
	for i, v := range verdicts {
		f := file(fmt.Sprintf("f%d.txt", i))
		f.Lang = ""
		judged = append(judged, walk.Judged{File: f, Verdict: v})
	}
	c.Learn(judged)
	c.Close()

	c = open(t, dir, build)
	for _, j := range judged {
		if v, _, ok := c.Known(j.File); !ok || v != j.Verdict {
			t.Errorf("%s: known = %v, %v, want %v", j.File.Path, v, ok, j.Verdict)
		}
		if _, ok := c.Lookup(goLang(t), j.File); ok {
			t.Errorf("%s: a file that was never parsed has no result", j.File.Path)
		}
	}
}

func TestLearnKeepsTheDigestOfAParsedFile(t *testing.T) {
	dir := t.TempDir()
	c := open(t, dir, build)
	f, d := file("a.go"), cache.Sum([]byte("content"))
	c.Put(goLang(t), d, sample())
	c.Remember(f, d)
	c.Close()

	c = open(t, dir, build)
	c.Learn([]walk.Judged{{File: f, Verdict: walk.Listed}})
	c.Close()
	if _, ok := open(t, dir, build).Lookup(goLang(t), f); !ok {
		t.Fatal("learning an unchanged file dropped its result")
	}
}

func TestBuildsDoNotShareWhatWasLearned(t *testing.T) {
	dir := t.TempDir()
	c := open(t, dir, build)
	f := file("a.go")
	c.Learn([]walk.Judged{{File: f, Verdict: walk.Listed}})
	c.Close()
	if _, _, ok := open(t, dir, build+" other").Known(f); ok {
		t.Fatal("a build trusted what another build learned")
	}
}

func TestRecentEditIsNotTrusted(t *testing.T) {
	testcases := []struct {
		name  string
		age   time.Duration
		trust bool
	}{
		{"edited just now", 0, false},
		{"edited within the window", time.Second, false},
		{"edited before the window", 10 * time.Second, true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			c := open(t, dir, build)
			f, d := file("a.go"), cache.Sum([]byte("content"))
			f.ModTime = time.Now().Add(-tc.age).UnixNano()
			c.Put(goLang(t), d, sample())
			c.Remember(f, d)
			c.Close()

			c = open(t, dir, build)
			if _, ok := c.Lookup(goLang(t), f); ok != tc.trust {
				t.Fatalf("lookup hit = %v, want %v", ok, tc.trust)
			}
			if _, _, ok := c.Known(f); ok != tc.trust {
				t.Fatalf("known hit = %v, want %v", ok, tc.trust)
			}
			if _, ok := c.Get(goLang(t), d); !ok {
				t.Fatal("the entry is still found by its content")
			}
		})
	}
}

func TestVersionsKeyEntries(t *testing.T) {
	l := goLang(t)
	tags, grammar, other := l, l, l
	tags.Tags = append([]byte("; changed\n"), l.Tags...)
	grammar.Wasm = append([]byte{0}, l.Wasm...)
	other.ID = "python"
	testcases := []struct {
		name  string
		build string
		lang  lang.Language
		hit   bool
	}{
		{"same", build, l, true},
		{"build", "other-build", l, false},
		{"tags query", build, tags, false},
		{"grammar", build, grammar, false},
		{"language", build, other, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			d := cache.Sum([]byte("content"))
			open(t, dir, build).Put(l, d, sample())

			if _, ok := open(t, dir, tc.build).Get(tc.lang, d); ok != tc.hit {
				t.Fatalf("hit = %v, want %v", ok, tc.hit)
			}
		})
	}
}

// seal wraps payload as the cache does, so a hostile payload passes the checksum.
func seal(magic string, payload []byte) []byte {
	out := append([]byte(magic), payload...)
	return binary.LittleEndian.AppendUint32(out, crc32.Checksum(payload, crc32.MakeTable(crc32.Castagnoli)))
}

func uvarints(vals ...uint64) []byte {
	var b []byte
	for _, v := range vals {
		b = binary.AppendUvarint(b, v)
	}
	return b
}

func TestCorruptShapeIsAMiss(t *testing.T) {
	zeros := make([]byte, 8)
	entry := func(parts ...[]byte) []byte {
		payload := append([]byte{0, 0}, uvarints(1, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 0)...)
		for _, b := range parts {
			payload = append(payload, b...)
		}
		return seal("exs4", append(payload, uvarints(0, 0)...))
	}
	gram := func(g uint32) []byte { return binary.LittleEndian.AppendUint32(nil, g) }
	testcases := []struct {
		name   string
		entry  []byte
		wantOK bool
	}{
		{"no shape", entry(uvarints(0)), true},
		{"ascending grams", entry(uvarints(5), zeros, uvarints(2), gram(1), gram(2)), true},
		{"descending grams", entry(uvarints(5), zeros, uvarints(2), gram(2), gram(1)), false},
		{"repeated gram", entry(uvarints(5), zeros, uvarints(2), gram(2), gram(2)), false},
		{"more grams than a body keeps", entry(uvarints(5), zeros, uvarints(shape.MaxGrams+1)), false},
		{"grams cut short", entry(uvarints(5), zeros, uvarints(2), gram(1)), false},
		{"whole cut short", entry(uvarints(5), zeros[:3]), false},
		{"size past int32", entry(uvarints(1 << 40)), false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			c := open(t, dir, build)
			d := cache.Sum([]byte("content"))
			c.Put(goLang(t), d, sample())
			write(t, entries(t, dir)[0], tc.entry)
			if _, ok := c.Get(goLang(t), d); ok != tc.wantOK {
				t.Fatalf("served = %v, want %v", ok, tc.wantOK)
			}
		})
	}
}

func TestCorruptEntryIsAMiss(t *testing.T) {
	testcases := []struct {
		name   string
		mutate func(valid []byte) []byte
	}{
		{"empty", func([]byte) []byte { return nil }},
		{"shorter than the checksum", func(v []byte) []byte { return v[:5] }},
		{"truncated", func(v []byte) []byte { return v[:len(v)/2] }},
		{"truncated by one byte", func(v []byte) []byte { return v[:len(v)-1] }},
		{"flipped payload byte", func(v []byte) []byte { v[len(v)/2] ^= 0xff; return v }},
		{"wrong magic", func(v []byte) []byte { v[0] = 'x'; return v }},
		{"appended garbage", func(v []byte) []byte { return append(v, 1, 2, 3) }},
		{"list longer than the data", func([]byte) []byte { return seal("exs1", append([]byte{0}, uvarints(1<<40)...)) }},
		{"string longer than the data", func([]byte) []byte {
			return seal("exs1", append([]byte{0}, uvarints(1, 0, 1<<30)...))
		}},
		{"kind out of range", func([]byte) []byte {
			return seal("exs1", append([]byte{0}, uvarints(1, 99, 0, 0, 0, 0, 0, 0, 1, 1, 0, 0, 0)...))
		}},
		{"start line zero", func([]byte) []byte {
			return seal("exs1", append([]byte{0}, uvarints(1, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0)...))
		}},
		{"line past int32", func([]byte) []byte {
			return seal("exs1", append([]byte{0}, uvarints(1, 0, 0, 0, 0, 0, 0, 0, 1<<40, 1<<40, 0, 0, 0)...))
		}},
		{"bytes left after the last list", func([]byte) []byte { return seal("exs1", []byte{0, 0, 0, 0, 9}) }},
		{"flag out of range", func([]byte) []byte { return seal("exs1", []byte{2, 0, 0, 0}) }},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			c := open(t, dir, build)
			d := cache.Sum([]byte("content"))
			c.Put(goLang(t), d, sample())
			path := entries(t, dir)[0]
			valid, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			write(t, path, tc.mutate(valid))

			if got, ok := c.Get(goLang(t), d); ok {
				t.Fatalf("corrupt entry was served: %+v", got)
			}
			c.Put(goLang(t), d, sample())
			if _, ok := c.Get(goLang(t), d); !ok {
				t.Fatal("a corrupt entry is replaced by the next put")
			}
		})
	}
}

// entryWithVerdict is a manifest of one file whose verdict byte is v.
func entryWithVerdict(v byte) []byte {
	b := append(uvarints(1, 1), 'a')
	b = append(b, uvarints(0, 0, 0, 0, 0)...)
	b = append(b, v)
	return append(b, make([]byte, len(cache.Digest{}))...)
}

func TestCorruptManifestIsAMiss(t *testing.T) {
	testcases := []struct {
		name   string
		mutate func(valid []byte) []byte
	}{
		{"truncated", func(v []byte) []byte { return v[:len(v)/2] }},
		{"flipped byte", func(v []byte) []byte { v[len(v)-6] ^= 0xff; return v }},
		{"entry count past the data", func([]byte) []byte { return seal("exm3", uvarints(1<<40)) }},
		{"entry count past the cap", func([]byte) []byte {
			return seal("exm3", append(uvarints(walk.MaxFiles+1), make([]byte, (walk.MaxFiles+1)*39)...))
		}},
		{"verdict that is not recorded", func([]byte) []byte { return seal("exm3", entryWithVerdict(byte(walk.Dropped))) }},
		{"verdict past the last", func([]byte) []byte { return seal("exm3", entryWithVerdict(byte(walk.LongLines)+1)) }},
		{"path past its bound", func([]byte) []byte { return seal("exm3", uvarints(1, 1<<20)) }},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			c := open(t, dir, build)
			f, d := file("a.go"), cache.Sum([]byte("content"))
			c.Put(goLang(t), d, sample())
			c.Remember(f, d)
			c.Close()
			path := filepath.Join(dir, "roots")
			manifest := files(t, path)[0]
			valid, err := os.ReadFile(manifest)
			if err != nil {
				t.Fatal(err)
			}
			write(t, manifest, tc.mutate(valid))

			c = open(t, dir, build)
			if _, ok := c.Lookup(goLang(t), f); ok {
				t.Fatal("corrupt manifest was trusted")
			}
			c.Remember(f, d)
			c.Close()
			if _, ok := open(t, dir, build).Lookup(goLang(t), f); !ok {
				t.Fatal("the next call rewrites the manifest")
			}
		})
	}
}

func TestConcurrentWriters(t *testing.T) {
	dir := t.TempDir()
	const writers, shared = 16, 8
	var wg sync.WaitGroup
	for w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := open(t, dir, build)
			for i := range shared {
				d := cache.Sum([]byte(strconv.Itoa(i)))
				c.Put(goLang(t), d, sample())
				c.Remember(file(strconv.Itoa(i)+".go"), d)
				c.Get(goLang(t), d)
			}
			own := cache.Sum([]byte("own" + strconv.Itoa(w)))
			c.Put(goLang(t), own, sample())
			c.Close()
		}()
	}
	wg.Wait()

	c := open(t, dir, build)
	for i := range shared {
		f := file(strconv.Itoa(i) + ".go")
		if got, ok := c.Lookup(goLang(t), f); !ok || !reflect.DeepEqual(got, sample()) {
			t.Fatalf("shared entry %d: %+v, %v", i, got, ok)
		}
	}
	for w := range writers {
		if _, ok := c.Get(goLang(t), cache.Sum([]byte("own"+strconv.Itoa(w)))); !ok {
			t.Fatalf("entry of writer %d is missing", w)
		}
	}
	for _, p := range files(t, dir) {
		if filepath.Base(p)[0] == '.' {
			t.Fatalf("temporary file left behind: %s", p)
		}
	}
}

func TestDirectoryPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits do not apply")
	}
	t.Run("created private", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "a", "explore")
		c := open(t, dir, build)
		c.Put(goLang(t), cache.Sum([]byte("x")), sample())
		c.Close()
		for _, p := range append(files(t, dir), dir, filepath.Join(dir, "parse")) {
			info, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if perm := info.Mode().Perm(); perm&0o077 != 0 {
				t.Errorf("%s has mode %o, others can access it", p, perm)
			}
		}
	})

	testcases := []struct {
		name  string
		setup func(t *testing.T, dir string) string
		ok    bool
	}{
		{"private", func(t *testing.T, dir string) string { return dir }, true},
		{"group writable", func(t *testing.T, dir string) string { return chmod(t, dir, 0o770) }, false},
		{"world writable", func(t *testing.T, dir string) string { return chmod(t, dir, 0o707) }, false},
		{"group readable only", func(t *testing.T, dir string) string { return chmod(t, dir, 0o750) }, true},
		{"symlink", func(t *testing.T, dir string) string {
			link := filepath.Join(filepath.Dir(dir), "link")
			if err := os.Symlink(dir, link); err != nil {
				t.Fatal(err)
			}
			return link
		}, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "cache")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			_, err := cache.Open(cache.Config{Dir: tc.setup(t, dir), Root: "/repo", Build: build})
			if tc.ok != (err == nil) || (!tc.ok && !errors.Is(err, cache.ErrInsecure)) {
				t.Fatalf("Open error = %v, want ok = %v", err, tc.ok)
			}
			if !tc.ok {
				return
			}
			info, err := os.Lstat(dir)
			if err != nil {
				t.Fatal(err)
			}
			if perm := info.Mode().Perm(); perm != 0o700 {
				t.Errorf("cache directory mode = %o, want 700", perm)
			}
		})
	}
}

func chmod(t *testing.T, dir string, mode os.FileMode) string {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestNilCacheMisses(t *testing.T) {
	var c *cache.Cache
	f, d := file("a.go"), cache.Sum([]byte("x"))
	c.Put(goLang(t), d, sample())
	c.Remember(f, d)
	if _, ok := c.Get(goLang(t), d); ok {
		t.Fatal("nil cache hit")
	}
	if _, ok := c.Lookup(goLang(t), f); ok {
		t.Fatal("nil cache hit")
	}
	c.Close()
}

func TestPruneRemovesLeastRecentlyUsed(t *testing.T) {
	dir := t.TempDir()
	l := goLang(t)
	seed := open(t, dir, build)
	digests := make([]cache.Digest, 4)
	for i := range digests {
		digests[i] = cache.Sum([]byte{byte(i)})
		seed.Put(l, digests[i], sample())
	}
	paths := entries(t, dir)
	for i, p := range paths {
		when := time.Now().Add(-time.Duration(i+2) * time.Hour)
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(paths[0])
	if err != nil {
		t.Fatal(err)
	}

	c, err := cache.Open(cache.Config{Dir: dir, Root: "/repo", Build: build, MaxBytes: 3 * info.Size()})
	if err != nil {
		t.Fatal(err)
	}
	used := digests[0]
	if _, ok := c.Get(l, used); !ok {
		t.Fatal("seeded entry is missing")
	}
	fresh := cache.Sum([]byte("fresh"))
	c.Put(l, fresh, sample())
	c.Close()

	if got := len(entries(t, dir)); got != 3 {
		t.Errorf("%d entries left, want 3", got)
	}
	check := open(t, dir, build)
	for name, d := range map[string]cache.Digest{"used by the call": used, "stored by the call": fresh} {
		if _, ok := check.Get(l, d); !ok {
			t.Errorf("entry %s was pruned", name)
		}
	}
}

func TestManifestIsWrittenOnlyWhenItChanged(t *testing.T) {
	testcases := []struct {
		name    string
		record  func(*cache.Cache, walk.File, cache.Digest)
		rewrite bool
	}{
		{"same record", func(c *cache.Cache, f walk.File, d cache.Digest) { c.Remember(f, d) }, false},
		{"same record learned", func(c *cache.Cache, f walk.File, _ cache.Digest) {
			c.Learn([]walk.Judged{{File: f, Verdict: walk.Listed}})
		}, false},
		{"other digest", func(c *cache.Cache, f walk.File, _ cache.Digest) { c.Remember(f, cache.Sum([]byte("other"))) }, true},
		{"other stat", func(c *cache.Cache, f walk.File, d cache.Digest) { f.Size++; c.Remember(f, d) }, true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			f, d := file("a.go"), cache.Sum([]byte("content"))
			c := open(t, dir, build)
			c.Remember(f, d)
			c.Close()
			manifest := files(t, filepath.Join(dir, "roots"))[0]
			before := statOpen(t, manifest)

			c = open(t, dir, build)
			tc.record(c, f, d)
			c.Close()
			after := statOpen(t, manifest)
			// A write goes to a temporary file that is renamed into place.
			if rewritten := !os.SameFile(before, after); rewritten != tc.rewrite {
				t.Fatalf("manifest rewritten = %v, want %v", rewritten, tc.rewrite)
			}
		})
	}
}

// statOpen stats through a handle because on Windows os.Stat resolves the file identity lazily by path, which makes os.SameFile always true across a rename.
func statOpen(t *testing.T, path string) os.FileInfo {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	return info
}
