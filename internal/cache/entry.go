package cache

import (
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/text"
)

const entryMagic = "exs4"

// The smallest encoded size of each list item, which bounds its count.
const (
	minSymbol    = 12
	minReference = 3
	minImport    = 2
)

func encodeEntry(f symbols.File) []byte {
	var w writer
	w.flag(f.Partial)
	w.uvarint(uint64(f.Build))
	w.uvarint(uint64(len(f.Symbols)))
	for _, s := range f.Symbols {
		w.uvarint(uint64(s.Kind))
		w.str(s.Tag)
		w.str(s.Name)
		w.str(s.Container)
		w.str(s.Signature)
		w.flag(s.Spaced)
		w.flag(s.Exported)
		w.str(s.Doc)
		w.uvarint(uint64(s.StartLine))
		w.uvarint(uint64(s.EndLine))
		w.uvarint(uint64(s.BodyLine))
		w.shape(s.Shape)
	}
	w.uvarint(uint64(len(f.References)))
	for _, ref := range f.References {
		w.str(ref.Kind)
		w.str(ref.Name)
		w.uvarint(uint64(ref.Line))
	}
	w.uvarint(uint64(len(f.Imports)))
	for _, imp := range f.Imports {
		w.str(imp.Path)
		w.uvarint(uint64(imp.Line))
	}
	return seal(entryMagic, w.b)
}

func decodeEntry(data []byte) (symbols.File, error) {
	payload, err := unseal(entryMagic, data)
	if err != nil {
		return symbols.File{}, err
	}
	r := reader{b: payload}
	f := symbols.File{Partial: r.flag(), Build: symbols.Build(r.uvarint(uint64(symbols.BuildIgnored)))}
	f.Symbols = list[symbols.Symbol](r.count(minSymbol))
	for i := range f.Symbols {
		s := &f.Symbols[i]
		s.Kind = symbols.Kind(r.uvarint(uint64(symbols.Other)))
		s.Tag = r.str(text.MaxSize)
		s.Name = r.str(text.MaxSize)
		s.Container = r.str(text.MaxSize)
		s.Signature = r.str(symbols.MaxSignature)
		s.Spaced = r.flag()
		s.Exported = r.flag()
		s.Doc = r.str(symbols.MaxDoc)
		s.StartLine, s.EndLine, s.BodyLine = r.line(), r.line(), r.line()
		s.Shape = r.shape()
		if s.StartLine < 1 || s.EndLine < s.StartLine || s.BodyLine != 0 && (s.BodyLine < s.StartLine || s.BodyLine > s.EndLine) {
			r.fail()
		}
	}
	f.References = list[symbols.Reference](r.count(minReference))
	for i := range f.References {
		ref := &f.References[i]
		ref.Kind, ref.Name, ref.Line = r.str(text.MaxSize), r.str(text.MaxSize), r.line()
	}
	f.Imports = list[symbols.Import](r.count(minImport))
	for i := range f.Imports {
		imp := &f.Imports[i]
		imp.Path, imp.Line = r.str(text.MaxSize), r.line()
	}
	if err := r.done(); err != nil {
		return symbols.File{}, err
	}
	return f, nil
}

// list returns nil for no items, as the extractor does.
func list[T any](n int) []T {
	if n == 0 {
		return nil
	}
	return make([]T, n)
}
