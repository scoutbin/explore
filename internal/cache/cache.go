// Package cache keeps the parse results of files between calls, in a directory
// only the current user can write. Its contents are untrusted input: a file that
// is missing, truncated, corrupt or from another version is a miss, never an
// error. Every operation is best effort, because the cache only saves time.
package cache

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scoutbin/explore/internal/walk"
	"github.com/scoutbin/syntax/lang"
	"github.com/scoutbin/syntax/symbols"
)

const (
	// DefaultMaxBytes is the size above which a call that wrote to the cache
	// prunes it.
	DefaultMaxBytes = 512 << 20

	// racyWindow is how long before a call starts a file must have changed for
	// the manifest to be trusted about it. A file edited closer to the stats
	// of the call may share its stat with the edit that follows.
	racyWindow = 2 * time.Second
	// touchAfter is the age of a used file at which its modification time is
	// renewed, which orders pruning by last use at the cost of one syscall per
	// file and hour. The compiled code is renewed at most that often. Entries
	// are renewed only while the cache may be over half its cap, as far below
	// it the order cannot matter before the next renewal.
	touchAfter = time.Hour
	// renewedName is the file in the compiled code directory whose modification
	// time says when the code was last renewed.
	renewedName = ".renewed"
	// maxFileBytes bounds what is read of one cache file.
	maxFileBytes = 64 << 20
)

// ErrInsecure is returned by Open for a directory that others may write to.
var ErrInsecure = errors.New("cache directory is not private to the current user")

// Digest is the SHA-256 of the content of a file.
type Digest [sha256.Size]byte

// Sum returns the digest of the content data, as Lookup and Get use it.
func Sum(data []byte) Digest { return sha256.Sum256(data) }

// DefaultDir is the cache directory of the current user and operating system.
func DefaultDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(base, "explore", "cache"), nil
	}
	return filepath.Join(base, "explore"), nil
}

// Build identifies this build of explore, whose extraction code decides what a
// parse result holds.
func Build() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	return Identify(info, executableStat)
}

