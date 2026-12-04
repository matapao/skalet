package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/launcherview"
	"skalet.app/skalet/internal/web"
)

const connectorPrefix = "gw___"

// connectorSignedIn is the launcher's route a provider sends the owner's browser back to, once they signed a connection
// in, at 127.0.0.1 or localhost, which the launcher's Host check takes both. The sign-in's state guards it, a credential of its own that is good once, so it goes
// without the owner's token, which a browser sent back by a provider doesn't carry. It is outside /api/connectors/,
// where a connector's own routes, the owner's alone, would take its path for a connector's id.
const connectorSignedIn = "/api/connector-signed-in"

// connectorAddMax bounds the owner's request to add a connector: an api connector's description, at most
// gateway.MaxDescription, with its id and kind.
const connectorAddMax = gateway.MaxDescription + 1024

// connectorInputsMax bounds the owner's values for an api connector's inputs: keys, client secrets and account names,
// a few KiB together, within 64 KiB however many inputs a description has.
const connectorInputsMax = 64 << 10

func connectorName(id, tool string) string {
	name := connectorPrefix + id + "__" + tool
	if len(name) <= 64 {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	return name[:39] + "_" + hex.EncodeToString(sum[:12])
}

// connectorCatalog is every tool of the enabled connections app may use (all of them for Skalet's own, ""), but those
// a rule turned off.
func (s *Server) connectorCatalog(app string) []availableTool {
	list := []availableTool{}
	for _, c := range s.Connectors.List(true) {
		if !c.UsableBy(app) {
			continue // another app's own
		}
		for _, t := range c.Tools {
			if c.Rule(t.Name) == gateway.RuleOff {
				continue // the owner, or the app that owns it, offers it to no one
			}
			name := connectorName(c.ID, t.Name)
			spec := map[string]any{"name": name, "description": t.Description, "inputSchema": t.Input}
			if t.Title != "" {
				spec["title"] = t.Title
			}
			if len(t.Annotations) > 0 {
				spec["annotations"] = t.Annotations // what the tool says of itself: whether it only reads, or destroys
			}
			if len(t.Output) > 0 {
				spec["outputSchema"] = t.Output // the structure of its results, which runtimes hold them to
			}
			if len(t.Meta) > 0 {
				spec["_meta"] = t.Meta // the provider's own, as it gives it: 1:1
			}
			list = append(list, availableTool{name: name, spec: spec, source: toolSource{revision: c.Revision}})
		}
	}
	return list
}
func (s *Server) connectorTools(app string) []map[string]any {
	list := []map[string]any{}
	for _, tool := range s.connectorCatalog(app) {
		list = append(list, tool.spec)
	}
	return list
}

// connectorCall is a call of a connector's tool as its agent reads it; ask answers what the connection's server asks
// in the middle of the call, and nil declines it.
func (s *Server) connectorCall(ctx context.Context, app, folder, name string, args json.RawMessage, revision string, ask gateway.Asker) map[string]any {
	result, err := s.dispatchConnector(ctx, app, folder, name, args, revision, ask)
	if err != nil {
		return toolError(err.Error())
	}
	return result
}

// dispatchConnector makes a call of a connector's tool for app (Skalet's own for ""), in folder when a turn makes it,
// as the owner's rule for the tool says: at once, held for the owner (held_calls.go), or not at all. ask, when not nil,
// answers the server's questions in a call made at once; a held call has no one to ask, and they are declined.
func (s *Server) dispatchConnector(ctx context.Context, app, folder, name string, args json.RawMessage, revision string, ask gateway.Asker) (map[string]any, error) {
	caller, door, err := s.connectorCaller(app)
	if err != nil {
		return nil, err
	}
	c, t, ok := s.connectorTool(app, name)
	if !ok || c.Rule(t.Name) == gateway.RuleOff {
		return nil, gateway.ErrUnavailable
	}
	if c.Rule(t.Name) == gateway.RuleAsk {
		return heldResult(s.holdConnectorCall(app, folder, name, args, revision, "")), nil
	}
	raw, err := s.Connectors.Call(ctx, c.ID, t.Name, args, caller, door, revision, ask)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if json.Unmarshal(raw, &result) == nil && result != nil {
		return result, nil
	}
	return nil, gateway.ErrNoReply
}

// connectorCaller is who a connector call is made for, as the gateway and the Door name it, and the Door it passes:
// Skalet's own for Skalet's turns, an app's when its manifest asks for one.
func (s *Server) connectorCaller(app string) (string, *appdoor.Gate, error) {
	if app == "" {
		return "skalet", s.Door, nil
	}
	a, err := s.Apps.Get(app)
	if err != nil {
		return "", nil, errors.New("the calling app is unavailable")
	}
	if a.Manifest.Door {
		return app, s.Door, nil
	}
	return app, nil, nil
}

// connectorTool is the enabled connector and tool that a gateway name stands for, of those app may use.
func (s *Server) connectorTool(app, name string) (gateway.Entry, gateway.Tool, bool) {
	for _, c := range s.Connectors.List(true) {
		if !c.UsableBy(app) {
			continue
		}
		for _, t := range c.Tools {
			if connectorName(c.ID, t.Name) == name {
				return c, t, true
			}
		}
	}
	return gateway.Entry{}, gateway.Tool{}, false
}
func (s *Server) connectorRoutes() {
	s.Launcher.Handle("GET /api/connector-tools", func(w http.ResponseWriter, _ *http.Request) {
		web.Reply(w, 200, map[string]any{"tools": s.connectorTools("")})
	})
	s.Launcher.Handle("POST /api/connector-tools", func(w http.ResponseWriter, r *http.Request) { s.readConnectorCall(w, r, "") })
	s.Launcher.Handle("GET /api/launcher/settings", s.settingsPanel)
	s.Launcher.Handle("GET /api/connectors", func(w http.ResponseWriter, r *http.Request) {
		if launcherview.Requested(w, r) {
			launcherview.Render(w, "connectors", s.shownConnections(s.Connectors.List(false)))
			return
		}
		web.Reply(w, 200, map[string]any{"connectors": connectionViews(s.shownConnections(s.Connectors.List(false)))})
	})
	s.Launcher.Handle("POST /api/connectors", func(w http.ResponseWriter, r *http.Request) { s.addConnection(w, r, "") })
	s.Launcher.Handle("POST /api/connectors/{id}", func(w http.ResponseWriter, r *http.Request) { s.changeConnection(w, r, "") })
	s.Launcher.Handle("POST /api/connectors/{id}/inputs", s.connectorInputs)
	s.Launcher.Handle("POST /api/connectors/{id}/sign-in", s.connectorSignIn)
	s.Launcher.Handle("POST /api/connectors/{id}/client", s.connectorClient)
	s.Launcher.HandleTokened("GET "+connectorSignedIn, s.Connectors.Callback)
	s.connectionRoutes()
}

// addConnection adds a connection of app's, or the owner's ("").
func (s *Server) addConnection(w http.ResponseWriter, r *http.Request, app string) {
	var b struct {
		gateway.Definition
		Bearer string
	}
	if !readRequest(w, r, "connector-add", connectorAddMax, &b) {
		return
	}
	result, err := s.Connectors.Add(r.Context(), app, b.Definition, b.Bearer)
	if err != nil {
		web.ReplyError(w, web.Fail(connectorStatus(err), err.Error()))
		return
	}
	web.Reply(w, 200, viewOf(result))
}

// changeConnection turns a connection on or off, signs it out or removes it, as the owner or app saw it: the owner
// changes every one, and an app its own (appConnectionRoutes), which it turns on only while the owner hasn't turned it
// off.
func (s *Server) changeConnection(w http.ResponseWriter, r *http.Request, app string) {
	var b struct{ Revision, Action string }
	if !readRequest(w, r, "connector-change", shortRequest, &b) {
		return
	}
	var err error
	switch b.Action {
	case "sign-out":
		err = s.Connectors.SignOut(r.Context(), r.PathValue("id"), b.Revision)
	case "remove":
		err = s.Connectors.Remove(r.Context(), r.PathValue("id"), b.Revision)
	case "enable", "disable":
		if app != "" {
			err = s.Connectors.SwitchFor(app, r.PathValue("id"), b.Revision, b.Action == "enable")
		} else {
			err = s.Connectors.Change(r.PathValue("id"), b.Revision, b.Action == "enable", false)
		}
	}
	if err != nil {
		web.ReplyError(w, web.Fail(409, err.Error()))
		return
	}
	w.WriteHeader(204)
}

// connectorInputs are the owner's values for an api connector's inputs; a secret one is never shown again.
func (s *Server) connectorInputs(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Revision string
		Values   map[string]string
	}
	if !readRequest(w, r, "connector-api-inputs", connectorInputsMax, &b) {
		return
	}
	entry, err := s.Connectors.SetInputs(r.Context(), r.PathValue("id"), b.Revision, b.Values)
	if err != nil {
		web.ReplyError(w, web.Fail(connectorStatus(err), err.Error()))
		return
	}
	web.Reply(w, 200, viewOf(entry))
}

