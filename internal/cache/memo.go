package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"time"

	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/walk"
)

const memoMagic = "exo1"

// MemoKey identifies a rendered output: it is the digest of the build, the
// root, input, which holds everything about the call that the output depends
// on, the versions of the languages of files, and the path, language and stat
// of every file. A change to any of them reads as a miss. ok is false when the
// output must not be stored: for a nil Cache, and for a file changed so
// recently that a later edit could keep its stat.
func (c *Cache) MemoKey(input []byte, files []walk.File) (key Digest, ok bool) {
	if c == nil {
		return Digest{}, false
	}
	cutoff := time.Now().Add(-racyWindow).UnixNano()
	h := sha256.New()
	var w writer
	w.str(c.cfg.Build)
	w.str(c.cfg.Root)
	w.str(string(input))
	var ids []string
	for _, f := range files {
		if f.ModTime > cutoff {
			return Digest{}, false
		}
		if f.Lang != "" && !slices.Contains(ids, f.Lang) {
			ids = append(ids, f.Lang)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		if l, found := lang.ByID(id); found {
			v := c.langVersion(l)
			w.b = append(w.b, v[:]...)
		}
	}
	h.Write(w.b)
	for _, f := range files {
		w.b = w.b[:0]
		w.str(f.Path)
		w.str(f.Lang)
		s := stampOf(f)
		w.varint(s.size)
		w.varint(s.mtime)
		w.uvarint(s.inode)
		w.varint(s.ctime)
		h.Write(w.b)
	}
	return Digest(h.Sum(nil)), true
}

// GetMemo returns the output stored under key.
func (c *Cache) GetMemo(key Digest) ([]byte, bool) {
	if c == nil {
		return nil, false
	}
	data, ok := c.read(c.memoPath(key))
	if !ok {
		return nil, false
	}
	out, err := unseal(memoMagic, data)
	return out, err == nil
}

// PutMemo stores out under key.
func (c *Cache) PutMemo(key Digest, out []byte) {
	if c == nil {
		return
	}
	c.store(c.memoPath(key), seal(memoMagic, out))
}

func (c *Cache) memoPath(key Digest) string {
	name := hex.EncodeToString(key[:])
	return filepath.Join(c.cfg.Dir, "memo", name[:2], name[2:])
}
