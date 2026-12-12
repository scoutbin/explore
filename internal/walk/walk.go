// Package walk lists the files explore may search: hidden files are never
// opened, explicit-only paths are left out unless named, and files that cannot
// be searched are counted by reason.
package walk

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/scoutbin/explore/internal/hidden"
	"github.com/scoutbin/explore/internal/ignore"
	"github.com/scoutbin/explore/internal/root"
)

// MaxFiles is the number of files after which a walk stops.
const MaxFiles = 200_000

var dependencyDirs = []string{
	"node_modules", "vendor", "dist", "build", "out", "target", "coverage",
	".next", ".nuxt", ".venv", "venv", "__pycache__", ".gradle", ".terraform", ".tox",
}

// Options select what a walk covers.
type Options struct {
	// Scope lists root-relative, slash-separated paths with symlinks already
	// evaluated. A path in scope is walked even when it is explicit-only. Empty
	// means the whole root.
	Scope []string
	// Include and Exclude are .gitignore-style patterns on root-relative paths.
	// A file must match an include pattern, when there are any, and no exclude
	// pattern. They never admit explicit-only paths.
	Include, Exclude []string
	// MaxFiles overrides the file cap. Zero means the package constant.
	MaxFiles int
	// Known tells the verdict an earlier walk reached about a file whose stat is
	// in the fields of f, and the language for a listed file. A known file is
	// judged without being read. It runs on several goroutines at once.
	Known func(f File) (v Verdict, lang string, ok bool)
	// Read sees the text of each file the walk read and listed, which it must
	// not keep. It runs on several goroutines at once.
	Read func(f File, data []byte)
}

// File is a searchable file.
type File struct {
	// Path is root-relative and slash-separated. For a symlink it is the link.
	Path string
	// Lang is the ID of a built-in language, empty for text-tier files.
	Lang    string
	Size    int64
	ModTime int64 // Unix nanoseconds
	// Inode and Ctime (Unix nanoseconds) are zero where the OS has none.
	Inode uint64
	Ctime int64
}

// Skipped counts files of the file set that cannot be searched, by reason.
type Skipped struct {
	Size      int
	LongLines int
	Encoding  int
	// Gone counts files that vanished or became binary after the walk. They are
	// in no coverage count.
	Gone int
}

// NotSearched counts explicit-only paths that were left out. A directory counts
// once, not per file in it. A path of several classes counts as dependency, then
// ignored, then nested-repo.
type NotSearched struct {
	Ignored    int
	Dependency int
	NestedRepo int
}

// Coverage is what a walk saw. Hidden files and binary files are in no count.
type Coverage struct {
	// Scanned is the number of returned files. Later stages that fail on a file
	// move it from here to their own skipped count.
	Scanned     int
	Skipped     Skipped
	NotSearched NotSearched
	// Truncated is set when the walk stopped at the file cap.
	Truncated bool
}

// Result is the sorted file list with its coverage. Judged is every file the
// walk looked at, searchable or not, in walk order.
type Result struct {
	Files    []File
	Judged   []Judged
	Coverage Coverage
}

// Walk lists the files under the scope in byte order of their path. Failing to
// read a directory, a file or an ignore file is an error, so a walk never
// reports coverage it did not have. A file that vanished or a symlink that is
// dangling, loops or leaves the root is left out.
func Walk(r root.Root, fsys FS, o Options) (Result, error) {
	w := &walker{
		root: r, fsys: fsys, known: o.Known, read: o.Read,
		include: parse(o.Include), exclude: parse(o.Exclude),
		max:  cmpOr(o.MaxFiles, MaxFiles),
		memo: map[string]hideState{}, seen: map[string]bool{},
	}
	w.ahead = newPrefetch(w)
	defer w.ahead.close()
	scope := slices.Clone(o.Scope)
	if len(scope) == 0 {
		scope = []string{""}
	}
	for _, s := range scope {
		s = path.Clean(s)
		if s == "." {
			s = ""
		}
		if s != "" && !fs.ValidPath(s) {
			return Result{}, fmt.Errorf("scope path %q is not inside the root", s)
		}
		if err := w.scope(s); err != nil {
			return Result{}, err
		}
		if w.cov.Truncated {
			break
		}
	}
	files, judged, err := w.inspect()
	if err != nil {
		return Result{}, err
	}
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	w.cov.Scanned = len(files)
	return Result{Files: files, Judged: judged, Coverage: w.cov}, nil
}

type hideState struct {
	set    hidden.Set
	hidden bool
}

type walker struct {
	root             root.Root
	fsys             FS
	include, exclude *ignore.Rules
	known            func(File) (Verdict, string, bool)
	read             func(File, []byte)
	max              int
	memo             map[string]hideState
	seen             map[string]bool
	count            int
	queue            []candidate
	ahead            *prefetch
	cov              Coverage
}

