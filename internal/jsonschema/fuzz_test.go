package jsonschema

import (
	"bytes"
	"encoding/json"
	"testing"
)

// FuzzDecode holds Decode to JSON for whatever bytes come in: it takes exactly what encoding/json calls valid, and what
// it takes encodes again to the same text, numbers as they were written.
func FuzzDecode(f *testing.F) {
	for _, seed := range []string{`{"a":[1,2.50,-3e2,null,true]}`, `"æøå\u0000"`, `1e400`, `{} {}`, `[`, ` 7 `, `{"a":1,"a":2}`} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		value, err := Decode(data)
		if (err == nil) != json.Valid(data) {
			t.Fatalf("Decode says %v of %q, which encoding/json calls valid: %v", err, data, json.Valid(data))
		}
		if err != nil {
			return
		}
		text, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("%q decoded to a value that doesn't encode: %v", data, err)
		}
		again, err := Decode(text)
		if err != nil {
			t.Fatalf("%q encodes as %q, which doesn't decode: %v", data, text, err)
		}
		if retext, _ := json.Marshal(again); !bytes.Equal(retext, text) {
			t.Fatalf("%q, decoded and encoded twice, is %q, then %q", data, text, retext)
		}
	})
}

// schemasForFuzzing use every keyword the validator takes.
var schemasForFuzzing = []string{
	`true`,
	`false`,
	`{"type":"object","properties":{"id":{"type":"string","pattern":"^[a-z]+$","minLength":1,"maxLength":8},
		"n":{"type":"integer","minimum":1,"maximum":3},"tags":{"type":"array","items":{"enum":["a","b",1,null]},
		"minItems":1,"maxItems":3}},"required":["id"],"additionalProperties":false}`,
	`{"type":["string","null"],"x-skalet-prepare":"trim","minLength":1,"maxLength":3}`,
	`{"type":"number","exclusiveMinimum":0,"exclusiveMaximum":1}`,
	`{"type":"object","propertyNames":{"pattern":"^[a-z]{1,4}$"},"additionalProperties":{"$ref":"#/$defs/tree"},
		"minProperties":1,"maxProperties":4,"$defs":{"tree":{"anyOf":[{"type":"integer"},
		{"type":"array","items":{"$ref":"#/$defs/tree"}}]}}}`,
	`{"oneOf":[{"type":"string"},{"type":"number"},{"const":{"a":[1,2]}}],"anyOf":[{"maxLength":2},{"type":"number"},
		{"type":"object"}]}`,
}

// FuzzValidate holds the validator to itself for any value: it never panics, gives the same answer twice, and a value
// that matches exactly one of a schema's oneOf matches its anyOf of the same options.
func FuzzValidate(f *testing.F) {
	compiled := make([]*Schema, 0, len(schemasForFuzzing))
	for _, text := range schemasForFuzzing {
		raw, err := Decode([]byte(text))
		if err != nil {
			f.Fatal(err)
		}
		schema, err := Compile(raw)
		if err != nil {
			f.Fatal(text, err)
		}
		compiled = append(compiled, schema)
	}
	for _, seed := range []string{`{"id":"abc","n":2,"tags":["a",1]}`, `"  ab "`, `0.5`, `{"ab":[1,[2,[3]]]}`,
		`{"a":[1,2]}`, `[]`, `null`, `"x"`, `{"id":"ABC","extra":1}`} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		value, err := Decode(data)
		if err != nil {
			return
		}
		for i, schema := range compiled {
			first, second := schema.Validate(value), schema.Validate(value)
			if (first == nil) != (second == nil) || (first != nil && first.Error() != second.Error()) {
				t.Fatalf("schema %d says %v, then %v, of %q", i, first, second, data)
			}
			if len(schema.oneOf) == 0 {
				continue
			}
			matched := 0
			for _, option := range schema.oneOf {
				if option.Validate(value) == nil {
					matched++
				}
			}
			either := &Schema{anyOf: schema.oneOf, root: schema.root}
			if matched == 1 && either.Validate(value) != nil {
				t.Fatalf("schema %d: %q matches one of its oneOf, but not their anyOf", i, data)
			}
		}
		if compiled[0].Validate(value) != nil || compiled[1].Validate(value) == nil {
			t.Fatalf("true refused %q, or false took it", data)
		}
	})
}
