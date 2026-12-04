package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/toolgraph"
	"skalet.app/skalet/schemas"
)

const askGraph = `{"entry":"desk","nodes":[{"id":"desk","instructions":["Be brief."],"exports":["sales"]},` +
	`{"id":"sales","title":"Sales","instructions":["Answer for sales."],"exports":["label_task","region"],"run":{"runtime":"codex","model":"fast"}},` +
	`{"id":"region","description":"Answers for a region.","run":{"runtime":"codex"},` +
	`"input":{"type":"object","properties":{"region":{"type":"string"}},"required":["region"],"additionalProperties":false}}],"mostAsks":3}`

// An agent calls a node that answers on its own as one of the app's tools: the node's agent answers on its runtime and
// model, told the instructions that flow down to it, in a run that reads the asking turn's folder, with what the node
// holds: the app's function there, which the page answers as the node's agent's, and the node under it, which it calls
// in turn with the input that node declares. The calling agent sees none of it, the page sees every run and who
// called it, and a call is held to the node's input and to how many a turn's agents may make.
func TestAnAgentAsksANodeThatAnswersWithWhatItHolds(t *testing.T) {
	r := start(t)
	if _, err := r.server.Apps.Install(t.Context(), askingFor(t, "reports", "codex"), false); err != nil {
		t.Fatal(err)
	}
	s := &Server{Apps: r.server.Apps, o: Options{TaskHome: t.TempDir()}}
	s.owner = &ownerTools{s: s}
	o := s.owner
	fns, err := o.turnFunctions("reports", functions(labelTask))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := schemas.Parse("assistant-turn", []byte(`{"runtime":"codex","prompt":"Sort it.","graph":`+askGraph+`}`)); err != nil {
		t.Fatal(err)
	}
	for _, refused := range []string{
		strings.Replace(askGraph, `"runtime":"codex","model"`, `"runtime":"claude-code","model"`, 1),
		strings.Replace(askGraph, `"model":"fast"`, `"model":"huge"`, 1),
		strings.Replace(askGraph, `"title":"Sales",`, ``, 1),
		strings.Replace(askGraph, `"instructions":["Be brief."]`, `"instructions":["1","2","3","4","5","6","7","8"]`, 1),
		strings.Replace(askGraph, `"input":{"type":"object","properties"`, `"input":{"type":"string","properties"`, 1),
		strings.Replace(askGraph, `"id":"desk",`, `"id":"desk","input":{"type":"object"},`, 1),
		strings.ReplaceAll(askGraph, `"sales"`, `"send"`),
	} {
		if _, err := o.turnGraph("reports", json.RawMessage(refused), map[string]toolSource{}, fns); err == nil {
			t.Fatal("took", refused)
		}
	}
	graph, err := o.turnGraph("reports", json.RawMessage(askGraph), map[string]toolSource{}, fns)
	if err != nil {
		t.Fatal(err)
	}
	window, _ := o.watch(t.Context(), "asking", "reports", map[string]toolSource{})
	defer o.release("asking")
	o.offer("asking", fns, graph)
	o.mu.Lock()
	access := o.opens["asking"]
	o.mu.Unlock()
	if access == nil {
		t.Fatal("the turn was not offered")
	}
	call := func(turn string, as *turnAccess, method, params string) string {
		t.Helper()
		result, failure := o.call(t.Context(), turn, as, &jsonrpc.Message{Method: method, Params: []byte(params)})
		if failure != nil {
			t.Fatal(failure)
		}
		data, _ := json.Marshal(result)
		return string(data)
	}
	if got := call("asking", access, "tools/list", `{}`); !strings.Contains(got, `"name":"reports__sales"`) || !strings.Contains(got, `"title":"Sales"`) ||
		strings.Contains(got, "label_task") || strings.Contains(got, "reports__region") {
		t.Fatal("the asking agent's menu isn't the tool of the node it sees, alone", got)
	}
	if got := call("asking", access, "tools/call", `{"name":"reports__label_task","arguments":{"label":"x"}}`); !strings.Contains(got, "unavailable") {
		t.Fatal("the asking agent called what the node holds", got)
	}
	const question = `{"name":"reports__sales","arguments":{"question":"Which offer in offer.md is current?"}}`
	if got := call("asking", access, "tools/call", question); !strings.Contains(got, "no folder") {
		t.Fatal("a turn with no folder was read", got)
	}
	const folder = "6f1c2a4e-3b5d-4c7e-9f8a-1b2c3d4e5f60"
	o.working(access, folder)
	seen := make(chan viewEvent, 64)
	go func() { // the page: it answers each call, and sees every event
		for {
			select {
			case event := <-window:
				if fields, _ := event.value.(map[string]any); event.name == "call" {
					id, _ := fields["id"].(string)
					o.mu.Lock()
					waiting := o.calls[id]
					o.mu.Unlock()
					if waiting != nil {
						waiting.answer <- json.RawMessage(`{"id":"` + id + `","result":{"labelled":true}}`)
					}
				}
				seen <- event
			case <-t.Context().Done():
				return
			}
		}
	}()
	var forwarded []engineTurn
	var reads, tools, labelled, nested string
	answer := "event: text\ndata: {\"text\":\"Looking.\"}\n\nevent: done\ndata: {\"ok\":true,\"text\":\"Offer 3 is current.\"}\n\n"
	s.o.executeTask = func(_ *Server, _ context.Context, _, path string, body []byte, h http.Header) (*http.Response, error) {
		var turn engineTurn
		if path != "/turns" || json.Unmarshal(body, &turn) != nil {
			t.Fatal("incorrect engine request", string(body))
		}
		asked, ok := o.authorized(turn.Turn, h.Get("X-Skalet-Session-Capability"))
		if !ok || h.Get("X-Skalet-Session-App") != "reports" {
			t.Fatal("the asked run has no capability of its own")
		}
		forwarded = append(forwarded, turn)
		if turn.Prompt == `{"region":"north"}` {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("event: done\ndata: {\"ok\":true,\"text\":\"North.\"}\n\n"))}, nil
		}
		reads = o.readsOf(asked)
		tools = call(turn.Turn, asked, "tools/list", `{}`)
		labelled = call(turn.Turn, asked, "tools/call", `{"name":"reports__label_task","arguments":{"label":"current"}}`)
		nested = call(turn.Turn, asked, "tools/call", `{"name":"reports__region","arguments":{ "region": "north" }}`)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(answer))}, nil
	}
	got := call("asking", access, "tools/call", question)
	if !strings.Contains(got, "Offer 3 is current.") || strings.Contains(got, `"isError":true`) {
		t.Fatal("the agent didn't get the answer", got)
	}
	if len(forwarded) != 2 {
		t.Fatal("the node's agent didn't ask the node under it", forwarded)
	}
	sales, region := forwarded[0], forwarded[1]
	if sales.Runtime != "codex" || sales.Model != "fast" || sales.Prompt != "Which offer in offer.md is current?" || strings.Join(sales.Instructions, "|") != "Be brief.|Answer for sales." ||
		sales.Task != "" || sales.Session != "" || reads != folder {
		t.Fatal("the asked run isn't the node's, told what flows down to it, reading the asker's folder", sales, reads)
	}
	if !strings.Contains(tools, `"name":"reports__label_task"`) || !strings.Contains(tools, `"name":"reports__region"`) || !strings.Contains(tools, `"required":["region"]`) {
		t.Fatal("the node's agent doesn't have what the node holds", tools)
	}
	if !strings.Contains(labelled, "labelled") || !strings.Contains(nested, "North.") || strings.Join(region.Instructions, "|") != "Be brief.|Answer for sales." {
		t.Fatal("the node's agent couldn't call or ask what the node holds", labelled, nested, region)
	}
	events := []string{}
	for range 6 {
		event := <-seen
		fields, _ := event.value.(map[string]any)
		events = append(events, fmt.Sprintf("%s:%v %v %v %v", event.name, fields["node"], fields["state"], fields["run"] == sales.Turn, fields["from"] == sales.Turn))
	}
	if strings.Join(events, " ") != "call:<nil> <nil> true false run:region started false true run:region done false true run:sales started false false run:sales text false false run:sales done false false" {
		t.Fatal("the page didn't see the runs, who asked them and who called", events)
	}
	for _, refused := range []string{`{"name":"reports__sales","arguments":{"question":"   "}}`,
		`{"name":"reports__sales","arguments":{"question":"` + strings.Repeat("a", toolgraph.QuestionChars+1) + `"}}`,
		`{"name":"reports__sales","arguments":{"question":"x","files":[]}}`, `{"name":"reports__desk","arguments":{"question":"x"}}`,
		`{"name":"reports__region","arguments":{"region":"north"}}`, `{"name":"ask","arguments":{"node":"sales","question":"x"}}`} {
		if got := call("asking", access, "tools/call", refused); !strings.Contains(got, `"isError":true`) {
			t.Fatal("a node's tool took", refused)
		}
	}
	answer = "event: done\ndata: {\"ok\":false,\"error\":\"The isolated runtime could not complete the turn.\"}\n\n"
	s.o.executeTask = func(_ *Server, _ context.Context, _, _ string, _ []byte, _ http.Header) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(answer))}, nil
	}
	if got := call("asking", access, "tools/call", question); !strings.Contains(got, `"isError":true`) || !strings.Contains(got, "could not answer") {
		t.Fatal("a run that failed answered", got)
	}
	if got := call("asking", access, "tools/call", question); !strings.Contains(got, "as many as it may") {
		t.Fatal("the turn's agents asked more than the turn said they may", got)
	}
}

