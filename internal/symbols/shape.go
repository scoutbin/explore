package symbols

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/shape"
	"github.com/scoutbin/explore/internal/wasm"
)

// Classes of tokens, so that an anonymous token and a named node of the same
// name, and a placeholder and a kind, never share a hash.
const (
	classNamed     = 'n'
	classAnonymous = 'a'
	classIdent     = 'i'
)

// kindInfo is what normalization needs to know of a node type.
type kindInfo struct {
	token      uint32
	identifier bool
	comment    bool
}

// shaper turns the nodes of one tree into shapes.
type shaper struct {
	src   []byte
	nodes []wasm.Node
	kinds map[uint32]kindInfo
}

func newShaper(ctx context.Context, inst *wasm.Instance, tree *wasm.Tree, src []byte) (*shaper, error) {
	nodes, err := inst.Nodes(ctx, tree)
	if err != nil {
		return nil, err
	}
	sh := &shaper{src: src, nodes: nodes, kinds: map[uint32]kindInfo{}}
	for _, n := range nodes {
		if _, ok := sh.kinds[n.Symbol|namedBit(n.Named)]; ok {
			continue
		}
		name, err := inst.SymbolName(ctx, n.Symbol)
		if err != nil {
			return nil, err
		}
		class := byte(classAnonymous)
		if n.Named {
			class = classNamed
		}
		sh.kinds[n.Symbol|namedBit(n.Named)] = kindInfo{
			token:      shape.Token(class, name),
			identifier: n.Named && (name == "identifier" || strings.HasSuffix(name, "_identifier")),
			comment:    n.Named && strings.HasSuffix(name, "comment"),
		}
	}
	return sh, nil
}

// namedBit keeps a named and an anonymous node of one symbol id apart.
func namedBit(named bool) uint32 {
	if named {
		return 1 << 31
	}
	return 0
}

// body is the shape of what lies inside the node at index i: its descendants,
// without the node itself and without the delimiters that open and close it,
// so that a body and the statements of a snippet of the same code line up.
// Comments are dropped, a node is its kind, and an identifier is a placeholder
// numbered by where its text first occurs, so that `a + b` and `x + y` have
// one shape and `a + a` has another.
func (sh *shaper) body(i int) shape.Shape {
	end := i + 1
	for end < len(sh.nodes) && sh.nodes[end].Depth > sh.nodes[i].Depth {
		end++
	}
	inner := sh.nodes[i+1 : end]
	if len(inner) > 0 && !inner[0].Named {
		inner = inner[1:]
	}
	if n := len(inner); n > 0 && !inner[n-1].Named && inner[n-1].Depth == sh.nodes[i].Depth+1 {
		inner = inner[:n-1]
	}
	var tokens []uint32
	idents := map[string]uint32{}
	for k := 0; k < len(inner); k++ {
		n := inner[k]
		info := sh.kinds[n.Symbol|namedBit(n.Named)]
		leaf := k+1 == len(inner) || inner[k+1].Depth <= n.Depth
		switch {
		case info.comment:
			for k+1 < len(inner) && inner[k+1].Depth > n.Depth {
				k++
			}
		case info.identifier && leaf:
			text := string(sh.src[n.Start:n.End])
			id, ok := idents[text]
			if !ok {
				id = uint32(len(idents))
				idents[text] = id
			}
			tokens = append(tokens, shape.Token(classIdent, strconv.FormatUint(uint64(id), 10)))
		default:
			tokens = append(tokens, info.token)
		}
	}
	return shape.Of(tokens)
}

// opened is the node whose inside is the body that the body node at i marks.
// A grammar that marks a body by the token that opens it, the colon of a
// Python function, has the body as the sibling that follows, after comments.
func (sh *shaper) opened(i int) int {
	n := sh.nodes[i]
	if n.Named {
		return i
	}
	for j := i + 1; j < len(sh.nodes) && sh.nodes[j].Depth == n.Depth; j++ {
		next := sh.nodes[j]
		if !sh.kinds[next.Symbol|namedBit(next.Named)].comment {
			if next.Named {
				return j
			}
			break
		}
		for j+1 < len(sh.nodes) && sh.nodes[j+1].Depth > n.Depth {
			j++
		}
	}
	return i
}

// index is the position of the first node that spans the bytes start to end,
// which is the outermost one when several do. ok is false when no node does.
func (sh *shaper) index(start, end uint32) (int, bool) {
	i, _ := slices.BinarySearchFunc(sh.nodes, start, func(n wasm.Node, start uint32) int { return cmp.Compare(n.Start, start) })
	for ; i < len(sh.nodes) && sh.nodes[i].Start == start; i++ {
		if sh.nodes[i].End == end {
			return i, true
		}
	}
	return 0, false
}

// Snippet reads src, a function in the language l, and returns the shape of its
// body. ok is false when src does not parse without errors or defines no
// function with a body.
func Snippet(ctx context.Context, inst *wasm.Instance, l lang.Language, src []byte) (s shape.Shape, ok bool, err error) {
	tree, err := inst.Parse(ctx, src)
	if err != nil {
		return shape.Shape{}, false, err
	}
	defer tree.Close(ctx)
	f, err := extractTree(ctx, inst, l, tree, src)
	if err != nil || f.Partial {
		return shape.Shape{}, false, err
	}
	for _, sym := range f.Symbols {
		if sym.Kind.Callable() && sym.Shape.Size > 0 {
			return sym.Shape, true, nil
		}
	}
	return shape.Shape{}, false, nil
}

// shapes sets the shape of every callable symbol with a body. syms are the
// symbols of the definitions of b, in the same order.
func (b *builder) shapes(ctx context.Context, inst *wasm.Instance, tree *wasm.Tree, syms []Symbol) error {
	var sh *shaper
	for i, d := range b.defs {
		if !syms[i].Kind.Callable() || d.body == nil {
			continue
		}
		if sh == nil {
			var err error
			if sh, err = newShaper(ctx, inst, tree, b.src); err != nil {
				return err
			}
		}
		if at, ok := sh.index(d.body.start, d.body.end); ok {
			syms[i].Shape = sh.body(sh.opened(at))
		}
	}
	return nil
}