// Identify returns a compact identity of a build: its version, toolchain,
// dependencies and VCS revision. A build without a clean VCS revision, such as
// a release built with -buildvcs=false or a modified checkout, also gets the
// size and modification time of its executable from stat, which is not called
// for a clean one.
func Identify(info *debug.BuildInfo, stat func() (size int64, mod time.Time)) string {
	var revision, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	deps := slices.Clone(info.Deps)
	slices.SortFunc(deps, func(a, b *debug.Module) int { return strings.Compare(a.Path, b.Path) })
	h := sha256.New()
	field := func(v string) {
		h.Write(binary.LittleEndian.AppendUint64(nil, uint64(len(v))))
		h.Write([]byte(v))
	}
	field(info.Main.Version)
	field(info.GoVersion)
	field(revision)
	field(modified)
	for _, d := range deps {
		if d.Replace != nil {
			d = d.Replace
		}
		field(d.Path)
		field(d.Version)
		field(d.Sum)
	}
	if revision == "" || modified == "true" {
		size, mod := stat()
		field(strconv.FormatInt(size, 10))
		field(strconv.FormatInt(mod.UnixNano(), 10))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// executableStat is the size and modification time of the running executable,
// zero when it cannot be read.
func executableStat() (int64, time.Time) {
	exe, err := os.Executable()
	if err != nil {
		return 0, time.Time{}
	}
	info, err := os.Stat(exe)
	if err != nil {
		return 0, time.Time{}
	}
	return info.Size(), info.ModTime()
}

// Config selects a cache directory and the root whose manifest the cache uses.
type Config struct {
	Dir string
	// Root is the absolute path of the root directory of the call.
	Root string
	// Build is part of every key, see Build.
	Build string
	// MaxBytes is the size above which Close prunes. Zero means DefaultMaxBytes.
	MaxBytes int64
}

// Cache holds the parse results of files. A nil *Cache misses on every lookup
// and stores nothing, which is what --no-cache needs. It is safe for concurrent
// use. It assumes one language per ID, as the built-in languages are.
type Cache struct {
	cfg   Config
	start time.Time

	loadOnce sync.Once
	loaded   manifest // read-only once loaded

	touchOnce sync.Once
	touch     bool // whether used entries renew their modification time

	sumOnce        sync.Once
	loadedSums     summaries // read-only once loaded
	loadedSumBytes int64

	mu    sync.Mutex
	fresh manifest // the records of this call
	dirty bool
	// freshSums are the summaries this call kept, of freshSumBytes in all.
	freshSums     summaries
	freshSumBytes int64
	written       int64 // bytes this call wrote, which Close adds to the usage record
	codeDir       string
	codeSig       codeSignature // what codeDir held when the call got it
	used          map[string]struct{}
	langs         map[string][sha256.Size]byte
}

// Open creates the directory when needed and checks that it is private to the
// current user. On a directory that is not, it returns ErrInsecure.
func Open(cfg Config) (*Cache, error) {
	if err := ensurePrivate(cfg.Dir); err != nil {
		return nil, err
	}
	if cfg.MaxBytes == 0 {
		cfg.MaxBytes = DefaultMaxBytes
	}
	return &Cache{
		cfg: cfg, start: time.Now(),
		fresh: manifest{}, freshSums: summaries{}, used: map[string]struct{}{}, langs: map[string][sha256.Size]byte{},
	}, nil
}

// CompiledDir returns the directory for the compiled grammars of this build,
// created and checked like the cache directory. Compiled code is loaded and
// run as it is, so a directory that is not private to the current user is an
// error. A nil *Cache returns an empty path, meaning no directory. The
// directory counts towards the size cap and its files are renewed like the
// others, so code in use is the last to be pruned.
func (c *Cache) CompiledDir() (string, error) {
	if c == nil {
		return "", nil
	}
	sum := sha256.Sum256([]byte(c.cfg.Build))
	code := filepath.Join(c.cfg.Dir, "code")
	dir := filepath.Join(code, hex.EncodeToString(sum[:8]))
	for _, d := range []string{code, dir} {
		if err := ensurePrivate(d); err != nil {
			return dir, err
		}
	}
	c.mu.Lock()
	c.codeDir = dir
	c.codeSig = signCode(dir)
	c.mu.Unlock()
	return dir, nil
}

// Lookup returns the result for f when the manifest knows its stat, without
// reading the file.
func (c *Cache) Lookup(l lang.Language, f walk.File) (symbols.File, bool) {
	if c == nil {
		return symbols.File{}, false
	}
	rec, ok := c.manifest()[f.Path]
	if !ok || rec.stamp != stampOf(f) || rec.digest == (Digest{}) {
		return symbols.File{}, false
	}
	res, ok := c.Get(l, rec.digest)
	if ok {
		c.mu.Lock()
		c.fresh[f.Path] = rec
		c.mu.Unlock()
	}
	return res, ok
}

// Known returns the verdict of an earlier walk about f, and the language of a
// searchable file, when the manifest knows its stat, without reading the file.
func (c *Cache) Known(f walk.File) (v walk.Verdict, lang string, ok bool) {
	if c == nil {
		return walk.Dropped, "", false
	}
	rec, ok := c.manifest()[f.Path]
	if !ok || rec.stamp != stampOf(f) {
		return walk.Dropped, "", false
	}
	return rec.verdict, rec.lang, true
}

// Learn records the files a walk looked at, with the stat they had when it did
// and what it found, so that a later call need not read them again.
func (c *Cache) Learn(judged []walk.Judged) {
	if c == nil {
		return
	}
	known := c.manifest()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, j := range judged {
		f := j.File
		if rec, ok := known[f.Path]; ok && rec.stamp == stampOf(f) {
			continue
		}
		if _, ok := c.fresh[f.Path]; !ok {
			c.fresh[f.Path] = record{stamp: stampOf(f), verdict: j.Verdict, lang: f.Lang}
			c.dirty = true
		}
	}
}

// Get returns the result for content with digest d, parsed as l.
func (c *Cache) Get(l lang.Language, d Digest) (symbols.File, bool) {
	if c == nil {
		return symbols.File{}, false
	}
	p := c.entryPath(l, d)
	data, ok := c.read(p)
	if !ok {
		return symbols.File{}, false
	}
	res, err := decodeEntry(data)
	return res, err == nil
}

// Put stores the result of parsing content with digest d as l.
func (c *Cache) Put(l lang.Language, d Digest, res symbols.File) {
	if c == nil {
		return
	}
	c.store(c.entryPath(l, d), encodeEntry(res))
}

// store writes a cache file and counts it as written and used by this call.
func (c *Cache) store(p string, data []byte) {
	if len(data) > maxFileBytes || writeAtomic(p, data) != nil {
		return
	}
	c.mu.Lock()
	c.written += int64(len(data))
	c.used[p] = struct{}{}
	c.mu.Unlock()
}

// Remember records that f, with the stat it has now, has content with digest d.
// The stat must have been taken before the content was read. A record the
// manifest already holds is not a change.
func (c *Cache) Remember(f walk.File, d Digest) {
	if c == nil {
		return
	}
	rec := record{stamp: stampOf(f), verdict: walk.Listed, lang: f.Lang, digest: d}
	known := c.manifest()
	c.mu.Lock()
	defer c.mu.Unlock()
	current, ok := c.fresh[f.Path]
	if !ok {
		current, ok = known[f.Path]
	}
	if ok && current == rec {
		return
	}
	c.fresh[f.Path] = rec
	c.dirty = true
}

// Close writes the manifest and the summaries when this call changed them. When
// this call wrote to the cache, it prunes the cache if it may be over its size
// cap. A call that wrote nothing leaves the cache as it is.
func (c *Cache) Close() {
	if c == nil {
		return
	}
	c.manifest() // loads it before the lock, which the load takes too
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dirty {
		c.writeManifest()
	}
	if c.freshSums.worthWriting(c.freshSumBytes, c.loadedSumBytes) {
		c.writeSummaries()
	}
	compiled := false
	if c.codeDir != "" {
		compiled = c.compiledCode()
		c.renewCode()
	}
	if c.written > 0 || compiled {
		c.settle(compiled)
	}
}

// compiledCode reports whether the compiled code directory changed since the
// call got it, which wazero does when it stores a module. Their size is not
// known to the call, so it ends in a walk.
func (c *Cache) compiledCode() bool {
	return signCode(c.codeDir) != c.codeSig
}

// codeSignature changes when a file in the compiled code directory is added,
// removed, resized or replaced.
type codeSignature struct {
	files  int
	size   int64
	newest time.Time
}

// signCode reads the files themselves because the modification time of a
// directory is not a reliable sign of a change inside it: on Windows it lags
// behind, even when read through a handle.
func signCode(dir string) codeSignature {
	var sig codeSignature
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			sig.files++
			sig.size += info.Size()
			if info.ModTime().After(sig.newest) {
				sig.newest = info.ModTime()
			}
		}
		return nil
	})
	return sig
}

