// Package core embeds the tree-sitter core module the grammars link against.
package core

import _ "embed"

//go:embed core.wasm.gz
var Wasm []byte
