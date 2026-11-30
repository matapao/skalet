// Package jsonschema validates JSON against the JSON Schemas in schemas/, with the standard library only. It takes
// the subset of draft 2020-12 that Skalet's schemas use, and refuses any other keyword when a schema loads, so a schema
// can never mean more than this validator checks.
package jsonschema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
)

// Schema is a compiled schema.
type Schema struct {
	any                  bool // true schema or {}
	none                 bool // false schema
	types                []string
	properties           map[string]*Schema
	required             []string
	additional           *Schema // nil: any additional property allowed
	propertyNames        *Schema
	items                *Schema
	minItems, maxItems   *int
	minLength, maxLength *int
	minProperties        *int
	maxProperties        *int
	trim                 bool // x-skalet-prepare: "trim", as JavaScript's trim, before the string checks
	pattern              *regexp.Regexp
	enum                 []any
	constant             *any
	minimum, maximum     *float64
	exclusiveMinimum     *float64
	exclusiveMaximum     *float64
	oneOf, anyOf         []*Schema
	ref                  string
	defs                 map[string]*Schema
	root                 *Schema
}

// ignored keywords are annotations: they never change validity.
var ignored = map[string]bool{"$schema": true, "$id": true, "$comment": true, "default": true, "format": true,
	"description": true, "title": true, "examples": true}

// Compile compiles a schema decoded by Decode. A schema in which some schema applies itself to the same value again
// is refused (progresses): a check of a value against it would never end.
func Compile(raw any) (*Schema, error) {
	s, err := compile(raw, nil)
	if err != nil {
		return nil, err
	}
	if err := s.progresses(); err != nil {
		return nil, err
	}
	return s, nil
}

// step is one schema a schema applies to the very value it checks, and the reference that leads there, if one does.
type step struct {
	to  *Schema
	ref string
}

// inPlace are the schemas s applies to the very value it checks: each option of anyOf and oneOf, and its reference's.
func (s *Schema) inPlace() []step {
	next := make([]step, 0, len(s.anyOf)+len(s.oneOf)+1)
	for _, option := range slices.Concat(s.anyOf, s.oneOf) {
		next = append(next, step{to: option})
	}
	if s.ref == "" || s.root == nil { // a boolean schema at the root has no root of its own, and no reference
		return next
	}
	if target := s.root.defs[s.ref]; target != nil {
		next = append(next, step{to: target, ref: s.ref})
	}
	return next
}

// parts are every schema s holds, whatever it applies them to, in the order of their keys.
func (s *Schema) parts() []*Schema {
	parts := slices.Concat(s.anyOf, s.oneOf)
	for _, named := range []map[string]*Schema{s.properties, s.defs} {
		for _, key := range slices.Sorted(maps.Keys(named)) {
			parts = append(parts, named[key])
		}
	}
	for _, sub := range []*Schema{s.additional, s.propertyNames, s.items} {
		if sub != nil {
			parts = append(parts, sub)
		}
	}
	return parts
}

// progresses says why root can't be checked to an end: some schema in it applies itself to the same value again
// through $ref, anyOf and oneOf alone. One that reaches itself only through a property's, an item's or a key's schema
// checks a part of the value each time, which ends with the value.
func (s *Schema) progresses() error {
	const open, closed = 1, 2
	state := map[*Schema]int{}
	var visit func(at step) error
	visit = func(at step) error {
		switch state[at.to] {
		case open:
			if at.ref == "" {
				return errors.New("anyOf, oneOf: an option applies its own schema to the same value again, so no " +
					"check of it would end")
			}
			return fmt.Errorf("$ref: #/$defs/%s applies itself to the same value again, through $ref, anyOf and "+
				"oneOf alone, so no check of it would end", at.ref)
		case closed:
			return nil
		}
		state[at.to] = open
		for _, next := range at.to.inPlace() {
			if err := visit(next); err != nil {
				return err
			}
		}
		state[at.to] = closed
		return nil
	}
	var every func(*Schema) error
	every = func(s *Schema) error {
		if err := visit(step{to: s}); err != nil {
			return err
		}
		for _, part := range s.parts() {
			if err := every(part); err != nil {
				return err
			}
		}
		return nil
	}
	return every(s)
}

func compile(raw any, root *Schema) (*Schema, error) {
	switch value := raw.(type) {
	case bool:
		return &Schema{any: value, none: !value, root: root}, nil
	case map[string]any:
		s := &Schema{root: root}
		if root == nil {
			s.root = s
		}
		if len(value) == 0 {
			s.any = true
			return s, nil
		}
		for _, key := range slices.Sorted(maps.Keys(value)) {
			if err := s.keyword(key, value[key]); err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
		}
		return s, nil
	}
	return nil, errors.New("a schema must be an object or a boolean")
}

