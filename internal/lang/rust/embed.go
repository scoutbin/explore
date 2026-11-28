// Package rust embeds the rust tree-sitter grammar.
package rust

import _ "embed"

const ID = "rust"

var Extensions = []string{".rs"}

//go:embed parser.wasm.gz
var Wasm []byte

//go:embed tags.scm
var Tags []byte

const Symbol = "tree_sitter_rust"
