package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// seen is one request the fake launcher took.
type seen struct{ method, path, body string }

// fakeLauncher answers the launcher's API with canned answers, and notes each request.
type fakeLauncher struct {
	mu      sync.Mutex
	seen    []seen
	answers map[string]func(body string) (int, string)
}

func (f *fakeLauncher) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	key := r.Method + " " + r.URL.RequestURI()
	f.mu.Lock()
	f.seen = append(f.seen, seen{r.Method, r.URL.RequestURI(), string(body)})
	answer := f.answers[key]
	f.mu.Unlock()
	if answer == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	status, text := answer(string(body))
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text)
}

func (f *fakeLauncher) requests() []seen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seen(nil), f.seen...)
}

func fixed(status int, text string) func(string) (int, string) {
	return func(string) (int, string) { return status, text }
}

// session runs requests through a server whose launcher is f, and gives each answer by its id.
func session(t *testing.T, f http.Handler, requests ...string) map[string]map[string]any {
	t.Helper()
	server := &Server{Platform: "darwin-arm64", Find: func(context.Context) (string, bool) { return "", false }}
	if f != nil {
		front := httptest.NewServer(f)
		t.Cleanup(front.Close)
		server.Find = func(context.Context) (string, bool) { return front.URL, true }
	}
	var out bytes.Buffer
	if err := server.Serve(t.Context(), strings.NewReader(strings.Join(requests, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	answers := map[string]map[string]any{}
	for line := range strings.SplitSeq(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		answers[fmt.Sprint(m["id"])] = m
	}
	return answers
}

// obj, list and str read a decoded JSON value as what it must be, failing the test when it isn't.
func obj(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not an object: %v", v)
	}
	return m
}

func list(t *testing.T, v any) []any {
	t.Helper()
	l, ok := v.([]any)
	if !ok {
		t.Fatalf("not a list: %v", v)
	}
	return l
}

func str(t *testing.T, v any) string {
	t.Helper()
	s, ok := v.(string)
	if !ok {
		t.Fatalf("not a string: %v", v)
	}
	return s
}

// call is a tools/call request.
func call(id int, name string, args string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, id, name, args)
}

// text is a tool result's text, and whether it is an error.
func text(t *testing.T, answer map[string]any) (string, bool) {
	t.Helper()
	result := obj(t, answer["result"])
	content := obj(t, list(t, result["content"])[0])
	isError, _ := result["isError"].(bool)
	return str(t, content["text"]), isError
}

func TestItIntroducesItselfListsItsToolsAndServesTheSkills(t *testing.T) {
	a := session(t, nil,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":5,"method":"resources/read","params":{"uri":"skalet://skills/sdk/SKILL.md"}}`,
		`{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"skalet://skills/nope.md"}}`,
		`{"jsonrpc":"2.0","id":7,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":8,"method":"sampling/createMessage"}`,
	)
	if len(a) != 8 {
		t.Fatalf("a notification was answered, or a request wasn't: %d answers", len(a))
	}
	first := obj(t, a["1"]["result"])
	// No instructions: Skalet puts nothing in the agent's context; its tools' own descriptions say what they do.
	if _, has := first["instructions"]; first["protocolVersion"] != "2025-11-25" ||
		obj(t, first["serverInfo"])["name"] != "skalet" || has {
		t.Fatalf("initialize: %v", first)
	}
	if obj(t, a["2"]["result"])["protocolVersion"] != versions[1] {
		t.Fatal("an unknown version isn't met with one this server speaks")
	}
	listed := list(t, obj(t, a["3"]["result"])["tools"])
	if len(listed) != len(tools) {
		t.Fatalf("%d tools listed, %d made", len(listed), len(tools))
	}
	for _, item := range listed {
		tool := obj(t, item)
		input := obj(t, tool["inputSchema"])
		hints := obj(t, tool["annotations"])
		if input["type"] != "object" || tool["description"] == "" || hints["openWorldHint"] != false {
			t.Errorf("%v: its input, description or hints", tool["name"])
		}
		destructive := map[string]bool{"install_app": true, "update_app": true, "remove_app": true, "remove_endpoint": true}
		if hints["destructiveHint"] != destructive[str(t, tool["name"])] {
			t.Errorf("%v: destructiveHint %v", tool["name"], hints["destructiveHint"])
		}
		if hints["readOnlyHint"] == true && hints["destructiveHint"] == true {
			t.Errorf("%v reads and destroys", tool["name"])
		}
	}
	resources := list(t, obj(t, a["4"]["result"])["resources"])
	if len(resources) < 7 {
		t.Fatalf("the skills: %d", len(resources))
	}
	read := obj(t, list(t, obj(t, a["5"]["result"])["contents"])[0])
	if !strings.Contains(str(t, read["text"]), "name: skalet-sdk") {
		t.Fatal("the sdk skill isn't read")
	}
	if a["6"]["error"] == nil || obj(t, a["8"]["error"])["code"] != float64(-32601) || a["7"]["result"] == nil {
		t.Fatalf("a missing resource, an unknown method, ping: %v %v %v", a["6"], a["8"], a["7"])
	}
}

func TestEachToolAsksTheLauncherWhatTheCLIWould(t *testing.T) {
	view := `{"id":"notes","name":"Notes","version":"0.1.0","state":"running","listeners":[],"runtimes":[]}`
	f := &fakeLauncher{answers: map[string]func(string) (int, string){
		"GET /api/health":                                fixed(200, `{"skalet":"0.9.0","boot":"b","pid":1,"name":"box","busy":0}`),
		"GET /api/settings":                              fixed(200, `{"name":"box","lan":false,"door":null,"suggestions":true}`),
		"GET /api/apps":                                  fixed(200, `{"apps":[`+view+`]}`),
		"POST /api/apps":                                 fixed(201, view),
		"DELETE /api/apps/notes?purge=true":              fixed(204, ``),
		"POST /api/apps/notes/start":                     fixed(200, view),
		"POST /api/apps/notes/stop":                      fixed(200, view),
		"POST /api/apps/notes/restart":                   fixed(200, view),
		"POST /api/settings":                             fixed(200, `{"name":"box","lan":true,"door":"http://192.168.1.2:4101","suggestions":true}`),
		"POST /api/inference/endpoints":                  fixed(201, `{"id":"0123456789","name":"Here","url":"http://127.0.0.1:11434","key":false,"formats":{},"models":[],"checkedAt":"t"}`),
		"POST /api/inference/endpoints/0123456789/check": fixed(200, `{"id":"0123456789","name":"Here","url":"http://127.0.0.1:11434","key":false,"formats":{},"models":[],"checkedAt":"t"}`),
		"DELETE /api/inference/endpoints/0123456789":     fixed(204, ``),
	}}
	a := session(t, f,
		call(1, "skalet_info", `{}`),
		call(2, "apps", `null`),
		call(3, "install_app", `{"source":"/srv/notes","force":true}`),
		call(4, "remove_app", `{"id":"notes","purge":true}`),
		call(5, "start_app", `{"id":"notes"}`),
		call(6, "stop_app", `{"id":"notes"}`),
		call(7, "restart_app", `{"id":"notes"}`),
		call(8, "set_settings", `{"lan":true}`),
		call(9, "add_endpoint", `{"name":"Here","url":"http://127.0.0.1:11434"}`),
		call(10, "check_endpoint", `{"id":"0123456789"}`),
		call(11, "remove_endpoint", `{"id":"0123456789"}`),
	)
	for id, answer := range a {
		if body, isError := text(t, answer); isError {
			t.Errorf("call %s failed: %s", id, body)
		}
	}
	info, _ := text(t, a["1"])
	if !strings.Contains(info, `"platform": "darwin-arm64"`) || !strings.Contains(info, `"skalet": "0.9.0"`) {
		t.Errorf("skalet_info: %s", info)
	}
	want := map[string]string{
		"POST /api/apps":                `{"force":true,"source":"/srv/notes"}`,
		"POST /api/settings":            `{"lan":true}`,
		"POST /api/inference/endpoints": `{"name":"Here","url":"http://127.0.0.1:11434"}`,
	}
	for _, r := range f.requests() {
		if body, ok := want[r.method+" "+r.path]; ok && r.body != body {
			t.Errorf("%s %s sent %s, not %s", r.method, r.path, r.body, body)
		}
	}
}

func TestArgumentsThatArentRightAreRefusedBeforeAnythingIsAsked(t *testing.T) {
	f := &fakeLauncher{answers: map[string]func(string) (int, string){}}
	a := session(t, f,
		call(1, "install_app", `{}`),
		call(2, "install_app", `{"source":"relative/path"}`),
		call(3, "add_endpoint", `{"name":"Gateway","url":"https://gateway.example","key":"sk-secret"}`),
		call(4, "remove_app", `{"id":"Not An Id"}`),
		call(5, "nope", `{}`),
		call(6, "set_inference_choice", `{"app":"notes","runtime":"cursor","allowed":[]}`),
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":"not an object"}`,
	)
	for id := range 6 {
		body, isError := text(t, a[fmt.Sprint(id+1)])
		if !isError {
			t.Errorf("call %d went through: %s", id+1, body)
		}
	}
	if body, _ := text(t, a["3"]); strings.Contains(body, "sk-secret") {
		t.Error("a refused key is said back")
	}
	if a["7"]["error"] == nil {
		t.Error("a call without its params is answered")
	}
	if got := f.requests(); len(got) != 0 {
		t.Fatalf("the launcher was asked: %v", got)
	}
}

func TestEveryFailureReachesTheAgentInSkaletsWordsNeverRawErrors(t *testing.T) {
	f := &fakeLauncher{answers: map[string]func(string) (int, string){
		"POST /api/apps/ghost/start": fixed(404, `{"error":"No app ghost is installed."}`),
		"POST /api/apps/notes/start": fixed(500, `panic: runtime error at 0x1234`),
		"GET /api/apps":              fixed(200, `not json`),
	}}
	a := session(t, f,
		call(1, "start_app", `{"id":"ghost"}`),
		call(2, "start_app", `{"id":"notes"}`),
		call(3, "apps", `{}`),
	)
	for id, want := range map[string]string{
		"1": "No app ghost is installed.",
		"2": "The Skalet here refused it (500).",
		"3": "The Skalet here answered in a way this server doesn't read: is it a different version?",
	} {
		if body, isError := text(t, a[id]); !isError || body != want {
			t.Errorf("call %s: %q", id, body)
		}
	}
	none := session(t, nil, call(1, "apps", `{}`))
	if body, _ := text(t, none["1"]); body != noSkalet.text {
		t.Errorf("with no Skalet: %q", body)
	}
	down := httptest.NewServer(f)
	address := down.URL
	down.Close()
	server := &Server{Find: func(context.Context) (string, bool) { return address, true }}
	var out bytes.Buffer
	_ = server.Serve(t.Context(), strings.NewReader(call(1, "apps", `{}`)+"\n"), &out)
	if !strings.Contains(out.String(), "The Skalet here didn't answer.") || strings.Contains(out.String(), "dial") {
		t.Errorf("a Skalet gone: %s", out.String())
	}
}

func TestRuntimesSayTheirStateButNeverASignInUnderWay(t *testing.T) {
	f := &fakeLauncher{answers: map[string]func(string) (int, string){
		"GET /api/runtimes": fixed(200, `{"runtimes":[{"id":"claude-code","name":"Claude Code","program":"/bin/claude",
			"version":"2.1","signedIn":false,"problem":null,"install":"https://x","chosen":false,"elsewhere":false,
			"signIn":{"page":"https://claude.ai/oauth?code=SECRETPAGE","code":"ABCD-1234"}}]}`),
	}}
	body, isError := text(t, session(t, f, call(1, "runtimes", `{}`))["1"])
	if isError || strings.Contains(body, "SECRETPAGE") || strings.Contains(body, "ABCD-1234") ||
		!strings.Contains(body, `"signedIn": false`) || !strings.Contains(body, "only in skalet.app") {
		t.Fatalf("runtimes: %s", body)
	}
}

func TestAppLogsGivesTheLastLinesAsked(t *testing.T) {
	var log strings.Builder
	for i := range 500 {
		fmt.Fprintf(&log, "line %d\n", i)
	}
	f := &fakeLauncher{answers: map[string]func(string) (int, string){"GET /api/apps/notes/log": fixed(200, log.String())}}
	a := session(t, f, call(1, "app_logs", `{"id":"notes"}`), call(2, "app_logs", `{"id":"notes","lines":3}`))
	first, _ := text(t, a["1"])
	if !strings.Contains(first, `"lines": 200`) || !strings.Contains(first, "line 499") || strings.Contains(first, "line 299\\n") {
		t.Errorf("the default: %.200s", first)
	}
	if second, _ := text(t, a["2"]); !strings.Contains(second, `"log": "line 497\nline 498\nline 499"`) {
		t.Errorf("three lines: %s", second)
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

func TestAMessageTooLongOrNotJSONIsAnsweredAndTheSessionGoesOn(t *testing.T) {
	long := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` + strings.Repeat("a", lineMax) + `"}}`
	a := session(t, nil, long, `this isn't json`, `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	if a["<nil>"] == nil || a["2"]["result"] == nil {
		t.Fatalf("answers: %v", len(a))
	}
}
