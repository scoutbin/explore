package walk

import (
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/scoutbin/explore/internal/hidden"
	"github.com/scoutbin/explore/internal/ignore"
	"github.com/scoutbin/explore/internal/root"
)

// ruleFiles tells which of the files that hold rules a directory lists.
type ruleFiles uint8

const (
	gitignoreFile ruleFiles = 1 << iota
	ignoreFile
	hideFile
	// anyRuleFile is for a directory whose listing is not known, which is
	// probed for every rule file.
	anyRuleFile = gitignoreFile | ignoreFile | hideFile
)

// ruleFilesOf finds the rule files among entries, by name without regard to
// case, because on a file system that ignores case a differently spelled name
// is the file.
func ruleFilesOf(entries []fs.DirEntry) ruleFiles {
	var found ruleFiles
	for _, e := range entries {
		switch name := e.Name(); {
		case strings.EqualFold(name, ".gitignore"):
			found |= gitignoreFile
		case strings.EqualFold(name, ".ignore"):
			found |= ignoreFile
		case strings.EqualFold(name, hidden.IgnoreFile):
			found |= hideFile
		}
	}
	return found
}

// extend adds the ignore files of dir that have is set for to stack.
func extend(r root.Root, stack ignore.Stack, dir string, have ruleFiles) (ignore.Stack, error) {
	stack = slices.Clip(stack)
	for _, f := range []struct {
		file ruleFiles
		name string
	}{{gitignoreFile, ".gitignore"}, {ignoreFile, ".ignore"}} {
		if have&f.file == 0 {
			continue
		}
		rules, err := ignore.Load(filepath.Join(r.Dir, filepath.FromSlash(dir), f.name), dir)
		if err != nil {
			return nil, err
		}
		stack = append(stack, rules)
	}
	return stack, nil
}

// dirIn is what a directory is judged by: the rules above it, and whether a
// scope names it, which exempts it from the explicit-only classes.
type dirIn struct {
	rel   string
	stack ignore.Stack // the ignore rules of the directories above rel
	hide  hidden.Set   // the hide list of the directories above rel
	named bool
}

type itemKind uint8

const (
	// itemDir is a directory to walk.
	itemDir itemKind = iota
	// itemFile is a regular file for inspection, with its stat.
	itemFile
	// itemLink is a symbolic link to resolve.
	itemLink
	// itemLeft is an explicit-only path that was left out, to be counted.
	itemLeft
)

type leftOut uint8

const (
	leftIgnored leftOut = iota
	leftDependency
)

// item is one thing a directory holds that the walk goes on with.
type item struct {
	kind  itemKind
	rel   string
	info  fs.FileInfo // itemFile
	entry fs.DirEntry // itemLink
	child dirIn       // itemDir
	left  leftOut     // itemLeft
}

// node is the decision about one directory: its items in walk order.
type node struct {
	// nested is set for a directory that has its own .git, which has no items.
	nested bool
	items  []item
}

// build lists and judges one directory. It depends on the directory and on in
// alone, so any goroutine can do it, in any order.
func (w *walker) build(in dirIn) (*node, error) {
	entries, err := w.fsys.ReadDir(fsPath(in.rel))
	if errors.Is(err, fs.ErrNotExist) {
		return &node{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !in.named && slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == ".git" }) {
		return &node{nested: true}, nil
	}
	have := ruleFilesOf(entries)
	stack, err := extend(w.root, in.stack, in.rel, have)
	if err != nil {
		return nil, err
	}
	hide := in.hide
	if have&hideFile != 0 {
		if hide, err = hide.Extend(w.root.Dir, in.rel); err != nil {
			return nil, err
		}
	}
	// Directories sort as their name plus "/", so the order is that of full paths.
	key := func(e fs.DirEntry) string {
		if e.IsDir() {
			return e.Name() + "/"
		}
		return e.Name()
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(key(a), key(b)) })
	n := &node{}
	for _, e := range entries {
		it, ok, err := w.judge(in.rel, e, stack, hide)
		if err != nil {
			return nil, err
		}
		if ok {
			n.items = append(n.items, it)
		}
	}
	return n, nil
}

