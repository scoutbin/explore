package app

import (
	"bytes"
	"cmp"
	"context"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/engine"
	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
)

// maxAlso is how many other matches an excerpt lists before it only counts them.
const maxAlso = 5

// source is a file a selector reads.
type source struct {
	path  string
	tier  string
	lines text.Lines
	syms  []symbols.Symbol
}

// block is what one selector shows: a range of one file.
type block struct {
	sel        selector
	src        *source
	start, end int
	sym        *symbols.Symbol // the symbol a symbol selector chose
	also       []string
	alsoMore   int
}

func (b *block) ref() string { return refOf(b.src.path, b.start, b.end) }

// headEnd is the last line of the head: the signature lines of a symbol, the
// first line of anything else.
func (b *block) headEnd() int {
	if b.sym == nil || b.sym.BodyLine < b.start {
		return b.start
	}
	return min(b.sym.BodyLine, b.end)
}

// resolver turns selectors into blocks and keeps what the call read.
type resolver struct {
	s       *session
	ctx     context.Context
	eng     *engine.Engine
	context int
	cov     output.Coverage
	files   map[string]*source
	counted map[string]bool
	walked  *walk.Result
}

func newResolver(ctx context.Context, s *session, context int) *resolver {
	return &resolver{s: s, ctx: ctx, context: context, files: map[string]*source{}, counted: map[string]bool{}}
}

func (r *resolver) close() {
	if r.eng != nil {
		r.eng.Close(r.ctx)
	}
}

// count adds a file to the coverage once.
func (r *resolver) count(p, reason string) {
	if r.counted[p] {
		return
	}
	r.counted[p] = true
	switch reason {
	case "":
		r.cov.Scanned++
	case skipSize:
		r.cov.Skipped.Size++
	case skipEncoding:
		r.cov.Skipped.Encoding++
	}
}

// walk lists the file set of the root once.
func (r *resolver) walk() (walk.Result, error) {
	if r.walked != nil {
		return *r.walked, nil
	}
	res, err := walk.Walk(r.s.root, r.s.fsys, walk.Options{})
	if err != nil {
		return res, err
	}
	r.cov = coverageOf(res.Coverage)
	for _, f := range res.Files {
		r.counted[f.Path] = true
	}
	r.walked = &res
	return res, nil
}

// open reads and parses the file at p. reason is set when the file is not text
// a show can use.
func (r *resolver) open(p string) (*source, string, error) {
	if src, ok := r.files[p]; ok {
		return src, "", nil
	}
	data, reason, err := r.s.load(p, true)
	if err != nil || reason != "" {
		r.count(p, reason)
		return nil, reason, err
	}
	r.count(p, "")
	src := &source{path: p, tier: output.TierText, lines: text.NewLines(data)}
	if l, ok := lang.Detect(path.Base(p), data[:min(len(data), 256)]); ok && text.Inspect(data) == text.Text {
		if r.eng == nil {
			r.eng = engine.New(r.ctx)
		}
		if f, err := r.eng.Extract(r.ctx, l, data); err == nil {
			src.syms, src.tier = f.Symbols, output.TierParsed
			if f.Partial {
				src.tier = output.TierPartial
			}
		} else if r.counted[p] {
			r.cov.Scanned--
			r.cov.Skipped.Parse++
		}
	}
	r.files[p] = src
	return src, "", nil
}

// resolve finds the block of a selector. A nil block means the selector is
// valid and matches nothing, with the reason.
func (r *resolver) resolve(sel selector) (*block, string, error) {
	if sel.kind == selName {
		return r.byName(sel)
	}
	src, reason, err := r.open(sel.target)
	if err != nil {
		return nil, "", err
	}
	if reason != "" {
		return nil, "the file is skipped (" + reason + ")", nil
	}
	n := src.lines.Count()
	b := &block{sel: sel, src: src}
	switch sel.kind {
	case selFile:
		b.start, b.end = 1, n
	case selLine:
		b.start, b.end = max(1, sel.start-r.context), min(n, sel.start+r.context)
		if sel.start > n {
			return nil, "the line is past the end of the file", nil
		}
	case selRange:
		if sel.start > n {
			return nil, "the range starts past the end of the file", nil
		}
		b.start, b.end = sel.start, min(sel.end, n)
	case selRegex:
		var hits []string
		first := 0
		for i := 1; i <= n; i++ {
			line, _ := src.lines.Line(i)
			if sel.re.Match(line) {
				if first == 0 {
					first = i
				} else {
					hits = append(hits, path.Clean(src.path)+":"+strconv.Itoa(i))
				}
			}
		}
		if first == 0 {
			return nil, "no line matches", nil
		}
		b.start, b.end = max(1, first-r.context), min(n, first+r.context)
		b.also, b.alsoMore = capAlso(hits)
	case selSymbol:
		container, name := splitMember(sel.name)
		var defs []definition
		for i := range src.syms {
			if matches(&src.syms[i], container, name) {
				defs = append(defs, definition{src, &src.syms[i]})
			}
		}
		if len(defs) == 0 {
			return nil, "no symbol of that name", nil
		}
		return r.symbolBlock(sel, defs), "", nil
	}
	if n == 0 {
		return nil, "the file is empty", nil
	}
	return b, "", nil
}

