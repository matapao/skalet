package server

import (
	"context"
	"maps"
	"net/http"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/door"
	"skalet.app/skalet/internal/harness"
	"skalet.app/skalet/internal/spaces"
	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/internal/web"
)

// openApps opens Spaces, the installed apps, their API on the launcher, and their lan fronts with the LAN switch.
func (s *Server) openApps(ctx context.Context) error {
	s.Spaces = spaces.New()
	m, err := apps.Open(ctx, apps.Options{Data: s.Data, Account: s.Account, Version: version.Version,
		Name: func() string { return s.Settings.Get().Name }, Hosts: s.Hosts, LANHost: firstLAN,
		Env: s.appEnv, Spaces: s.spacesFront, Changed: s.appChanged,
		Note: func(id, name, kind, text string) { s.Activity.Note("app:"+id, name, kind, text) }})
	if err != nil {
		return err
	}
	s.Apps = m
	local, err := s.Spaces.Listen(ctx, s.Account.Run(), localApps{m}, func() string {
		return web.Loopback(s.launcherPort) + "/.skalet/mcp"
	})
	if err != nil {
		return err
	}
	s.local = local
	door := &spaces.MCPDoor{K: s.Spaces, Guides: guides()}
	s.Launcher.Handle("POST /.skalet/mcp", door.ServeHTTP)
	s.Launcher.Handle("GET /.skalet/mcp", door.ServeHTTP)
	apps.Routes(s.Launcher, m)
	harness.Routes(s.Launcher, s.Harnesses)
	s.Launcher.Handle("GET /api/sessions", func(w http.ResponseWriter, _ *http.Request) {
		web.Reply(w, http.StatusOK, map[string]any{"sessions": s.Activity.Sessions()})
	})
	s.Launcher.Handle("GET /api/suggestions", func(w http.ResponseWriter, r *http.Request) {
		web.Reply(w, http.StatusOK, map[string]any{"suggestions": s.suggestions(r.URL.Query().Get("app"))})
	})
	s.Launcher.Handle("POST /api/ask", s.ask)
	s.Door.Handle("POST /api/door/join", s.joinByCode)
	s.OnLAN(m.SetLAN)
	return nil
}

// appEnv is what an app's service gets of the harnesses its manifest asks for, and to reach Spaces' local socket.
func (s *Server) appEnv(a *apps.App) map[string]string {
	env := s.Harnesses.HandOver(a.Manifest.Harnesses)
	if s.local != nil {
		maps.Copy(env, s.local.LocalEnv(a.ID()))
	}
	return env
}

// node is the Node that apps run on, for a harness whose program is npm's wrapper of it.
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

func (l localApps) Busy(id string, n int) { l.m.SetBusy(id, n) }
