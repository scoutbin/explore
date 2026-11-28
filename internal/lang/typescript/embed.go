// Package typescript embeds the typescript tree-sitter grammar.
package typescript

import _ "embed"

const ID = "typescript"

var Extensions = []string{".ts", ".mts", ".cts"}

//go:embed parser.wasm.gz
var Wasm []byte

//go:embed tags.scm
var Tags []byte

const Symbol = "tree_sitter_typescript"
