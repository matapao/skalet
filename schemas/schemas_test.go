package schemas

import (
	"strings"
	"testing"
)

func TestEverySchemaCompiles(t *testing.T) {
	names, err := Names()
	if err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 {
		t.Fatal("no schemas")
	}
}

func TestExamples(t *testing.T) {
	cases := []struct {
		schema, value string
		ok            bool
	}{
		{"discovery", `{"skalet":"0.1.0","name":"skalet-kari"}`, true},
		{"discovery", `{"skalet":"0.1.0","name":"Skalet Kari"}`, false},
		{"discovery", `{"skalet":"0.1.0","name":"skalet-kari","owner":"x"}`, false},
		{"settings.v1", `{"version":1,"name":"skalet-box","lan":false}`, true},
		{"settings", `{"version":2,"name":"skalet-box","suggestions":{"skalet":true,"off":[]}}`, true},
		{"settings", `{"version":2,"name":"skalet-box","suggestions":{"skalet":true,"off":["notes"]},` +
			`"parts":{"any-part":{"x":1}},"kept":{"lan":true}}`, true},
		{"settings", `{"version":2,"name":"skalet-box","suggestions":{"skalet":true}}`, false},
		{"settings", `{"version":2,"name":"skalet-box","suggestions":{"skalet":true,"off":[]},"lan":true}`, false},
		{"settings-update", `{"suggestions":{"skalet":false}}`, true},
		{"settings-update", `{"suggestions":{"app":"notes","on":true}}`, true},
		{"settings-update", `{"suggestions":{"app":"notes"}}`, false},
		{"settings-update", `{"suggestions":true}`, false},
		{"settings-update", `{}`, false},
		{"start", `{"skalet":"0.1.0","launcher":"http://127.0.0.1:4100","pid":12,"data":"/d"}`, true},
		{"start", `{"existing":true,"skalet":"0.1.0","launcher":"http://127.0.0.1:4100","pid":12}`, true},
		{"start", `{"skalet":"0.1.0","launcher":"http://0.0.0.0:4100","pid":12,"data":"/d"}`, false},
		{"app-status", `{}`, true},
		{"app-status", `{"busy":2,"needs":1}`, true},
		{"app-status", `{"busy":1000}`, true},
		{"app-status", `{"busy":1001}`, false},
		{"app-status", `{"needs":-1}`, false},
		{"app-status", `{"busy":1.5}`, false},
		{"app-status", `{"busy":"2"}`, false},
		{"app-status", `{"busy":1,"waiting":2}`, false},
	}
	for _, c := range cases {
		_, err := Parse(c.schema, []byte(c.value))
		if (err == nil) != c.ok {
			t.Errorf("%s %s: ok %v, got %v", c.schema, c.value, c.ok, err)
		}
	}
}

func TestUnknownSchema(t *testing.T) {
	if err := Check("nope", nil); err == nil || !strings.Contains(err.Error(), "unknown schema") {
		t.Fatal(err)
	}
}
