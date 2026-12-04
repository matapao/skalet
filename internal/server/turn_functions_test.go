package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"skalet.app/skalet/internal/jsonrpc"
)

func functions(items ...string) []json.RawMessage {
	raw := make([]json.RawMessage, 0, len(items))
	for _, item := range items {
		raw = append(raw, json.RawMessage(item))
	}
	return raw
}

const labelTask = `{"name":"label_task","description":"Label a task.","input":{"type":"object","properties":{"label":{"type":"string"}},"required":["label"],"additionalProperties":false},"annotations":{"idempotentHint":true}}`

// answer is the app's answer to a call, as its page or service sends it.
func answer(t *testing.T, s *Server, app, body string) int {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), "POST", "/.skalet/host/session/answer", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.answerFunction(w, r, app)
	return w.Code
}

// A turn's functions are checked: Skalet's own turns offer none, and a reserved name, a name another function took,
// and an input that isn't an object's schema are refused.
func TestATurnsFunctionsAreChecked(t *testing.T) {
	r := start(t)
	if _, err := r.server.Apps.Install(t.Context(), examples(t, "static-hello"), false); err != nil {
		t.Fatal(err)
	}
	o := r.server.owner
	if got, err := o.turnFunctions("static-hello", functions(labelTask)); err != nil || got["static-hello__label_task"] == nil {
		t.Fatal("a function was refused", err)
	}
	for _, refused := range []struct {
		app   string
		items []string
	}{
		{"", []string{labelTask}},
		{"static-hello", []string{strings.Replace(labelTask, "label_task", "send", 1)}},
		{"static-hello", []string{labelTask, labelTask}},
		{"static-hello", []string{`{"name":"label_task","description":"Label.","input":{"type":"string"}}`}},
		{"static-hello", []string{`{"name":"label_task","description":"Label.","input":{"type":"object","minLength":"x"}}`}},
	} {
		if _, err := o.turnFunctions(refused.app, functions(refused.items...)); err == nil {
			t.Fatalf("%q offered %v", refused.app, refused.items)
		}
	}
}

// An agent's call of its turn's function reaches the request that started the turn as an event, its input held to the
// function's schema first, and the app's answer comes back to the agent; only that app answers, and only once.
func TestAnAppAnswersItsTurnsFunctions(t *testing.T) {
	s := start(t).server
	o := s.owner
	fns, err := o.turnFunctions("notes", functions(labelTask))
	if err != nil {
		t.Fatal(err)
	}
	window, _ := o.watch(t.Context(), "turn", "notes", map[string]toolSource{})
	defer o.release("turn")
	o.offer("turn", fns, nil)
	o.mu.Lock()
	access := o.opens["turn"]
	o.mu.Unlock()
	if access == nil {
		t.Fatal("the turn was not offered")
	}
	call := func(ctx context.Context, method, params string) string {
		result, failure := o.call(ctx, "turn", access, &jsonrpc.Message{Method: method, Params: []byte(params)})
		if failure != nil {
			t.Error(failure)
		}
		data, _ := json.Marshal(result)
		return string(data)
	}
	if list := call(t.Context(), "tools/list", "{}"); !strings.Contains(list, `"name":"notes__label_task"`) || !strings.Contains(list, `"idempotentHint":true`) {
		t.Fatal("the agent isn't offered the function", list)
	}
	if got := call(t.Context(), "tools/call", `{"name":"notes__label_task","arguments":{"label":7}}`); !strings.Contains(got, `"isError":true`) || len(window) != 0 {
		t.Fatal("a call whose input breaks the schema reached the app", got)
	}
	result := make(chan string, 1)
	go func() {
		result <- call(t.Context(), "tools/call", `{"name":"notes__label_task","arguments":{"label":"Urgent"}}`)
	}()
	event := <-window
	fields, _ := event.value.(map[string]any)
	id, _ := fields["id"].(string)
	args, _ := fields["arguments"].(json.RawMessage)
	if event.name != "call" || fields["name"] != "label_task" || string(args) != `{"label":"Urgent"}` || id == "" {
		t.Fatal("the call event isn't the call", event)
	}
	if code := answer(t, s, "other", `{"id":"`+id+`","result":{"labelled":true}}`); code != 404 {
		t.Fatal("another app answered", code)
	}
	if code := answer(t, s, "notes", `{"id":"`+id+`","result":{"labelled":true},"error":"both"}`); code != 400 {
		t.Fatal("an answer with a result and an error was taken", code)
	}
	if code := answer(t, s, "notes", `{"id":"`+id+`","result":{"labelled":true}}`); code != 204 {
		t.Fatal("the app's answer was refused", code)
	}
	got := <-result
	if !strings.Contains(got, `"structuredContent":{"labelled":true}`) || strings.Contains(got, `"isError":true`) {
		t.Fatal("the agent didn't get the app's answer", got)
	}
	if code := answer(t, s, "notes", `{"id":"`+id+`","result":{}}`); code != 404 {
		t.Fatal("a call was answered twice", code)
	}

	go func() {
		result <- call(t.Context(), "tools/call", `{"name":"notes__label_task","arguments":{"label":"Later"}}`)
	}()
	event = <-window
	fields, _ = event.value.(map[string]any)
	id, _ = fields["id"].(string)
	if code := answer(t, s, "notes", `{"id":"`+id+`","error":"The person said no."}`); code != 204 {
		t.Fatal(code)
	}
	if got := <-result; !strings.Contains(got, "The person said no.") || !strings.Contains(got, `"isError":true`) {
		t.Fatal("the app's error didn't reach the agent", got)
	}

	ended, end := context.WithCancel(t.Context())
	go func() {
		result <- call(ended, "tools/call", `{"name":"notes__label_task","arguments":{"label":"Never"}}`)
	}()
	<-window
	end()
	if got := <-result; !strings.Contains(got, "did not answer") {
		t.Fatal("a call outlived its turn", got)
	}
}

