package server

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"sync"

	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/web"
)

// A connection's resources and prompts, besides its tools, as its MCP server offers them: listed, read and got by a
// page (under /.skalet/host/connectors/) and the owner's skalet mcp (/api/connector-resources and /api/connector-prompts, its prompts named gw___<id>__<prompt> as
// tools are). Every request goes through the gateway as a call does, and may ask its caller a question
// (connectors_ask.go).

// connectionRequestMax bounds a read's or a prompt's request: an address and a prompt's arguments, as a call's.
const connectionRequestMax = 1 << 20

// connectionRoutes are the owner's routes of connections' resources and prompts.
func (s *Server) connectionRoutes() {
	s.Launcher.Handle("GET /api/connector-resources", s.ownerResources)
	s.Launcher.Handle("POST /api/connector-resources", func(w http.ResponseWriter, r *http.Request) { s.readConnection(w, r, "") })
	s.Launcher.Handle("GET /api/connector-prompts", s.ownerPrompts)
	s.Launcher.Handle("POST /api/connector-prompts", func(w http.ResponseWriter, r *http.Request) { s.getConnectionPrompt(w, r, "") })
}

// connectionPageRoutes are the same routes for an app's pages, on its own listener.
func (s *Server) connectionPageRoutes(mux *http.ServeMux, app string) {
	mux.HandleFunc("GET /.skalet/host/connectors/resources", func(w http.ResponseWriter, r *http.Request) { s.connectionResources(w, r, app) })
	mux.HandleFunc("POST /.skalet/host/connectors/read", func(w http.ResponseWriter, r *http.Request) { s.readConnection(w, r, app) })
	mux.HandleFunc("GET /.skalet/host/connectors/prompts", func(w http.ResponseWriter, r *http.Request) { s.connectionPrompts(w, r, app) })
	mux.HandleFunc("POST /.skalet/host/connectors/prompt", func(w http.ResponseWriter, r *http.Request) { s.getConnectionPrompt(w, r, app) })
}

// connectionUsable says whether app may use connection id, answering as for one that isn't there when not: another
// app's own connection is no other's to use. One Skalet doesn't hold is the gateway's to refuse.
func (s *Server) connectionUsable(w http.ResponseWriter, app, id string) bool {
	for _, c := range s.Connectors.List(false) {
		if c.ID == id && !c.UsableBy(app) {
			replyConnection(w)(nil, gateway.ErrUnavailable)
			return false
		}
	}
	return true
}

// connectionResources lists one enabled connection's resources now, with its templates, as its server gives them.
func (s *Server) connectionResources(w http.ResponseWriter, r *http.Request, app string) {
	q := r.URL.Query()
	if !s.connectionUsable(w, app, q.Get("connection")) {
		return
	}
	listing, err := s.Connectors.Resources(r.Context(), q.Get("connection"), q.Get("revision"))
	if err != nil {
		replyConnection(w)(nil, err)
		return
	}
	web.Reply(w, http.StatusOK, listing)
}

// connectionPrompts are one enabled connection's prompts, as its server defined them.
func (s *Server) connectionPrompts(w http.ResponseWriter, r *http.Request, app string) {
	q := r.URL.Query()
	if !s.connectionUsable(w, app, q.Get("connection")) {
		return
	}
	prompts, err := s.Connectors.Prompts(q.Get("connection"), q.Get("revision"))
	if err != nil {
		replyConnection(w)(nil, err)
		return
	}
	if prompts == nil {
		prompts = []json.RawMessage{}
	}
	web.Reply(w, http.StatusOK, map[string]any{"prompts": prompts})
}

// ownedResources is a connection's listing as the owner's skalet mcp takes it, by its id.
type ownedResources struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	gateway.Listing
}

