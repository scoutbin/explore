package cache_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/cache"
)

// slack is room for the bookkeeping the cache keeps next to its entries.
const slack = 512

// seedOld stores n entries that were last used long before any call starts, and
// returns the size of one.
func seedOld(t testing.TB, dir string, n int) int64 {
	t.Helper()
	seed := open(t, dir, build)
	for i := range n {
		seed.Put(goLang(t), cache.Sum([]byte("seed"+strconv.Itoa(i))), sample())
	}
	for _, p := range entries(t, dir) {
		when := time.Now().Add(-2 * time.Hour)
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(entries(t, dir)[0])
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

// usageRecord is the usage record of a cache whose last walk measured base
// bytes at walked, followed by one entry per later call.
func usageRecord(base uint64, walked time.Time, appended ...uint64) []byte {
	rec := binary.LittleEndian.AppendUint64(nil, base)
	rec = binary.LittleEndian.AppendUint64(rec, uint64(walked.Unix()))
	for _, n := range appended {
		rec = binary.LittleEndian.AppendUint64(rec, n)
	}
	return rec
}

func total(t testing.TB, dir string) int64 {
	t.Helper()
	var sum int64
	for _, p := range files(t, dir) {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		sum += info.Size()
	}
	return sum
}

func TestPruneWalksOnlyWhenTheCacheMayBeOverItsCap(t *testing.T) {
	const seeded = 40
	now := time.Now()
	testcases := []struct {
		name string
		// record is the usage record of the cache, as a function of its cap. Nil
		// means there is none.
		record func(limit uint64) []byte
		// wrote is whether the call stores an entry.
		wrote bool
		// compiled is whether the call stores a compiled module.
		compiled   bool
		wantPruned bool
	}{
		{name: "nothing written and no record", wantPruned: false},
		{name: "nothing written, record over the cap", record: func(l uint64) []byte { return usageRecord(2*l, now) }, wantPruned: false},
		{name: "written, no record", wrote: true, wantPruned: true},
		{name: "written, record far under the cap", record: func(uint64) []byte { return usageRecord(0, now) }, wrote: true, wantPruned: false},
		{name: "written, record counts the writes of other calls", record: func(l uint64) []byte { return usageRecord(0, now, l/2, l/2) }, wrote: true, wantPruned: true},
		{name: "written, record at the cap", record: func(l uint64) []byte { return usageRecord(l, now) }, wrote: true, wantPruned: true},
		{name: "compiled module stored, record far under the cap", record: func(uint64) []byte { return usageRecord(0, now) }, compiled: true, wantPruned: true},
		{name: "written, record from a walk long ago", record: func(uint64) []byte { return usageRecord(0, now.Add(-48*time.Hour)) }, wrote: true, wantPruned: true},
		{name: "written, record from the future", record: func(uint64) []byte { return usageRecord(0, now.Add(48*time.Hour)) }, wrote: true, wantPruned: true},
		{name: "written, empty record", record: func(uint64) []byte { return nil }, wrote: true, wantPruned: true},
		{name: "written, record shorter than its header", record: func(uint64) []byte { return usageRecord(0, now)[:11] }, wrote: true, wantPruned: true},
		{name: "written, record with a partial entry", record: func(uint64) []byte { return append(usageRecord(0, now), 1, 2, 3) }, wrote: true, wantPruned: true},
		{name: "written, record with an absurd size", record: func(uint64) []byte { return usageRecord(1<<62, now) }, wrote: true, wantPruned: true},
		{name: "written, record with an absurd entry", record: func(uint64) []byte { return usageRecord(0, now, ^uint64(0)) }, wrote: true, wantPruned: true},
		{name: "written, record with too many entries", record: func(uint64) []byte { return usageRecord(0, now, make([]uint64, 5000)...) }, wrote: true, wantPruned: true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			size := seedOld(t, dir, seeded)
			limit := 10 * size
			if tc.record != nil {
				write(t, filepath.Join(dir, "usage"), tc.record(uint64(limit)))
			}
			c, err := cache.Open(cache.Config{Dir: dir, Root: "/repo", Build: build, MaxBytes: limit})
			if err != nil {
				t.Fatal(err)
			}
			code, err := c.CompiledDir()
			if err != nil {
				t.Fatal(err)
			}
			if tc.compiled {
				write(t, filepath.Join(code, "module"), []byte("compiled"))
			}
			if tc.wrote {
				c.Put(goLang(t), cache.Sum([]byte("fresh")), sample())
			}
			c.Close()

			want := seeded
			if tc.wrote {
				want++
			}
			switch got := len(entries(t, dir)); {
			case tc.wantPruned && total(t, dir) > limit+slack:
				t.Errorf("cache holds %d bytes, over its cap of %d", total(t, dir), limit)
			case tc.wantPruned && got >= want:
				t.Errorf("%d entries left of %d, want some pruned", got, want)
			case !tc.wantPruned && got != want:
				t.Errorf("%d entries left, want all %d: the cache was walked", got, want)
			}
		})
	}
}

func TestCapHoldsAcrossCalls(t *testing.T) {
	dir := t.TempDir()
	probe := open(t, filepath.Join(dir, "probe"), build)
	probe.Put(goLang(t), cache.Sum([]byte("probe")), sample())
	limit := 5 * total(t, filepath.Join(dir, "probe"))

	var last cache.Digest
	for i := range 40 {
		c, err := cache.Open(cache.Config{Dir: filepath.Join(dir, "cache"), Root: "/repo", Build: build, MaxBytes: limit})
		if err != nil {
			t.Fatal(err)
		}
		last = cache.Sum([]byte("call" + strconv.Itoa(i)))
		c.Put(goLang(t), last, sample())
		c.Close()
		if got := total(t, filepath.Join(dir, "cache")); got > limit+slack {
			t.Fatalf("call %d: cache holds %d bytes, over its cap of %d", i, got, limit)
		}
	}
	if _, ok := open(t, filepath.Join(dir, "cache"), build).Get(goLang(t), last); !ok {
		t.Error("the entry of the last call was pruned")
	}
}

func TestConcurrentWritersKeepTheCap(t *testing.T) {
	dir := t.TempDir()
	probe := open(t, filepath.Join(dir, "probe"), build)
	probe.Put(goLang(t), cache.Sum([]byte("probe")), sample())
	limit := 20 * total(t, filepath.Join(dir, "probe"))
	cacheDir := filepath.Join(dir, "cache")

	const writers, each = 16, 8
	var wg sync.WaitGroup
	for w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := cache.Open(cache.Config{Dir: cacheDir, Root: "/repo", Build: build, MaxBytes: limit})
			if err != nil {
				t.Error(err)
				return
			}
			for i := range each {
				c.Put(goLang(t), cache.Sum([]byte(strconv.Itoa(w)+"/"+strconv.Itoa(i))), sample())
			}
			c.Close()
		}()
	}
	wg.Wait()

	// What the writers stored is far over the cap. A record that lost it would
	// let this call skip the walk.
	c, err := cache.Open(cache.Config{Dir: cacheDir, Root: "/repo", Build: build, MaxBytes: limit})
	if err != nil {
		t.Fatal(err)
	}
	c.Put(goLang(t), cache.Sum([]byte("last")), sample())
	c.Close()
	if got := total(t, cacheDir); got > limit+slack {
		t.Errorf("cache holds %d bytes, over its cap of %d", got, limit)
	}
}

