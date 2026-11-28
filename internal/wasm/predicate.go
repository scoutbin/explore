package wasm

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"regexp"
	"slices"
)

const (
	stepDone    = 0
	stepCapture = 1
	stepString  = 2
	stepBytes   = 8
)

// predicate decides one match. nodes returns the text of every node the match has
// for a capture index.
type predicate func(nodes func(capture uint32) [][]byte) bool

// loadPredicates reads the text predicates of every pattern, using the first word at
// scratch for lengths and counts. Directives and predicates of other names are skipped.
func (i *Instance) loadPredicates(ctx context.Context, q *Query, scratch uint32) error {
	patterns, err := i.call(ctx, i.fn.queryPatternCount, uint64(q.ptr))
	if err != nil {
		return err
	}
	strs, err := i.loadStrings(ctx, q, scratch)
	if err != nil {
		return err
	}
	for pattern := range uint32(patterns) {
		ptr, err := i.call(ctx, i.fn.queryPredicateSteps, uint64(q.ptr), uint64(pattern), uint64(scratch))
		if err != nil {
			return err
		}
		count, err := i.read(scratch, 4)
		if err != nil {
			return err
		}
		n := binary.LittleEndian.Uint32(count)
		if n == 0 {
			continue
		}
		raw, err := i.read(uint32(ptr), n*stepBytes)
		if err != nil {
			return err
		}
		preds, err := compilePredicates(raw, strs, len(q.names))
		if err != nil {
			start, startErr := i.call(ctx, i.fn.queryPatternStart, uint64(q.ptr), uint64(pattern))
			if startErr != nil {
				return startErr
			}
			return &QueryError{Offset: uint32(start), Type: QueryErrorPredicate, Detail: err.Error()}
		}
		if len(preds) == 0 {
			continue
		}
		if q.predicates == nil {
			q.predicates = make([][]predicate, patterns)
		}
		q.predicates[pattern] = preds
	}
	return nil
}

func (i *Instance) loadStrings(ctx context.Context, q *Query, scratch uint32) ([]string, error) {
	n, err := i.call(ctx, i.fn.queryStringCount, uint64(q.ptr))
	if err != nil {
		return nil, err
	}
	strs := make([]string, n)
	for id := range uint32(n) {
		ptr, err := i.call(ctx, i.fn.queryString, uint64(q.ptr), uint64(id), uint64(scratch))
		if err != nil {
			return nil, err
		}
		length, err := i.read(scratch, 4)
		if err != nil {
			return nil, err
		}
		text, err := i.read(uint32(ptr), binary.LittleEndian.Uint32(length))
		if err != nil {
			return nil, err
		}
		strs[id] = string(text)
	}
	return strs, nil
}

// arg is one argument of a predicate: a capture index or a string.
type arg struct {
	capture bool
	index   uint32
	text    string
}

// compilePredicates turns the steps of one pattern, each predicate ending in a done
// step, into the predicates explore evaluates.
func compilePredicates(raw []byte, strs []string, captures int) ([]predicate, error) {
	var out []predicate
	var name string
	var args []arg
	first := true
	for k := 0; k+stepBytes <= len(raw); k += stepBytes {
		kind := binary.LittleEndian.Uint32(raw[k:])
		value := binary.LittleEndian.Uint32(raw[k+4:])
		switch kind {
		case stepDone:
			p, err := compilePredicate(name, args)
			if err != nil {
				return nil, err
			}
			if p != nil {
				out = append(out, p)
			}
			name, args, first = "", nil, true
		case stepCapture:
			if value >= uint32(captures) {
				return nil, fmt.Errorf("capture %d does not exist", value)
			}
			args = append(args, arg{capture: true, index: value})
		case stepString:
			if value >= uint32(len(strs)) {
				return nil, fmt.Errorf("string %d does not exist", value)
			}
			if first {
				name, first = strs[value], false
				continue
			}
			args = append(args, arg{text: strs[value]})
		}
	}
	return out, nil
}

