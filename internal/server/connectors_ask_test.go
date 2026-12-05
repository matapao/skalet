package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/held"
	"skalet.app/skalet/internal/paths"
)

// askQuestion is what the connection's tool confirm asks before it answers.
var askQuestion = json.RawMessage(`{"method":"elicitation/create","params":{"message":"Send it?","requestedSchema":{"type":"object","properties":{"sure":{"type":"boolean"}},"required":["sure"]}}}`)

type connectionFixture struct {
	s        *Server
	app      *apps.App
	page     http.Handler
	revision string
	asked    chan bool // whether each call had someone to ask
}

// newConnectionFixture is a Skalet with an app and an enabled connection records, whose server offers a tool that
// asks (confirm), a resource, a template and a prompt.
func newConnectionFixture(t *testing.T) *connectionFixture {
	t.Helper()
	f := &connectionFixture{asked: make(chan bool, 16)}
	store, err := gateway.Open(paths.Account(t.TempDir()), func(ctx context.Context, r gateway.Request) (json.RawMessage, error) {
		switch r.Action {
		case "discover":
			return json.Marshal(gateway.Catalog{Fingerprint: strings.Repeat("a", 64), Readable: true,
				Tools:     []gateway.Tool{{Name: "confirm", Input: json.RawMessage(`{"type":"object"}`)}},
				Prompts:   []json.RawMessage{json.RawMessage(`{"name":"summarize","arguments":[{"name":"topic"}]}`)},
				Templates: []json.RawMessage{json.RawMessage(`{"name":"record","uriTemplate":"records://{id}"}`)}})
		case "resources":
			return json.RawMessage(`{"resources":[{"name":"Today","uri":"records://today"}],"resourceTemplates":[{"name":"record","uriTemplate":"records://{id}"}]}`), nil
		case "read":
			if r.URI == "records://missing" {
				return nil, &gateway.RPCError{Code: -32602, Message: "Resource not found"}
			}
			return json.RawMessage(`{"contents":[{"uri":"` + r.URI + `","text":"hello"}]}`), nil
		case "prompt":
			return json.RawMessage(`{"messages":[],"arguments":` + string(r.Arguments) + `}`), nil
		}
		f.asked <- r.Ask != nil
		action := "decline"
		if r.Ask != nil {
			answer, err := r.Ask(ctx, askQuestion)
			var answered struct{ Action string }
			if err != nil || json.Unmarshal(answer, &answered) != nil {
				answered.Action = "cancel"
			}
			action = answered.Action
		}
		return json.RawMessage(`{"content":[{"type":"text","text":"` + action + `"}]}`), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	row, err := store.Add(t.Context(), "", gateway.Definition{ID: "records", Kind: "http", URL: "https://records.example/mcp"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Change(row.ID, row.Revision, true, false); err != nil {
		t.Fatal(err)
	}
	f.revision = store.List(true)[0].Revision
	m, err := apps.Open(t.Context(), apps.Options{Data: paths.Data(t.TempDir()), Version: "0.1.0", Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(context.Background()) })
	if f.app, err = m.Install(t.Context(), examples(t, "static-hello"), false); err != nil {
		t.Fatal(err)
	}
	hold, err := held.Open(filepath.Join(t.TempDir(), "held"))
	if err != nil {
		t.Fatal(err)
	}
	f.s = &Server{Apps: m, Connectors: store, Held: hold}
	f.page = f.s.browserAPI(f.app)
	t.Cleanup(f.s.heldSends.stop)
	return f
}

// exchange sends a request to h, and gives its status and reply.
func exchange(t *testing.T, h http.HandlerFunc, method, target, body string) (int, map[string]json.RawMessage) {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	h(w, r)
	var reply map[string]json.RawMessage
	_ = json.Unmarshal(w.Body.Bytes(), &reply)
	return w.Code, reply
}

// fromPage sends a request to the app's page API for connectors.
func (f *connectionFixture) fromPage(t *testing.T, method, path, body string) (int, map[string]json.RawMessage) {
	t.Helper()
	return exchange(t, f.page.ServeHTTP, method, "/.skalet/host/connectors"+path, body)
}

func TestAPageAnswersAConnectionsQuestionByCallingAgain(t *testing.T) {
	f := newConnectionFixture(t)
	call := `{"name":"gw___records__confirm","arguments":{"n":1},"revision":"` + f.revision + `"`
	ask := func() string {
		t.Helper()
		code, reply := f.fromPage(t, "POST", "", call+`,"ask":true}`)
		var requests map[string]json.RawMessage
		var state string
		_ = json.Unmarshal(reply["inputRequests"], &requests)
		_ = json.Unmarshal(reply["requestState"], &state)
		var want bytes.Buffer
		_ = json.Compact(&want, askQuestion)
		if code != 200 || string(reply["resultType"]) != `"input_required"` || string(requests[answerKey]) != want.String() || state == "" {
			t.Fatal("no question", code, reply)
		}
		return state
	}
	answer := func(state, body string) string {
		return call + `,"requestState":"` + state + `","inputResponses":{"elicitation":` + body + `}}`
	}
	state := ask()
	other := `{"name":"gw___records__confirm","arguments":{"n":2},"revision":"` + f.revision + `","requestState":"` + state + `","inputResponses":{"elicitation":{"action":"decline"}}}`
	if code, _ := f.fromPage(t, "POST", "", other); code != http.StatusConflict {
		t.Fatal("another request's answer was taken", code)
	}
	if code, _ := exchange(t, func(w http.ResponseWriter, r *http.Request) { f.s.readConnectorCall(w, r, "") }, "POST", "/api/connector-tools", answer(state, `{"action":"decline"}`)); code != http.StatusConflict {
		t.Fatal("the owner answered the app's question", code)
	}
	if code, _ := f.fromPage(t, "POST", "", answer(state, `{"action":"accept","content":{}}`)); code != http.StatusBadRequest {
		t.Fatal("an answer the form doesn't take", code)
	}
	code, reply := f.fromPage(t, "POST", "", answer(state, `{"action":"accept","content":{"sure":true}}`))
	if code != 200 || !strings.Contains(string(reply["content"]), `"text":"accept"`) {
		t.Fatal("the answer", code, reply)
	}
	if code, _ := f.fromPage(t, "POST", "", answer(state, `{"action":"accept","content":{"sure":true}}`)); code != http.StatusConflict {
		t.Fatal("a state was good twice", code)
	}
	state = ask()
	f.s.questions.mu.Lock()
	for _, q := range f.s.questions.waiting {
		q.expires = time.Now().Add(-time.Second)
	}
	f.s.questions.mu.Unlock()
	if code, _ := f.fromPage(t, "POST", "", answer(state, `{"action":"decline"}`)); code != http.StatusConflict {
		t.Fatal("an expired question was answered", code)
	}
	code, reply = f.fromPage(t, "POST", "", call+`}`)
	if code != 200 || !strings.Contains(string(reply["content"]), `"text":"decline"`) {
		t.Fatal("a caller that can't answer", code, reply)
	}
	if asked := []bool{<-f.asked, <-f.asked, <-f.asked}; asked[0] != true || asked[1] != true || asked[2] != false {
		t.Fatal("who could answer", asked)
	}
}

func TestPagesAndTheOwnerReadAConnectionsResourcesAndGetItsPrompts(t *testing.T) {
	f := newConnectionFixture(t)
	if code, reply := f.fromPage(t, "GET", "?endpoint=https://records.example/mcp&kind=http", ""); code != 200 || string(reply["id"]) != `"records"` {
		t.Fatal("resolve gives no id", code, reply)
	}
	if code, reply := f.fromPage(t, "GET", "/resources?connection=records&revision="+f.revision, ""); code != 200 || !strings.Contains(string(reply["resources"]), "records://today") ||
		!strings.Contains(string(reply["resourceTemplates"]), "records://{id}") {
		t.Fatal("resources", code, reply)
	}
	if code, reply := f.fromPage(t, "GET", "/prompts?connection=records", ""); code != 200 || !strings.Contains(string(reply["prompts"]), `"name":"summarize"`) {
		t.Fatal("prompts", code, reply)
	}
	if code, reply := f.fromPage(t, "POST", "/read", `{"connection":"records","uri":"records://7"}`); code != 200 || !strings.Contains(string(reply["contents"]), "hello") {
		t.Fatal("read", code, reply)
	}
	if code, reply := f.fromPage(t, "POST", "/read", `{"connection":"records","uri":"records://missing"}`); code != http.StatusBadGateway || !strings.Contains(string(reply["providerError"]), `"code":-32602`) {
		t.Fatal("the server's error", code, reply)
	}
	if code, _ := f.fromPage(t, "POST", "/read", `{"connection":"other","uri":"records://7"}`); code != http.StatusNotFound {
		t.Fatal("a connection that isn't", code)
	}
	if code, reply := f.fromPage(t, "POST", "/prompt", `{"connection":"records","name":"summarize","arguments":{"topic":"rain"}}`); code != 200 || string(reply["arguments"]) != `{"topic":"rain"}` {
		t.Fatal("prompt", code, reply)
	}
	if code, reply := exchange(t, f.s.ownerPrompts, "GET", "/api/connector-prompts", ""); code != 200 || !strings.Contains(string(reply["prompts"]), `"name":"gw___records__summarize"`) {
		t.Fatal("the owner's prompts", code, reply)
	}
	owned := func(w http.ResponseWriter, r *http.Request) { f.s.getConnectionPrompt(w, r, "") }
	if code, reply := exchange(t, owned, "POST", "/api/connector-prompts", `{"name":"gw___records__summarize","arguments":{"topic":"snow"}}`); code != 200 || string(reply["arguments"]) != `{"topic":"snow"}` {
		t.Fatal("the owner's prompt", code, reply)
	}
	if code, reply := exchange(t, f.s.ownerResources, "GET", "/api/connector-resources", ""); code != 200 || !strings.Contains(string(reply["connections"]), `"id":"records"`) {
		t.Fatal("the owner's resources", code, reply)
	}
}

// A held call goes when it is approved, with no one there to answer its server's question, which Skalet declines.
func TestAHeldCallThatGoesDeclinesItsServersQuestion(t *testing.T) {
	f := newConnectionFixture(t)
	code, reply := exchange(t, f.page.ServeHTTP, "POST", "/.skalet/host/held", `{"tool":"gw___records__confirm","arguments":{}}`)
	var c held.Call
	if code != 200 || json.Unmarshal(reply["call"], &c) != nil {
		t.Fatal("not held", code, reply)
	}
	code, reply = exchange(t, f.page.ServeHTTP, "POST", "/.skalet/host/held/decision", `{"id":"`+c.ID+`","approve":true}`)
	if code != 200 || json.Unmarshal(reply["call"], &c) != nil || c.Status != held.Sending {
		t.Fatal("the held call", code, reply)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if c, err := f.s.Held.Wait(ctx, c.ID); err != nil || c.Status != held.Sent || !strings.Contains(string(c.Result), `"text":"decline"`) || <-f.asked {
		t.Fatal("the held call", c.Status, err)
	}
}