func cmpOr(v, def int) int {
	if v != 0 {
		return v
	}
	return def
}

func parse(globs []string) *ignore.Rules {
	if len(globs) == 0 {
		return nil
	}
	return ignore.Parse("", []byte(strings.Join(globs, "\n")))
}

// hideSet returns the hide list in force inside dir and whether dir is itself
// hidden. A hidden directory is never extended into.
func (w *walker) hideSet(dir string) (hideState, error) {
	if st, ok := w.memo[dir]; ok {
		return st, nil
	}
	var parent hidden.Set
	if dir != "" {
		ps, err := w.hideSet(parentOf(dir))
		if err != nil {
			return hideState{}, err
		}
		parent = ps.set
		if ps.hidden || parent.Hidden(dir, true) {
			w.memo[dir] = hideState{hidden: true}
			return w.memo[dir], nil
		}
	}
	set, err := parent.Extend(w.root.Dir, dir)
	if err != nil {
		return hideState{}, err
	}
	w.memo[dir] = hideState{set: set}
	return w.memo[dir], nil
}

func (w *walker) isHidden(rel string, isDir bool) (bool, error) {
	st, err := w.hideSet(parentOf(rel))
	if err != nil {
		return false, err
	}
	return st.hidden || st.set.Hidden(rel, isDir), nil
}

func (w *walker) scope(rel string) error {
	if hidden.InGit(rel) {
		return nil
	}
	// The type is unknown before a stat, and a stat of a hidden path is not
	// allowed, so a path that is hidden as either a file or a directory is hidden.
	for _, isDir := range []bool{false, true} {
		if h, err := w.isHidden(rel, isDir); err != nil || h {
			return err
		}
	}
	info, err := w.fsys.Stat(fsPath(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		stack, err := w.ancestors(rel)
		if err != nil {
			return err
		}
		above, err := w.hideSet(parentOf(rel))
		if err != nil {
			return err
		}
		return w.walkDir(dirIn{rel: rel, stack: stack, hide: above.set, named: true})
	}
	return w.file(rel, rel, info, true)
}

// ancestors returns the ignore rules in force above dir: info/exclude and the
// ignore files of every directory from the root down to dir's parent.
func (w *walker) ancestors(dir string) (ignore.Stack, error) {
	var stack ignore.Stack
	if w.root.Exclude != "" {
		rules, err := ignore.Load(w.root.Exclude, "")
		if err != nil {
			return nil, err
		}
		stack = append(stack, rules)
	}
	if dir == "" {
		return stack, nil
	}
	parts := strings.Split(dir, "/")
	for i := range parts {
		var err error
		if stack, err = w.extend(stack, strings.Join(parts[:i], "/")); err != nil {
			return nil, err
		}
	}
	return stack, nil
}

func (w *walker) extend(stack ignore.Stack, dir string) (ignore.Stack, error) {
	return extend(w.root, stack, dir, anyRuleFile)
}

func (w *walker) link(rel string) error {
	target, err := w.fsys.Resolve(fsPath(rel))
	if err != nil {
		return nil
	}
	// Whatever the link points at is held to the hide list as well.
	if hidden.InGit(target) {
		return nil
	}
	if h, err := w.isHidden(target, false); err != nil || h {
		return err
	}
	info, err := w.fsys.Stat(fsPath(target))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return err
	}
	return w.file(rel, target, info, false)
}

func (w *walker) selected(rel string) bool {
	if w.include != nil && !w.include.Ignored(rel, false) {
		return false
	}
	return w.exclude == nil || !w.exclude.Ignored(rel, false)
}

// file queues the file at rel, whose content is at target and whose stat is
// info, for inspection. A file named by the scope still goes through the
// filters.
func (w *walker) file(rel, target string, info fs.FileInfo, named bool) error {
	if named && !w.selected(rel) {
		return nil
	}
	if w.seen[rel] {
		return nil
	}
	if w.count >= w.max {
		w.cov.Truncated = true
		return nil
	}
	w.seen[rel] = true
	w.count++
	w.queue = append(w.queue, candidate{rel: rel, target: target, info: info})
	return nil
}

// countOnce counts a path left out, once even when several scope paths reach it.
func (w *walker) countOnce(rel string, n *int) {
	if w.seen[rel] {
		return
	}
	w.seen[rel] = true
	*n++
}

func fsPath(rel string) string {
	if rel == "" {
		return "."
	}
	return rel
}

// parentOf is the directory of rel, "" for the root.
func parentOf(rel string) string {
	if d := path.Dir(rel); d != "." {
		return d
	}
	return ""
}
