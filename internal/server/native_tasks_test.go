package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skalet.app/skalet/internal/tasksandbox"
)

func TestTaskGatewayBindsOneLiveTurnAndRejectsOtherTraffic(t *testing.T) {
	s := &Server{}
	s.owner = &ownerTools{s: s}
	_, capability := s.owner.watch(t.Context(), "abc", "notes", nil)
	defer s.owner.release("abc")
	relay := turnGateway{server: s, host: "127.0.0.1:41234", token: "temporary", turn: "abc", capability: capability, modelKey: "different"}
	call := func(method, address, token string) int {
		r := httptest.NewRequestWithContext(t.Context(), method, address, strings.NewReader(`{"jsonrpc":"2.0","method":"ping","id":1}`))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		relay.ServeHTTP(w, r)
		return w.Code
	}
	base := "http://" + relay.host
	if got := call("POST", base+"/mcp", "temporary"); got != 200 {
		t.Fatal(got)
	}
	if got := call("GET", base+"/mcp", "temporary"); got != http.StatusNotAcceptable {
		t.Fatal("a GET for the turn's events didn't reach its tools", got)
	}
	for _, tc := range []struct{ method, url, key string }{
		{"POST", base + "/mcp", "only-the-engine"}, {"POST", base + "/mcp", capability}, {"POST", base + "/mcp?turn=other", "temporary"},
		{"POST", "http://127.0.0.1:41235/mcp", "temporary"}, {"CONNECT", base + "/mcp", "temporary"},
		{"POST", base + "/.skalet/native-task", "temporary"}, {"POST", base + "/v1/responses", "temporary"},
		{"GET", base + "/v1/responses", "temporary"}, {"GET", base + "/mcp", capability},
	} {
		if got := call(tc.method, tc.url, tc.key); got < 400 {
			t.Fatal(tc.url, got)
		}
	}
	// A turn on its runtime's own sign-in has no model door: its runtime reaches its maker itself.
	relay.modelKey = ""
	for _, path := range []string{"/v1/messages", "/v1/messages/count_tokens", "/v1/responses"} {
		if got := call("POST", base+path, "temporary"); got != http.StatusNotFound {
			t.Fatal(path, got)
		}
	}
	s.owner.release("abc")
	if got := call("POST", base+"/mcp", "temporary"); got != http.StatusUnauthorized {
		t.Fatal("expired task accepted", got)
	}
}

func TestServiceReportsItsOwnBoundaryFailure(t *testing.T) {
	s := &Server{o: Options{TaskHome: t.TempDir()}, taskCheck: &tasksandbox.Report{Backend: "native", Problem: "generation 3 could read a sibling task"}}
	w := httptest.NewRecorder()
	s.taskIsolationStatus(w, httptest.NewRequestWithContext(t.Context(), "GET", "/api/task-isolation", nil))
	if got := w.Body.String(); !strings.Contains(got, `"available":false`) || !strings.Contains(got, "generation 3") {
		t.Fatal(got)
	}
}

// Without a default model the owner chose for its runtime, a new session runs on the runtime's own sign-in, in the
// runtime's own folder, with no key for a model door; a resumed session runs on what it began on.
func TestASessionWithoutADefaultModelRunsOnItsRuntimesOwnSignIn(t *testing.T) {
	r := start(t)
	model := func(caller, runtime string, resumed, own bool) (tasksandbox.Model, string, bool, error) {
		m, key, err := r.server.nativeModel(t.Context(), caller, runtime, resumed, &own)
		return m, key, own, err
	}
	for _, runtime := range []string{"claude-code", "codex"} {
		folder, err := r.server.Runtimes.Folder(runtime)
		if err != nil {
			t.Fatal(err)
		}
		for _, resumed := range []bool{false, true} {
			got, key, own, err := model("", runtime, resumed, true)
			if err != nil || key != "" || !own || got != (tasksandbox.Model{Own: folder}) {
				t.Errorf("%s, resumed %t: %+v %q %t %v", runtime, resumed, got, key, own, err)
			}
		}
		// A session that began on an endpoint's model resumes on one, never on the runtime's own sign-in.
		if got, _, _, err := model("", runtime, true, false); err == nil {
			t.Errorf("%s: a session on an endpoint's model resumed on %+v", runtime, got)
		}
	}
	if _, _, _, err := model("", "other", false, false); err == nil {
		t.Error("a session on a runtime Skalet doesn't know")
	}
	if _, _, _, err := model("not-installed", "codex", false, false); err == nil {
		t.Error("a session for an app that isn't installed")
	}
	// An app whose traffic the Door reviews runs only on a model the owner chose, through the Door.
	dir := askingFor(t, "reviewed", "codex")
	manifest := map[string]any{}
	data, err := os.ReadFile(filepath.Join(dir, "skalet.json")) // #nosec G304 -- the test's own app
	if err != nil || json.Unmarshal(data, &manifest) != nil {
		t.Fatal(err)
	}
	manifest["door"] = true
	if data, err = json.Marshal(manifest); err != nil || os.WriteFile(filepath.Join(dir, "skalet.json"), data, 0o600) != nil {
		t.Fatal(err)
	}
	if _, err := r.server.Apps.Install(t.Context(), dir, false); err != nil {
		t.Fatal(err)
	}
	for _, resumed := range []bool{false, true} {
		if got, _, _, err := model("reviewed", "codex", resumed, true); err == nil {
			t.Errorf("a session of an app the Door reviews, resumed %t, on its runtime's own sign-in: %+v", resumed, got)
		}
	}
}
