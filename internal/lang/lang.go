// Package lang lists the built-in languages and detects the language of a file.
package lang

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/scoutbin/explore/internal/lang/bash"
	"github.com/scoutbin/explore/internal/lang/core"
	"github.com/scoutbin/explore/internal/lang/csharp"
	"github.com/scoutbin/explore/internal/lang/golang"
	"github.com/scoutbin/explore/internal/lang/java"
	"github.com/scoutbin/explore/internal/lang/javascript"
	"github.com/scoutbin/explore/internal/lang/python"
	"github.com/scoutbin/explore/internal/lang/rust"
	"github.com/scoutbin/explore/internal/lang/typescript"
)

// Language is a built-in language. Wasm is the gzipped grammar and Symbol its export.
type Language struct {
	ID         string
	Extensions []string
	// Shebang lists the interpreters that identify a file without an extension.
	Shebang []string
	Wasm    []byte
	Tags    []byte
	Symbol  string
}

var builtins = []Language{
	{golang.ID, golang.Extensions, nil, golang.Wasm, golang.Tags, golang.Symbol},
	{typescript.ID, typescript.Extensions, nil, typescript.Wasm, typescript.Tags, typescript.Symbol},
	{javascript.ID, javascript.Extensions, nil, javascript.Wasm, javascript.Tags, javascript.Symbol},
	{python.ID, python.Extensions, []string{"python", "python3"}, python.Wasm, python.Tags, python.Symbol},
	{rust.ID, rust.Extensions, nil, rust.Wasm, rust.Tags, rust.Symbol},
	{java.ID, java.Extensions, nil, java.Wasm, java.Tags, java.Symbol},
	{csharp.ID, csharp.Extensions, nil, csharp.Wasm, csharp.Tags, csharp.Symbol},
	{bash.ID, bash.Extensions, []string{"sh", "bash"}, bash.Wasm, bash.Tags, bash.Symbol},
}

// Fingerprint identifies everything that determines how l is parsed: its ID,
// grammar, tags query and the core runtime module. It changes whenever any of
// them does, so callers can key cached parse results on it.
func (l Language) Fingerprint() [sha256.Size]byte {
	h := sha256.New()
	for _, part := range [][]byte{[]byte(l.ID), l.Wasm, l.Tags, core.Wasm} {
		h.Write(binary.LittleEndian.AppendUint64(nil, uint64(len(part))))
		h.Write(part)
	}
	return [sha256.Size]byte(h.Sum(nil))
}

// Builtins returns the built-in languages in the order of the language table.
func Builtins() []Language { return slices.Clone(builtins) }

// ByID returns the built-in language with the given ID.
func ByID(id string) (Language, bool) {
	i := slices.IndexFunc(builtins, func(l Language) bool { return l.ID == id })
	if i < 0 {
		return Language{}, false
	}
	return builtins[i], true
}

// Detect returns the built-in language of the file called name, whose content starts
// with head. A file with an extension is matched on the extension alone, case-sensitive.
// A file without one is matched on the interpreter of its shebang line.
func Detect(name string, head []byte) (Language, bool) {
	if ext := filepath.Ext(name); ext != "" {
		i := slices.IndexFunc(builtins, func(l Language) bool { return slices.Contains(l.Extensions, ext) })
		if i < 0 {
			return Language{}, false
		}
		return builtins[i], true
	}
	interpreter := shebangInterpreter(head)
	if interpreter == "" {
		return Language{}, false
	}
	i := slices.IndexFunc(builtins, func(l Language) bool { return slices.Contains(l.Shebang, interpreter) })
	if i < 0 {
		return Language{}, false
	}
	return builtins[i], true
}

// shebangInterpreter returns the base name of the first word of the shebang line, or of
// the word after env. Words are taken literally, so `env -S bash` yields "-S".
func shebangInterpreter(head []byte) string {
	line, ok := bytes.CutPrefix(head, []byte("#!"))
	if !ok {
		return ""
	}
	line, _, _ = bytes.Cut(line, []byte("\n"))
	words := strings.Fields(string(line))
	if len(words) == 0 {
		return ""
	}
	if path.Base(words[0]) == "env" {
		if len(words) < 2 {
			return ""
		}
		return path.Base(words[1])
	}
	return path.Base(words[0])
}
