// Package text decides whether a file is searchable text and gives its lines.
package text

import (
	"bytes"
	"path"
	"strings"
	"unicode/utf8"
)

const (
	// MaxSize is the largest file that is read.
	MaxSize = 1 << 20
	// MaxLine is the longest line a file may have to be searched or parsed.
	MaxLine = 4 << 10
	// ShowLine is where an explicitly shown line is cut.
	ShowLine = 1 << 10
	// CutMark follows a line cut at ShowLine.
	CutMark = "…[cut]"

	binaryHead = 8 << 10
)

// Verdict is what the content of a file allows.
type Verdict uint8

const (
	// Text is valid UTF-8 without NUL bytes and with lines of at most MaxLine bytes.
	Text Verdict = iota
	// Binary has a NUL byte in its first 8 KiB.
	Binary
	// Encoding is not valid UTF-8, UTF-16 included.
	Encoding
	// LongLines is text with a line over MaxLine bytes.
	LongLines
)

var (
	bom      = []byte("\xef\xbb\xbf")
	utf16BOM = [][]byte{{0xff, 0xfe}, {0xfe, 0xff}}

	binaryExtensions = map[string]bool{
		// images
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".bmp": true, ".ico": true,
		".webp": true, ".tif": true, ".tiff": true, ".heic": true, ".avif": true, ".psd": true,
		// archives
		".zip": true, ".tar": true, ".gz": true, ".tgz": true, ".bz2": true, ".xz": true,
		".zst": true, ".7z": true, ".rar": true, ".jar": true, ".war": true, ".ear": true,
		".apk": true, ".ipa": true, ".dmg": true, ".iso": true,
		// fonts
		".ttf": true, ".otf": true, ".woff": true, ".woff2": true, ".eot": true,
		// compiled objects
		".o": true, ".a": true, ".so": true, ".dylib": true, ".dll": true, ".exe": true,
		".obj": true, ".lib": true, ".class": true, ".pyc": true, ".pyo": true, ".pyd": true,
		".wasm": true, ".node": true,
		// media and documents
		".mp3": true, ".mp4": true, ".mov": true, ".avi": true, ".mkv": true, ".wav": true,
		".flac": true, ".ogg": true, ".webm": true, ".pdf": true,
	}
)

// BinaryName reports whether the extension of name marks a binary file, which
// is then never opened.
func BinaryName(name string) bool {
	return binaryExtensions[strings.ToLower(path.Ext(name))]
}

// Inspect classifies the content of a file. A UTF-16 file has NUL bytes, so its
// byte order mark is checked before the NUL scan.
func Inspect(data []byte) Verdict {
	for _, m := range utf16BOM {
		if bytes.HasPrefix(data, m) {
			return Encoding
		}
	}
	if bytes.IndexByte(data[:min(len(data), binaryHead)], 0) >= 0 {
		return Binary
	}
	data = bytes.TrimPrefix(data, bom)
	if !utf8.Valid(data) {
		return Encoding
	}
	for rest := data; len(rest) > 0; {
		line, next, _ := bytes.Cut(rest, []byte{'\n'})
		if len(bytes.TrimSuffix(line, []byte{'\r'})) > MaxLine {
			return LongLines
		}
		rest = next
	}
	return Text
}

// Lines indexes the lines of a text. Lines end at LF and a CR before the LF is
// not part of the line. A lone CR is content. The last line counts without a
// trailing newline.
type Lines struct {
	data   []byte
	starts []int
}

// TrimBOM removes a UTF-8 byte order mark from the start of data.
func TrimBOM(data []byte) []byte { return bytes.TrimPrefix(data, bom) }

// LineCount is the number of lines of data, which NewLines(data).Count()
// gives too, without indexing them.
func LineCount(data []byte) int {
	data = TrimBOM(data)
	if len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

// NewLines indexes data, which may start with a UTF-8 byte order mark.
func NewLines(data []byte) Lines {
	data = TrimBOM(data)
	l := Lines{data: data}
	if len(data) == 0 {
		return l
	}
	l.starts = append(l.starts, 0)
	for i, b := range data {
		if b == '\n' && i+1 < len(data) {
			l.starts = append(l.starts, i+1)
		}
	}
	return l
}

// Count is the number of lines.
func (l Lines) Count() int { return len(l.starts) }

// Line returns line n, counted from 1, without its line end.
func (l Lines) Line(n int) ([]byte, bool) {
	if n < 1 || n > len(l.starts) {
		return nil, false
	}
	end := len(l.data)
	if n < len(l.starts) {
		end = l.starts[n]
	}
	line := bytes.TrimSuffix(l.data[l.starts[n-1]:end], []byte{'\n'})
	return bytes.TrimSuffix(line, []byte{'\r'}), true
}

// Cut shortens a line longer than ShowLine bytes at a character boundary and
// marks the cut.
func Cut(line []byte) []byte {
	if len(line) <= ShowLine {
		return line
	}
	n := ShowLine
	for n > 0 && !utf8.RuneStart(line[n]) {
		n--
	}
	return append(line[:n:n], CutMark...)
}

// Escape makes s safe for a terminal. Control characters, bidirectional
// overrides and bytes that are not UTF-8 are written as \x, \u or \r, \n and
// \t escapes. Tab is kept.
func Escape(s string) string {
	if !strings.ContainsFunc(s, needsEscape) && utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteString(hex(`\x`, uint32(s[i]), 2))
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\n':
			b.WriteString(`\n`)
		case needsEscape(r) && r < 0x80:
			b.WriteString(hex(`\x`, uint32(r), 2))
		case needsEscape(r):
			b.WriteString(hex(`\u`, uint32(r), 4))
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

func needsEscape(r rune) bool {
	switch {
	case r == '\t':
		return false
	case r < 0x20, r == 0x7f, r >= 0x80 && r < 0xa0:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x2028, r == 0x2029:
		return true
	}
	return false
}

func hex(prefix string, v uint32, width int) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(prefix)+width)
	out = append(out, prefix...)
	for shift := (width - 1) * 4; shift >= 0; shift -= 4 {
		out = append(out, digits[(v>>shift)&0xf])
	}
	return string(out)
}
