package admin

// The owner's connections, as this server gives them besides their tools: their resources and templates, each at an
// address of its own (gateway.ConnectionResources), and their prompts, named gw___<id>__<prompt> as their tools are,
// all through the launcher's API. A connection's server may ask a question in the middle of a call, a read or a prompt: it goes to
// the client when the client declared elicitation, and is declined otherwise.

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/jsonrpc"
)

// The bounds of a session's questions.
const (
	// callsAtOnce bounds the calls a session that answers questions runs at once, each beside its reading of the
	// client's answers: an agent runs a few tools in parallel, not dozens.
	callsAtOnce = 8
	// askWait bounds the wait for the client's answer to a question: a person reads a short form and fills it in,
	// within the launcher's own wait for the answer.
	askWait = 5 * time.Minute
	// roundsMax bounds the questions of one request this server passes on: past the gateway's own bound.
	roundsMax = 16
)

// cancelled is the answer to a question no answer came for.
var cancelled = json.RawMessage(`{"action":"cancel"}`)

// formMode is whether a client's elicitation capability takes a form: {} (as before modes) or one with form.
func formMode(capability json.RawMessage) bool {
	var modes map[string]json.RawMessage
	if json.Unmarshal(capability, &modes) != nil || modes == nil {
		return false
	}
	_, form := modes["form"]
	return form || len(modes) == 0
}

// mayAsk is whether a request may put a question to the client, and so runs beside the session's reading.
func (s *Server) mayAsk(m *jsonrpc.Message) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.elicits && slices.Contains([]string{"tools/call", "resources/read", "prompts/get"}, m.Method)
}

// answered gives the client's answer to the question it answers.
func (s *Server) answered(m *jsonrpc.Message) {
	s.mu.Lock()
	waiting := s.asked[string(m.ID)]
	delete(s.asked, string(m.ID))
	s.mu.Unlock()
	if waiting != nil {
		waiting <- m
	}
}

// question puts a connection's question to the client and gives its answer, held to the question's form: cancel
// when none comes within askWait, or one the form doesn't take.
func (s *Server) question(ctx context.Context, request json.RawMessage) json.RawMessage {
	var q struct {
		Params json.RawMessage `json:"params"`
	}
	if json.Unmarshal(request, &q) != nil {
		return cancelled
	}
	answer := make(chan *jsonrpc.Message, 1)
	s.mu.Lock()
	s.asks++
	id := fmt.Sprintf(`"skalet-%d"`, s.asks)
	s.asked[id] = answer
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.asked, id)
		s.mu.Unlock()
	}()
	message, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "method": "elicitation/create", "params": q.Params})
	if err != nil {
		return cancelled
	}
	s.write(message)
	timer := time.NewTimer(askWait)
	defer timer.Stop()
	select {
	case m := <-answer:
		if m.Error == nil && gateway.CheckAnswer(request, m.Result) == nil {
			return m.Result
		}
	case <-timer.C:
	case <-s.ended:
	case <-ctx.Done():
	}
	return cancelled
}

// asking makes a request of the launcher that may ask: when the client declared elicitation, it says it can answer,
// and each question the launcher gives goes to the client, its answer back with the launcher's state.
func (s *Server) asking(ctx context.Context, path string, body map[string]any) (json.RawMessage, error) {
	s.mu.Lock()
	elicits := s.elicits
	s.mu.Unlock()
	if elicits {
		body["ask"] = true
	}
	for range roundsMax {
		var reply json.RawMessage
		if err := s.fetch(ctx, http.MethodPost, path, body, &reply); err != nil {
			return nil, err
		}
		state, request, ok := inputRequired(reply)
		if !ok {
			return reply, nil
		}
		body = maps.Clone(body)
		delete(body, "ask")
		body["requestState"] = state
		body["inputResponses"] = map[string]json.RawMessage{"elicitation": s.question(ctx, request)}
	}
	return nil, said{"The connection asked more than this server passes on."}
}

// inputRequired is the state and question of the launcher's reply that a request's server asks one; false for an
// end.
func inputRequired(reply json.RawMessage) (string, json.RawMessage, bool) {
	var next struct {
		ResultType    string                     `json:"resultType"`
		RequestState  string                     `json:"requestState"`
		InputRequests map[string]json.RawMessage `json:"inputRequests"`
	}
	_ = json.Unmarshal(reply, &next)
	question := next.InputRequests["elicitation"]
	return next.RequestState, question, next.ResultType == "input_required" && question != nil
}

// connectionResources are the enabled connections' resources and templates, each its server's own but its address,
// which goes to gateway.ConnectionResources, the address its server gave in _meta: none when no Skalet runs here.
func (s *Server) connectionResources(ctx context.Context) (resources, templates []map[string]any) {
	var listed struct {
		Connections []struct {
			ID        string           `json:"id"`
			Resources []map[string]any `json:"resources"`
			Templates []map[string]any `json:"resourceTemplates"`
		} `json:"connections"`
	}
	resources, templates = []map[string]any{}, []map[string]any{}
	if s.fetch(ctx, http.MethodGet, "/api/connector-resources", nil, &listed) != nil {
		return resources, templates
	}
	wrap := func(id, key string, definition map[string]any) map[string]any {
		address, _ := definition[key].(string)
		wrapped := maps.Clone(definition)
		wrapped[key] = gateway.ConnectionResources + id + "/" + address
		meta, _ := definition["_meta"].(map[string]any)
		meta = maps.Clone(meta)
		if meta == nil {
			meta = map[string]any{}
		}
		meta["app.skalet/connection"], meta["app.skalet/"+key] = id, address
		wrapped["_meta"] = meta
		return wrapped
	}
	for _, c := range listed.Connections {
		for _, r := range c.Resources {
			resources = append(resources, wrap(c.ID, "uri", r))
		}
		for _, t := range c.Templates {
			templates = append(templates, wrap(c.ID, "uriTemplate", t))
		}
	}
	return resources, templates
}

// readConnection reads a connection's resource by the address this server gave it: its server's answer, whole.
func (s *Server) readConnection(ctx context.Context, uri string) (any, error) {
	id, address, ok := strings.Cut(strings.TrimPrefix(uri, gateway.ConnectionResources), "/")
	if !ok || id == "" || address == "" {
		return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, "No resource "+uri+".")
	}
	return s.asking(ctx, "/api/connector-resources", map[string]any{"connection": id, "uri": address})
}

// connectionPrompts are the enabled connections' prompts: none when no Skalet runs here.
func (s *Server) connectionPrompts(ctx context.Context) map[string]any {
	var listed struct {
		Prompts []map[string]any `json:"prompts"`
	}
	if s.fetch(ctx, http.MethodGet, "/api/connector-prompts", nil, &listed) != nil || listed.Prompts == nil {
		listed.Prompts = []map[string]any{}
	}
	return map[string]any{"prompts": listed.Prompts}
}

// connectionPrompt gets a connection's prompt by its gw___ name: its server's answer, whole.
func (s *Server) connectionPrompt(ctx context.Context, params json.RawMessage) (any, error) {
	var p struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if json.Unmarshal(params, &p) != nil || p.Name == "" {
		return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, "prompts/get takes {name, arguments}, its arguments strings.")
	}
	body := map[string]any{"name": p.Name}
	if len(p.Arguments) > 0 {
		body["arguments"] = p.Arguments
	}
	return s.asking(ctx, "/api/connector-prompts", body)
}