type predicateKind uint8

const (
	kindEq predicateKind = iota
	kindMatch
	kindOf
)

// predicateSpec is what a predicate name means. any makes one node enough, where otherwise
// every node of the capture must hold.
type predicateSpec struct {
	kind          predicateKind
	positive, any bool
}

var predicateSpecs = map[string]predicateSpec{
	"eq?": {kindEq, true, false}, "not-eq?": {kindEq, false, false},
	"any-eq?": {kindEq, true, true}, "any-not-eq?": {kindEq, false, true},
	"match?": {kindMatch, true, false}, "not-match?": {kindMatch, false, false},
	"any-match?": {kindMatch, true, true}, "any-not-match?": {kindMatch, false, true},
	"any-of?": {kindOf, true, false}, "not-any-of?": {kindOf, false, false},
}

// compilePredicate returns nil for directives and for predicates explore does not know,
// which tree-sitter also leaves to the host.
func compilePredicate(name string, args []arg) (predicate, error) {
	spec, ok := predicateSpecs[name]
	if !ok {
		return nil, nil
	}
	if len(args) < 2 || !args[0].capture {
		return nil, fmt.Errorf("#%s needs a capture and at least one more argument", name)
	}
	subject := args[0].index
	var holds func(text []byte) bool
	switch spec.kind {
	case kindEq:
		if len(args) != 2 {
			return nil, fmt.Errorf("#%s takes two arguments", name)
		}
		if args[1].capture {
			other := args[1].index
			return func(nodes func(uint32) [][]byte) bool {
				a, b := nodes(subject), nodes(other)
				return spec.check(min(len(a), len(b)), func(k int) bool { return bytes.Equal(a[k], b[k]) })
			}, nil
		}
		want := []byte(args[1].text)
		holds = func(text []byte) bool { return bytes.Equal(text, want) }
	case kindMatch:
		if len(args) != 2 || args[1].capture {
			return nil, fmt.Errorf("#%s takes a capture and a pattern", name)
		}
		re, err := regexp.Compile(args[1].text)
		if err != nil {
			return nil, fmt.Errorf("#%s: %w", name, err)
		}
		holds = re.Match
	case kindOf:
		values := make([]string, len(args)-1)
		for k, a := range args[1:] {
			if a.capture {
				return nil, fmt.Errorf("#%s takes strings after its capture", name)
			}
			values[k] = a.text
		}
		holds = func(text []byte) bool { return slices.Contains(values, string(text)) }
	}
	return func(nodes func(uint32) [][]byte) bool {
		ns := nodes(subject)
		return spec.check(len(ns), func(k int) bool { return holds(ns[k]) })
	}, nil
}

// check applies holds to n items. A positive predicate wants holds true and a negated one
// false. With any, one item is enough, and no items fail. Otherwise every item must agree,
// and no items pass.
func (s predicateSpec) check(n int, holds func(k int) bool) bool {
	for k := range n {
		if holds(k) == s.positive {
			if s.any {
				return true
			}
		} else if !s.any {
			return false
		}
	}
	return !s.any
}

// filter drops the matches that fail a text predicate. Captures of one match are
// adjacent in caps.
func (q *Query) filter(caps []Capture, src []byte) []Capture {
	if q.predicates == nil {
		return caps
	}
	out := caps[:0]
	for start := 0; start < len(caps); {
		end := start + 1
		for end < len(caps) && caps[end].Match == caps[start].Match {
			end++
		}
		group := caps[start:end]
		if q.matches(group, src) {
			out = append(out, group...)
		}
		start = end
	}
	return out
}

func (q *Query) matches(group []Capture, src []byte) bool {
	nodes := func(index uint32) [][]byte {
		var texts [][]byte
		for _, c := range group {
			if c.Index == index {
				texts = append(texts, src[c.StartByte:c.EndByte])
			}
		}
		return texts
	}
	for _, p := range q.predicates[group[0].Pattern] {
		if !p(nodes) {
			return false
		}
	}
	return true
}
