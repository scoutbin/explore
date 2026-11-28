package symbols

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// exported applies the built-in rule of the language to a definition the query did not
// mark with @exported. A language without a rule, such as a plugin's, exports everything.
//
// TypeScript and JavaScript need the file's export statements, which only the query
// sees. It marks the declaration of an export statement with @_export_decl and each
// name in an export clause with @_export_name.
func (b *builder) exported(d *definition, name string) bool {
	switch b.lang {
	case "go":
		r, _ := utf8.DecodeRuneInString(name)
		return unicode.IsUpper(r)
	case "python":
		return !strings.HasPrefix(name, "_")
	case "typescript", "javascript":
		for _, decl := range b.exportDecls {
			if decl == d.span {
				return true
			}
		}
		return d.parent == nil && b.exportNames[name]
	case "rust":
		rest, ok := strings.CutPrefix(b.text(span{start: d.span.start, end: d.name.start}), "pub")
		return ok && (rest == "" || !isWordByte(rest[0]))
	case "java", "csharp":
		if d.parent != nil && d.parent.kind == Interface {
			return true
		}
		for word := range strings.FieldsFuncSeq(b.text(span{start: d.span.start, end: d.name.start}), func(r rune) bool { return r >= utf8.RuneSelf || !isWordByte(byte(r)) }) {
			if word == "public" || word == "protected" {
				return true
			}
		}
		return false
	}
	return true
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
