// Package hidden decides which paths explore never opens, lists or counts: the
// built-in credential files and what .exploreignore files add.
package hidden

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/scoutbin/explore/internal/ignore"
)

// IgnoreFile is the name of the file that holds a repository hide list.
const IgnoreFile = ".exploreignore"

var (
	exactNames = []string{
		".env",
		"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519",
		".npmrc", ".yarnrc.yml", ".pypirc", ".netrc", ".git-credentials", ".htpasswd",
		"credentials", "credentials.json",
		// A repository's hide list is never shown, so the files that hold it are hidden too.
		IgnoreFile,
	}
	suffixes = []string{
		".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".kdbx",
		".tfstate", ".tfstate.backup", ".tfvars",
	}
	envExamples = []string{".env.example", ".env.sample", ".env.template"}
	directories = []string{".ssh", ".gnupg", ".aws", ".kube", ".docker"}
)

// Set is the built-in list plus the .exploreignore files loaded so far. The zero
// value holds the built-in list alone. A Set is immutable, so one can be shared
// by every directory below the one it was extended in.
type Set struct {
	files []*ignore.Rules
}

// Extend returns the set with the .exploreignore of dir added. root is the
// absolute root and dir is slash-separated, relative to it ("" for the root).
// A .exploreignore that cannot be read is an error, so a walk never carries on
// without a hide list it was meant to apply.
func (s Set) Extend(root, dir string) (Set, error) {
	rules, err := ignore.Load(filepath.Join(root, filepath.FromSlash(dir), IgnoreFile), dir)
	if err != nil {
		return Set{}, err
	}
	return Set{files: append(slices.Clip(s.files), rules)}, nil
}

// Hidden reports whether rel, a slash-separated path relative to the root, is
// hidden. A path below a hidden directory is hidden. It looks at names only and
// never touches the file system.
func (s Set) Hidden(rel string, isDir bool) bool {
	segs := strings.FieldsFunc(rel, func(r rune) bool { return r == '/' })
	for i, seg := range segs {
		last := i == len(segs)-1
		if slices.Contains(directories, strings.ToLower(seg)) {
			return true
		}
		if last && !isDir && credentialFile(seg) {
			return true
		}
	}
	// Each file decides alone, so a ! line only undoes earlier lines of its own file.
	return slices.ContainsFunc(s.files, func(r *ignore.Rules) bool { return r.Ignored(rel, isDir) })
}

// InGit reports whether rel, a slash-separated path relative to the root, is
// the .git directory or lies inside it.
func InGit(rel string) bool {
	return slices.Contains(strings.Split(rel, "/"), ".git")
}

// Check reports whether rel is hidden, loading the .exploreignore of the root
// and of every directory above rel. It is for a caller that has no walk to
// carry a Set, and it checks the name only: a caller that does not know
// whether rel is a file or a directory checks both.
func Check(root, rel string, isDir bool) (bool, error) {
	set, err := Set{}.Extend(root, "")
	if err != nil {
		return false, err
	}
	segs := strings.FieldsFunc(rel, func(r rune) bool { return r == '/' })
	for i := range max(len(segs)-1, 0) {
		dir := strings.Join(segs[:i+1], "/")
		if set.Hidden(dir, true) {
			return true, nil
		}
		if set, err = set.Extend(root, dir); err != nil {
			return false, err
		}
	}
	return set.Hidden(rel, isDir), nil
}

func credentialFile(name string) bool {
	name = strings.ToLower(name)
	if slices.Contains(exactNames, name) {
		return true
	}
	if slices.ContainsFunc(suffixes, func(s string) bool { return strings.HasSuffix(name, s) }) {
		return true
	}
	if strings.HasPrefix(name, ".env.") {
		return !slices.Contains(envExamples, name)
	}
	if rest, ok := strings.CutPrefix(name, "service-account"); ok {
		return strings.HasSuffix(rest, ".json")
	}
	return false
}
