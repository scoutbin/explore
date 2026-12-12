package root

import (
	"os"
	"path/filepath"
	"strings"
)

// Canonical returns p spelled the way it is on disk, component by component,
// so that a case-insensitive file system cannot give one path two spellings.
// p keeps its form: absolute stays absolute and relative stays relative to the
// root. A component that does not exist, or that cannot be told apart from its
// siblings, is left as typed together with the rest of the path.
func (r Root) Canonical(p string) string {
	if p == "" {
		return p
	}
	if filepath.IsAbs(p) {
		return canonical(filepath.Clean(p), r.Dir)
	}
	rel := filepath.Clean(p)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return rel
	}
	return strings.TrimPrefix(canonical(filepath.Join(r.Dir, rel), r.Dir), r.Dir+string(filepath.Separator))
}

// canonical fixes the case of the components of abs below known, a prefix that
// already has its on-disk spelling. An empty known starts at the volume root.
func canonical(abs, known string) string {
	if known == "" || abs != known && !strings.HasPrefix(abs, known+string(filepath.Separator)) {
		known = filepath.VolumeName(abs) + string(filepath.Separator)
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(abs, known), string(filepath.Separator))
	cur := known
	parts := strings.Split(rest, string(filepath.Separator))
	for i, name := range parts {
		if name == "" {
			break
		}
		fixed, ok := onDisk(cur, name)
		if !ok {
			return filepath.Join(append([]string{cur}, parts[i:]...)...)
		}
		cur = filepath.Join(cur, fixed)
	}
	return cur
}

// onDisk returns the name in dir that is name, or the one entry that is the
// same file as name under another case. A name that is not there is not found.
func onDisk(dir, name string) (string, bool) {
	typed, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		return "", false
	}
	f, err := os.Open(dir)
	if err != nil {
		return "", false
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return "", false
	}
	match := ""
	for _, n := range names {
		if n == name {
			return n, true
		}
		if strings.EqualFold(n, name) {
			if match != "" {
				return "", false
			}
			match = n
		}
	}
	if match == "" {
		return "", false
	}
	other, err := os.Lstat(filepath.Join(dir, match))
	if err != nil || !os.SameFile(typed, other) {
		return "", false
	}
	return match, true
}
