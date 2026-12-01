package schemas

import (
	"os"
	"slices"
	"testing"

	"skalet.app/skalet/internal/jsonschema"
)

// FuzzParse holds every contract to whatever comes in its place (a manifest, an API body, a space's message): Parse
// never panics, and what it takes is JSON that its schema takes again.
func FuzzParse(f *testing.F) {
	names, err := Names()
	if err != nil {
		f.Fatal(err)
	}
	slices.Sort(names)
	for _, file := range []string{"../examples/static-hello/skalet.json", "../examples/service-hello/skalet.json",
		"../internal/manifest/testdata/full.json"} {
		data, err := os.ReadFile(file) // #nosec G304 -- the repository's own examples
		if err != nil {
			f.Fatal(err)
		}
		f.Add("app.v0", data)
	}
	for name, seed := range map[string]string{
		"discovery":       `{"skalet":"0.1.0","name":"skalet-kari"}`,
		"settings-update": `{"suggestions":{"app":"notes","on":false}}`,
		"start":           `{"existing":true,"skalet":"0.1.0","launcher":"http://127.0.0.1:4100","pid":12}`,
		"spaces-hello":    `{"protocol":1,"space":"3f9a0c21b7d4","credential":{"resume":"x"},"features":["bin.v1"]}`,
		"door-join":       `{"code":"ABCD"}`,
	} {
		f.Add(name, []byte(seed))
	}
	f.Fuzz(func(t *testing.T, name string, data []byte) {
		if !slices.Contains(names, name) {
			name = names[len(name)%len(names)] // every input reaches a schema
		}
		value, err := Parse(name, data)
		if err != nil {
			return
		}
		if again, err := jsonschema.Decode(data); err != nil || !jsonschema.Equal(again, value) {
			t.Fatalf("%s took %q, which decodes as %v (%v)", name, data, again, err)
		}
		if err := Check(name, value); err != nil {
			t.Fatalf("%s took %q, then refused it: %v", name, data, err)
		}
	})
}
