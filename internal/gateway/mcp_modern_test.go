package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/paths"
)

// modernMCP is an MCP server that speaks 2026-07-28 alone, as its specification has it: POST only, no session, every
// request's version and capabilities in its _meta, its method and what it names in headers. Its tool confirm asks a
// question (input_required) rounds times before it answers.
type modernMCP struct {
	t      *testing.T
	mu     sync.Mutex
	seen   []modernRequest
	rounds int
}

type modernRequest struct {
	id     string
	method string
	header http.Header
	params map[string]any
}

// question is confirm's form.
var question = map[string]any{"method": "elicitation/create", "params": map[string]any{"mode": "form", "message": "Send it?",
	"requestedSchema": map[string]any{"type": "object", "properties": map[string]any{"sure": map[string]any{"type": "boolean"},
		"note": map[string]any{"type": "string", "maxLength": 20}, "color": map[string]any{"type": "string", "enum": []any{"red", "blue"}, "enumNames": []any{"Red", "Blue"}}},
		"required": []any{"sure"}}}}

func (m *modernMCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var msg struct {
		ID     json.RawMessage
		Method string
		Params map[string]any
	}
	if json.NewDecoder(r.Body).Decode(&msg) != nil {
		m.t.Error("not a message")
		return
	}
	m.mu.Lock()
	m.seen = append(m.seen, modernRequest{string(msg.ID), msg.Method, r.Header.Clone(), msg.Params})
	rounds := m.rounds
	m.mu.Unlock()
	reply := func(status int, v map[string]any) {
		v["jsonrpc"], v["id"] = "2.0", msg.ID
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	meta, _ := msg.Params["_meta"].(map[string]any)
	if meta == nil || meta["io.modelcontextprotocol/protocolVersion"] != modernVersion || meta["io.modelcontextprotocol/clientCapabilities"] == nil {
		reply(http.StatusBadRequest, map[string]any{"error": map[string]any{"code": -32602, "message": "Missing _meta"}})
		return
	}
	if r.Header.Get("MCP-Protocol-Version") != modernVersion || r.Header.Get("Mcp-Method") != msg.Method || r.Header.Get("Mcp-Session-Id") != "" {
		reply(http.StatusBadRequest, map[string]any{"error": map[string]any{"code": headerMismatch, "message": "Header mismatch"}})
		return
	}
	named, _ := msg.Params["name"].(string)
	uri, _ := msg.Params["uri"].(string)
	if (msg.Method == "tools/call" || msg.Method == "prompts/get") && r.Header.Get("Mcp-Name") != named ||
		msg.Method == "resources/read" && r.Header.Get("Mcp-Name") != uri {
		reply(http.StatusBadRequest, map[string]any{"error": map[string]any{"code": headerMismatch, "message": "Header mismatch"}})
		return
	}
	result := map[string]any{"resultType": "complete"}
	switch msg.Method {
	case "server/discover":
		result["supportedVersions"] = []string{modernVersion}
		result["capabilities"] = map[string]any{"tools": map[string]any{}, "prompts": map[string]any{}, "resources": map[string]any{}}
		result["instructions"] = "From 2026"
		result["ttlMs"], result["cacheScope"] = 60000, "private"
	case "tools/list":
		if msg.Params["cursor"] == nil {
			result["tools"] = []any{map[string]any{"name": "lookup", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{
				"region":  map[string]any{"type": "string", "x-mcp-header": "Region"},
				"options": map[string]any{"type": "object", "properties": map[string]any{"verbose": map[string]any{"type": "boolean", "x-mcp-header": "Verbose"}}},
				"q":       map[string]any{"type": "string"}}}}}
			result["nextCursor"] = "2"
			break
		}
		result["tools"] = []any{
			map[string]any{"name": "confirm", "inputSchema": map[string]any{"type": "object"}},
			map[string]any{"name": "broken", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{
				"list": map[string]any{"type": "array", "items": map[string]any{"type": "string", "x-mcp-header": "Item"}}}}}}
	case "prompts/list":
		result["prompts"] = []any{map[string]any{"name": "summarize", "description": "Summarize a topic.", "arguments": []any{map[string]any{"name": "topic", "required": true}}},
			map[string]any{"name": "has space"}}
	case "resources/templates/list":
		result["resourceTemplates"] = []any{map[string]any{"name": "record", "uriTemplate": "records://{id}", "mimeType": "text/plain"}}
	case "resources/list":
		result["resources"] = []any{map[string]any{"name": "Today", "uri": "records://today", "mimeType": "text/plain", "size": 5}}
	case "resources/read":
		if uri == "records://missing" {
			reply(http.StatusOK, map[string]any{"error": map[string]any{"code": -32602, "message": "Resource not found", "data": map[string]any{"uri": uri}}})
			return
		}
		result["contents"] = []any{map[string]any{"uri": uri, "mimeType": "text/plain", "text": "hello"}}
	case "prompts/get":
		args, _ := msg.Params["arguments"].(map[string]any)
		topic, _ := args["topic"].(string)
		result["messages"] = []any{map[string]any{"role": "user", "content": map[string]any{"type": "text", "text": "Summarize " + topic}}}
	case "tools/call":
		responses, _ := msg.Params["inputResponses"].(map[string]any)
		if named == "confirm" && len(m.answers()) < rounds {
			if responses != nil && msg.Params["requestState"] != "state" {
				m.t.Error("the request state didn't come back", msg.Params["requestState"])
			}
			reply(http.StatusOK, map[string]any{"result": map[string]any{"resultType": "input_required",
				"inputRequests": map[string]any{"go": question}, "requestState": "state"}})
			return
		}
		action := "none"
		if answer, ok := responses["go"].(map[string]any); ok {
			action, _ = answer["action"].(string)
		}
		result["content"] = []any{map[string]any{"type": "text", "text": action}}
	default:
		reply(http.StatusNotFound, map[string]any{"error": map[string]any{"code": -32601, "message": "Method not found"}})
		return
	}
	reply(http.StatusOK, map[string]any{"result": result})
}

