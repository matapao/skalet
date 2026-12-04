package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"skalet.app/skalet/internal/paths"
)

// legacyMCP is an older MCP server: 2025-11-25's Streamable HTTP, with a session, which answers a request before
// initialize with 400; or, sse, 2024-11-05's HTTP+SSE transport. Its tool confirm asks for a sample first, which
// Skalet never declares, then a question, on the stream, before it answers.
type legacyMCP struct {
	t        *testing.T
	sse      bool
	mu       sync.Mutex
	methods  []string
	declared []any
	answers  []map[string]any // the client's answers to the server's requests
	replies  chan map[string]any
	streams  sync.Map // sse: each session's stream, by its id
	deleted  bool
}

func newLegacyMCP(t *testing.T, sse bool) *legacyMCP {
	return &legacyMCP{t: t, sse: sse, replies: make(chan map[string]any, 4)}
}

func (m *legacyMCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && m.sse:
		w.Header().Set("Content-Type", "text/event-stream")
		id, stream := rand.Text(), make(chan []byte, 16)
		m.streams.Store(id, stream)
		defer m.streams.Delete(id)
		_, _ = fmt.Fprintf(w, "event: endpoint\ndata: /messages?id=%s\n\n", id)
		for {
			if http.NewResponseController(w).Flush() != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case b := <-stream:
				_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			}
		}
	case r.Method == http.MethodDelete:
		m.mu.Lock()
		m.deleted = true
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var msg map[string]any
	if json.NewDecoder(r.Body).Decode(&msg) != nil {
		m.t.Error("not a message")
		return
	}
	method, _ := msg["method"].(string)
	if method == "" {
		m.replies <- msg // an answer to one of the server's requests
		w.WriteHeader(http.StatusAccepted)
		return
	}
	m.mu.Lock()
	m.methods = append(m.methods, method)
	m.mu.Unlock()
	if !m.sse && method != "initialize" && r.Header.Get("Mcp-Session-Id") != "session" {
		http.Error(w, "Bad Request: Server not initialized", http.StatusBadRequest)
		return
	}
	if method == "notifications/initialized" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if m.sse {
		found, ok := m.streams.Load(r.URL.Query().Get("id"))
		stream, _ := found.(chan []byte)
		if !ok {
			m.t.Error("no such session")
			return
		}
		w.WriteHeader(http.StatusAccepted)
		go m.handle(msg, method, func(b []byte) { stream <- b })
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	if method == "initialize" {
		w.Header().Set("Mcp-Session-Id", "session")
	}
	m.handle(msg, method, func(b []byte) {
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		_ = http.NewResponseController(w).Flush()
	})
}

func (m *legacyMCP) handle(msg map[string]any, method string, out func([]byte)) {
	send := func(v map[string]any) {
		v["jsonrpc"] = "2.0"
		b, _ := json.Marshal(v)
		out(b)
	}
	params, _ := msg["params"].(map[string]any)
	var result any
	switch method {
	case "initialize":
		m.mu.Lock()
		m.declared = append(m.declared, params["capabilities"])
		m.mu.Unlock()
		result = map[string]any{"protocolVersion": params["protocolVersion"], "instructions": "older",
			"capabilities": map[string]any{"tools": map[string]any{}, "prompts": map[string]any{}, "resources": map[string]any{}}}
	case "tools/list":
		result = map[string]any{"tools": []any{map[string]any{"name": "confirm", "inputSchema": map[string]any{"type": "object"}}}}
	case "prompts/list":
		result = map[string]any{"prompts": []any{map[string]any{"name": "greet"}}}
	case "resources/templates/list":
		send(map[string]any{"id": msg["id"], "error": map[string]any{"code": -32601, "message": "Method not found"}})
		return
	case "resources/list":
		result = map[string]any{"resources": []any{map[string]any{"name": "Notes", "uri": "file:///notes.txt"}}}
	case "resources/read":
		result = map[string]any{"contents": []any{map[string]any{"uri": params["uri"], "text": "notes"}}}
	case "tools/call":
		send(map[string]any{"id": 7, "method": "sampling/createMessage", "params": map[string]any{"messages": []any{}, "maxTokens": 10}})
		sampled := m.reply()
		send(map[string]any{"method": "notifications/progress", "params": map[string]any{"progressToken": 1, "progress": 1}})
		send(map[string]any{"id": "q-1", "method": "elicitation/create", "params": question["params"]})
		answered := m.reply()
		answer, _ := answered["result"].(map[string]any)
		action, _ := answer["action"].(string)
		if sampled["error"] == nil || sampled["id"] != float64(7) || answered["id"] != "q-1" {
			m.t.Error("the client's answers", sampled, answered)
		}
		result = map[string]any{"content": []any{map[string]any{"type": "text", "text": action}}}
	default:
		m.t.Error("unexpected", method)
		return
	}
	send(map[string]any{"id": msg["id"], "result": result})
}

