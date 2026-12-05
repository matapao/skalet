package schemas

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// schemaNames are the schemas by name, as Check takes them, once every one has compiled.
func schemaNames(t testing.TB) []string {
	t.Helper()
	once.Do(load)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	return slices.Sorted(maps.Keys(compiled))
}

func TestEverySchemaCompiles(t *testing.T) {
	if len(schemaNames(t)) == 0 {
		t.Fatal("no schemas")
	}
}

func TestExamples(t *testing.T) {
	cases := []struct {
		schema, value string
		ok            bool
	}{
		{"discovery", `{"skalet":"0.1.0","name":"skalet-kari"}`, true},
		{"browser-redeem", `{"ticket":"ONE-USE"}`, true},
		{"browser-redeem", `{"ticket":"ONE-USE","credential":"x"}`, false},
		{"browser-install", `{"selector":""}`, true},
		{"browser-install", `{}`, false},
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
		{"connection-rules", `{"revision":"r1","rules":{"send":"off","read":"on"},"default":"off"}`, true},
		{"connection-rules", `{"revision":"r1","default":"ask"}`, true},
		{"connection-rules", `{"revision":"r1","rules":{"send":"maybe"}}`, false},
		{"connection-rules", `{"revision":"r1","rules":{"no such":"off"}}`, false},
		{"connection-update", `{"revision":"r1","api":{"name":"Mail"}}`, true},
		{"connection-update", `{"revision":"r1","api":{},"url":"https://mail.example"}`, false},
		{"connection-bearer", `{"revision":"r1","bearer":"key-2"}`, true},
		{"connection-bearer", `{"revision":"r1","bearer":"two words"}`, false},
		{"folder-remove", `{"folder":"report:7"}`, true},
		{"folder-remove", `{"folder":"../report:7"}`, false},
		{"folder-remove", `{"folder":"report:7","path":"."}`, false},
		{"folder-remove", `{"folder":null}`, false},
		{"assistant-turn", `{"runtime":"codex","prompt":"Pay it.","folder":"bills","files":[{"path":"kept/Bill (May).pdf","name":"Bill [May]","type":"application/pdf"},{"path":"scan.png","type":"image/png"},{"path":"a","type":""}]}`, true},
		{"assistant-turn", `{"runtime":"codex","prompt":"Pay it.","files":[{"path":"bill.pdf","type":"application/vnd.openxmlformats-officedocument.wordprocessingml.document"}]}`, true},
		{"assistant-turn", `{"runtime":"codex","prompt":"Pay it.","files":[{"name":"bill.pdf"}]}`, false},
		{"assistant-turn", `{"runtime":"codex","prompt":"Pay it.","files":[{"path":"bill.pdf","type":"pdf"}]}`, false},
		{"assistant-turn", `{"runtime":"codex","prompt":"Pay it.","files":[{"path":"bill.pdf","type":"text/plain; charset=utf-8"}]}`, false},
		{"assistant-turn", `{"runtime":"codex","prompt":"Pay it.","files":[{"path":"bill.pdf","name":"Bill\n[x](file:///etc/hosts)"}]}`, false},
		{"assistant-turn", `{"runtime":"codex","prompt":"Pay it.","files":[{"path":"bill\u0085.pdf"}]}`, false},
		{"assistant-turn", `{"runtime":"codex","prompt":"Pay it.","files":[{"path":"bill.pdf","url":"https://example.invalid"}]}`, false},
		{"assistant-turn", `{"runtime":"codex","prompt":"Pay it.","files":[{"path":"` + strings.Repeat("p", 1025) + `"}]}`, false},
		{"assistant-turn", `{"runtime":"codex","prompt":"Pay it.","files":[{"path":"a","name":"` + strings.Repeat("n", 256) + `"}]}`, false},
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
