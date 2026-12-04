//go:build !first

package inference

import (
	"net/http"
	"slices"

	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/launcherview"
	"skalet.app/skalet/internal/web"
)

// App is an app as the inference settings show it: its id, its name, and the runtimes its manifest asks for.
type App struct {
	ID       string
	Name     string
	Runtimes []string
}

// runtimeView is what the launcher says of a runtime here: its name, and the format an endpoint must speak for it.
type runtimeView struct {
	Name   string `json:"name"`
	Format string `json:"format"`
}

var runtimeViews = map[string]runtimeView{
	"claude-code": {Name: "Claude Code", Format: "anthropicMessages"},
	"codex":       {Name: "Codex", Format: "openaiResponses"},
}

// appView is an app with what each runtime it asks for may use.
type appView struct {
	ID       string                    `json:"id"`
	Name     string                    `json:"name"`
	Runtimes map[string]runtimeChoices `json:"runtimes"`
}

type runtimeChoices struct {
	Allowed []Given `json:"allowed"`
	Default *Given  `json:"default"`
}

// bodyMax bounds a request's body: an endpoint with its key, or an app's choices of 64 models a runtime, a few KB.
const bodyMax = 64 << 10

// Routes adds the inference settings to the launcher, the owner's alone: the endpoints, adding, changing, checking
// and removing one, and what each app's runtimes may use. apps lists the apps that ask for runtimes. No answer
// carries a key: an endpoint says only whether it has one.
func Routes(l *launcher.Launcher, s *Store, apps func() []App) {
	view := func() map[string]any {
		list := []appView{}
		for _, a := range apps() {
			given := s.Given(a.ID, a.Runtimes)
			runtimes := map[string]runtimeChoices{}
			for _, runtime := range a.Runtimes {
				if _, known := runtimeViews[runtime]; !known {
					continue
				}
				entry := runtimeChoices{Allowed: []Given{}}
				if g, ok := given[runtime]; ok {
					entry.Allowed, entry.Default = g.Allowed, g.Given
				}
				runtimes[runtime] = entry
			}
			if len(runtimes) > 0 {
				list = append(list, appView{ID: a.ID, Name: a.Name, Runtimes: runtimes})
			}
		}
		return map[string]any{"endpoints": s.Endpoints(), "apps": list, "runtimes": runtimeViews}
	}
	body := func(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
		data, err := web.ReadJSON(r, bodyMax)
		if err != nil {
			web.ReplyError(w, err)
			return nil, false
		}
		return data, true
	}
	l.Handle("GET /api/inference", func(w http.ResponseWriter, r *http.Request) {
		v := view()
		if launcherview.Requested(w, r) {
			launcherview.Serve(w, panel, "inference", v)
			return
		}
		web.Reply(w, http.StatusOK, v)
	})
	l.Handle("POST /api/inference/endpoints", func(w http.ResponseWriter, r *http.Request) {
		data, ok := body(w, r)
		if !ok {
			return
		}
		e, err := s.Add(r.Context(), data)
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		web.Reply(w, http.StatusCreated, e)
	})
	l.Handle("PUT /api/inference/endpoints/{id}", func(w http.ResponseWriter, r *http.Request) {
		data, ok := body(w, r)
		if !ok {
			return
		}
		e, err := s.Change(r.Context(), r.PathValue("id"), data)
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		web.Reply(w, http.StatusOK, e)
	})
	l.Handle("POST /api/inference/endpoints/{id}/check", func(w http.ResponseWriter, r *http.Request) {
		e, err := s.Recheck(r.Context(), r.PathValue("id"))
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		web.Reply(w, http.StatusOK, e)
	})
	l.Handle("DELETE /api/inference/endpoints/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Remove(r.PathValue("id")); err != nil {
			web.ReplyError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	l.Handle("PUT /api/inference/apps/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		list := apps()
		at := slices.IndexFunc(list, func(a App) bool { return a.ID == id })
		if at < 0 {
			web.ReplyError(w, web.Fail(http.StatusNotFound, "No app "+id+" asks for a runtime."))
			return
		}
		data, ok := body(w, r)
		if !ok {
			return
		}
		if _, err := s.SetApp(id, list[at].Runtimes, data); err != nil {
			web.ReplyError(w, err)
			return
		}
		web.Reply(w, http.StatusOK, view())
	})
}
