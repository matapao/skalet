//go:build !first

package admin

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The inference part's tools ask the launcher's inference API, and the network part's setting goes through
// set_settings, in a build that carries both.
func TestThePartsToolsAskTheLauncher(t *testing.T) {
	endpoint := `{"id":"0123456789","name":"Here","url":"http://127.0.0.1:11434","key":false,"formats":{},"models":[],` +
		`"checkedAt":"t"}`
	f := &fakeLauncher{answers: map[string]func(string) (int, string){
		"POST /api/inference/endpoints":                  fixed(201, endpoint),
		"POST /api/inference/endpoints/0123456789/check": fixed(200, endpoint),
		"DELETE /api/inference/endpoints/0123456789":     fixed(204, ``),
		"POST /api/settings": fixed(200, `{"name":"box","lan":true,"door":"http://192.168.1.2:4101",`+
			`"suggestions":{"skalet":true,"off":[]}}`),
	}}
	a := session(t, f,
		call(1, "add_endpoint", `{"name":"Here","url":"http://127.0.0.1:11434"}`),
		call(2, "check_endpoint", `{"id":"0123456789"}`),
		call(3, "remove_endpoint", `{"id":"0123456789"}`),
		call(4, "set_settings", `{"lan":true}`),
	)
	for id, answer := range a {
		if body, isError := text(t, answer); isError {
			t.Errorf("call %s failed: %s", id, body)
		}
	}
	want := map[string]string{
		"POST /api/inference/endpoints": `{"name":"Here","url":"http://127.0.0.1:11434"}`,
		"POST /api/settings":            `{"lan":true}`,
	}
	for _, r := range f.requests() {
		if body, ok := want[r.method+" "+r.path]; ok && r.body != body {
			t.Errorf("%s %s sent %s, not %s", r.method, r.path, r.body, body)
		}
	}
}

// The inference tools refuse what isn't right before anything is asked: a key, a runtime there is none of.
func TestTheInferenceToolsArgumentsAreChecked(t *testing.T) {
	f := &fakeLauncher{answers: map[string]func(string) (int, string){}}
	a := session(t, f,
		call(1, "add_endpoint", `{"name":"Gateway","url":"https://gateway.example","key":"sk-secret"}`),
		call(2, "set_inference_choice", `{"app":"notes","runtime":"cursor","allowed":[]}`),
	)
	for id := range 2 {
		if body, isError := text(t, a[fmt.Sprint(id+1)]); !isError {
			t.Errorf("call %d went through: %s", id+1, body)
		}
	}
	if body, _ := text(t, a["1"]); strings.Contains(body, "sk-secret") {
		t.Error("a refused key is said back")
	}
	if got := f.requests(); len(got) != 0 {
		t.Fatalf("the launcher was asked: %v", got)
	}
}

func TestSettingOneRuntimesChoiceKeepsTheAppsOthers(t *testing.T) {
	view := `{"endpoints":[],"runtimes":{},"apps":[{"id":"notes","name":"Notes","runtimes":{
		"claude-code":{"allowed":[{"provider":"aaaaaaaaaa","name":"Gateway","url":"https://g.example","model":"claude-x","supported":true}],
			"default":{"provider":"aaaaaaaaaa","name":"Gateway","url":"https://g.example","model":"claude-x","supported":true}},
		"codex":{"allowed":[],"default":null}}}]}`
	var put string
	f := &fakeLauncher{answers: map[string]func(string) (int, string){
		"GET /api/inference": fixed(200, view),
		"PUT /api/inference/apps/notes": func(body string) (int, string) {
			put = body
			return 200, view
		},
	}}
	a := session(t, f,
		call(1, "set_inference_choice", `{"app":"notes","runtime":"codex","allowed":[{"endpoint":"bbbbbbbbbb","model":"gpt-oss:20b"}],"default":{"endpoint":"bbbbbbbbbb","model":"gpt-oss:20b"}}`),
		call(2, "set_inference_choice", `{"app":"other","runtime":"codex","allowed":[]}`),
		call(3, "inference_choices", `{"app":"notes"}`),
	)
	if body, isError := text(t, a["1"]); isError {
		t.Fatal(body)
	}
	var sent struct {
		Runtimes map[string]runtimeBody `json:"runtimes"`
	}
	if err := json.Unmarshal([]byte(put), &sent); err != nil {
		t.Fatal(err)
	}
	claude, codex := sent.Runtimes["claude-code"], sent.Runtimes["codex"]
	if len(claude.Allowed) != 1 || claude.Default == nil || claude.Default.Model != "claude-x" ||
		len(codex.Allowed) != 1 || codex.Default.Endpoint != "bbbbbbbbbb" {
		t.Fatalf("sent: %s", put)
	}
	if body, isError := text(t, a["2"]); !isError || body != "No app other asks for a runtime." {
		t.Errorf("another app: %q", body)
	}
	if body, _ := text(t, a["3"]); !strings.Contains(body, `"claude-x"`) {
		t.Errorf("the choices: %s", body)
	}
}