// reply is the client's next answer to one of the server's requests.
func (m *legacyMCP) reply() map[string]any {
	select {
	case r := <-m.replies:
		m.mu.Lock()
		m.answers = append(m.answers, r)
		m.mu.Unlock()
		return r
	case <-m.t.Context().Done():
		return nil
	}
}

func TestAnOlderServerIsInitializedAndAskedOnItsStream(t *testing.T) {
	for _, sse := range []bool{false, true} {
		t.Run(map[bool]string{false: "2025-11-25", true: "2024-11-05 sse"}[sse], func(t *testing.T) {
			m := newLegacyMCP(t, sse)
			server := httptest.NewServer(m)
			defer server.Close()
			s, err := Open(paths.Account(t.TempDir()), TransportRequest)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			kind := map[bool]string{false: "http", true: "sse"}[sse]
			added, err := s.Add(t.Context(), "", Definition{ID: "notes", Kind: kind, URL: server.URL}, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(added.Tools) != 1 || len(added.Prompts) != 1 || len(added.Templates) != 0 || len(added.Resources) != 1 || !added.Readable || added.Instructions != "older" {
				t.Fatalf("%+v", added.Catalog)
			}
			if err := s.Change("notes", added.Revision, true, false); err != nil {
				t.Fatal(err)
			}
			revision := s.List(true)[0].Revision
			var asked json.RawMessage
			ask := func(_ context.Context, request json.RawMessage) (json.RawMessage, error) {
				asked = request
				return json.RawMessage(`{"action":"accept","content":{"sure":true}}`), nil
			}
			result, err := s.Call(t.Context(), "notes", "confirm", nil, "reports", nil, revision, ask)
			if err != nil || !strings.Contains(string(result), `"text":"accept"`) || named(asked, "method") != "elicitation/create" {
				t.Fatal(string(result), err, string(asked))
			}
			if result, err = s.Call(t.Context(), "notes", "confirm", nil, "reports", nil, revision, nil); err != nil || !strings.Contains(string(result), `"text":"decline"`) {
				t.Fatal("no one to ask", string(result), err)
			}
			if result, err = s.Read(t.Context(), "notes", "file:///notes.txt", "reports", nil, revision, nil); err != nil || !strings.Contains(string(result), `"text":"notes"`) {
				t.Fatal(string(result), err)
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			sampled, _ := m.answers[0]["error"].(map[string]any)
			if sampled["code"] != float64(-32601) || len(m.declared) < 3 {
				t.Fatal("sampling was taken", sampled)
			}
			// discovery, the call with someone to ask, the call without
			withAsker, _ := m.declared[1].(map[string]any)
			without, _ := m.declared[2].(map[string]any)
			if withAsker["elicitation"] == nil || without["elicitation"] != nil {
				t.Fatal("capabilities", m.declared)
			}
			if !sse && (!m.deleted || m.methods[0] != "server/discover" || m.methods[1] != "initialize") {
				t.Fatal("the session", m.methods, m.deleted)
			}
			if sse && slices.Contains(m.methods, "server/discover") {
				t.Fatal("an sse server was asked what it speaks")
			}
		})
	}
}

func TestAQuestionSkaletDoesntShowIsDeclinedUnasked(t *testing.T) {
	for _, request := range []string{
		`{"method":"elicitation/create","params":{"mode":"url","message":"Go there","url":"https://example.com/","elicitationId":"1"}}`,
		`{"method":"elicitation/create","params":{"message":"Nested","requestedSchema":{"type":"object","properties":{"a":{"type":"object"}}}}}`,
		`{"method":"elicitation/create","params":{"message":"No form"}}`,
	} {
		asked := false
		session := &mcpSession{ask: func(context.Context, json.RawMessage) (json.RawMessage, error) {
			asked = true
			return json.RawMessage(`{"action":"cancel"}`), nil
		}}
		if answer := session.question(t.Context(), json.RawMessage(request)); string(answer) != string(declined) || asked {
			t.Fatal(request, string(answer))
		}
	}
	failing := &mcpSession{ask: func(context.Context, json.RawMessage) (json.RawMessage, error) {
		return nil, errors.New("no one answered")
	}}
	request, _ := json.Marshal(question)
	if answer := failing.question(t.Context(), request); string(answer) != string(cancelled) {
		t.Fatal("an unanswered question", string(answer))
	}
	for answer, ok := range map[string]bool{
		`{"action":"accept","content":{"sure":true,"color":"blue","note":"ok"}}`: true,
		`{"action":"accept","content":{"sure":"yes"}}`:                           false,
		`{"action":"accept","content":{"sure":true,"color":"green"}}`:            false,
		`{"action":"accept"}`:                          false,
		`{"action":"decline"}`:                         true,
		`{"action":"decline","content":{"sure":true}}`: false,
		`{"action":"maybe"}`:                           false,
	} {
		if err := CheckAnswer(request, json.RawMessage(answer)); (err == nil) != ok {
			t.Error(answer, err)
		}
	}
}

func TestHeaderValuesAndParameters(t *testing.T) {
	for value, want := range map[string]string{"lookup": "lookup", "records://a b": "records://a b", " padded": "=?base64?IHBhZGRlZA==?=",
		"=?base64?eA==?=": "=?base64?PT9iYXNlNjQ/ZUE9PT89?=", "line\nbreak": "=?base64?bGluZQpicmVhaw==?="} {
		if got := headerValue(value); got != want {
			t.Errorf("%q: %q", value, got)
		}
	}
	for schema, ok := range map[string]bool{
		`{"type":"object","properties":{"a":{"type":"integer","x-mcp-header":"A"},"b":{"type":"string","x-mcp-header":"B-2"}}}`: true,
		`{"type":"object","properties":{"a":{"type":"string","x-mcp-header":"A"},"b":{"type":"string","x-mcp-header":"a"}}}`:    false,
		`{"type":"object","properties":{"a":{"type":"number","x-mcp-header":"A"}}}`:                                             false,
		`{"type":"object","properties":{"a":{"type":"string","x-mcp-header":"Not a token"}}}`:                                   false,
		`{"type":"object","anyOf":[{"properties":{"a":{"type":"string","x-mcp-header":"A"}}}]}`:                                 false,
		`{"type":"object","$defs":{"a":{"type":"string","x-mcp-header":"A"}}}`:                                                  false,
		`{"type":"object","x-mcp-header":"Root"}`:                                                                               false,
		`{"type":"object","properties":{"a":{"type":"string","default":{"x-mcp-header":1}}}}`:                                   true,
	} {
		var decoded any
		_ = json.Unmarshal([]byte(schema), &decoded)
		if _, got := headerParams(decoded); got != ok {
			t.Error(schema, got)
		}
	}
}

// A server with nothing but tools is signed as it was before prompts and templates were: its connections stay as the
// owner approved them.
func TestAToolsOnlyCatalogKeepsItsFingerprint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			ID     int
			Method string
		}
		_ = json.NewDecoder(r.Body).Decode(&msg)
		results := map[string]any{"initialize": map[string]any{"protocolVersion": "2025-06-18"},
			"tools/list": map[string]any{"tools": []any{map[string]any{"name": "t", "inputSchema": map[string]any{"type": "object"}}}}}
		if msg.Method == "notifications/initialized" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if results[msg.Method] == nil {
			http.Error(w, "unknown", http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": results[msg.Method]})
	}))
	defer server.Close()
	raw, err := TransportRequest(t.Context(), Request{Action: "discover", Kind: "http", URL: server.URL})
	c, _ := readCatalog(raw)
	want := fmt.Sprintf("%x", sha256.Sum256([]byte(`[{"description":"","inputSchema":{"type":"object"},"name":"t"}]`)))
	if err != nil || c.Fingerprint != want || c.Readable || c.Prompts != nil {
		t.Fatal(c, err)
	}
}