// A turn with no folder has no tools, task or session: an app's, and Skalet's own, which otherwise may call every tool.
func TestATurnWithNoFolderHasNothingElse(t *testing.T) {
	r := start(t)
	if _, err := r.server.Apps.Install(t.Context(), askingFor(t, "reports", "codex"), false); err != nil {
		t.Fatal(err)
	}
	s := &Server{Apps: r.server.Apps, Activity: r.server.Activity, o: Options{TaskHome: t.TempDir()}}
	s.owner = &ownerTools{s: s}
	var forwarded engineTurn
	s.o.executeTask = func(_ *Server, _ context.Context, _, _ string, body []byte, _ http.Header) (*http.Response, error) {
		_ = json.Unmarshal(body, &forwarded)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("event: done\ndata: {\"ok\":true,\"text\":\"sales\"}\n\n"))}, nil
	}
	for body, want := range map[string]int{
		`{"runtime":"codex","prompt":"Which unit?","folder":"none"}`:                  http.StatusOK,
		`{"runtime":"codex","prompt":"Which unit?","folder":"none","task":"route:1"}`: http.StatusBadRequest,
		`{"runtime":"codex","prompt":"Which unit?","folder":"none","session":"s1"}`:   http.StatusBadRequest,
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/.skalet/host/session", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.appSessionFor(w, req, "reports")
		if w.Code != want {
			t.Fatal(body, w.Code, w.Body.String())
		}
	}
	if forwarded.Folder != "none" {
		t.Fatal("the engine wasn't told the turn has no folder", forwarded)
	}
	var listed []map[string]any
	s.o.executeTask = func(_ *Server, _ context.Context, _, _ string, body []byte, _ http.Header) (*http.Response, error) {
		_ = json.Unmarshal(body, &forwarded)
		s.owner.mu.Lock()
		access := s.owner.opens[forwarded.Turn]
		s.owner.mu.Unlock()
		listed = s.owner.turnList("", access)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("event: done\ndata: {\"ok\":true,\"text\":\"sales\"}\n\n"))}, nil
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/assistant/turns", strings.NewReader(`{"runtime":"codex","prompt":"Which unit?","folder":"none"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.sessionTurn(w, req, "")
	if w.Code != http.StatusOK || listed == nil || len(listed) != 0 {
		t.Fatal("Skalet's own turn with no folder was given tools", w.Code, listed)
	}
}

// A page names its own functions in its graph as it names them, without its app's id.
func TestAGraphTakesTheAppsOwnNames(t *testing.T) {
	r := start(t)
	if _, err := r.server.Apps.Install(t.Context(), askingFor(t, "reports", "codex"), false); err != nil {
		t.Fatal(err)
	}
	s := &Server{Apps: r.server.Apps, o: Options{TaskHome: t.TempDir()}}
	s.owner = &ownerTools{s: s}
	fns, err := s.owner.turnFunctions("reports", functions(labelTask))
	if err != nil {
		t.Fatal(err)
	}
	own := `{"entry":"desk","nodes":[{"id":"desk","exports":["label_task"]}]}`
	graph, err := s.owner.turnGraph("reports", json.RawMessage(own), map[string]toolSource{}, fns)
	if err != nil {
		t.Fatal(err)
	}
	if graph.Outline() != "- reports__label_task" {
		t.Fatal("the page's own names didn't name its tools", graph.Outline())
	}
}
