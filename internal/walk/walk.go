// Package walk lists the files explore may search: hidden files are never
// opened, explicit-only paths are left out unless named, and files that cannot
// be searched are counted by reason.
package walk

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/scoutbin/explore/internal/hidden"
	"github.com/scoutbin/explore/internal/ignore"
	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/root"
	"github.com/scoutbin/explore/internal/text"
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

// Result is the sorted file list with its coverage.
type Result struct {
	Files    []File
	Coverage Coverage
}

// Walk lists the files under the scope in byte order of their path. Failing to
// read a directory, a file or an ignore file is an error, so a walk never
// reports coverage it did not have. A file that vanished or a symlink that is
// dangling, loops or leaves the root is left out.
func Walk(r root.Root, fsys FS, o Options) (Result, error) {
	w := &walker{
		root: r, fsys: fsys,
		include: parse(o.Include), exclude: parse(o.Exclude),
		max:  cmpOr(o.MaxFiles, MaxFiles),
		memo: map[string]hideState{}, seen: map[string]bool{},
	}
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
	slices.SortFunc(w.files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	w.cov.Scanned = len(w.files)
	return Result{Files: w.files, Coverage: w.cov}, nil
}

type hideState struct {
	set    hidden.Set
	hidden bool
}

type walker struct {
	root             root.Root
	fsys             FS
	include, exclude *ignore.Rules
	max              int
	memo             map[string]hideState
	seen             map[string]bool
	count            int
	files            []File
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
	if slices.Contains(strings.Split(rel, "/"), ".git") {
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
		parent, err := w.ancestors(rel)
		if err != nil {
			return err
		}
		return w.dir(rel, parent, true)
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
	stack = slices.Clip(stack)
	for _, name := range []string{".gitignore", ".ignore"} {
		rules, err := ignore.Load(filepath.Join(w.root.Dir, filepath.FromSlash(dir), name), dir)
		if err != nil {
			return nil, err
		}
		stack = append(stack, rules)
	}
	return stack, nil
}

// dir walks dir, whose parent's rules are given. The directory a scope names is
// exempt from the explicit-only classes, everything below it is not.
func (w *walker) dir(rel string, parent ignore.Stack, named bool) error {
	entries, err := w.fsys.ReadDir(fsPath(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !named && slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == ".git" }) {
		w.countOnce(rel, &w.cov.NotSearched.NestedRepo)
		return nil
	}
	stack, err := w.extend(parent, rel)
	if err != nil {
		return err
	}
	// Directories sort as their name plus "/", so the order is that of full paths.
	key := func(e fs.DirEntry) string {
		if e.IsDir() {
			return e.Name() + "/"
		}
		return e.Name()
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(key(a), key(b)) })
	for _, e := range entries {
		if w.cov.Truncated {
			return nil
		}
		if err := w.entry(path.Join(rel, e.Name()), e, stack); err != nil {
			return err
		}
	}
	return nil
}

func (w *walker) entry(rel string, e fs.DirEntry, stack ignore.Stack) error {
	if e.Name() == ".git" {
		return nil
	}
	// Names only: a hidden entry is not stat'ed, opened or resolved.
	if h, err := w.isHidden(rel, e.IsDir()); err != nil || h {
		return err
	}
	switch {
	case e.IsDir():
		if w.exclude != nil && w.exclude.Ignored(rel, true) {
			return nil
		}
		switch {
		case slices.Contains(dependencyDirs, e.Name()):
			w.countOnce(rel, &w.cov.NotSearched.Dependency)
			return nil
		case stack.Match(rel, true):
			w.countOnce(rel, &w.cov.NotSearched.Ignored)
			return nil
		}
		return w.dir(rel, stack, false)
	case e.Type().IsRegular() || e.Type()&fs.ModeSymlink != 0:
		if !w.selected(rel) {
			return nil
		}
		if stack.Match(rel, false) {
			w.countOnce(rel, &w.cov.NotSearched.Ignored)
			return nil
		}
		return w.link(rel, e)
	}
	return nil
}

func (w *walker) link(rel string, e fs.DirEntry) error {
	if e.Type()&fs.ModeSymlink == 0 {
		return w.file(rel, rel, nil, false)
	}
	target, err := w.fsys.Resolve(fsPath(rel))
	if err != nil {
		return nil
	}
	// Whatever the link points at is held to the hide list as well.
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

// file adds the file at rel, whose content is at target, or counts why it
// cannot be searched. A file named by the scope still goes through the filters.
// info is nil for a file that has not been stat'ed: it is taken from the open
// file, which saves a lookup, unless the name says the file is never read.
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
	if info == nil && text.BinaryName(rel) {
		var err error
		if info, err = w.fsys.Stat(fsPath(target)); err != nil {
			return ignoreGone(err)
		}
	}
	if info != nil {
		switch {
		case info.Size() > text.MaxSize:
			w.cov.Skipped.Size++
			return nil
		case text.BinaryName(rel):
			return nil
		}
	}
	info, data, err := w.read(target, info)
	if err != nil {
		return ignoreGone(err)
	}
	switch {
	case info == nil:
		return nil
	case len(data) > text.MaxSize:
		w.cov.Skipped.Size++
		return nil
	}
	switch text.Inspect(data) {
	case text.Binary:
		return nil
	case text.Encoding:
		w.cov.Skipped.Encoding++
		return nil
	case text.LongLines:
		w.cov.Skipped.LongLines++
		return nil
	}
	f := File{Path: rel, Size: info.Size(), ModTime: info.ModTime().UnixNano()}
	f.Inode, f.Ctime = fileID(info)
	if l, ok := lang.Detect(path.Base(rel), data[:min(len(data), 256)]); ok {
		f.Lang = l.ID
	}
	w.files = append(w.files, f)
	return nil
}

// read returns the stat and the start of the file at target, at most MaxSize
// plus one byte. A nil stat means the file is not a regular file or is too big
// to read, which Skipped counts. A known info is returned as given.
func (w *walker) read(target string, info fs.FileInfo) (fs.FileInfo, []byte, error) {
	f, err := w.fsys.Open(fsPath(target))
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	if info == nil {
		if info, err = f.Stat(); err != nil {
			return nil, nil, err
		}
		switch {
		case !info.Mode().IsRegular():
			return nil, nil, nil
		case info.Size() > text.MaxSize:
			w.cov.Skipped.Size++
			return nil, nil, nil
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, text.MaxSize+1))
	return info, data, err
}

func ignoreGone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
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
