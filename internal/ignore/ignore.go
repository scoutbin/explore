// Package ignore matches paths against gitignore rules.
package ignore

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

const maxFile = 1 << 20

// Rules are the patterns of one ignore file. They apply to paths below the
// directory the file lives in.
type Rules struct {
	base     []string
	patterns []pattern
}

type pattern struct {
	negate  bool
	dirOnly bool
	segs    []segment
}

// Parse compiles the content of an ignore file that lives in the directory base,
// a slash-separated path relative to the root ("" for the root). Blank lines,
// comments and patterns git rejects are dropped.
func Parse(base string, data []byte) *Rules {
	r := &Rules{base: split(base)}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	for line := range strings.SplitSeq(string(data), "\n") {
		if p, ok := compile(strings.TrimSuffix(line, "\r")); ok {
			r.patterns = append(r.patterns, p)
		}
	}
	return r
}

// Load reads and parses the ignore file at path. A missing file has no rules,
// and neither has one below a directory that is a file.
// A file that is not a regular file (a symlink, for instance) or is over 1 MiB is
// an error, so a caller never silently drops rules it was meant to apply.
func Load(path, base string) (*Rules, error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return &Rules{base: split(base)}, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFile {
		return nil, fmt.Errorf("%s is larger than 1 MiB", path)
	}
	return Parse(base, data), nil
}

// Ignored reports whether the rules of this one file ignore rel, which is
// relative to the root. A path below an ignored directory is ignored.
func (r *Rules) Ignored(rel string, isDir bool) bool {
	return Stack{r}.Ignored(rel, isDir)
}

// Stack is a list of rules ordered from lowest to highest precedence: git's
// info/exclude first, then the ignore files from the root down to the deepest
// directory. The last matching pattern of the highest rules wins.
type Stack []*Rules

// Match reports whether rel is ignored by a pattern that matches rel itself.
// Callers that walk top-down and skip ignored directories need nothing more.
func (s Stack) Match(rel string, isDir bool) bool {
	return s.decide(split(rel), isDir)
}

// Ignored is Match plus the rule that a path below an ignored directory is
// ignored, which no pattern can undo.
func (s Stack) Ignored(rel string, isDir bool) bool {
	segs := split(rel)
	for i := 1; i < len(segs); i++ {
		if s.decide(segs[:i], true) {
			return true
		}
	}
	return s.decide(segs, isDir)
}

func (s Stack) decide(segs []string, isDir bool) bool {
	for i := len(s) - 1; i >= 0; i-- {
		if ignored, matched := s[i].decide(segs, isDir); matched {
			return ignored
		}
	}
	return false
}

func (r *Rules) decide(segs []string, isDir bool) (ignored, matched bool) {
	if len(segs) <= len(r.base) {
		return false, false
	}
	for i, b := range r.base {
		if segs[i] != b {
			return false, false
		}
	}
	segs = segs[len(r.base):]
	for i := len(r.patterns) - 1; i >= 0; i-- {
		p := r.patterns[i]
		if (!p.dirOnly || isDir) && matchPath(p.segs, segs) {
			return !p.negate, true
		}
	}
	return false, false
}

func split(rel string) []string {
	return strings.FieldsFunc(rel, func(r rune) bool { return r == '/' })
}

func compile(line string) (pattern, bool) {
	line = trimTrailingSpaces(line)
	if line == "" || line[0] == '#' {
		return pattern{}, false
	}
	var p pattern
	if line[0] == '!' {
		p.negate = true
		line = line[1:]
	}
	if rest, ok := strings.CutSuffix(line, "/"); ok {
		p.dirOnly = true
		line = rest
	}
	if line == "" {
		return pattern{}, false
	}
	anchored := strings.Contains(line, "/")
	parts := split(line)
	if len(parts) == 0 {
		return pattern{}, false
	}
	if !anchored {
		parts = append([]string{"**"}, parts...)
	}
	// A trailing ** matches what is inside a directory, never the directory itself.
	if parts[len(parts)-1] == "**" {
		parts = append(parts[:len(parts)-1], "*", "**")
	}
	for _, part := range parts {
		s, ok := compileSegment(part)
		if !ok {
			return pattern{}, false
		}
		p.segs = append(p.segs, s)
	}
	return p, true
}

// trimTrailingSpaces removes trailing spaces unless the last one is escaped.
func trimTrailingSpaces(line string) string {
	trimmed := strings.TrimRight(line, " ")
	if len(trimmed) == len(line) {
		return line
	}
	backslashes := len(trimmed) - len(strings.TrimRight(trimmed, `\`))
	if backslashes%2 == 1 {
		return trimmed + " "
	}
	return trimmed
}

// matchPath matches the pattern segments against the path segments, where a **
// segment matches zero or more segments. Only the last ** needs backtracking,
// so the cost stays linear in the product of both lengths.
func matchPath(pat []segment, segs []string) bool {
	p, s := 0, 0
	starP, starS := -1, 0
	for s < len(segs) {
		switch {
		case p < len(pat) && pat[p].any:
			starP, starS = p, s
			p++
		case p < len(pat) && pat[p].match(segs[s]):
			p++
			s++
		case starP >= 0:
			starS++
			s, p = starS, starP+1
		default:
			return false
		}
	}
	for p < len(pat) && pat[p].any {
		p++
	}
	return p == len(pat)
}
