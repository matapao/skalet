package server

import (
	"context"
	"net/http"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/engine"
	"skalet.app/skalet/internal/runtimes"
	"skalet.app/skalet/internal/spaces"
	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/internal/web"
)

// openApps opens Spaces, the installed apps with their owner fronts, and their API on the launcher.
func (s *Server) openApps(ctx context.Context) error {
	s.Spaces = spaces.New()
	m, err := apps.Open(ctx, apps.Options{Data: s.Data, Account: s.Account, Version: version.Version,
		Name: func() string { return s.Settings.Get().Name }, BrowserAPI: s.browserAPI, Spaces: s.spacesFront,
		Browsers: s.Browsers, LauncherOrigin: web.Loopback(s.launcherPort), Door: s.Door, Changed: s.appChanged,
		System: []string{engine.ID}, Owner: s.o.Owner,
		Note: func(id, name, kind, text string) { s.Activity.Note("app:"+id, name, kind, text) }})
	if err != nil {
		return err
	}
	s.Apps = m
	// Settings that had every suggestion off, before they were each app's, turn off those of the apps there are.
	ids := []string{}
	for _, a := range m.List() {
		ids = append(ids, a.ID())
	}
	if err := s.Settings.Settle(ids); err != nil {
		return err
	}
	if err := engine.Install(ctx, m, s.Data, version.Version); err != nil {
		return err
	}
	apps.Routes(s.Launcher, m)
	s.Launcher.Handle("POST /api/apps/{id}/browser/{listener}", s.frameTicket)
	s.doorRoutes()
	s.heldOwnerRoutes()
	s.workspaceRoutes()
	s.connectorRoutes()
	s.resourceRoutes(ctx)
	for _, path := range []string{"/v1/messages", "/v1/messages/count_tokens", "/v1/responses"} {
		s.Launcher.HandleTokened("POST "+modelDoorPath+path, s.modelDoor)
	}
	if problem := s.taskRuntimeProblem(); problem == "" {
		runtimes.Routes(s.Launcher.Handle, s.Runtimes)
	} else {
		unavailable := func(w http.ResponseWriter, _ *http.Request) {
			web.ReplyError(w, web.Fail(http.StatusServiceUnavailable, problem))
		}
		s.Launcher.Handle("GET /api/runtimes", func(w http.ResponseWriter, r *http.Request) {
			runtimes.ReplyList(w, r, []runtimes.Status{}, problem)
		})
		s.Launcher.Handle("/api/runtimes/", unavailable)
	}
	s.Launcher.Handle("GET /api/sessions", func(w http.ResponseWriter, _ *http.Request) {
		web.Reply(w, http.StatusOK, map[string]any{"sessions": s.Activity.Sessions()})
	})
	s.Launcher.Handle("GET /api/suggestions", func(w http.ResponseWriter, r *http.Request) {
		web.Reply(w, http.StatusOK, map[string]any{"suggestions": s.suggestions(r.URL.Query().Get("app"))})
	})
	s.Launcher.Handle("POST /api/ask", s.ask)
	s.Launcher.Handle("GET /api/task-isolation", s.taskIsolationStatus)
	s.Launcher.Handle("GET /api/assistant/runtimes", s.assistantRuntimes)
	s.Launcher.Handle("POST /api/assistant/turns", s.assistantTurn)
	s.Launcher.Handle("DELETE /api/assistant/turns/{turn}", s.assistantCancel)
	return nil
}

// spacesFront is Spaces on one of an app's fronts.
func (s *Server) spacesFront(a *apps.App, audience, listener string) http.Handler {
	return &spaces.Front{K: s.Spaces, Audience: audience, Listener: listener,
		App: func() spaces.App {
			return spaces.App{ID: a.Manifest.ID, Spaces: a.Manifest.Spaces, Listeners: a.Manifest.Listeners}
		},
		Link: func(name, host string) string { return a.ListenerURL(name, host) + a.JoinPath(name) }}
}

func (s *Server) appChanged(id string, removed bool) {
	s.resources.forget(id)
	if s.Door != nil {
		s.Door.Interrupt(id)
	}
	s.each(func(p *Part) {
		if p.appChanged != nil {
			p.appChanged(id, removed)
		}
	})
	if removed {
		_ = s.Settings.Forget(id) // its suggestions' choice; a fresh install of it starts on
		if s.Held != nil {
			_ = s.Held.Forget(id, "") // nobody is left to show them to; an update keeps them
		}
		if s.Connectors != nil {
			_ = s.Connectors.Forget(context.Background(), id) // an app's own connections are its alone; a fresh install adds its own
		}
	}
	if s.Spaces == nil {
		return
	}
	if removed {
		s.Spaces.CloseApp(id, "closed", "The app was removed.")
	} else {
		s.Spaces.CloseApp(id, "app-updated", "The app was updated: join again.")
	}
}
