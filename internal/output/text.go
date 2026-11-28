package output

import (
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/text"
)

// Tiers of a file.
const (
	TierParsed  = "parsed"
	TierPartial = "partial"
	TierText    = "text"
)

// Marker is the bracketed marker that follows a ref, with its leading space.
// A fully parsed file has none.
func Marker(tier string) string {
	switch tier {
	case TierPartial:
		return " [partial]"
	case TierText:
		return " [text]"
	}
	return ""
}

// Symbol is the JSON form of a symbol and the source of its text label.
type Symbol struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Tag       string `json:"tag,omitempty"`
	Container string `json:"container,omitempty"`
	Signature string `json:"signature,omitempty"`
	// Spaced is set when the source has whitespace between the name and the
	// signature. It is not part of the JSON form.
	Spaced   bool `json:"-"`
	Exported bool `json:"exported"`
}

// Label is "<kind> <Container.Name>", with the tag in place of kind other.
func (s Symbol) Label() string {
	kind := s.Kind
	if s.Tag != "" {
		kind = s.Tag
	}
	name := s.Name
	if s.Container != "" {
		name = s.Container + "." + name
	}
	return kind + " " + name
}

// Declaration is Label followed by the signature, with one space between them
// when the source has whitespace there and none otherwise.
func (s Symbol) Declaration() string {
	switch {
	case s.Signature == "":
		return s.Label()
	case s.Spaced:
		return s.Label() + " " + s.Signature
	}
	return s.Label() + s.Signature
}

// Excerpt is one line of file content: its number, a tab and the escaped text.
func Excerpt(n int, line string) string {
	return strconv.Itoa(n) + "\t" + text.Escape(line) + "\n"
}

// OmittedLine is the footer that says how much was left out and how to
// continue.
func OmittedLine(count int, next string) string {
	return "-- " + strconv.Itoa(count) + " more: " + text.Escape(next) + "\n"
}

// FoldLine is the marker of a folded range with the command that shows it.
func FoldLine(line, end int, next string) string {
	return "-- folded " + strconv.Itoa(line) + "-" + strconv.Itoa(end) + ": " + text.Escape(next) + "\n"
}

// CoverageLine is the footer that says what a call scanned and skipped.
func CoverageLine(c Coverage) string {
	var b strings.Builder
	b.WriteString("-- scanned " + number(c.Scanned) + " " + Plural(c.Scanned, "file"))
	if reasons := c.skippedReasons(); len(reasons) > 0 {
		total := 0
		parts := make([]string, 0, len(reasons))
		for _, r := range reasons {
			total += r.n
			if len(reasons) > 1 {
				parts = append(parts, number(r.n)+" "+r.name)
			} else {
				parts = append(parts, r.name)
			}
		}
		b.WriteString("; skipped " + number(total) + " (" + strings.Join(parts, ", ") + ")")
	}
	if c.Truncated {
		b.WriteString("; stopped at the file limit")
	}
	if classes := c.notSearchedClasses(); len(classes) > 0 {
		b.WriteString("; not searched: " + strings.Join(classes, ", ") + " paths (name a path to include one)")
	}
	b.WriteString("\n")
	return b.String()
}

func Plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// number writes n with a comma between groups of three digits.
func number(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