// judge decides what the walk does with one entry of the directory dir, whose
// rules are given. Names only: a hidden entry is not stat'ed, opened or resolved.
func (w *walker) judge(dir string, e fs.DirEntry, stack ignore.Stack, hide hidden.Set) (item, bool, error) {
	if hidden.InGit(e.Name()) {
		return item{}, false, nil
	}
	rel := path.Join(dir, e.Name())
	if hide.Hidden(rel, e.IsDir()) {
		return item{}, false, nil
	}
	switch {
	case e.IsDir():
		if w.exclude != nil && w.exclude.Ignored(rel, true) {
			return item{}, false, nil
		}
		switch {
		case slices.Contains(dependencyDirs, e.Name()):
			return item{kind: itemLeft, rel: rel, left: leftDependency}, true, nil
		case stack.Match(rel, true):
			return item{kind: itemLeft, rel: rel, left: leftIgnored}, true, nil
		}
		return item{kind: itemDir, rel: rel, child: dirIn{rel: rel, stack: stack, hide: hide}}, true, nil
	case e.Type().IsRegular() || e.Type()&fs.ModeSymlink != 0:
		if !w.selected(rel) {
			return item{}, false, nil
		}
		if stack.Match(rel, false) {
			return item{kind: itemLeft, rel: rel, left: leftIgnored}, true, nil
		}
		if e.Type()&fs.ModeSymlink != 0 {
			return item{kind: itemLink, rel: rel, entry: e}, true, nil
		}
		info, err := e.Info()
		if err != nil {
			return item{}, false, ignoreGone(err)
		}
		return item{kind: itemFile, rel: rel, info: info}, true, nil
	}
	return item{}, false, nil
}

// walkDir takes the items of a directory in order, which is what makes the
// files, the counts and the cap come out the same however the directories were
// built.
func (w *walker) walkDir(in dirIn) error {
	n, err := w.nodeOf(in)
	if err != nil {
		return err
	}
	if n.nested {
		w.countOnce(in.rel, &w.cov.NotSearched.NestedRepo)
		return nil
	}
	for _, it := range n.items {
		if w.cov.Truncated {
			return nil
		}
		switch it.kind {
		case itemDir:
			err = w.walkDir(it.child)
		case itemFile:
			err = w.file(it.rel, it.rel, it.info, false)
		case itemLink:
			err = w.link(it.rel)
		case itemLeft:
			if it.left == leftDependency {
				w.countOnce(it.rel, &w.cov.NotSearched.Dependency)
			} else {
				w.countOnce(it.rel, &w.cov.NotSearched.Ignored)
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

type dirKey struct {
	rel   string
	named bool
}

// future is the node of a directory, built once by whoever gets to it first.
type future struct {
	in   dirIn
	once sync.Once
	n    *node
	err  error
}

// prefetch builds directories ahead of the walk, on workers. The walk takes
// their nodes in its own order, and builds the ones nobody got to itself.
type prefetch struct {
	w       *walker
	mu      sync.Mutex
	wake    *sync.Cond
	futures map[dirKey]*future
	queue   []*future
	closed  bool
	found   atomic.Int64 // files the nodes hold, which bounds the work done ahead
	wg      sync.WaitGroup
}

func newPrefetch(w *walker) *prefetch {
	p := &prefetch{w: w, futures: map[dirKey]*future{}}
	p.wake = sync.NewCond(&p.mu)
	for range workersPerCPU * runtime.GOMAXPROCS(0) {
		p.wg.Add(1)
		go p.work()
	}
	return p
}

func (p *prefetch) work() {
	defer p.wg.Done()
	for {
		p.mu.Lock()
		for len(p.queue) == 0 && !p.closed {
			p.wake.Wait()
		}
		if p.closed {
			p.mu.Unlock()
			return
		}
		f := p.queue[0]
		p.queue = p.queue[1:]
		p.mu.Unlock()
		if p.found.Load() < int64(p.w.max) {
			p.run(f)
		}
	}
}

func (p *prefetch) future(in dirIn) *future {
	k := dirKey{in.rel, in.named}
	p.mu.Lock()
	defer p.mu.Unlock()
	f, ok := p.futures[k]
	if !ok {
		f = &future{in: in}
		p.futures[k] = f
	}
	return f
}

// run builds the node of f unless that is done or going on, and queues the
// directories it holds.
func (p *prefetch) run(f *future) {
	f.once.Do(func() {
		f.n, f.err = p.w.build(f.in)
		if f.err != nil {
			return
		}
		var files int64
		for _, it := range f.n.items {
			switch it.kind {
			case itemDir:
				p.mu.Lock()
				child, ok := p.futures[dirKey{it.rel, false}]
				if !ok {
					child = &future{in: it.child}
					p.futures[dirKey{it.rel, false}] = child
				}
				p.queue = append(p.queue, child)
				p.mu.Unlock()
				p.wake.Signal()
			case itemFile, itemLink:
				files++
			}
		}
		p.found.Add(files)
	})
}

func (p *prefetch) close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.wake.Broadcast()
	p.wg.Wait()
}

// nodeOf returns the node of a directory, built now when no worker has.
func (w *walker) nodeOf(in dirIn) (*node, error) {
	f := w.ahead.future(in)
	w.ahead.run(f)
	w.ahead.mu.Lock()
	delete(w.ahead.futures, dirKey{in.rel, in.named})
	w.ahead.mu.Unlock()
	return f.n, f.err
}