// A function may declare its output: the agent sees it as the tool's outputSchema, and an answer that doesn't hold to
// it reaches the agent as an error, never as the function's result.
func TestAFunctionsAnswersHoldToItsOutput(t *testing.T) {
	s := start(t).server
	o := s.owner
	const showOffer = `{"name":"show_offer","description":"Show an offer to the person.","input":{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]},"output":{"type":"object","properties":{"shown":{"type":"boolean"}},"required":["shown"],"additionalProperties":false}}`
	if _, err := o.turnFunctions("notes", functions(strings.Replace(showOffer, `"output":{"type":"object"`, `"output":{"type":"array"`, 1))); err == nil {
		t.Fatal("an output that isn't an object's schema was taken")
	}
	fns, err := o.turnFunctions("notes", functions(showOffer))
	if err != nil {
		t.Fatal(err)
	}
	window, _ := o.watch(t.Context(), "turn", "notes", map[string]toolSource{})
	defer o.release("turn")
	o.offer("turn", fns, nil)
	o.mu.Lock()
	access := o.opens["turn"]
	o.mu.Unlock()
	if access == nil {
		t.Fatal("the turn was not offered")
	}
	call := func(params string) string {
		result, _ := o.call(t.Context(), "turn", access, &jsonrpc.Message{Method: "tools/call", Params: []byte(params)})
		data, _ := json.Marshal(result)
		return string(data)
	}
	list, _ := o.call(t.Context(), "turn", access, &jsonrpc.Message{Method: "tools/list", Params: []byte(`{}`)})
	if data, _ := json.Marshal(list); !strings.Contains(string(data), `"outputSchema":{"type":"object"`) {
		t.Fatal("the agent isn't told the function's output", string(data))
	}
	for answerBody, want := range map[string]string{
		`"result":{"shown":true}`:         `"structuredContent":{"shown":true}`,
		`"result":{"shown":"yes"}`:        "doesn't hold to its output",
		`"result":["shown"]`:              "doesn't hold to its output",
		`"error":"The person closed it."`: "The person closed it.",
	} {
		result := make(chan string, 1)
		go func() { result <- call(`{"name":"notes__show_offer","arguments":{"id":"offer-3"}}`) }()
		event := <-window
		fields, _ := event.value.(map[string]any)
		id, _ := fields["id"].(string)
		if code := answer(t, s, "notes", `{"id":"`+id+`",`+answerBody+`}`); code != 204 {
			t.Fatal(code)
		}
		if got := <-result; !strings.Contains(got, want) {
			t.Fatal(answerBody, got)
		}
	}
}
