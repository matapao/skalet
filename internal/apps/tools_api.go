package apps

import (
	"encoding/json"
	"net/http"

	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// toolRoutes adds an app's tools to the launcher's API, the owner's: what they are, turning them on or off for the
// owner's agents, and calling one, which skalet mcp does for those agents, as OwnerAgent.
func toolRoutes(l *launcher.Launcher, m *Manager) {
	l.Handle("GET /api/apps/{id}/tools", func(w http.ResponseWriter, r *http.Request) {
		a, err := m.Get(r.PathValue("id"))
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		web.Reply(w, http.StatusOK, m.Tools(a))
	})
	l.Handle("POST /api/apps/{id}/tools", func(w http.ResponseWriter, r *http.Request) {
		a, err := m.Get(r.PathValue("id"))
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		data, err := web.ReadJSON(r, 1024)
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		if _, err := schemas.Parse("app-tools", data); err != nil {
			web.ReplyError(w, web.Fail(http.StatusBadRequest, err.Error()))
			return
		}
		var body struct {
			On bool `json:"on"`
		}
		if json.Unmarshal(data, &body) != nil {
			web.ReplyError(w, web.Fail(http.StatusBadRequest, "Invalid request."))
			return
		}
		if err := m.SetTools(a.Manifest.ID, body.On); err != nil {
			web.ReplyError(w, err)
			return
		}
		web.Reply(w, http.StatusOK, m.Tools(a))
	})
	l.Handle("POST /api/apps/{id}/tools/{tool}", func(w http.ResponseWriter, r *http.Request) {
		a, err := m.Get(r.PathValue("id"))
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		if !m.ToolsOn(a.Manifest.ID) {
			web.ReplyError(w, web.Fail(http.StatusForbidden, a.Manifest.Name+"'s tools aren't on for your agents: "+
				"the owner turns them on in skalet.app, in the app's settings."))
			return
		}
		input, err := web.ReadJSON(r, ToolInputMax)
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		answer, err := a.CallTool(r.Context(), r.PathValue("tool"), input, OwnerAgent)
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		w.Header().Set("content-type", "application/json")
		w.Header().Set("cache-control", "no-store")
		w.WriteHeader(http.StatusOK)
		// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- JSON the tool answered, checked as JSON, with its own content type
		_, _ = w.Write(answer) // #nosec G705 -- JSON with its own content type
	})
}
