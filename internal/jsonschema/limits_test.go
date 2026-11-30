package jsonschema

import (
	"fmt"
	"strings"
	"testing"
)

func TestASchemaThatAppliesItselfToTheSameValueAgainIsRefused(t *testing.T) {
	for text, want := range map[string]string{
		`{"$defs":{"a":{"$ref":"#/$defs/a"}},"$ref":"#/$defs/a"}`: "#/$defs/a applies itself",
		`{"$defs":{"a":{"$ref":"#/$defs/a"}}}`:                    "#/$defs/a applies itself",
		`{"$defs":{"a":{"anyOf":[{"type":"string"},{"$ref":"#/$defs/b"}]},"b":{"oneOf":[{"$ref":"#/$defs/a"}]}}}`: "applies " +
			"itself to the same value again",
		`{"properties":{"x":{"$ref":"#/$defs/a"}},"$defs":{"a":{"oneOf":[{"$ref":"#/$defs/b"}]},"b":{"$ref":"#/$defs/a"}}}`: "applies " +
			"itself to the same value again",
		`{"$ref":"#/$defs/"}`: "only local #/$defs references",
	} {
		raw, err := Decode([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Compile(raw); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", text, err, want)
		}
	}
	// through a part of the value it is a tree, which ends with the value
	tree := mustCompile(t, `{"$defs":{"t":{"type":"object","properties":{"kids":{"type":"array","items":{"$ref":"#/$defs/t"}}},
		"additionalProperties":{"$ref":"#/$defs/t"},"propertyNames":{"$ref":"#/$defs/name"}},
		"name":{"anyOf":[{"$ref":"#/$defs/short"}]},"short":{"type":"string","maxLength":4}},"$ref":"#/$defs/t"}`)
	if err := check(t, tree, `{"kids":[{"kids":[]},{"more":{}}]}`); err != nil {
		t.Error(err)
	}
	if err := check(t, tree, `{"kids":[{"toolong":{}}]}`); err == nil {
		t.Error("a key past its schema passed")
	}
	if err := check(t, mustCompile(t, `true`), `1`); err != nil {
		t.Error(err)
	}
}

func TestACheckStopsAtItsLimitsAndFailsWhole(t *testing.T) {
	deep := func(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) }
	tree := mustCompile(t, `{"$defs":{"t":{"type":"array","items":{"$ref":"#/$defs/t"}}},"$ref":"#/$defs/t"}`)
	if err := check(t, tree, deep(validationDepth/2-1)); err != nil {
		t.Errorf("within the depth: %v", err)
	}
	err := check(t, tree, deep(validationDepth/2+1))
	if err == nil || !strings.Contains(err.Error(), "too complex to check") {
		t.Errorf("past the depth: %v", err)
	}
	// each anyOf checks the next twice, 2^30 steps, cut at the limit. The limit is reached in the oneOf's second option,
	// after its first matched: the check fails whole rather than say the value matched one option.
	defs := []string{`"a30":{}`}
	for i := range 30 {
		defs = append(defs, fmt.Sprintf(`"a%d":{"anyOf":[{"$ref":"#/$defs/a%d","const":0},{"$ref":"#/$defs/a%d"}]}`,
			i, i+1, i+1))
	}
	blowup := mustCompile(t, `{"$defs":{`+strings.Join(defs, ",")+`},"oneOf":[{"type":"string"},{"$ref":"#/$defs/a0"}]}`)
	want := fmt.Sprintf("too complex to check: more than %d schemas applied, or %d within each other",
		validationSteps, validationDepth)
	if err := check(t, blowup, `"x"`); err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
	if err := check(t, blowup, `0`); err != nil {
		t.Errorf("a value each first option takes is checked in a few steps: %v", err)
	}
}
