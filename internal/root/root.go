// Package root finds the root of a repository and keeps every path inside it.
package root

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

var (
	// ErrNeedRoot means the current directory is the file system root or the home
	// directory and has no git root, so the caller must name the root explicitly.
	ErrNeedRoot = errors.New("refusing to use the file system root or the home directory as root, pass --root")
	// ErrOutside means a path resolves outside the root.
	ErrOutside = errors.New("path is outside the root")
)

const maxGitFile = 4 << 10

// Root is a repository root.
type Root struct {
	// Dir is absolute and has its symlinks evaluated.
	Dir string
	// Exclude is the path of the repository's info/exclude, empty without git.
	// It may lie outside Dir.
	Exclude string
}

// Detect walks up from start to the first directory that contains .git, as a
// directory or a file. Without one, start is the root unless it is the file
// system root or home.
func Detect(start, home string) (Root, error) {
	dir, err := realDir(start)
	if err != nil {
		return Root{}, err
	}
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return open(d)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return Root{}, err
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	if filepath.Dir(dir) == dir || isHome(dir, home) {
		return Root{}, ErrNeedRoot
	}
	return open(dir)
}

// Open returns the root at dir, which is used as given, without walking up.
func Open(dir string) (Root, error) {
	d, err := realDir(dir)
	if err != nil {
		return Root{}, err
	}
	return open(d)
}

// Resolve returns the root-relative, slash-separated path of p with its symlinks
// evaluated. p is relative to the root or absolute. The root itself is "".
// A path that does not exist yet is resolved through its nearest existing parent.
func (r Root) Resolve(p string) (string, error) {
	if !filepath.IsAbs(p) {
		p = filepath.Join(r.Dir, p)
	}
	real, err := evalExisting(r.Canonical(p))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(r.Dir, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %s", ErrOutside, p)
	}
	if rel == "." {
		return "", nil
	}
	return filepath.ToSlash(rel), nil
}

func realDir(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	real = canonical(real, "")
	fi, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a directory", p)
	}
	return real, nil
}

func isHome(dir, home string) bool {
	if home == "" {
		return false
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	return dir == filepath.Clean(home)
}

func open(dir string) (Root, error) {
	exclude, err := excludePath(dir)
	if err != nil {
		return Root{}, err
	}
	return Root{Dir: dir, Exclude: exclude}, nil
}

// excludePath locates info/exclude of the repository at dir. A .git file is
// followed through its gitdir line and, for worktrees, the commondir file. Nothing
// else of the git directory is read.
func excludePath(dir string) (string, error) {
	dotgit := filepath.Join(dir, ".git")
	fi, err := os.Lstat(dotgit)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if fi.IsDir() {
		return filepath.Join(dotgit, "info", "exclude"), nil
	}
	line, err := readLine(dotgit)
	if err != nil {
		return "", err
	}
	target, ok := strings.CutPrefix(line, "gitdir:")
	if !ok || strings.TrimSpace(target) == "" {
		return "", fmt.Errorf("%s: no gitdir line", dotgit)
	}
	gitdir := joinFrom(dir, strings.TrimSpace(target))
	common := gitdir
	if c, err := readLine(filepath.Join(gitdir, "commondir")); err == nil {
		common = joinFrom(gitdir, c)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return filepath.Join(common, "info", "exclude"), nil
}

func joinFrom(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(base, p)
}

// readLine returns the first line of a small file.
func readLine(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxGitFile))
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(string(b), "\n")
	return strings.TrimSpace(line), nil
}

// evalExisting evaluates the symlinks of p. When p does not exist, the nearest
// existing parent is evaluated and the missing rest is appended. A dangling
// symlink is an error, because its target cannot be checked, and so is a rest
// below a parent that is not a directory, which is a path that does not exist.
func evalExisting(p string) (string, error) {
	var rest []string
	for cur := p; ; cur = filepath.Dir(cur) {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			if len(rest) > 0 {
				fi, err := os.Stat(real)
				if err != nil {
					return "", err
				}
				if !fi.IsDir() {
					return "", fmt.Errorf("%s: not a directory: %w", real, fs.ErrNotExist)
				}
			}
			return filepath.Join(append([]string{real}, rest...)...), nil
		}
		if errors.Is(err, syscall.ENOTDIR) {
			return "", fmt.Errorf("%s: %w", cur, fs.ErrNotExist)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if _, lerr := os.Lstat(cur); lerr == nil {
			return "", err
		}
		if filepath.Dir(cur) == cur {
			return "", err
		}
		rest = append([]string{filepath.Base(cur)}, rest...)
	}
}
