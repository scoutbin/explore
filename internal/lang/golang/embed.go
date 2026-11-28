// Package golang embeds the go tree-sitter grammar.
package golang

import _ "embed"

const ID = "go"

var Extensions = []string{".go"}

//go:embed parser.wasm.gz
var Wasm []byte

//go:embed tags.scm
var Tags []byte

const Symbol = "tree_sitter_go"
