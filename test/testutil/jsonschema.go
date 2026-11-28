// Package testutil holds helpers shared by explore's tests.
package testutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

// Schema validates JSON documents against the subset of JSON Schema that
// explore's schema uses: $ref into $defs, type, const, enum, properties,
// required, items, oneOf, minimum and pattern. A keyword outside the subset is
// an error, so a schema never passes by being ignored.
type Schema struct {
	root map[string]any
}

// CompileSchema parses a schema document.
func CompileSchema(data []byte) (*Schema, error) {
	v, err := decode(data)
	if err != nil {
		return nil, err
	}
	root, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("schema is not an object")
	}
	return &Schema{root: root}, nil
}

// Validate checks doc against the schema. Properties that the schema does not
// list are errors, so a misspelled field in explore's output fails the test.
func (s *Schema) Validate(doc []byte) error {
	v, err := decode(doc)
	if err != nil {
		return err
	}
	return s.check(s.root, v, "$")
}

func decode(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("more than one JSON value")
	}
	return v, nil
}

var annotations = []string{"$schema", "$id", "$defs", "title", "description"}

func (s *Schema) check(schema map[string]any, v any, at string) error {
	for name, arg := range schema {
		var err error
		switch name {
		case "$ref":
			err = s.ref(arg, v, at)
		case "type":
			err = checkType(arg, v)
		case "const":
			if !equal(arg, v) {
				err = fmt.Errorf("must be %v", arg)
			}
		case "enum":
			if !slices.ContainsFunc(arg.([]any), func(c any) bool { return equal(c, v) }) {
				err = fmt.Errorf("must be one of %v", arg)
			}
		case "properties", "required":
			// Handled together below.
		case "items":
			err = s.items(arg.(map[string]any), v, at)
		case "oneOf":
			err = s.oneOf(arg.([]any), v, at)
		case "minimum":
			if n, ok := v.(json.Number); ok {
				f, _ := n.Float64()
				if min, _ := arg.(json.Number).Float64(); f < min {
					err = fmt.Errorf("must be at least %v", arg)
				}
			}
		case "maximum":
			if n, ok := v.(json.Number); ok {
				f, _ := n.Float64()
				if max, _ := arg.(json.Number).Float64(); f > max {
					err = fmt.Errorf("must be at most %v", arg)
				}
			}
		case "pattern":
			if str, ok := v.(string); ok && !regexp.MustCompile(arg.(string)).MatchString(str) {
				err = fmt.Errorf("must match %s", arg)
			}
		default:
			if !slices.Contains(annotations, name) {
				err = fmt.Errorf("schema keyword %q is not supported by the validator", name)
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", at, err)
		}
	}
	if obj, ok := v.(map[string]any); ok {
		return s.object(schema, obj, at)
	}
	return nil
}

func (s *Schema) ref(arg, v any, at string) error {
	name, ok := strings.CutPrefix(arg.(string), "#/$defs/")
	if !ok {
		return fmt.Errorf("unsupported $ref %q", arg)
	}
	defs, _ := s.root["$defs"].(map[string]any)
	target, ok := defs[name].(map[string]any)
	if !ok {
		return fmt.Errorf("unknown $ref %q", arg)
	}
	return s.check(target, v, at)
}

func (s *Schema) items(schema map[string]any, v any, at string) error {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	for i, item := range arr {
		if err := s.check(schema, item, fmt.Sprintf("%s[%d]", at, i)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Schema) oneOf(options []any, v any, at string) error {
	matches := 0
	var last error
	for _, o := range options {
		if err := s.check(o.(map[string]any), v, at); err != nil {
			last = err
			continue
		}
		matches++
	}
	if matches != 1 {
		return fmt.Errorf("matches %d of %d alternatives (last: %v)", matches, len(options), last)
	}
	return nil
}

// object checks required and properties, and rejects what neither lists.
func (s *Schema) object(schema map[string]any, obj map[string]any, at string) error {
	if _, typed := schema["properties"]; !typed && schema["required"] == nil {
		return nil
	}
	props, _ := schema["properties"].(map[string]any)
	if req, ok := schema["required"].([]any); ok {
		for _, r := range req {
			if _, ok := obj[r.(string)]; !ok {
				return fmt.Errorf("%s: missing %q", at, r)
			}
		}
	}
	if props == nil {
		return nil
	}
	for _, name := range sortedKeys(obj) {
		sub, ok := props[name].(map[string]any)
		if !ok {
			return fmt.Errorf("%s: unexpected property %q", at, name)
		}
		if err := s.check(sub, obj[name], at+"."+name); err != nil {
			return err
		}
	}
	return nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func checkType(arg, v any) error {
	types, ok := arg.([]any)
	if !ok {
		types = []any{arg}
	}
	for _, t := range types {
		if hasType(t.(string), v) {
			return nil
		}
	}
	return fmt.Errorf("must be of type %v", arg)
}

func hasType(t string, v any) bool {
	switch t {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "null":
		return v == nil
	case "number":
		_, ok := v.(json.Number)
		return ok
	case "integer":
		n, ok := v.(json.Number)
		if !ok {
			return false
		}
		f, err := n.Float64()
		return err == nil && f == math.Trunc(f)
	}
	return false
}

func equal(a, b any) bool {
	an, aok := a.(json.Number)
	bn, bok := b.(json.Number)
	if aok && bok {
		af, _ := an.Float64()
		bf, _ := bn.Float64()
		return af == bf
	}
	return a == b
}
