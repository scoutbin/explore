package app

import (
	"sort"
	"strconv"

	"github.com/scoutbin/explore/internal/output"
)

// foldMargin covers the envelope differences between a fold command's own
// document and the one measured here.
const foldMargin = 128

// view is what the output of one show call is rendered from.
type view struct {
	opts    options
	context int
	input   output.Input
	cov     output.Coverage
}

// seg is a run of lines of a block, shown or folded.
type seg struct {
	a, b int
	fold bool
}

type fold struct{ cmd string }

// prepared is a block with the fold commands worked out so far.
type prepared struct {
	*block
	folds map[[2]int]fold
}

func (v *view) prepare(b *block) *prepared {
	return &prepared{block: b, folds: map[[2]int]fold{}}
}

// foldOf is the command that shows exactly the range of a fold. It carries
// the budget it needs when the range does not fit the default one.
func (v *view) foldOf(p *prepared, a, b int) fold {
	key := [2]int{a, b}
	if f, ok := p.folds[key]; ok {
		return f
	}
	sel := p.src.path + ":" + strconv.Itoa(a) + "-" + strconv.Itoa(b)
	whole := &prepared{block: &block{src: p.src, start: a, end: b}}
	size := len(v.piece(whole, []seg{{a: a, b: b}}))
	if v.opts.json {
		n, _ := v.doc(nil, 0).Overhead()
		size += n + foldMargin
	}
	budget := max(v.opts.defaultBudget, output.Tokens(size))
	args := append([]string{"show", sel}, v.opts.carry(budget)...)
	f := fold{cmd: output.Command(args...)}
	p.folds[key] = f
	return f
}

// piece renders one result with the given layout.
func (v *view) piece(p *prepared, segs []seg) string {
	if !v.opts.json {
		return v.textPiece(p, segs)
	}
	raw, err := v.jsonPiece(p, segs)
	if err != nil {
		return ""
	}
	return string(raw)
}

func full(b *block) []seg { return []seg{{a: b.start, b: b.end}} }

// layout picks what to show of p within avail bytes: every line, else the
// bodies of the symbols inside folded largest first, else the head, as many
// lines after it as fit, and the last line.
func (v *view) layout(p *prepared, avail int) ([]seg, int, bool) {
	size := func(segs []seg) int { return len(v.piece(p, segs)) }
	segs := full(p.block)
	if n := size(segs); v.opts.all || n <= avail {
		return segs, n, true
	}
	for _, s := range p.inner() {
		a, c := foldRange(s)
		next, ok := split(segs, a, c)
		if !ok || size(next) >= size(segs) {
			continue
		}
		if segs = next; size(segs) <= avail {
			return segs, size(segs), true
		}
	}
	head, last := p.headEnd(), p.end
	build := func(k int) []seg {
		out := []seg{{a: p.start, b: head + k}, {a: head + k + 1, b: last - 1, fold: true}}
		return append(out, seg{a: last, b: last})
	}
	most := last - 2 - head
	if most < 0 || size(build(0)) > avail {
		return nil, 0, false
	}
	k := sort.Search(most+1, func(k int) bool { return size(build(k)) > avail }) - 1
	return build(k), size(build(k)), true
}

// split folds a..c inside the shown segment that holds it.
func split(segs []seg, a, c int) ([]seg, bool) {
	for i, s := range segs {
		if s.fold || a < s.a || c > s.b {
			continue
		}
		var out []seg
		out = append(out, segs[:i]...)
		if a > s.a {
			out = append(out, seg{a: s.a, b: a - 1})
		}
		out = append(out, seg{a: a, b: c, fold: true})
		if c < s.b {
			out = append(out, seg{a: c + 1, b: s.b})
		}
		return append(out, segs[i+1:]...), true
	}
	return nil, false
}
