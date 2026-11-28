// Package javascript embeds the javascript tree-sitter grammar.
package javascript

import _ "embed"

const ID = "javascript"

var Extensions = []string{".js", ".mjs", ".cjs", ".jsx"}

//go:embed parser.wasm.gz
var Wasm []byte

//go:embed tags.scm
var Tags []byte

const Symbol = "tree_sitter_javascript"
