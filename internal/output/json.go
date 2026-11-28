package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
)

// Schema names the JSON format.
const Schema = "explore/1"

// Error codes of an error document.
const (
	CodeUsage    = "usage"
	CodeRoot     = "root"
	CodePath     = "path"
	CodePlugin   = "plugin"
	CodeInternal = "internal"
)

// Input echoes what a call was asked.
type Input struct {
	Query     string         `json:"query,omitempty"`
	Selectors []string       `json:"selectors,omitempty"`
	Scope     []string       `json:"scope,omitempty"`
	Flags     map[string]any `json:"flags"`
}

// Omitted describes the tail of the results a budget cut.
type Omitted struct {
	Count int      `json:"count"`
	Refs  []string `json:"refs"`
	Next  string   `json:"next"`
}

// Skipped counts files that could not be searched, by reason. A reason with no
// files is left out.
type Skipped struct {
	Size      int `json:"size,omitempty"`
	LongLines int `json:"long-lines,omitempty"`
	Encoding  int `json:"encoding,omitempty"`
	Parse     int `json:"parse,omitempty"`
}

// NotSearched counts explicit-only paths a call left out. A class with no
// paths is left out.
type NotSearched struct {
	Ignored    int `json:"ignored,omitempty"`
	Dependency int `json:"dependency,omitempty"`
	NestedRepo int `json:"nested-repo,omitempty"`
}

// Coverage is what a call scanned and skipped. Truncated is left out unless the
// walk stopped at the file cap.
type Coverage struct {
	Scanned     int         `json:"scanned"`
	Skipped     Skipped     `json:"skipped"`
	NotSearched NotSearched `json:"notSearched"`
	Truncated   bool        `json:"truncated,omitempty"`
}

type count struct {
	name string
	n    int
}

func (c Coverage) skippedReasons() []count {
	return nonZero(count{"size", c.Skipped.Size}, count{"long-lines", c.Skipped.LongLines},
		count{"encoding", c.Skipped.Encoding}, count{"parse", c.Skipped.Parse})
}

func (c Coverage) notSearchedClasses() []string {
	var names []string
	for _, r := range nonZero(count{"ignored", c.NotSearched.Ignored}, count{"dependency", c.NotSearched.Dependency},
		count{"nested-repo", c.NotSearched.NestedRepo}) {
		names = append(names, r.name)
	}
	return names
}

func nonZero(counts ...count) []count {
	var out []count
	for _, c := range counts {
		if c.n > 0 {
			out = append(out, c)
		}
	}
	return out
}

// Doc is the JSON document of one call.
type Doc struct {
	Command  string
	Input    Input
	Results  []json.RawMessage
	Omitted  *Omitted
	Coverage Coverage
	// Limit is the budget in tokens.
	Limit int
}

// Overhead is the size in bytes of the document without results. The budget
// digits are taken at their widest, so it never underestimates.
func (d Doc) Overhead() (int, error) {
	d.Results = nil
	b, err := d.render(d.Limit)
	return len(b), err
}

// Marshal writes the document. Its budget.used is the estimate of the
// document itself, which has to settle because the number is part of the
// document.
func (d Doc) Marshal() ([]byte, error) {
	used := 0
	for range 8 {
		b, err := d.render(used)
		if err != nil {
			return nil, err
		}
		if t := Tokens(len(b)); t != used {
			used = t
			continue
		}
		return b, nil
	}
	return nil, errors.New("budget used does not settle")
}

func (d Doc) render(used int) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`{"schema":"` + Schema + `","command":`)
	if err := encode(&b, d.Command); err != nil {
		return nil, err
	}
	b.WriteString(`,"input":`)
	if err := encode(&b, d.Input); err != nil {
		return nil, err
	}
	b.WriteString(`,"results":[`)
	for i, r := range d.Results {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(r)
	}
	b.WriteByte(']')
	if d.Omitted != nil {
		o := *d.Omitted
		if o.Refs == nil {
			o.Refs = []string{}
		}
		b.WriteString(`,"omitted":`)
		if err := encode(&b, o); err != nil {
			return nil, err
		}
	}
	b.WriteString(`,"coverage":`)
	if err := encode(&b, d.Coverage); err != nil {
		return nil, err
	}
	b.WriteString(`,"budget":{"limit":` + strconv.Itoa(d.Limit) + `,"used":` + strconv.Itoa(used) + "}}\n")
	return b.Bytes(), nil
}

// Report is the JSON document of a command whose results have no budget or
// coverage, such as cache.
func Report(command string, input Input, results ...any) ([]byte, error) {
	var b bytes.Buffer
	err := encode(&b, struct {
		Schema  string `json:"schema"`
		Command string `json:"command"`
		Input   Input  `json:"input"`
		Results []any  `json:"results"`
	}{Schema, command, input, results})
	b.WriteByte('\n')
	return b.Bytes(), err
}

// Raw marshals v as compact JSON, for a result of a document.
func Raw(v any) (json.RawMessage, error) {
	var b bytes.Buffer
	if err := encode(&b, v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// String returns s as a JSON string, the way a document writes it.
func String(s string) string {
	b, _ := Raw(s)
	return string(b)
}

// encode writes v as compact JSON without a trailing newline and without HTML
// escaping, so file content is written as it is.
func encode(b *bytes.Buffer, v any) error {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	b.Truncate(b.Len() - 1)
	return nil
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ErrorDocument is what stdout holds on exit 2 with --json.
func ErrorDocument(code, message string) []byte {
	b, _ := Raw(struct {
		Schema string    `json:"schema"`
		Error  errorBody `json:"error"`
	}{Schema, errorBody{code, message}})
	return append(b, '\n')
}
