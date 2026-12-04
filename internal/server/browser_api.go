package server

import (
	"net/http"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/internal/webui"
)

// The authenticated listener selects the app. The browser gets neither an app token nor an owner token.
func (s *Server) browserAPI(a *apps.App) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.skalet/host/browser.js", func(w http.ResponseWriter, r *http.Request) { webui.Serve(w, r, "browser.js") })
	mux.HandleFunc("GET /.skalet/host/session", func(w http.ResponseWriter, r *http.Request) { s.appSessionFor(w, r, a.ID()) })
	mux.HandleFunc("POST /.skalet/host/session", func(w http.ResponseWriter, r *http.Request) { s.appSessionFor(w, r, a.ID()) })
	mux.HandleFunc("DELETE /.skalet/host/session", func(w http.ResponseWriter, r *http.Request) { s.appSessionFor(w, r, a.ID()) })
	mux.HandleFunc("POST /.skalet/host/session/answer", func(w http.ResponseWriter, r *http.Request) { s.answerFunction(w, r, a.ID()) })
	mux.HandleFunc("GET /.skalet/host/connectors", func(w http.ResponseWriter, r *http.Request) { s.listAppConnectorTools(w, r, a.ID()) })
	mux.HandleFunc("POST /.skalet/host/connectors", func(w http.ResponseWriter, r *http.Request) { s.readConnectorCall(w, r, a.ID()) })
	s.connectionPageRoutes(mux, a.ID())
	s.appConnectionRoutes(mux, a)
	mux.HandleFunc("GET /.skalet/host/state", a.BrowserState)
	mux.HandleFunc("PUT /.skalet/host/state", a.BrowserState)
	mux.HandleFunc("GET /.skalet/host/listeners", func(w http.ResponseWriter, _ *http.Request) {
		web.Reply(w, http.StatusOK, map[string]any{"listeners": a.OwnerOrigins()})
	})
	mux.HandleFunc("GET /.skalet/host/resources", func(w http.ResponseWriter, r *http.Request) { s.appResourceFor(w, r, a) })
	mux.HandleFunc("POST /.skalet/host/resources", func(w http.ResponseWriter, r *http.Request) { s.appResourceFor(w, r, a) })
	s.heldRoutes(mux, a)
	return mux
}
