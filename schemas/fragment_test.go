package schemas

import (
	"strings"
	"testing"

	"skalet.app/skalet/internal/jsonschema"
)

func decoded(t *testing.T, text string) any {
	t.Helper()
	value, err := jsonschema.Decode([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// A part's fragment adds its keys where it says, and never one that is there already, nor to a schema no build part
// has, nor where there is no object to add to.
func TestAFragmentAddsItsKeysOnly(t *testing.T) {
	raws := map[string]any{
		"shared": decoded(t, `{"type":"object","properties":{"a":{}},"$defs":{},`+
			`"oneOf":[{"type":"object","properties":{}}]}`),
	}
	add := func(at string, keys map[string]any) error {
		return extend(raws, fragment{name: "x.part.json", extends: "shared", at: at, add: keys})
	}
	if err := add("/properties", map[string]any{"b": map[string]any{"type": "boolean"}}); err != nil {
		t.Fatal(err)
	}
	if err := add("/oneOf/0/properties", map[string]any{"c": map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if err := add("/$defs", map[string]any{"d": map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	shared, _ := raws["shared"].(map[string]any)
	root, _ := shared["properties"].(map[string]any)
	if root["b"] == nil {
		t.Fatal("b wasn't added:", root)
	}
	for _, c := range []struct {
		at, key, says string
	}{
		{"/properties", "a", "has \"a\" already"},
		{"/oneOf/3/properties", "e", "no item 3"},
		{"/type", "e", "not an object schema"},
		{"/oneOf/x", "e", "no item x"},
	} {
		if err := add(c.at, map[string]any{c.key: map[string]any{}}); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("at %q: %v", c.at, err)
		}
	}
	err := extend(raws, fragment{name: "y.part.json", extends: "absent", at: "/properties", add: map[string]any{"z": true}})
	if err == nil || !strings.Contains(err.Error(), "no build part has") {
		t.Error(err)
	}
	for _, text := range []string{`{"add":{"a":{}},"at":"/properties"}`, `{"extends":"shared","add":{"a":{}}}`,
		`{"extends":"shared","at":"/properties"}`} {
		if _, err := fragmentOf("z.part.json", decoded(t, text)); err == nil {
			t.Errorf("%s was taken", text)
		}
	}
}

// Source is a schema as this build has it: its parts' fragments in it.
func TestSourceIsTheSchemaWithItsParts(t *testing.T) {
	data, err := Source("settings-update")
	if err != nil || !strings.Contains(string(data), `"suggestions"`) {
		t.Fatal(string(data), err)
	}
	if _, err := Source("nope"); err == nil {
		t.Fatal("an unknown schema had a source")
	}
}
