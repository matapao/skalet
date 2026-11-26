package jsonschema

import (
	"strings"
	"testing"
)

func mustCompile(t *testing.T, text string) *Schema {
	t.Helper()
	raw, err := Decode([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	schema, err := Compile(raw)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func check(t *testing.T, schema *Schema, value string) error {
	t.Helper()
	decoded, err := Decode([]byte(value))
	if err != nil {
		t.Fatal(err)
	}
	return schema.Validate(decoded)
}

func TestObjectsAreStrictWhereTheSchemaSaysSo(t *testing.T) {
	schema := mustCompile(t, `{"type":"object","properties":{"id":{"type":"string","pattern":"^[a-z]+$"},
		"n":{"type":"integer","minimum":1,"maximum":3}},"required":["id"],"additionalProperties":false}`)
	for _, ok := range []string{`{"id":"abc"}`, `{"id":"abc","n":2}`, `{"id":"abc","n":2.0}`} {
		if err := check(t, schema, ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for value, want := range map[string]string{
		`{"n":1}`:                   "id · required",
		`{"id":"ABC"}`:              "id · invalid string",
		`{"id":"abc","n":4}`:        "n · too big",
		`{"id":"abc","n":1.5}`:      "n · expected integer",
		`{"id":"abc","extra":true}`: `unrecognized key: "extra"`,
		`[]`:                        "expected object, received array",
	} {
		err := check(t, schema, value)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", value, err, want)
		}
	}
}

func TestStringsCountCodePointsAndCanBeTrimmed(t *testing.T) {
	schema := mustCompile(t, `{"type":"string","minLength":1,"maxLength":3,"x-skalet-prepare":"trim"}`)
	for _, ok := range []string{`"abc"`, `"  ab  "`, `"æøå"`} {
		if err := check(t, schema, ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{`"   "`, `"abcd"`} {
		if check(t, schema, bad) == nil {
			t.Errorf("%s passed", bad)
		}
	}
}

func TestReferencesEnumsConstsAndCombinations(t *testing.T) {
	schema := mustCompile(t, `{"$defs":{"role":{"enum":["player","spectator"]}},"type":"object",
		"properties":{"role":{"$ref":"#/$defs/role"},"v":{"const":1},
		"to":{"anyOf":[{"enum":["all","host"]},{"type":"integer","minimum":1,"maximum":253}]},
		"one":{"oneOf":[{"type":"string"},{"type":"integer"}]}},"additionalProperties":false}`)
	for _, ok := range []string{`{"role":"player"}`, `{"v":1.0}`, `{"to":"host"}`, `{"to":7}`, `{"one":"x"}`} {
		if err := check(t, schema, ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{`{"role":"owner"}`, `{"v":2}`, `{"to":"seat"}`, `{"to":254}`, `{"one":true}`} {
		if check(t, schema, bad) == nil {
			t.Errorf("%s passed", bad)
		}
	}
}

func TestArraysAndObjectSizes(t *testing.T) {
	schema := mustCompile(t, `{"type":"object","properties":{"list":{"type":"array","items":{"type":"string"},
		"minItems":1,"maxItems":2}},"propertyNames":{"pattern":"^[a-z]+$"},"maxProperties":2}`)
	for _, bad := range []string{`{"list":[]}`, `{"list":["a","b","c"]}`, `{"list":[1]}`, `{"Bad":1}`, `{"a":1,"b":2,"c":3}`} {
		if check(t, schema, bad) == nil {
			t.Errorf("%s passed", bad)
		}
	}
}

func TestUnknownKeywordsRefuseTheSchema(t *testing.T) {
	raw, err := Decode([]byte(`{"type":"string","contentMediaType":"text/html"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(raw); err == nil {
		t.Fatal("a keyword the validator doesn't check was accepted")
	}
}

func TestDecodeRefusesTrailingData(t *testing.T) {
	for _, bad := range []string{`{} {}`, `{}]`, `1 2`} {
		if _, err := Decode([]byte(bad)); err == nil {
			t.Errorf("%s decoded", bad)
		}
	}
}

func TestTrimIsJavaScripts(t *testing.T) {
	if got := Trim("\ufeff a \u00a0"); got != "a" {
		t.Errorf("got %q", got)
	}
	if got := Trim("\u0085a"); got != "\u0085a" {
		t.Errorf("U+0085 is not white space in JavaScript, got %q", got)
	}
}

func TestNumbersPastFloat64EqualTheirOwnTextOnly(t *testing.T) {
	decode := func(text string) any {
		value, err := Decode([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	huge := decode(`{"n":1e400}`)
	if !Equal(huge, decode(`{"n":1e400}`)) || Equal(huge, decode(`{"n":1e401}`)) || Equal(huge, decode(`{"n":1}`)) {
		t.Fatal("1e400 is equal to itself alone")
	}
	if !Equal(decode(`1.0`), decode(`1`)) {
		t.Fatal("numbers within float64 compare by value")
	}
	// The validator still refuses such a number wherever it checks a number.
	if err := check(t, mustCompile(t, `{"enum":[1e400]}`), `1e400`); err == nil {
		t.Fatal("took a number past float64's range")
	}
}
