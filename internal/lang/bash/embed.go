// Package bash embeds the bash tree-sitter grammar.
package bash

import _ "embed"

const ID = "bash"

var Extensions = []string{".sh", ".bash"}

//go:embed parser.wasm.gz
var Wasm []byte

//go:embed tags.scm
var Tags []byte

const Symbol = "tree_sitter_bash"