// answers are the inputResponses confirm's calls carried, in order.
func (m *modernMCP) answers() []any {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []any{}
	for _, r := range m.seen {
		if r.method == "tools/call" && r.params["inputResponses"] != nil {
			out = append(out, r.params["inputResponses"])
		}
	}
	return out
}

// requests are the requests the server saw, in order.
func (m *modernMCP) requests() []modernRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.seen)
}

// last is the last request of method the server saw.
func (m *modernMCP) last(method string) modernRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range slices.Backward(m.seen) {
		if r.method == method {
			return r
		}
	}
	return modernRequest{}
}

// declared are the capabilities a request declared in its _meta.
func declared(r modernRequest) map[string]any {
	meta, _ := r.params["_meta"].(map[string]any)
	capabilities, _ := meta["io.modelcontextprotocol/clientCapabilities"].(map[string]any)
	return capabilities
}

// modernStore is a store with the server's connection, on.
func modernStore(t *testing.T, m *modernMCP) (*Store, string) {
	t.Helper()
	server := httptest.NewServer(m)
	t.Cleanup(server.Close)
	s, err := Open(paths.Account(t.TempDir()), TransportRequest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	added, err := s.Add(t.Context(), "", Definition{ID: "records", Kind: "http", URL: server.URL}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Change("records", added.Revision, true, false); err != nil {
		t.Fatal(err)
	}
	return s, s.List(true)[0].Revision
}

func TestA2026ServerIsSpokenToIn2026AndOffersItsPromptsAndResources(t *testing.T) {
	m := &modernMCP{t: t, rounds: 1}
	s, revision := modernStore(t, m)
	c := s.List(true)[0]
	tools := []string{}
	for _, tool := range c.Tools {
		tools = append(tools, tool.Name)
	}
	if !slices.Equal(tools, []string{"confirm", "lookup"}) || c.Instructions != "From 2026" || len(c.Prompts) != 1 || named(c.Prompts[0], "name") != "summarize" ||
		len(c.Templates) != 1 || len(c.Resources) != 1 || !c.Readable {
		t.Fatalf("catalog: %v %+v", tools, c.Catalog)
	}
	for _, r := range m.requests() {
		if r.method == "initialize" || r.header.Get("Mcp-Session-Id") != "" {
			t.Fatal("a 2026 server was initialized", r.method)
		}
	}
	ctx := t.Context()
	if _, err := s.Call(ctx, "records", "lookup", json.RawMessage(`{"region":"Tromsø","options":{"verbose":true},"q":"x"}`), "reports", nil, revision, nil); err != nil {
		t.Fatal(err)
	}
	call := m.last("tools/call")
	if call.header.Get("Mcp-Param-Region") != "=?base64?VHJvbXPDuA==?=" || call.header.Get("Mcp-Param-Verbose") != "true" ||
		call.header.Get("Mcp-Name") != "lookup" || len(declared(call)) != 0 {
		t.Fatal("call headers", call.header, declared(call))
	}
	if _, err := s.Call(ctx, "records", "broken", json.RawMessage(`{}`), "reports", nil, revision, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal("a tool whose header parameter MCP doesn't take was offered", err)
	}

	var asked json.RawMessage
	ask := func(_ context.Context, request json.RawMessage) (json.RawMessage, error) {
		asked = request
		return json.RawMessage(`{"action":"accept","content":{"sure":true,"color":"red"}}`), nil
	}
	result, err := s.Call(ctx, "records", "confirm", nil, "reports", nil, revision, ask)
	if err != nil || !strings.Contains(string(result), `"text":"accept"`) || named(asked, "method") != "elicitation/create" || !strings.Contains(string(asked), "Send it?") {
		t.Fatal(string(result), err, string(asked))
	}
	seen := m.requests()
	first, retry := seen[len(seen)-2], m.last("tools/call")
	if first.method != "tools/call" || first.id == retry.id || retry.params["requestState"] != "state" || declared(first)["elicitation"] == nil {
		t.Fatal("the retry", first, retry)
	}

	cases := map[string]Asker{
		"decline": nil, // no one to ask
		"cancel": func(context.Context, json.RawMessage) (json.RawMessage, error) { // an answer the form doesn't take
			return json.RawMessage(`{"action":"accept","content":{"note":"far too long for the field"}}`), nil
		},
	}
	for want, asker := range cases {
		m.mu.Lock()
		m.seen = nil
		m.mu.Unlock()
		if result, err := s.Call(ctx, "records", "confirm", nil, "reports", nil, revision, asker); err != nil || !strings.Contains(string(result), `"text":"`+want+`"`) {
			t.Fatal(want, string(result), err)
		}
	}

	if result, err := s.Read(ctx, "records", "records://today", "reports", nil, revision, nil); err != nil || !strings.Contains(string(result), "hello") {
		t.Fatal(string(result), err)
	}
	if m.last("resources/read").header.Get("Mcp-Name") != "records://today" {
		t.Fatal("read headers")
	}
	_, err = s.Read(ctx, "records", "records://missing", "reports", nil, revision, nil)
	if refused, ok := errors.AsType[*RPCError](err); !ok || !errors.Is(err, ErrNoReply) || refused.Code != -32602 || string(refused.Data) != `{"uri":"records://missing"}` {
		t.Fatal("a missing resource", err)
	}
	if result, err := s.Prompt(ctx, "records", "summarize", map[string]string{"topic": "rain"}, "reports", nil, revision, nil); err != nil || !strings.Contains(string(result), "Summarize rain") {
		t.Fatal(string(result), err)
	}
	if _, err := s.Prompt(ctx, "records", "has space", nil, "reports", nil, revision, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal("a prompt Skalet can't name was offered", err)
	}
	listing, err := s.Resources(ctx, "records", revision)
	if err != nil || len(listing.Resources) != 1 || len(listing.Templates) != 1 || named(listing.Resources[0], "uri") != "records://today" {
		t.Fatal(listing, err)
	}
	if prompts, err := s.Prompts("records", revision); err != nil || len(prompts) != 1 {
		t.Fatal(prompts, err)
	}
	if _, err := s.Prompts("records", "stale"); !errors.Is(err, ErrUnavailable) {
		t.Fatal("a stale revision's prompts", err)
	}
}

func TestA2026ServerAsksWithinItsRoundsAndThroughTheDoor(t *testing.T) {
	m := &modernMCP{t: t, rounds: askRounds + 1}
	s, revision := modernStore(t, m)
	var asked int
	ask := func(context.Context, json.RawMessage) (json.RawMessage, error) {
		asked++
		return json.RawMessage(`{"action":"decline"}`), nil
	}
	if _, err := s.Call(t.Context(), "records", "confirm", nil, "reports", nil, revision, ask); !errors.Is(err, ErrNoReply) || asked != askRounds {
		t.Fatal("rounds past the bound", asked, err)
	}

	m.mu.Lock()
	m.seen, m.rounds = nil, 1
	m.mu.Unlock()
	g, err := appdoor.Open(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	done := make(chan error, 1)
	go func() {
		_, err := s.Call(t.Context(), "records", "confirm", nil, "reports", g, revision, func(_ context.Context, request json.RawMessage) (json.RawMessage, error) {
			if !strings.Contains(string(request), "Send it?") {
				t.Error("the question didn't pass the Door whole")
			}
			return json.RawMessage(`{"action":"accept","content":{"sure":false}}`), nil
		})
		done <- err
	}()
	for _, step := range []struct {
		direction appdoor.Direction
		operation string
	}{{appdoor.Out, "confirm"}, {appdoor.In, "elicitation/create"}, {appdoor.Out, "elicitation/create"}, {appdoor.In, "confirm"}} {
		passing := next(t, g, step.direction)
		if passing.Operation != step.operation {
			t.Fatal("the Door saw", passing.Operation, "for", step.operation)
		}
		if err := g.Decide(passing.ID, passing.Digest, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	answers := m.answers()
	responses, _ := answers[0].(map[string]any)
	answer, _ := responses["go"].(map[string]any)
	if len(answers) != 1 || answer["action"] != "accept" {
		t.Fatal("the answer the Door passed", answers)
	}
}
