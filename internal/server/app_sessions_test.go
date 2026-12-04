package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/tasksandbox"
)

func TestSessionCapabilitiesBelongToOneLiveTurn(t *testing.T) {
	o := &ownerTools{}
	_, sidebar := o.watch(t.Context(), "one", "", nil)
	_, application := o.watch(t.Context(), "two", "notes", nil)
	defer o.release("one")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp?turn=two", nil)
	req.Header.Set("Authorization", application)
	denied := httptest.NewRecorder()
	o.ServeHTTP(denied, req)
	if denied.Code != http.StatusUnauthorized {
		t.Fatal("accepted a capability without its bearer scheme")
	}
	if a, ok := o.authorized("two", application); !ok || a == nil || a.app != "notes" {
		t.Fatal("lost app scope")
	}
	for _, token := range []string{"", sidebar, "master"} {
		if _, ok := o.authorized("two", token); ok {
			t.Fatal("cross-session capability")
		}
	}
	a, _ := o.authorized("two", application)
	o.release("two")
	if a == nil || a.life.Err() != context.Canceled {
		t.Fatal("call outlived its turn")
	}
	if _, ok := o.authorized("two", application); ok {
		t.Fatal("completed session still authorized")
	}
	result, err := o.call(t.Context(), "two", &turnAccess{app: "notes"}, &jsonrpc.Message{Method: "tools/call", Params: []byte(`{"name":"open_app","arguments":{}}`)})
	reply, ok := result.(map[string]any)
	if err != nil || !ok || reply["isError"] != true {
		t.Fatal("app could use an owner-only tool")
	}
}

func TestTemporaryViewsStayInTheCallingWindow(t *testing.T) {
	o := &ownerTools{}
	left, _ := o.watch(t.Context(), "left", "", nil)
	right, _ := o.watch(t.Context(), "right", "", nil)
	defer o.release("right")
	html := json.RawMessage(`{"title":"Totals","panes":[{"title":"Chart","html":"<svg></svg>"},{"title":"Data","html":"<table></table>"}]}`)
	if got := o.tool(t.Context(), "left", "show_view", html); got["isError"] != false {
		t.Fatal(got)
	}
	item := <-left
	data, err := json.Marshal(item.value)
	if item.name != "view" || err != nil || !strings.Contains(string(data), "Totals") || len(right) != 0 {
		t.Fatal(item)
	}
	if got := o.tool(t.Context(), "left", "show_view", []byte(`{"title":"Broken","panes":[]}`)); got["isError"] != true {
		t.Fatal(got)
	}
	o.release("left")
	if got := o.tool(t.Context(), "left", "show_view", html); got["isError"] != true {
		t.Fatal("detached view reported as shown")
	}
}

func TestUnisolatedAccountsCannotLaunchAManagedHarness(t *testing.T) {
	failed := &tasksandbox.Report{Backend: "macOS Seatbelt", Problem: "A sibling task was read."}
	for _, s := range []*Server{{}, {taskCheck: failed}} {
		for _, path := range []string{"/turns", "/turns/0123456789abcdef", "/runtimes"} {
			response, err := s.engineRequest(t.Context(), http.MethodPost, path, nil, nil)
			if response != nil {
				_ = response.Body.Close()
			}
			if err == nil || !strings.Contains(err.Error(), s.taskRuntimeProblem()) {
				t.Fatal(path, err)
			}
		}
	}
}

