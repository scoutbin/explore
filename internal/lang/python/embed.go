// Package python embeds the python tree-sitter grammar.
package python

import _ "embed"

const ID = "python"

var Extensions = []string{".py", ".pyi"}

//go:embed parser.wasm.gz
var Wasm []byte

//go:embed tags.scm
var Tags []byte

const Symbol = "tree_sitter_python"
