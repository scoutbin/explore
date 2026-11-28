// Package java embeds the java tree-sitter grammar.
package java

import _ "embed"

const ID = "java"

var Extensions = []string{".java"}

//go:embed parser.wasm.gz
var Wasm []byte

//go:embed tags.scm
var Tags []byte

const Symbol = "tree_sitter_java"
