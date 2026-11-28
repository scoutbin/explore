package output

import (
	"strings"
	"unicode"
)

// Quote quotes s for a POSIX shell. A string of safe characters is returned
// as is, anything else in single quotes.
func Quote(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool { return !safe(r) }) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func safe(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_@%+=:,./-", r)
}

// Command returns the explore command line with the given arguments. It always
// starts with explore, whatever name the tool was called by.
func Command(args ...string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, "explore")
	for _, a := range args {
		parts = append(parts, Quote(a))
	}
	return strings.Join(parts, " ")
}
