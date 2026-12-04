package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"skalet.app/skalet/internal/owner"
)

// seen is one request the fake launcher took.
type seen struct{ method, path, body string }

// ownersToken is the owner's token in these tests: the fake launcher holds its hash, as Skalet does, and the server's
// client sends it, as skalet mcp's does.
const ownersToken = "the-owners-token"

// fakeLauncher answers the launcher's API with canned answers, and notes each request. As Skalet's launcher, it proves
// it holds the hash of the owner's token, and refuses every request without the token but its health.
type fakeLauncher struct {
	mu      sync.Mutex
	seen    []seen
	answers map[string]func(body string) (int, string)
}

func (f *fakeLauncher) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	gate, err := owner.NewGate(owner.HashOf(ownersToken))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if r.URL.Path == owner.ProofPath {
		_, port, _ := net.SplitHostPort(r.Host)
		n, _ := strconv.Atoi(port)
		_ = json.NewEncoder(w).Encode(owner.Proof{Boot: "boot", Proof: gate.Prove(r.URL.Query().Get("nonce"), n)})
		return
	}
	if r.URL.Path != "/api/health" && !gate.Allows(r) {
		owner.Refuse(w)
		return
	}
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
	server := &Server{Platform: "darwin-arm64", Find: func(context.Context) (string, bool) { return "", false },
		Owner: owner.NewClient(ownersToken)}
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
		`{"jsonrpc":"2.0","id":5,"method":"resources/read","params":{"uri":"skalet://skills/web-apps/SKILL.md"}}`,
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
	if len(resources) < 6 {
		t.Fatalf("the skills: %d", len(resources))
	}
	read := obj(t, list(t, obj(t, a["5"]["result"])["contents"])[0])
	if !strings.Contains(str(t, read["text"]), "name: skalet-web-apps") {
		t.Fatal("the web-apps skill isn't read")
	}
	if a["6"]["error"] == nil || obj(t, a["8"]["error"])["code"] != float64(-32601) || a["7"]["result"] == nil {
		t.Fatalf("a missing resource, an unknown method, ping: %v %v %v", a["6"], a["8"], a["7"])
	}
}

func TestEachToolAsksTheLauncherWhatTheCLIWould(t *testing.T) {
	view := `{"id":"notes","name":"Notes","version":"0.1.0","listeners":[],"runtimes":[]}`
	f := &fakeLauncher{answers: map[string]func(string) (int, string){
		"GET /api/health":                   fixed(200, `{"skalet":"0.9.0","boot":"b","pid":1,"name":"box"}`),
		"GET /api/settings":                 fixed(200, `{"name":"box","suggestions":{"skalet":true,"off":[]}}`),
		"GET /api/apps":                     fixed(200, `{"apps":[`+view+`]}`),
		"POST /api/apps":                    fixed(201, view),
		"DELETE /api/apps/notes?purge=true": fixed(204, ``),
		"POST /api/settings":                fixed(200, `{"name":"box","suggestions":{"skalet":false,"off":[]}}`),
	}}
	a := session(t, f,
		call(1, "skalet_info", `{}`),
		call(2, "apps", `null`),
		call(3, "install_app", `{"source":"/srv/notes","force":true}`),
		call(4, "remove_app", `{"id":"notes","purge":true}`),
		call(5, "set_settings", `{"suggestions":{"skalet":false}}`),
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
		"POST /api/apps":     `{"force":true,"source":"/srv/notes"}`,
		"POST /api/settings": `{"suggestions":{"skalet":false}}`,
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
		call(3, "set_settings", `{"suggestions":true}`),
		call(4, "remove_app", `{"id":"Not An Id"}`),
		call(5, "nope", `{}`),
		call(6, "set_settings", `{}`),
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":"not an object"}`,
	)
	for id := range 6 {
		body, isError := text(t, a[fmt.Sprint(id+1)])
		if !isError {
			t.Errorf("call %d went through: %s", id+1, body)
		}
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
		"DELETE /api/apps/ghost": fixed(404, `{"error":"No app ghost is installed."}`),
		"DELETE /api/apps/notes": fixed(500, `panic: runtime error at 0x1234`),
		"GET /api/apps":          fixed(200, `not json`),
	}}
	a := session(t, f,
		call(1, "remove_app", `{"id":"ghost"}`),
		call(2, "remove_app", `{"id":"notes"}`),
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
	server := &Server{Find: func(context.Context) (string, bool) { return address, true }, Owner: owner.NewClient(ownersToken)}
	var out bytes.Buffer
	_ = server.Serve(t.Context(), strings.NewReader(call(1, "apps", `{}`)+"\n"), &out)
	if !strings.Contains(out.String(), "The Skalet here didn't answer.") || strings.Contains(out.String(), "dial") {
		t.Errorf("a Skalet gone: %s", out.String())
	}
	// Someone but the owner, with a token of their own or none, is refused: the Skalet asks for the owner's.
	front := httptest.NewServer(f)
	t.Cleanup(front.Close)
	for _, token := range []string{"", "someone else's"} {
		someone := &Server{Find: func(context.Context) (string, bool) { return front.URL, true }, Owner: owner.NewClient(token)}
		out.Reset()
		_ = someone.Serve(t.Context(), strings.NewReader(call(1, "apps", `{}`)+"\n"), &out)
		if !strings.Contains(out.String(), "The Skalet here refused it (401).") {
			t.Errorf("with %q: %s", token, out.String())
		}
	}
}

func TestRuntimesSayTheirStateButNeverASignInUnderWay(t *testing.T) {
	f := &fakeLauncher{answers: map[string]func(string) (int, string){
		"GET /api/runtimes": fixed(200, `{"runtimes":[{"id":"claude-code","name":"Claude Code","program":"/bin/claude",
			"version":"2.1","signedIn":false,"problem":null,"install":"https://x","chosen":false,"elsewhere":false,
			"signIn":{"page":"https://claude.ai/oauth?code=SECRETPAGE","code":"ABCD-1234"}},
			{"id":"codex","name":"Codex","program":null,"version":null,"signedIn":null,"sandboxed":false,
			"problem":"Codex can't run here: no isolated task runner.","install":"https://y","signIn":null}]}`),
	}}
	body, isError := text(t, session(t, f, call(1, "runtimes", `{}`))["1"])
	if isError || strings.Contains(body, "SECRETPAGE") || strings.Contains(body, "ABCD-1234") ||
		!strings.Contains(body, `"signedIn": false`) || !strings.Contains(body, "only in the web launcher") ||
		!strings.Contains(body, "Codex can't run here: no isolated task runner.") {
		t.Fatalf("runtimes: %s", body)
	}
}

func TestAMessageTooLongOrNotJSONIsAnsweredAndTheSessionGoesOn(t *testing.T) {
	long := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` + strings.Repeat("a", lineMax) + `"}}`
	a := session(t, nil, long, `this isn't json`, `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	if a["<nil>"] == nil || a["2"]["result"] == nil {
		t.Fatalf("answers: %v", len(a))
	}
}
