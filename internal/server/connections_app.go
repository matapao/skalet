package server

import (
	"errors"
	"net/http"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/web"
)

// An app's page adds and keeps connections of its own when its manifest asks for them (connections), which the owner
// granted by installing it: as many of one connector as it wants, each an instance of its own, shown as the app likes.
// It changes its own alone, with the requests the owner's Settings make, and its word never loosens the owner's
// (gateway's owners.go). Its sign-in returns to the launcher's route, as the owner's does, and the page learns it ended
// when its connection lists hasSignIn.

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
		web.Reply(w, http.StatusOK, map[string]any{"connections": s.shownConnections(s.Connectors.Owned(app))})
	}))
	mux.HandleFunc("POST /.skalet/host/connections", granted(func(w http.ResponseWriter, r *http.Request) { s.addConnection(w, r, app) }))
	mux.HandleFunc("POST /.skalet/host/connections/{id}", own(func(w http.ResponseWriter, r *http.Request) { s.changeConnection(w, r, app) }))
	mux.HandleFunc("POST /.skalet/host/connections/{id}/inputs", own(s.connectorInputs))
	mux.HandleFunc("POST /.skalet/host/connections/{id}/sign-in", own(s.connectorSignIn))
	mux.HandleFunc("POST /.skalet/host/connections/{id}/client", own(s.connectorClient))
	mux.HandleFunc("POST /.skalet/host/connections/{id}/rules", own(func(w http.ResponseWriter, r *http.Request) { s.connectionRule(w, r, app) }))
}

// connectionRule is a rule for one tool of a connection, as its owner saw it at revision: the owner's (""), or app's for
// its own, which only tightens the owner's.
func (s *Server) connectionRule(w http.ResponseWriter, r *http.Request, app string) {
	var b struct{ Revision, Tool, Rule string }
	if !readRequest(w, r, "connector-rule", shortRequest, &b) {
		return
	}
	set := s.Connectors.SetRule
	if app != "" {
		set = func(id, revision, tool, rule string) error {
			return s.Connectors.SetAppRule(app, id, revision, tool, rule)
		}
	}
	if err := set(r.PathValue("id"), b.Revision, b.Tool, b.Rule); err != nil {
		status := http.StatusConflict
		if errors.Is(err, gateway.ErrUnavailable) {
			status = http.StatusNotFound
		}
		web.ReplyError(w, web.Fail(status, err.Error()))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