// ownerResources are every enabled connection's resources and templates that lists them now; one that doesn't answer
// is left out.
func (s *Server) ownerResources(w http.ResponseWriter, r *http.Request) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	found := map[string]ownedResources{}
	ctx := r.Context()
	for _, c := range s.Connectors.List(true) {
		if !c.Readable {
			continue
		}
		wg.Go(func() {
			listing, err := s.Connectors.Resources(ctx, c.ID, c.Revision)
			if err == nil {
				mu.Lock()
				found[c.ID] = ownedResources{c.ID, c.Revision, listing}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	list := []ownedResources{}
	for _, id := range slices.Sorted(maps.Keys(found)) {
		list = append(list, found[id])
	}
	web.Reply(w, http.StatusOK, map[string]any{"connections": list})
}

// ownerPrompts are every enabled connection's prompts, each its server's definition but its name: gw___<id>__<name>.
func (s *Server) ownerPrompts(w http.ResponseWriter, _ *http.Request) {
	list := []map[string]any{}
	for _, c := range s.Connectors.List(true) {
		for _, raw := range c.Prompts {
			var prompt map[string]any
			if json.Unmarshal(raw, &prompt) != nil || prompt == nil {
				continue
			}
			name, _ := prompt["name"].(string)
			prompt["name"] = connectorName(c.ID, name)
			list = append(list, prompt)
		}
	}
	web.Reply(w, http.StatusOK, map[string]any{"prompts": list})
}

// readConnection reads one of a connection's resources for app (the owner for ""), through its Door when it has one.
func (s *Server) readConnection(w http.ResponseWriter, r *http.Request, app string) {
	var b struct {
		Connection, URI, Revision string
		answering
	}
	if !readRequest(w, r, "connector-read", connectionRequestMax, &b) || !s.connectionUsable(w, app, b.Connection) {
		return
	}
	caller, door, err := s.connectorCaller(app)
	if err != nil {
		web.ReplyError(w, web.Fail(http.StatusForbidden, err.Error()))
		return
	}
	digest := func() string { return requestDigest("read", b.Connection, b.URI, b.Revision) }
	s.asking(w, r, app, digest, b.answering, func(ctx context.Context, ask gateway.Asker) (json.RawMessage, error) {
		return s.Connectors.Read(ctx, b.Connection, b.URI, caller, door, b.Revision, ask)
	}, replyConnection(w))
}

// getConnectionPrompt gets one of a connection's prompts for app: by the connection's id and its name for an app,
// by its gw___ name for the owner.
func (s *Server) getConnectionPrompt(w http.ResponseWriter, r *http.Request, app string) {
	var b struct {
		Connection, Name, Revision string
		Arguments                  map[string]string
		answering
	}
	if !readRequest(w, r, "connector-prompt", connectionRequestMax, &b) {
		return
	}
	if app == "" && b.Connection == "" {
		b.Connection, b.Name = s.connectionPrompt(b.Name)
	}
	if !s.connectionUsable(w, app, b.Connection) {
		return
	}
	caller, door, err := s.connectorCaller(app)
	if err != nil {
		web.ReplyError(w, web.Fail(http.StatusForbidden, err.Error()))
		return
	}
	digest := func() string { return requestDigest("prompt", b.Connection, b.Name, b.Arguments, b.Revision) }
	s.asking(w, r, app, digest, b.answering, func(ctx context.Context, ask gateway.Asker) (json.RawMessage, error) {
		return s.Connectors.Prompt(ctx, b.Connection, b.Name, b.Arguments, caller, door, b.Revision, ask)
	}, replyConnection(w))
}

// connectionPrompt is the connection and prompt a gw___ name stands for, or none.
func (s *Server) connectionPrompt(name string) (string, string) {
	for _, c := range s.Connectors.List(true) {
		for _, raw := range c.Prompts {
			var prompt struct{ Name string }
			if json.Unmarshal(raw, &prompt) == nil && connectorName(c.ID, prompt.Name) == name {
				return c.ID, prompt.Name
			}
		}
	}
	return "", ""
}

// replyConnection answers a request of a connection's: its server's answer as it gave it; its server's error, with
// its code, message and data, as a 502; and Skalet's refusal before anything went.
func replyConnection(w http.ResponseWriter) func(json.RawMessage, error) {
	return func(result json.RawMessage, err error) {
		refused, isRefusal := errors.AsType[*gateway.RPCError](err)
		switch {
		case isRefusal:
			web.Reply(w, http.StatusBadGateway, map[string]any{"error": "The connection's server answered with an error: " + refused.Message, "providerError": refused})
		case errors.Is(err, gateway.ErrNoReply):
			web.ReplyError(w, web.Fail(http.StatusBadGateway, "Skalet could not release the connection's reply."))
		case errors.Is(err, gateway.ErrUnavailable):
			web.ReplyError(w, web.Fail(http.StatusNotFound, "No enabled connection offers this."))
		case err != nil:
			web.ReplyError(w, web.Fail(http.StatusConflict, "Skalet declined the request before it went: "+err.Error()))
		default:
			web.Reply(w, http.StatusOK, result)
		}
	}
}
