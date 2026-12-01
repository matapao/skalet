package server

import (
	"context"
	"maps"
	"net/http"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/engine"
	"skalet.app/skalet/internal/runtimes"
	"skalet.app/skalet/internal/spaces"
	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/skills"
)

// appGuides are one app's own skills as the MCP door serves them, to an agent in that app's space.
func appGuides(m *apps.Manager) func(app string) []spaces.Guide {
	return func(id string) []spaces.Guide {
		a, err := m.Get(id)
		if err != nil {
			return nil
		}
		list := []spaces.Guide{}
		for _, text := range a.SkillTexts() {
			list = append(list, spaces.Guide{URI: text.URI, Name: id + "/" + text.Skill + "/" + text.File,
				Description: text.Description, Text: text.Text})
		}
		return list
	}
}

// openApps opens Spaces, the installed apps with their owner fronts, and their API on the launcher.
func (s *Server) openApps(ctx context.Context) error {
	s.Spaces = spaces.New()
	m, err := apps.Open(ctx, apps.Options{Data: s.Data, Account: s.Account, Version: version.Version,
		Name: func() string { return s.Settings.Get().Name }, Env: s.appEnv, Spaces: s.spacesFront,
		Changed: s.appChanged, System: []string{engine.ID}, Owner: s.o.Owner,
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
	// The sidebar's engine, as this binary carries it; a binary built without it answers by rule.
	if bundle := engine.Bundle(); bundle != nil {
		if err := engine.Install(ctx, m, s.Data, version.Version, bundle); err != nil {
			s.Activity.Note("skalet", "Skalet", "engine", "The sidebar's engine couldn't be installed: "+err.Error())
		}
	}
	local, err := s.Spaces.Listen(ctx, s.Account.Run(), localApps{m}, func() string {
		return web.Loopback(s.launcherPort) + "/.skalet/mcp"
	})
	if err != nil {
		return err
	}
	s.local = local
	door := &spaces.MCPDoor{K: s.Spaces, Guides: skills.Guides(), AppGuides: appGuides(m)}
	s.Launcher.HandleTokened("POST /.skalet/mcp", door.ServeHTTP)
	s.Launcher.HandleTokened("GET /.skalet/mcp", door.ServeHTTP)
	apps.Routes(s.Launcher, m)
	runtimes.Routes(s.Launcher, s.Runtimes)
	s.Launcher.Handle("GET /api/sessions", func(w http.ResponseWriter, _ *http.Request) {
		web.Reply(w, http.StatusOK, map[string]any{"sessions": s.Activity.Sessions()})
	})
	s.Launcher.Handle("GET /api/suggestions", func(w http.ResponseWriter, r *http.Request) {
		web.Reply(w, http.StatusOK, map[string]any{"suggestions": s.suggestions(r.URL.Query().Get("app"))})
	})
	s.Launcher.Handle("POST /api/ask", s.ask)
	s.Launcher.HandleTokened("POST "+OwnerPath, s.owner.ServeHTTP)
	s.Launcher.HandleTokened("GET "+OwnerPath, s.owner.ServeHTTP)
	s.Launcher.Handle("GET /api/assistant/runtimes", s.assistantRuntimes)
	s.Launcher.Handle("POST /api/assistant/turns", s.assistantTurn)
	s.Launcher.Handle("DELETE /api/assistant/turns/{turn}", s.assistantCancel)
	return nil
}

// appEnv is what an app's service gets of the runtimes its manifest asks for, what the parts hand it, and how to
// reach Spaces' local socket. Skalet's engine also gets the owner's tools, which no other app does.
func (s *Server) appEnv(a *apps.App) map[string]string {
	env := s.Runtimes.HandOver(a.Manifest.Runtimes)
	s.each(func(p *Part) {
		if p.appEnv != nil {
			p.appEnv(a, env)
		}
	})
	if a.ID() == engine.ID {
		env["SKALET_OWNER_TOOLS_URL"] = web.Loopback(s.launcherPort) + OwnerPath
		env["SKALET_OWNER_TOOLS_TOKEN"] = s.owner.token
	}
	if s.local != nil {
		maps.Copy(env, s.local.LocalEnv(a.ID()))
	}
	return env
}

// node is the Node that apps run on, for a runtime whose program is npm's wrapper of it.
func node(ctx context.Context) (string, []string, bool) {
	found, ok := apps.FindNode(ctx)
	return found.Program, found.Env(), ok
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
	s.each(func(p *Part) {
		if p.appChanged != nil {
			p.appChanged(id, removed)
		}
	})
	if removed {
		_ = s.Settings.Forget(id) // its suggestions' choice; a fresh install of it starts on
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

func (s *Server) busy() int {
	if s.Apps == nil {
		return 0
	}
	return s.Apps.Busy()
}

// localApps is the installed apps, as Spaces' local socket reads them.
type localApps struct{ m *apps.Manager }

func (l localApps) App(id string) (spaces.App, bool) {
	a, err := l.m.Get(id)
	if err != nil {
		return spaces.App{}, false
	}
	return spaces.App{ID: id, Spaces: a.Manifest.Spaces, Listeners: a.Manifest.Listeners}, true
}

func (l localApps) Link(id, listener string) string {
	a, err := l.m.Get(id)
	if err != nil {
		return ""
	}
	return a.ListenerURL(listener, "") + a.JoinPath(listener)
}

func (l localApps) Status(id string, busy, needs int) {
	l.m.SetStatus(id, apps.Status{Busy: busy, Needs: needs})
}
