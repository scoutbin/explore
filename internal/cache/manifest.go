package cache

import (
	"math"

	"github.com/scoutbin/explore/internal/walk"
)

const (
	manifestMagic = "exm3"
	maxPath       = 4096
	// maxManifestEntries is the most files a manifest holds, the most a walk returns.
	maxManifestEntries = walk.MaxFiles
	// maxLang bounds a language ID.
	maxLang = 64
	// minManifestEntry is the smallest encoded entry: a path, four numbers, a
	// language, a verdict and a digest.
	minManifestEntry = 7 + len(Digest{})
)

// stamp is what a file's stat says, which says whether its content changed.
type stamp struct {
	size, mtime int64
	inode       uint64
	ctime       int64
}

func stampOf(f walk.File) stamp {
	return stamp{f.Size, f.ModTime, f.Inode, f.Ctime}
}

// record is what an earlier call learned about the file a stamp describes: the
// verdict of the walk, the language it found in a searchable file and, once the
// file was parsed, the digest of its content, which is zero before.
type record struct {
	stamp
	verdict walk.Verdict
	lang    string
	digest  Digest
}

// manifest maps the paths of one root to what was learned about their content
// when their stat was last seen.
type manifest map[string]record

func (m manifest) encode() []byte {
	var w writer
	w.uvarint(uint64(len(m)))
	for p, rec := range m {
		w.str(p)
		w.varint(rec.size)
		w.varint(rec.mtime)
		w.uvarint(rec.inode)
		w.varint(rec.ctime)
		w.str(rec.lang)
		w.b = append(w.b, byte(rec.verdict))
		w.b = append(w.b, rec.digest[:]...)
	}
	return seal(manifestMagic, w.b)
}

func decodeManifest(data []byte) (manifest, error) {
	payload, err := unseal(manifestMagic, data)
	if err != nil {
		return nil, err
	}
	r := reader{b: payload}
	n := r.count(minManifestEntry)
	if n > maxManifestEntries {
		return nil, errCorrupt
	}
	m := make(manifest, n)
	for range n {
		p := r.str(maxPath)
		rec := record{stamp: stamp{size: r.varint(), mtime: r.varint(), inode: r.uvarint(math.MaxUint64), ctime: r.varint()}, lang: r.str(maxLang)}
		rec.verdict = r.verdict()
		copy(rec.digest[:], r.bytes(len(rec.digest)))
		m[p] = rec
	}
	if err := r.done(); err != nil {
		return nil, err
	}
	return m, nil
}

// verdict reads the verdict of a file, which is never Dropped: a dropped file is
// not recorded.
func (r *reader) verdict() walk.Verdict {
	b := r.bytes(1)
	if len(b) == 0 || b[0] < byte(walk.Listed) || b[0] > byte(walk.LongLines) {
		r.fail()
		return walk.Dropped
	}
	return walk.Verdict(b[0])
}
