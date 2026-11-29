package jsonschema

import (
	"encoding/json"
	"os"
	"testing"
)

// The cases the SDK's validator is held to as well (sdk/test/schema.test.ts): each schema holds its valid values and
// refuses its invalid ones, and a refused schema doesn't compile.
func TestTheValidationCasesTheSDKSharesHold(t *testing.T) {
	data, err := os.ReadFile("../../schemas/testdata/validation.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			Schema  json.RawMessage   `json:"schema"`
			Valid   []json.RawMessage `json:"valid"`
			Invalid []json.RawMessage `json:"invalid"`
		} `json:"cases"`
		Refused []json.RawMessage `json:"refused"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	decode := func(raw json.RawMessage) any {
		value, err := Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	for _, c := range file.Cases {
		schema, err := Compile(decode(c.Schema))
		if err != nil {
			t.Fatalf("%s: %v", c.Schema, err)
		}
		for _, value := range c.Valid {
			if err := schema.Validate(decode(value)); err != nil {
				t.Errorf("%s refuses %s: %v", c.Schema, value, err)
			}
		}
		for _, value := range c.Invalid {
			if schema.Validate(decode(value)) == nil {
				t.Errorf("%s holds %s", c.Schema, value)
			}
		}
	}
	for _, raw := range file.Refused {
		if _, err := Compile(decode(raw)); err == nil {
			t.Errorf("%s compiled", raw)
		}
	}
}
