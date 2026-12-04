package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/engine"
	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/owner"
)

func TestOwnerInitializationAddsNoContext(t *testing.T) {
	o := &ownerTools{}
	result, failure := o.call(t.Context(), "", &turnAccess{}, &jsonrpc.Message{Method: "initialize"})
	fields, ok := result.(map[string]any)
	if failure != nil || !ok || fields["instructions"] != nil || fields["capabilities"] == nil {
		t.Fatalf("owner MCP initialization: %#v, %v", result, failure)
	}
}

// The test transport exercises the same per-turn HTTP capability as a vendor client.
func fixtureEngine(s *Server, ctx context.Context, method, path string, body []byte, headers http.Header) (*http.Response, error) {
	reply := func(b string) *http.Response {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(b))}
	}
	if path == "/runtimes" {
		return reply(`{"runtimes":[{"id":"claude-code","name":"Claude Code","ready":true,"detail":"fixture available","model":{"options":[]}}]}`), nil
	}
	if method != "POST" || path != "/turns" {
		return &http.Response{StatusCode: 404, Body: http.NoBody}, nil
	}
	var t engineTurn
	if err := json.Unmarshal(body, &t); err != nil {
		return nil, err
	}
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "open_app", "arguments": map[string]string{"app": t.Prompt}}})
	req := httptest.NewRequestWithContext(ctx, "POST", "/mcp?turn="+t.Turn, bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer "+headers.Get("X-Skalet-Session-Capability"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.owner.ServeHTTP(w, req)
	var events bytes.Buffer
	writeEvent(&events, "text", map[string]string{"text": "Opening…"})
	writeEvent(&events, "tool", map[string]string{"tool": "mcp__skalet__open_app", "summary": w.Body.String()})
	writeEvent(&events, "done", map[string]any{"ok": true, "text": "Opened " + t.Prompt + "."})
	return reply(events.String()), nil
}

// The engine's events are read for as long as the turn's response wants them: when it ends with events still to
// come, nobody takes them, and the reader ends rather than wait for ever.
func TestTheEventReaderEndsWithItsTurn(t *testing.T) {
	stream := strings.NewReader(strings.Repeat("event: text\ndata: {\"text\":\"more\"}\n\n", 100))
	ctx, stop := context.WithCancel(context.Background())
	events, ended := make(chan sse), make(chan struct{})
	go func() {
		readEvents(ctx, stream, events)
		close(ended)
	}()
	if event := <-events; event.name != "text" {
		t.Fatal(event)
	}
	stop() // the turn's response has gone, with 99 events unread
	select {
	case <-ended:
	case <-time.After(10 * time.Second): // the race's own limit: it ends at once, or never
		t.Fatal("the reader outlived its turn")
	}
}

func TestTheSidebarAsksTheEngine(t *testing.T) {
	r := start(t)
	_, view := installApp(t, r, examples(t, "static-hello"))
	// The engine is Skalet's own: no app of the owner's, and not theirs to remove.
	if _, body := send(t, "GET", r.url("/api/apps"), "", nil); strings.Contains(body, engine.ID) {
		t.Fatal("the engine was listed:", body)
	}
	if status, _ := send(t, "DELETE", r.url("/api/apps/"+engine.ID), "", nil); status.StatusCode != 403 {
		t.Fatal("the engine was removed:", status.StatusCode)
	}
	// It gets the runtime's folder and the owner's tools.
	if _, body := send(t, "GET", r.url("/api/assistant/runtimes"), "", nil); !strings.Contains(body, `"detail":"fixture available"`) {
		t.Fatal(body)
	}
	if status, _ := send(t, "POST", r.url("/api/assistant/turns"), `{"runtime":"gemini","prompt":"hi"}`, nil); status.StatusCode != 400 {
		t.Fatal("a runtime Skalet doesn't know:", status.StatusCode)
	}
	request, err := http.NewRequestWithContext(context.Background(), "POST", r.url("/api/assistant/turns"),
		strings.NewReader(`{"runtime":"claude-code","prompt":"static-hello","model":"fast"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("content-type", "application/json")
	request.Header.Set(owner.Header, ownersToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	names, opened := []string{}, ""
	scanner := bufio.NewScanner(response.Body)
	var name string
	for scanner.Scan() {
		line := scanner.Text()
		if after, ok := strings.CutPrefix(line, "event: "); ok {
			name = after
			names = append(names, name)
		}
		if after, ok := strings.CutPrefix(line, "data: "); ok && name == "open" {
			var open struct{ URL string }
			_ = json.Unmarshal([]byte(after), &open)
			opened = open.URL
		}
	}
	if len(names) < 5 || names[0] != "turn" || names[len(names)-1] != "done" || !slices.Contains(names, "text") ||
		!slices.Contains(names, "tool") || view.Open == nil || opened != *view.Open {
		t.Fatalf("events %v, opened %q", names, opened)
	}
	// The request and its reply are Skalet's own thread.
	_, body := send(t, "GET", r.url("/api/sessions"), "", nil)
	if !strings.Contains(body, `"kind":"you","text":"static-hello"`) || !strings.Contains(body, `"kind":"reply","text":"Opened static-hello."`) {
		t.Fatal(body)
	}
	// The owner's tools are a turn's alone, through its own gateway: neither the launcher nor an app's front serves them.
	tools := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for _, at := range []string{r.url("/.skalet/owner"), *view.Open + "/.skalet/owner"} {
		if status, _ := send(t, "POST", at, tools, nil); status.StatusCode == 200 {
			t.Fatal("the owner's tools answered outside a turn's gateway:", at)
		}
	}
}