func capAlso(refs []string) ([]string, int) {
	if len(refs) <= maxAlso {
		return refs, 0
	}
	return refs[:maxAlso], len(refs) - maxAlso
}

// splitMember reads Type.member as a container and a name.
func splitMember(s string) (container, name string) {
	if i := strings.LastIndex(s, "."); i > 0 && i < len(s)-1 {
		return s[:i], s[i+1:]
	}
	return "", s
}

func matches(s *symbols.Symbol, container, name string) bool {
	return s.Name == name && (container == "" || s.Container == container)
}

type definition struct {
	src *source
	sym *symbols.Symbol
}

// rank orders definitions best first: code before tests, exported before not,
// by kind, then the shallower and earlier path.
func rank(a, b definition) int {
	return cmp.Or(
		cmp.Compare(boolInt(isTestPath(a.src.path)), boolInt(isTestPath(b.src.path))),
		cmp.Compare(boolInt(!a.sym.Exported), boolInt(!b.sym.Exported)),
		cmp.Compare(a.sym.Kind, b.sym.Kind),
		cmp.Compare(strings.Count(a.src.path, "/"), strings.Count(b.src.path, "/")),
		strings.Compare(a.src.path, b.src.path),
		cmp.Compare(a.sym.StartLine, b.sym.StartLine),
	)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isTestPath(p string) bool {
	for _, seg := range strings.Split(path.Dir(p), "/") {
		switch seg {
		case "test", "tests", "__tests__", "spec", "specs":
			return true
		}
	}
	stem := strings.TrimSuffix(path.Base(p), path.Ext(p))
	return strings.HasSuffix(stem, "_test") || strings.HasPrefix(stem, "test_") ||
		strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") ||
		strings.HasSuffix(stem, "Test") || strings.HasSuffix(stem, "Tests")
}

// symbolBlock shows the best of defs and lists the others.
func (r *resolver) symbolBlock(sel selector, defs []definition) *block {
	slices.SortStableFunc(defs, rank)
	best := defs[0]
	b := &block{sel: sel, src: best.src, start: best.sym.StartLine, end: best.sym.EndLine, sym: best.sym}
	var others []string
	for _, d := range defs[1:] {
		others = append(others, refOf(d.src.path, d.sym.StartLine, d.sym.EndLine))
	}
	b.also, b.alsoMore = capAlso(others)
	return b
}

// byName finds the definitions of a name in every file of the file set. Files
// whose bytes do not hold the name are not parsed.
func (r *resolver) byName(sel selector) (*block, string, error) {
	res, err := r.walk()
	if err != nil {
		return nil, "", err
	}
	container, name := splitMember(sel.name)
	var defs []definition
	for _, f := range res.Files {
		if f.Lang == "" {
			continue
		}
		data, reason, err := r.s.load(f.Path, false)
		if err != nil {
			return nil, "", err
		}
		if reason != "" || !bytes.Contains(data, []byte(name)) {
			continue
		}
		src, _, err := r.open(f.Path)
		if err != nil {
			return nil, "", err
		}
		for i := range src.syms {
			if matches(&src.syms[i], container, name) {
				defs = append(defs, definition{src, &src.syms[i]})
			}
		}
	}
	if len(defs) == 0 {
		return nil, "no definition of that name", nil
	}
	return r.symbolBlock(sel, defs), "", nil
}

// inner lists the symbols that lie wholly inside the block, apart from the
// block itself, whose bodies can be folded, largest first.
func (b *block) inner() []*symbols.Symbol {
	var out []*symbols.Symbol
	for i := range b.src.syms {
		s := &b.src.syms[i]
		if s.StartLine < b.start || s.EndLine > b.end || s == b.sym || (s.StartLine == b.start && s.EndLine == b.end) {
			continue
		}
		if a, c := foldRange(s); a <= c {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b *symbols.Symbol) int {
		return cmp.Or(cmp.Compare(b.EndLine-b.StartLine, a.EndLine-a.StartLine), cmp.Compare(a.StartLine, b.StartLine))
	})
	return out
}

// foldRange is the body of a symbol without its head and its closing line.
func foldRange(s *symbols.Symbol) (int, int) {
	head := max(s.StartLine, s.BodyLine)
	return head + 1, s.EndLine - 1
}