// connectorSignIn begins the owner's sign-in to a connection in the browser, an api connector's or an MCP server's: the
// answer is the provider's page, which sends the browser back to the launcher (connectorSignedIn, at the host an MCP
// connection's owner chose), or to a port of an api provider's own.
func (s *Server) connectorSignIn(w http.ResponseWriter, r *http.Request) {
	var b struct{ Revision string }
	if !readRequest(w, r, "connector-api-sign-in", shortRequest, &b) {
		return
	}
	page, err := s.Connectors.SignIn(r.Context(), r.PathValue("id"), b.Revision, web.Loopback(s.launcherPort)+connectorSignedIn)
	if err != nil {
		web.ReplyError(w, web.Fail(connectorStatus(err), err.Error()))
		return
	}
	web.Reply(w, 200, map[string]string{"url": page})
}

// shownConnections are connections as their owner sees them: an MCP connection that signs in with the address its
// provider sends the browser back to, which the owner registers with their own client there.
func (s *Server) shownConnections(list []gateway.Entry) []gateway.Entry {
	for _, e := range list {
		if e.SignIn != nil {
			e.SignIn.Redirect = gateway.Redirect(web.Loopback(s.launcherPort)+connectorSignedIn, e.SignIn.RedirectHost)
		}
	}
	return list
}

