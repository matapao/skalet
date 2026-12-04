package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/web"
)

// An app's page adds and keeps connections of its own when its manifest asks for them (connections), which the owner
// granted by installing it: as many of one connector as it wants, each an instance of its own, shown as the app likes.
// It changes its own alone, with the requests the owner's Settings make and a few of its own (rules for many tools at
// once, an api connection's new description, a new bearer token), and its word never loosens the owner's (gateway's
// owners.go). Its sign-in returns to the launcher's route, as the owner's does: its connection lists signingIn until
// the token is in, hasSignIn after, or signInError.

// appConnectionRoutes are the page's requests for its app's own connections, under /.skalet/host/connections.
func (s *Server) appConnectionRoutes(mux *http.ServeMux, a *apps.App) {
	app := a.ID()
	granted := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if current, err := s.Apps.Get(app); err != nil || current == nil || !current.Manifest.Connections {
				web.ReplyError(w, web.Fail(http.StatusForbidden, "This app's manifest doesn't ask for connections of its own."))
				return
			}
			h(w, r)
		}
	}
	// own lets h change connection {id} only when it is app's: another's is answered as one that isn't there.
	own := func(h http.HandlerFunc) http.HandlerFunc {
		return granted(func(w http.ResponseWriter, r *http.Request) {
			if !s.Connectors.OwnedBy(app, r.PathValue("id")) {
				web.ReplyError(w, web.Fail(http.StatusNotFound, gateway.ErrUnavailable.Error()))
				return
			}
			h(w, r)
		})
	}
	mux.HandleFunc("GET /.skalet/host/connections", granted(func(w http.ResponseWriter, _ *http.Request) {
		web.Reply(w, http.StatusOK, map[string]any{"connections": connectionViews(s.shownConnections(s.Connectors.Owned(app)))})
	}))
	mux.HandleFunc("POST /.skalet/host/connections", granted(func(w http.ResponseWriter, r *http.Request) { s.addConnection(w, r, app) }))
	mux.HandleFunc("POST /.skalet/host/connections/{id}", own(func(w http.ResponseWriter, r *http.Request) { s.changeConnection(w, r, app) }))
	mux.HandleFunc("POST /.skalet/host/connections/{id}/inputs", own(s.connectorInputs))
	mux.HandleFunc("POST /.skalet/host/connections/{id}/sign-in", own(s.connectorSignIn))
	mux.HandleFunc("POST /.skalet/host/connections/{id}/client", own(s.connectorClient))
	mux.HandleFunc("POST /.skalet/host/connections/{id}/rules", own(func(w http.ResponseWriter, r *http.Request) { s.appRules(w, r, app) }))
	mux.HandleFunc("POST /.skalet/host/connections/{id}/update", own(func(w http.ResponseWriter, r *http.Request) { s.updateConnection(w, r, app) }))
	mux.HandleFunc("POST /.skalet/host/connections/{id}/bearer", own(s.connectionBearer))
}

// connectionView is a connection as its owner, the person or an app, sees it: each tool with the name a turn is
// granted it by (connectorName).
type connectionView struct {
	gateway.Entry
	Tools []connectionTool `json:"tools"`
}
type connectionTool struct {
	gateway.Tool
	GatewayName string `json:"gatewayName"`
}

func connectionViews(list []gateway.Entry) []connectionView {
	views := make([]connectionView, 0, len(list))
	for _, e := range list {
		views = append(views, viewOf(e))
	}
	return views
}
func viewOf(e gateway.Entry) connectionView {
	v := connectionView{Entry: e, Tools: make([]connectionTool, 0, len(e.Tools))}
	for _, t := range e.Tools {
		v.Tools = append(v.Tools, connectionTool{Tool: t, GatewayName: connectorName(e.ID, t.Name)})
	}
	return v
}

// connectionRule is the owner's rule for one tool of a connection, as they saw it at revision.
func (s *Server) connectionRule(w http.ResponseWriter, r *http.Request) {
	var b struct{ Revision, Tool, Rule string }
	if !readRequest(w, r, "connector-rule", shortRequest, &b) {
		return
	}
	if err := s.Connectors.SetRule(r.PathValue("id"), b.Revision, b.Tool, b.Rule); err != nil {
		web.ReplyError(w, web.Fail(ruleStatus(err), err.Error()))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// appRules are app's rules for tools of its own connection, and its default for the rest, as it saw it at revision.
func (s *Server) appRules(w http.ResponseWriter, r *http.Request, app string) {
	var b struct {
		Revision string
		Rules    map[string]string
		Default  string
	}
	if !readRequest(w, r, "connection-rules", connectionRulesMax, &b) {
		return
	}
	if err := s.Connectors.SetAppRules(app, r.PathValue("id"), b.Revision, b.Rules, b.Default); err != nil {
		web.ReplyError(w, web.Fail(ruleStatus(err), err.Error()))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ruleStatus is the status of a rule the gateway refused: no such connection or tool, or seen stale.
func ruleStatus(err error) int {
	if errors.Is(err, gateway.ErrUnavailable) {
		return http.StatusNotFound
	}
	return http.StatusConflict
}

// updateConnection gives app's own api connection a new description at the same address, keeping what it holds.
func (s *Server) updateConnection(w http.ResponseWriter, r *http.Request, app string) {
	var b struct {
		Revision string
		API      json.RawMessage
	}
	if !readRequest(w, r, "connection-update", connectorAddMax, &b) {
		return
	}
	id := r.PathValue("id")
	entry, err := s.Connectors.Update(r.Context(), app, id, b.Revision, gateway.Definition{ID: id, Kind: "api", API: b.API})
	if err != nil {
		web.ReplyError(w, web.Fail(connectorStatus(err), err.Error()))
		return
	}
	web.Reply(w, http.StatusOK, viewOf(entry))
}

// connectionBearer gives a connection that calls with a bearer token a new one; it is never shown again.
func (s *Server) connectionBearer(w http.ResponseWriter, r *http.Request) {
	var b struct{ Revision, Bearer string }
	if !readRequest(w, r, "connection-bearer", bearerRequest, &b) {
		return
	}
	entry, err := s.Connectors.SetBearer(r.Context(), r.PathValue("id"), b.Revision, b.Bearer)
	if err != nil {
		web.ReplyError(w, web.Fail(connectorStatus(err), err.Error()))
		return
	}
	web.Reply(w, http.StatusOK, viewOf(entry))
}
