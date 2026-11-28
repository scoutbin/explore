// Package csharp embeds the c-sharp tree-sitter grammar.
package csharp

import _ "embed"

const ID = "csharp"

var Extensions = []string{".cs"}

//go:embed parser.wasm.gz
var Wasm []byte

//go:embed tags.scm
var Tags []byte

const Symbol = "tree_sitter_c_sharp"
