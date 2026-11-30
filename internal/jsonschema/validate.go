package jsonschema

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Failure is a validation error at a JSON location.
type Failure struct {
	Path    []string
	Message string
}

func (f *Failure) Error() string {
	if len(f.Path) == 0 {
		return f.Message
	}
	return strings.Join(f.Path, ".") + " · " + f.Message
}

func fails(path []string, format string, args ...any) *Failure {
	return &Failure{append([]string{}, path...), fmt.Sprintf(format, args...)}
}

func typeOf(value any) string {
	switch v := value.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case json.Number:
		if f, err := v.Float64(); err == nil && f == math.Trunc(f) && !math.IsInf(f, 0) {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "unknown"
}

// Equal compares decoded JSON values, numbers by value and objects whatever their key order. A number past float64's
// range (1e400) equals only the same text.
func Equal(a, b any) bool {
	an, aNumber := a.(json.Number)
	bn, bNumber := b.(json.Number)
	if aNumber || bNumber {
		if !aNumber || !bNumber {
			return false
		}
		af, aErr := an.Float64()
		bf, bErr := bn.Float64()
		if aErr != nil || bErr != nil {
			return aErr != nil && bErr != nil && an == bn
		}
		return af == bf
	}
	switch av := a.(type) {
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !Equal(av[i], bv[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for key, value := range av {
			other, ok := bv[key]
			if !ok || !Equal(value, other) {
				return false
			}
		}
		return true
	}
	return a == b
}

// The limits of checking one value, each with its reason. The SDK's validator (sdk/src/schema.ts) counts the same way,
// to the same limits.
const (
	// validationSteps bounds the schemas applied to a value and its parts, each one a step. A tool's input, within
	// apps.ToolInputMax, holds at most about half a million values, each checked by a schema or a few; anyOf and oneOf
	// within each other can multiply that without end, and a schema that needs more steps than this is one no input is
	// held to.
	validationSteps = 1 << 22
	// validationDepth bounds how deep schemas apply within each other at once: a reference, an option of anyOf or oneOf,
	// a property's or an item's schema each one deeper. A tool's input nested a few hundred deep is no agent's, and the
	// stack stays small.
	validationDepth = 1024
)

// walk is one value's check as it goes: the steps taken, how deep it is now, and whether it went past either limit.
type walk struct {
	steps, depth int
	over         bool
}

// Validate checks a value decoded by Decode and returns the first failure as a *Failure. A check that goes past its
// limits fails whole, whatever it found before.
func (s *Schema) Validate(value any) error {
	w := walk{}
	err := s.validate(&w, value, nil)
	if w.over {
		return fails(nil, "too complex to check: more than %d schemas applied, or %d within each other",
			validationSteps, validationDepth)
	}
	if err != nil {
		return err
	}
	return nil
}

func (s *Schema) validate(w *walk, value any, path []string) *Failure {
	w.steps++
	if w.over || w.steps > validationSteps || w.depth >= validationDepth {
		w.over = true
		return fails(path, "too complex to check")
	}
	w.depth++
	defer func() { w.depth-- }()
	if s.none {
		return fails(path, "not allowed")
	}
	if s.any {
		return nil
	}
	if s.ref != "" {
		target := s.root.defs[s.ref]
		if target == nil {
			return fails(path, "unknown reference %s", s.ref)
		}
		if err := target.validate(w, value, path); err != nil {
			return err
		}
	}
	if err := s.validateKind(value, path); err != nil {
		return err
	}
	switch v := value.(type) {
	case string:
		return s.validateString(w, v, path)
	case json.Number:
		return s.validateNumber(w, v, path)
	case []any:
		return s.validateArray(w, v, path)
	case map[string]any:
		if err := s.validateObject(w, v, path); err != nil {
			return err
		}
	}
	return s.validateCombinations(w, value, path)
}

func (s *Schema) validateKind(value any, path []string) *Failure {
	kind := typeOf(value)
	if len(s.types) > 0 {
		matched := false
		for _, name := range s.types {
			matched = matched || name == kind || (name == "number" && kind == "integer")
		}
		if !matched {
			return fails(path, "expected %s, received %s", strings.Join(s.types, " or "), kind)
		}
	}
	if s.constant != nil && !Equal(*s.constant, value) {
		return fails(path, "invalid value")
	}
	if s.enum != nil {
		found := false
		for _, option := range s.enum {
			found = found || Equal(option, value)
		}
		if !found {
			return fails(path, "invalid option")
		}
	}
	return nil
}

func (s *Schema) validateString(w *walk, v string, path []string) *Failure {
	if s.trim {
		v = Trim(v)
	}
	// Count code points only when the byte length can't decide: a string has at most as many code points as bytes,
	// and at least a quarter as many.
	if s.minLength != nil && len(v) < 4*(*s.minLength) && utf8.RuneCountInString(v) < *s.minLength {
		return fails(path, "too small: expected at least %d characters", *s.minLength)
	}
	if s.maxLength != nil && len(v) > *s.maxLength && utf8.RuneCountInString(v) > *s.maxLength {
		return fails(path, "too big: expected at most %d characters", *s.maxLength)
	}
	if s.pattern != nil && !s.pattern.MatchString(v) {
		return fails(path, "invalid string: must match pattern %s", s.pattern)
	}
	return s.validateCombinations(w, v, path)
}

func (s *Schema) validateNumber(w *walk, v json.Number, path []string) *Failure {
	f, err := v.Float64()
	if err != nil {
		return fails(path, "invalid number")
	}
	if (s.minimum != nil && f < *s.minimum) || (s.exclusiveMinimum != nil && f <= *s.exclusiveMinimum) {
		return fails(path, "too small")
	}
	if (s.maximum != nil && f > *s.maximum) || (s.exclusiveMaximum != nil && f >= *s.exclusiveMaximum) {
		return fails(path, "too big")
	}
	return s.validateCombinations(w, v, path)
}

func (s *Schema) validateArray(w *walk, v []any, path []string) *Failure {
	if s.minItems != nil && len(v) < *s.minItems {
		return fails(path, "too small: expected at least %d items", *s.minItems)
	}
	if s.maxItems != nil && len(v) > *s.maxItems {
		return fails(path, "too big: expected at most %d items", *s.maxItems)
	}
	if s.items != nil {
		for i, item := range v {
			if err := s.items.validate(w, item, append(path, strconv.Itoa(i))); err != nil {
				return err
			}
		}
	}
	return s.validateCombinations(w, v, path)
}

func (s *Schema) validateObject(w *walk, v map[string]any, path []string) *Failure {
	if s.minProperties != nil && len(v) < *s.minProperties {
		return fails(path, "too small: expected at least %d properties", *s.minProperties)
	}
	if s.maxProperties != nil && len(v) > *s.maxProperties {
		return fails(path, "too big: expected at most %d properties", *s.maxProperties)
	}
	for _, name := range s.required {
		if _, ok := v[name]; !ok {
			return fails(append(path, name), "required")
		}
	}
	for _, key := range slices.Sorted(maps.Keys(v)) {
		if s.propertyNames != nil {
			if err := s.propertyNames.validate(w, key, append(path, key)); err != nil {
				return err
			}
		}
		if child, ok := s.properties[key]; ok {
			if err := child.validate(w, v[key], append(path, key)); err != nil {
				return err
			}
		} else if s.additional != nil {
			if s.additional.none {
				return fails(path, "unrecognized key: %q", key)
			}
			if err := s.additional.validate(w, v[key], append(path, key)); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateCombinations runs anyOf and oneOf once the value's own checks pass. A string, number or array returns from
// its own check through here; an object reaches it from validate.
func (s *Schema) validateCombinations(w *walk, value any, path []string) *Failure {
	if len(s.anyOf) > 0 {
		var first *Failure
		for _, option := range s.anyOf {
			err := option.validate(w, value, path)
			if err == nil {
				first = nil
				break
			}
			if first == nil {
				first = err
			}
		}
		if first != nil {
			return first
		}
	}
	if len(s.oneOf) > 0 {
		matches := 0
		var closest *Failure
		for _, option := range s.oneOf {
			if err := option.validate(w, value, path); err == nil {
				matches++
			} else if closest == nil || len(err.Path) > len(closest.Path) {
				closest = err // the branch that got furthest explains the failure best
			}
		}
		if matches == 0 {
			return closest
		}
		if matches > 1 {
			return fails(path, "matches more than one option")
		}
	}
	return nil
}