// renewCode touches the old compiled code files, which only wazero reads, at
// most once per touchAfter.
func (c *Cache) renewCode() {
	now := time.Now()
	stamp := filepath.Join(c.codeDir, renewedName)
	if info, err := os.Stat(stamp); err == nil && now.Sub(info.ModTime()) < touchAfter {
		return
	}
	filepath.WalkDir(c.codeDir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil && now.Sub(info.ModTime()) > touchAfter {
			os.Chtimes(p, now, now)
		}
		return nil
	})
	if f, err := os.OpenFile(stamp, os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		f.Close()
	}
}

// settle keeps the cache within its cap after a call that wrote to it. It adds
// what the call wrote to the usage record, and walks the cache to prune it only
// when the record says it may be over the cap, or says nothing. force walks in
// any case.
func (c *Cache) settle(force bool) {
	now := time.Now()
	if size, ok := c.estimate(now); ok && !force && size+c.written <= c.cfg.MaxBytes {
		c.recordWrite(c.written)
		return
	}
	c.recordSize(c.prune(), now)
}

func (c *Cache) manifest() manifest {
	c.loadOnce.Do(func() {
		p := c.manifestPath()
		if data, ok := c.read(p); ok {
			c.loaded, _ = decodeManifest(data)
		}
	})
	return c.loaded
}

