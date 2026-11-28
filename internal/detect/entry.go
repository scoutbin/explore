package detect

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// PathEntry returns the reason p is an entry point by its path alone, or "".
func PathEntry(p string) string {
	dir, base := path.Split(p)
	dir = strings.TrimSuffix(dir, "/")
	switch {
	case base == "main.rs" && path.Base(dir) == "src":
		return "src/main.rs"
	case path.Ext(base) == ".rs" && path.Base(dir) == "bin" && path.Base(path.Dir(dir)) == "src":
		return "src/bin"
	case base == "__main__.py":
		return "__main__.py"
	}
	return ""
}

// CmdDir returns the cmd/<name> directory that holds the file p, or "".
func CmdDir(p string) string {
	segs := strings.Split(p, "/")
	for i := 0; i+2 < len(segs); i++ {
		if segs[i] == "cmd" {
			return strings.Join(segs[:i+2], "/")
		}
	}
	return ""
}

// Rule finds an entry point in the text of a file. A file qualifies when it
// is in the language and directory the rule names, defines the symbol it
// names, holds every Require pattern and matches Mark. The line of the first
// Mark match is the entry point.
type Rule struct {
	Reason string
	Lang   string
	// Dirs lists the directory names the file may be directly in. Empty means any.
	Dirs []string
	// Symbol is a name the file must define. Empty means none.
	Symbol string
	// Needle is lower-case text the file must hold, ignoring case. It lets a
	// search skip files cheaply. Empty means every file is read.
	Needle  string
	Require []*regexp.Regexp
	Mark    *regexp.Regexp
}

// Rules are the entry point signals found in file text.
var Rules = []Rule{
	{
		Reason: "package main", Lang: "go", Symbol: "main",
		Require: []*regexp.Regexp{regexp.MustCompile(`(?m)^package\s+main\b`)},
		Mark:    regexp.MustCompile(`(?m)^func\s+main\s*\(`),
	},
	{
		Reason: "__main__ block", Lang: "python", Needle: "__main__",
		Mark: regexp.MustCompile(`(?m)^if\s+__name__\s*==\s*["']__main__["']`),
	},
	{
		Reason: "static void main", Lang: "java", Symbol: "main",
		Mark: regexp.MustCompile(`\bstatic\b[^;{}()=]*\bvoid\s+main\s*\(`),
	},
	{
		Reason: "static Main", Lang: "csharp", Symbol: "Main",
		Mark: regexp.MustCompile(`\bstatic\b[^;{}()=]*\bMain\s*\(`),
	},
	{
		Reason: "shebang", Dirs: []string{"bin", "scripts"}, Needle: "#!",
		Mark: regexp.MustCompile(`\A#!`),
	},
}

// Applies reports whether the file at p in language lang may match the rule,
// before its text is read.
func (r Rule) Applies(p, lang string) bool {
	if r.Lang != "" && r.Lang != lang {
		return false
	}
	return len(r.Dirs) == 0 || slices.Contains(r.Dirs, path.Base(path.Dir(p)))
}

// Line returns the line of the entry point in data, or 0 when the rule does
// not match.
func (r Rule) Line(data []byte) int {
	for _, re := range r.Require {
		if !re.Match(data) {
			return 0
		}
	}
	loc := r.Mark.FindIndex(data)
	if loc == nil {
		return 0
	}
	line := 1
	for _, b := range data[:loc[0]] {
		if b == '\n' {
			line++
		}
	}
	return line
}