func TestCompiledCodeIsRenewedAtMostOncePerHour(t *testing.T) {
	dir := t.TempDir()
	age := func(p string) {
		t.Helper()
		old := time.Now().Add(-2 * time.Hour)
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	c := open(t, dir, build)
	code, err := c.CompiledDir()
	if err != nil {
		t.Fatal(err)
	}
	module := filepath.Join(code, "module")
	write(t, module, []byte("compiled"))
	age(module)
	c.Close()
	info, err := os.Stat(module)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(info.ModTime()) > time.Minute {
		t.Fatal("the first call did not renew code in use")
	}

	age(module)
	later := open(t, dir, build)
	if _, err := later.CompiledDir(); err != nil {
		t.Fatal(err)
	}
	later.Close()
	if info, err = os.Stat(module); err != nil {
		t.Fatal(err)
	}
	if time.Since(info.ModTime()) < time.Hour {
		t.Error("a call within the hour walked the compiled code again")
	}
}

func TestUsedEntriesAreRenewedOnlyNearTheCap(t *testing.T) {
	now := time.Now()
	testcases := []struct {
		name string
		// record is the usage record of the cache, as a function of its cap. Nil
		// means there is none.
		record      func(limit uint64) []byte
		wantRenewed bool
	}{
		{name: "no record", record: nil, wantRenewed: true},
		{name: "record far under the cap", record: func(uint64) []byte { return usageRecord(0, now) }, wantRenewed: false},
		{name: "record at half the cap", record: func(l uint64) []byte { return usageRecord(l/2, now) }, wantRenewed: false},
		{name: "record over half the cap", record: func(l uint64) []byte { return usageRecord(l/2+1, now) }, wantRenewed: true},
		{name: "record from a walk long ago", record: func(uint64) []byte { return usageRecord(0, now.Add(-48*time.Hour)) }, wantRenewed: true},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			size := seedOld(t, dir, 1)
			limit := 10 * size
			if tc.record != nil {
				write(t, filepath.Join(dir, "usage"), tc.record(uint64(limit)))
			}
			c, err := cache.Open(cache.Config{Dir: dir, Root: "/repo", Build: build, MaxBytes: limit})
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := c.Get(goLang(t), cache.Sum([]byte("seed0"))); !ok {
				t.Fatal("seeded entry is missing")
			}
			info, err := os.Stat(entries(t, dir)[0])
			if err != nil {
				t.Fatal(err)
			}
			c.Close()
			if renewed := time.Since(info.ModTime()) < time.Hour; renewed != tc.wantRenewed {
				t.Errorf("entry renewed = %v, want %v", renewed, tc.wantRenewed)
			}
		})
	}
}