// connectorClient is the owner's own client at an MCP connection's provider; its secret is never shown again.
func (s *Server) connectorClient(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Revision, ClientID, RedirectHost string
		ClientSecret                     *string
	}
	if !readRequest(w, r, "connector-mcp-client", clientRequest, &b) {
		return
	}
	entry, err := s.Connectors.SetClient(r.Context(), r.PathValue("id"), b.Revision, b.ClientID, b.ClientSecret, b.RedirectHost)
	if err != nil {
		web.ReplyError(w, web.Fail(connectorStatus(err), err.Error()))
		return
	}
	web.Reply(w, 200, viewOf(entry))
}

// connectorStatus is the status of a connector change the gateway refused: gone, changed since the owner saw it, or
// not one it takes.
func connectorStatus(err error) int {
	switch {
	case errors.Is(err, gateway.ErrUnavailable):
		return http.StatusNotFound
	case errors.Is(err, gateway.ErrChanged), errors.Is(err, gateway.ErrTaken), errors.Is(err, gateway.ErrOwnerOff):
		return http.StatusConflict
	}
	return http.StatusBadRequest
}

// Resolve an enabled endpoint (an API's by its baseUrl, kind api) to its id, its original tool names and revision. Two accounts
// at the same endpoint require an explicit choice before an app can use either one.
func (s *Server) listAppConnectorTools(w http.ResponseWriter, r *http.Request, app string) {
	q := r.URL.Query()
	if !q.Has("endpoint") {
		web.Reply(w, 200, map[string]any{"tools": s.connectorTools(app)})
		return
	}
	var match *gateway.Entry
	for _, c := range s.Connectors.List(true) {
		if c.URL != q.Get("endpoint") || c.Kind != q.Get("kind") || !c.UsableBy(app) {
			continue
		}
		if match != nil {
			web.ReplyError(w, web.Fail(409, "Multiple enabled connections match this endpoint."))
			return
		}
		match = &c
	}
	if match == nil {
		web.ReplyError(w, web.Fail(404, "No enabled connection matches this endpoint."))
		return
	}
	type tool struct {
		gateway.Tool
		GatewayName string `json:"gatewayName"`
	}
	tools := make([]tool, 0, len(match.Tools))
	for _, t := range match.Tools {
		if match.Rule(t.Name) != gateway.RuleOff {
			tools = append(tools, tool{t, connectorName(match.ID, t.Name)})
		}
	}
	web.Reply(w, 200, map[string]any{"id": match.ID, "tools": tools, "revision": match.Revision, "instructions": match.Instructions})
}

func (s *Server) readConnectorCall(w http.ResponseWriter, r *http.Request, app string) {
	var b struct {
		Name, Revision string
		Arguments      json.RawMessage
		answering
	}
	if !readRequest(w, r, "connector-call", connectionRequestMax, &b) {
		return
	}
	digest := func() string { return requestDigest("call", b.Name, b.Arguments, b.Revision) }
	s.asking(w, r, app, digest, b.answering, func(ctx context.Context, ask gateway.Asker) (json.RawMessage, error) {
		if b.Revision == "" {
			return json.Marshal(s.connectorCall(ctx, app, "", b.Name, b.Arguments, "", ask))
		}
		result, err := s.dispatchConnector(ctx, app, "", b.Name, b.Arguments, b.Revision, ask)
		if err != nil {
			return nil, err
		}
		return json.Marshal(result)
	}, func(result json.RawMessage, err error) {
		switch {
		case errors.Is(err, gateway.ErrNoReply):
			web.ReplyError(w, web.Fail(http.StatusBadGateway, "Skalet could not release the connector reply."))
		case err != nil:
			web.ReplyError(w, web.Fail(http.StatusConflict, "Skalet declined the connector call before dispatch."))
		default:
			web.Reply(w, 200, result)
		}
	})
}