func number(raw any) (float64, error) {
	n, ok := raw.(json.Number)
	if !ok {
		return 0, errors.New("expected a number")
	}
	return n.Float64()
}

func count(raw any) (*int, error) {
	f, err := number(raw)
	if err != nil || f < 0 || f != math.Trunc(f) {
		return nil, errors.New("expected a non-negative integer")
	}
	n := int(f)
	return &n, nil
}

func bound(raw any) (*float64, error) {
	f, err := number(raw)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (s *Schema) sub(raw any) (*Schema, error) { return compile(raw, s.root) }

// subs compiles a map of named schemas (properties, $defs).
func (s *Schema) subs(raw any) (map[string]*Schema, error) {
	fields, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("expected an object")
	}
	compiled := make(map[string]*Schema, len(fields))
	for name, raw := range fields {
		child, err := s.sub(raw)
		if err != nil {
			return nil, err
		}
		compiled[name] = child
	}
	return compiled, nil
}

// list compiles a list of schemas (oneOf, anyOf).
func (s *Schema) list(raw any) ([]*Schema, error) {
	items, ok := raw.([]any)
	if !ok {
		return nil, errors.New("expected a list of schemas")
	}
	compiled := make([]*Schema, 0, len(items))
	for _, item := range items {
		child, err := s.sub(item)
		if err != nil {
			return nil, err
		}
		compiled = append(compiled, child)
	}
	return compiled, nil
}

func names(raw any) ([]string, error) {
	list, ok := raw.([]any)
	if !ok {
		return nil, errors.New("expected a list")
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		name, ok := item.(string)
		if !ok {
			return nil, errors.New("expected names")
		}
		out = append(out, name)
	}
	return out, nil
}

func (s *Schema) keyword(key string, raw any) error {
	var err error
	switch key {
	case "type":
		if name, ok := raw.(string); ok {
			s.types = []string{name}
		} else {
			s.types, err = names(raw)
		}
	case "properties":
		s.properties, err = s.subs(raw)
	case "required":
		s.required, err = names(raw)
	case "additionalProperties":
		s.additional, err = s.sub(raw)
	case "propertyNames":
		s.propertyNames, err = s.sub(raw)
	case "items":
		s.items, err = s.sub(raw)
	case "minItems":
		s.minItems, err = count(raw)
	case "maxItems":
		s.maxItems, err = count(raw)
	case "minLength":
		s.minLength, err = count(raw)
	case "maxLength":
		s.maxLength, err = count(raw)
	case "minProperties":
		s.minProperties, err = count(raw)
	case "maxProperties":
		s.maxProperties, err = count(raw)
	case "pattern":
		text, ok := raw.(string)
		if !ok {
			return errors.New("expected a pattern")
		}
		s.pattern, err = regexp.Compile(text)
	case "x-skalet-prepare":
		if raw != "trim" {
			return errors.New("expected trim")
		}
		s.trim = true
	case "enum":
		list, ok := raw.([]any)
		if !ok {
			return errors.New("expected a list")
		}
		s.enum = list
	case "const":
		value := raw
		s.constant = &value
	case "minimum":
		s.minimum, err = bound(raw)
	case "maximum":
		s.maximum, err = bound(raw)
	case "exclusiveMinimum":
		s.exclusiveMinimum, err = bound(raw)
	case "exclusiveMaximum":
		s.exclusiveMaximum, err = bound(raw)
	case "oneOf":
		s.oneOf, err = s.list(raw)
	case "anyOf":
		s.anyOf, err = s.list(raw)
	case "$ref":
		text, ok := raw.(string)
		if !ok || !strings.HasPrefix(text, "#/$defs/") || text == "#/$defs/" {
			return errors.New("only local #/$defs references are supported")
		}
		s.ref = strings.TrimPrefix(text, "#/$defs/")
	case "$defs":
		s.defs, err = s.subs(raw)
	default:
		if !ignored[key] {
			return errors.New("unsupported keyword")
		}
	}
	return err
}

// Decode parses JSON the way the validator expects: numbers stay exact (json.Number), and data after the value is an
// error.
func Decode(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	// More() reports false before a stray } or ], so ask for the next token.
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after the JSON value")
	}
	return value, nil
}

// Trim is JavaScript's String.prototype.trim. Its white space differs from unicode.IsSpace: U+FEFF is white space and
// U+0085 is not.
func Trim(s string) string { return strings.TrimFunc(s, jsSpace) }

func jsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}
