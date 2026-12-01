package server

import (
	"context"
	"maps"
	"net/http"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/door"
	"skalet.app/skalet/internal/engine"
	"skalet.app/skalet/internal/inference"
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

// openApps opens Spaces, the installed apps, their API on the launcher, and their lan fronts with the LAN switch.
func (s *Server) openApps(ctx context.Context) error {
	s.Spaces = spaces.New()
	m, err := apps.Open(ctx, apps.Options{Data: s.Data, Account: s.Account, Version: version.Version,
		Name: func() string { return s.Settings.Get().Name }, Hosts: s.Hosts, LANHost: firstLAN,
		Env: s.appEnv, Spaces: s.spacesFront, Changed: s.appChanged, System: []string{engine.ID}, Owner: s.o.Owner,
		Note: func(id, name, kind, text string) { s.Activity.Note("app:"+id, name, kind, text) }})
	if err != nil {
		return err
	}
	s.Apps = m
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
	inference.Routes(s.Launcher, s.Inference, s.inferenceApps)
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
	s.Door.Handle("POST /api/door/join", s.joinByCode)
	s.OnLAN(m.SetLAN)
	return nil
}

// appEnv is what an app's service gets of the runtimes its manifest asks for, with the inference endpoints the owner
// allowed each (SKALET_INFERENCE, and their keys in variables of their own), and to reach Spaces' local socket.
// Skalet's engine also gets the owner's tools, which no other app does.
func (s *Server) appEnv(a *apps.App) map[string]string {
	env := s.Runtimes.HandOver(a.Manifest.Runtimes)
	maps.Copy(env, s.Inference.Env(a.ID(), a.Manifest.Runtimes))
	if a.ID() == engine.ID {
		env["SKALET_OWNER_TOOLS_URL"] = web.Loopback(s.launcherPort) + OwnerPath
		env["SKALET_OWNER_TOOLS_TOKEN"] = s.owner.token
	}
	if s.local != nil {
		maps.Copy(env, s.local.LocalEnv(a.ID()))
	}
	return env
}

// inferenceApps are the apps whose manifests ask for runtimes, and Skalet's own sidebar, as the inference settings
// list them.
func (s *Server) inferenceApps() []inference.App {
	if s.Apps == nil {
		return nil
	}
	list := []inference.App{}
	if own, err := s.Apps.Get(engine.ID); err == nil && len(own.Manifest.Runtimes) > 0 {
		list = append(list, inference.App{ID: engine.ID, Name: "Skalet's sidebar", Runtimes: own.Manifest.Runtimes})
	}
	for _, a := range s.Apps.List() {
		if len(a.Manifest.Runtimes) > 0 {
			list = append(list, inference.App{ID: a.ID(), Name: a.Manifest.Name, Runtimes: a.Manifest.Runtimes})
		}
	}
	return list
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
	if removed && s.Inference != nil {
		s.Inference.Forget(id)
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

func (s *Server) doorApps(host string) []door.App {
	if s.Apps == nil {
		return nil
	}
	return s.Apps.DoorApps(host)
}

// firstLAN is this device's first address on its network, or "" when it has none.
func firstLAN() string {
	if lan := lanAddresses(); len(lan) > 0 {
		return lan[0]
	}
	return ""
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