// A turn an app's page starts is granted the owner's tools it names, bound to its task, and each grant ends when the
// owner changes that tool's connector.
func TestManagedTurnBindsNamedTaskAndRequestedTools(t *testing.T) {
	f := newHeldFixture(t)
	s := f.s
	if _, err := s.Apps.Install(t.Context(), askingFor(t, "reports", "codex"), false); err != nil {
		t.Fatal(err)
	}
	request := func(method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, "/.skalet/host/session", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.appSessionFor(w, req, "reports")
		return w
	}
	if initial := request(http.MethodGet, ""); initial.Code != 200 || !strings.Contains(initial.Body.String(), `"isolatedRunnerAvailable":false`) ||
		!strings.Contains(initial.Body.String(), `"ready":{"codex":{"ready":false,"detail":"`+taskIsolationRequired) {
		t.Fatal(initial.Code, initial.Body.String())
	}
	launch := `{"runtime":"codex","folder":"report:42","prompt":"work","tools":["` + heldTool + `"]}`
	var turns int
	var turn, token string
	s.o.executeTask = func(_ *Server, ctx context.Context, _, path string, body []byte, h http.Header) (*http.Response, error) {
		turns++
		var input engineTurn
		if path != "/turns" || json.Unmarshal(body, &input) != nil || input.Folder != "report:42" || strings.Contains(string(body), "tools") || h.Get("X-Skalet-Session-App") != "reports" {
			t.Fatal("incorrect engine request", string(body))
		}
		turn, token = input.Turn, h.Get("X-Skalet-Session-Capability")
		a, ok := s.owner.authorized(turn, token)
		if !ok {
			t.Fatal("missing task capability")
		}
		call := func(method, params string) string {
			result, failure := s.owner.call(ctx, turn, a, &jsonrpc.Message{Method: method, Params: []byte(params)})
			if failure != nil {
				t.Fatal(failure)
			}
			data, _ := json.Marshal(result)
			return string(data)
		}
		if list := call("tools/list", "{}"); strings.Contains(list, "open_app") || strings.Contains(list, heldTool) != (turns == 1) {
			t.Fatal("incorrect task catalog", list)
		}
		if !strings.Contains(call("tools/call", `{"name":"open_app","arguments":{}}`), `"isError":true`) {
			t.Fatal("an owner tool ran in an app's turn")
		}
		if turns == 1 {
			for _, on := range []bool{false, true} {
				entry := s.Connectors.List(false)[0]
				if err := s.Connectors.Change(entry.ID, entry.Revision, on, false); err != nil {
					t.Fatal(err)
				}
				if strings.Contains(call("tools/list", "{}"), heldTool) || !strings.Contains(call("tools/call", `{"name":"`+heldTool+`","arguments":{}}`), `"isError":true`) {
					t.Fatal("revoked task grant still works")
				}
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("event: done\ndata: {\"ok\":true,\"text\":\"done\"}\n\n"))}, nil
	}
	preflight := request(http.MethodGet, "")
	if preflight.Code != 200 || !strings.Contains(preflight.Body.String(), heldTool) || !strings.Contains(preflight.Body.String(), `"runtimes":["codex"]`) || !strings.Contains(preflight.Body.String(), `"isolatedRunnerAvailable":true`) ||
		!strings.Contains(preflight.Body.String(), `"ready":{"codex":{"ready":true}}`) {
		t.Fatal(preflight.Code, preflight.Body.String())
	}
	unknown := strings.Replace(launch, "send", "unknown", 1)
	for _, check := range []struct {
		body string
		want int
		says string
	}{
		{unknown, 403, ""},
		{strings.Replace(launch, `"`+heldTool+`"`, `"`+heldTool+`","`+heldTool+`"`, 1), 400, ""},
		{strings.Replace(launch, "report:42", "../outside", 1), 400, ""},
		{strings.Replace(unknown, `"prompt"`, `"skipUnavailable":"yes","prompt"`, 1), 400, ""},
		{launch, 200, `{"turn":"`},
		{strings.Replace(unknown, `"prompt"`, `"skipUnavailable":true,"prompt"`, 1), 200, `"unavailable":["` + connectorName("mail", "unknown") + `"]`},
		{`{"runtime":"codex","folder":"report:42","prompt":"work"}`, 200, `{"turn":"`},
	} {
		w := request(http.MethodPost, check.body)
		if w.Code != check.want || !strings.Contains(w.Body.String(), check.says) || check.want == 200 && check.body == launch && strings.Contains(w.Body.String(), `"unavailable":[`) {
			t.Fatal(w.Code, w.Body.String())
		}
		if _, ok := s.owner.authorized(turn, token); ok {
			t.Fatal("turn capability outlived its request")
		}
	}
	if turns != 3 {
		t.Fatal("unexpected number of launches", turns)
	}
}

// An app ends its turn by ending its request: the engine's context ends, and the turn's capability with it. A page
// that closes so ends every turn it had running, and resumes them by their sessions.
func TestAppTurnEndsWhenItsRequestEnds(t *testing.T) {
	r := start(t)
	m := r.server.Apps
	if _, err := m.Install(t.Context(), askingFor(t, "reports", "codex"), false); err != nil {
		t.Fatal(err)
	}
	s := &Server{Apps: m}
	s.owner = &ownerTools{s: s}
	started := make(chan [2]string, 1)
	ended := make(chan struct{})
	s.o.executeTask = func(_ *Server, ctx context.Context, _, _ string, body []byte, h http.Header) (*http.Response, error) {
		var input engineTurn
		if json.Unmarshal(body, &input) != nil {
			t.Error("invalid engine request")
		}
		started <- [2]string{input.Turn, h.Get("X-Skalet-Session-Capability")}
		reader, writer := io.Pipe()
		go func() {
			<-ctx.Done()
			close(ended)
			_ = writer.CloseWithError(ctx.Err())
		}()
		return &http.Response{StatusCode: 200, Body: reader}, nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/.skalet/host/session", strings.NewReader(`{"runtime":"codex","folder":"report:7","prompt":"work"}`))
	req.Header.Set("Content-Type", "application/json")
	returned := make(chan struct{})
	go func() {
		s.appSessionFor(httptest.NewRecorder(), req, "reports")
		close(returned)
	}()
	var turn [2]string
	select {
	case turn = <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn never reached the engine")
	}
	access, ok := s.owner.authorized(turn[0], turn[1])
	if !ok || access == nil || access.life == nil || access.life.Err() != nil {
		t.Fatal("the running turn has no live grant")
		return
	}
	life := access.life
	cancel()
	for name, done := range map[string]chan struct{}{"the engine's context": ended, "the request": returned} {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal(name, "outlived the app's request")
		}
	}
	if _, ok := s.owner.authorized(turn[0], turn[1]); ok || life.Err() == nil {
		t.Fatal("the turn's capability outlived the app's request")
	}
}