func (c *Cache) writeManifest() {
	merged := make(manifest, len(c.loaded)+len(c.fresh))
	maps.Copy(merged, c.loaded)
	maps.Copy(merged, c.fresh)
	if len(merged) > maxManifestEntries {
		merged = c.fresh
	}
	cutoff := c.start.Add(-racyWindow).UnixNano()
	for p, rec := range merged {
		if rec.mtime > cutoff {
			delete(merged, p)
		}
	}
	data := merged.encode()
	if writeAtomic(c.manifestPath(), data) == nil {
		c.written += int64(len(data))
	}
}

// read returns the content of a cache file, and renews its use time when it is
// old. A file that cannot be read in full within the bound is a miss.
func (c *Cache) read(p string) ([]byte, bool) {
	f, err := os.Open(p)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > maxFileBytes {
		return nil, false
	}
	data := make([]byte, info.Size())
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, false
	}
	if c.touching() && time.Since(info.ModTime()) > touchAfter {
		now := time.Now()
		os.Chtimes(p, now, now)
	}
	c.mu.Lock()
	c.used[p] = struct{}{}
	c.mu.Unlock()
	return data, true
}

// touching reports whether used entries renew their modification time: when
// the usage record says the cache may be over half its cap, or says nothing.
func (c *Cache) touching() bool {
	c.touchOnce.Do(func() {
		size, ok := c.estimate(c.start)
		c.touch = !ok || size > c.cfg.MaxBytes/2
	})
	return c.touch
}

func (c *Cache) manifestPath() string {
	sum := sha256.Sum256([]byte(c.cfg.Build + "\x00" + c.cfg.Root))
	return filepath.Join(c.cfg.Dir, "roots", hex.EncodeToString(sum[:]))
}

// entryPath is keyed by the content, the language, its grammar and tags query
// and this build, so a change to any of them reads as a miss.
func (c *Cache) entryPath(l lang.Language, d Digest) string {
	h := sha256.New()
	version := c.langVersion(l)
	h.Write(version[:])
	h.Write(d[:])
	name := hex.EncodeToString(h.Sum(nil))
	return filepath.Join(c.cfg.Dir, "parse", name[:2], name[2:])
}

func (c *Cache) langVersion(l lang.Language) [sha256.Size]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.langs[l.ID]; ok {
		return v
	}
	h := sha256.New()
	h.Write(binary.LittleEndian.AppendUint64(nil, uint64(len(c.cfg.Build))))
	h.Write([]byte(c.cfg.Build))
	fp := l.Fingerprint()
	h.Write(fp[:])
	v := [sha256.Size]byte(h.Sum(nil))
	c.langs[l.ID] = v
	return v
}

// ensurePrivate creates dir when needed and checks that it is a directory,
// not a link, that only the current user can write to.
func ensurePrivate(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := checkPrivate(dir); err != nil {
		return err
	}
	return restrict(dir)
}

// checkPrivate is ensurePrivate for a directory that is not created.
func checkPrivate(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || insecure(info) {
		return fmt.Errorf("%w: %s", ErrInsecure, dir)
	}
	return nil
}

// writeAtomic makes data appear at p whole or not at all: it is written to a
// temporary file in the same directory and renamed into place.
func writeAtomic(p string, data []byte) error {
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), p)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// prune removes the least recently used files until the cache fits its cap. It
// leaves the files this call used and the files used since it started. It
// returns the size the cache has left.
func (c *Cache) prune() int64 {
	type file struct {
		path  string
		size  int64
		mtime time.Time
	}
	var files []file
	var total int64
	filepath.WalkDir(c.cfg.Dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			files = append(files, file{p, info.Size(), info.ModTime()})
			total += info.Size()
		}
		return nil
	})
	if total <= c.cfg.MaxBytes {
		return total
	}
	slices.SortFunc(files, func(a, b file) int { return a.mtime.Compare(b.mtime) })
	for _, f := range files {
		if total <= c.cfg.MaxBytes {
			break
		}
		if _, used := c.used[f.path]; used || f.mtime.After(c.start) {
			continue
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
	return total
}
