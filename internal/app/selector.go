package app

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/output"
)

type selectorKind int

const (
	selFile   selectorKind = iota // path
	selLine                       // path:line
	selRange                      // path:start-end and path:start+count
	selRegex                      // path:/regex/
	selSymbol                     // path#Symbol
	selName                       // Symbol
)

// selector is a parsed show argument.
type selector struct {
	raw    string
	kind   selectorKind
	target string // the file read, for every kind but selName
	start  int
	end    int
	re     *regexp.Regexp
	name   string
}

var numbers = regexp.MustCompile(`^(\d+)(?:([-+])(\d+))?$`)

// suffix reads what follows a ':' or '#'. ok is false when it is not a valid
// suffix for that separator.
func suffix(sep byte, s string) (sel selector, ok bool) {
	if sep == '#' {
		return selector{kind: selSymbol, name: s}, s != ""
	}
	if len(s) >= 3 && s[0] == '/' && s[len(s)-1] == '/' {
		re, err := regexp.Compile(s[1 : len(s)-1])
		return selector{kind: selRegex, re: re}, err == nil
	}
	m := numbers.FindStringSubmatch(s)
	if m == nil {
		return selector{}, false
	}
	first, err := strconv.Atoi(m[1])
	if err != nil || first < 1 {
		return selector{}, false
	}
	if m[2] == "" {
		return selector{kind: selLine, start: first, end: first}, true
	}
	second, err := strconv.Atoi(m[3])
	if err != nil {
		return selector{}, false
	}
	if m[2] == "-" {
		return selector{kind: selRange, start: first, end: second}, second >= first
	}
	if second < 1 || first > math.MaxInt-second {
		return selector{}, false
	}
	return selector{kind: selRange, start: first, end: first + second - 1}, true
}

func missing(err error) bool {
	var f *failure
	return errors.As(err, &f) && f.missing
}

// parseSelector splits raw at the first ':' or '#' where the part before it
// names a file and the part after it is a valid suffix. Without such a split,
// raw is a file, a directory (a usage error) or a symbol name. A path that is
// missing or hidden is one and the same error.
func (s *session) parseSelector(raw string) (selector, error) {
	var recoverable error
	for i := 1; i < len(raw); i++ {
		if raw[i] != ':' && raw[i] != '#' {
			continue
		}
		sel, ok := suffix(raw[i], raw[i+1:])
		if !ok {
			continue
		}
		arg := raw[:i]
		target, info, err := s.locate(arg)
		switch {
		case err != nil && !missing(err):
			return selector{}, err
		case err != nil:
			recoverable = cmpErr(recoverable, err)
		case info.IsDir():
			recoverable = cmpErr(recoverable, dirError(arg))
		default:
			sel.raw, sel.target = raw, target
			return sel, nil
		}
	}
	target, info, err := s.locate(raw)
	switch {
	case err == nil && info.IsDir():
		return selector{}, dirError(raw)
	case err == nil:
		return selector{raw: raw, kind: selFile, target: target}, nil
	case !missing(err):
		return selector{}, err
	case recoverable != nil:
		return selector{}, recoverable
	case strings.ContainsAny(raw, ":#"):
		return selector{}, usage("malformed selector %q", raw)
	}
	return selector{raw: raw, kind: selName, name: raw}, nil
}

func cmpErr(first, next error) error {
	if first != nil {
		return first
	}
	return next
}

func dirError(arg string) error {
	return usage("%q is a directory, use %s", arg, output.Command("outline", arg))
}
