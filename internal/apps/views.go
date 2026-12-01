package apps

import (
	"net"
	"strconv"
	"strings"

	"skalet.app/skalet/internal/door"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/web"
)

// View is an app as the launcher shows it (GET /api/apps).
type View struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Version     string         `json:"version"`
	Description string         `json:"description"`
	Icon        *string        `json:"icon"`
	State       string         `json:"state"`
	Problem     *string        `json:"problem"`
	Static      bool           `json:"static"`
	Open        *string        `json:"open"`
	Listeners   []ListenerView `json:"listeners"`
	Runtimes    []string       `json:"runtimes"`
	Tools       int            `json:"tools"`   // how many tools the app declares
	ToolsOn     bool           `json:"toolsOn"` // the owner's switch: whether the owner's agents may use them
	// Busy and Needs are what the app last said of itself as it runs (Status): its work in progress, and what waits
	// for the person.
	Busy  int `json:"busy"`
	Needs int `json:"needs"`
}

// ListenerView is one listener of an app: its address, or none while its front isn't open (a lan one, LAN off).
type ListenerView struct {
	Name     string  `json:"name"`
	Audience string  `json:"audience"`
	URL      *string `json:"url"`
}

// View is the app as the launcher shows it.
func (a *App) View() View {
	state, problem := a.State()
	m := a.Manifest
	view := View{ID: m.ID, Name: m.Name, Version: m.Version, Description: m.Description, State: state,
		Static: m.Run.Static != nil, Listeners: []ListenerView{}, Runtimes: append([]string{}, m.Runtimes...)}
	a.mu.Lock()
	if a.frontErr != "" {
		problem = a.frontErr
	}
	a.mu.Unlock()
	if problem != "" {
		view.Problem = &problem
	}
	if m.Icon != "" {
		icon := "/api/apps/" + m.ID + "/icon"
		view.Icon = &icon
	}
	a.mu.Lock()
	open := map[string]bool{}
	for name := range a.fronts {
		open[name] = true
	}
	a.mu.Unlock()
	for _, name := range m.ListenerNames() {
		listener := ListenerView{Name: name, Audience: m.Listeners[name].Audience}
		if open[name] {
			url := a.ListenerURL(name, "")
			listener.URL = &url
		}
		view.Listeners = append(view.Listeners, listener)
	}
	if name := m.OpenListener(); name != "" && open[name] {
		url := a.ListenerURL(name, "")
		view.Open = &url
	}
	return view
}

// ListenerURL is where people reach a listener: on loopback for the owner; on the host a guest's request named, or
// this device's address on its network, for guests.
func (a *App) ListenerURL(name, host string) string {
	port := a.Ports[name]
	if a.Manifest.Listeners[name].Audience == manifest.Owner {
		return web.Loopback(port)
	}
	if host == "" && a.m.o.LANHost != nil {
		host = a.m.o.LANHost()
	}
	if host == "" {
		host = "127.0.0.1"
	}
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return "http://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
}

// JoinPath is the page a space's link and the door send people to on a listener: spaces.join's, else "/".
func (a *App) JoinPath(listener string) string {
	if s := a.Manifest.Spaces; s != nil && s.Join[listener] != "" {
		return s.Join[listener]
	}
	return "/"
}

// Info is /.skalet/app.json: the app, and the listeners of the audience that asks, by the host it reached (front.Target).
func (a *App) Info(audience, requestHost string) any {
	type listener struct {
		Audience string `json:"audience"`
		URL      string `json:"url"`
	}
	host := requestHost
	if h, _, err := net.SplitHostPort(requestHost); err == nil {
		host = h
	}
	listeners := map[string]listener{}
	for name, l := range a.Manifest.Listeners {
		if audience == manifest.LAN && l.Audience != manifest.LAN {
			continue
		}
		reach := ""
		if l.Audience == manifest.LAN {
			reach = host
		}
		listeners[name] = listener{l.Audience, a.ListenerURL(name, reach)}
	}
	return map[string]any{"id": a.Manifest.ID, "name": a.Manifest.Name, "version": a.Manifest.Version,
		"listeners": listeners}
}

// DoorApps are the apps guests may open: each app's first lan listener, on the host the guest reached the door by.
func (m *Manager) DoorApps(host string) []door.App {
	list := []door.App{}
	for _, a := range m.List() {
		for _, name := range a.Manifest.ListenerNames() {
			if a.Manifest.Listeners[name].Audience == manifest.LAN {
				list = append(list, door.App{ID: a.Manifest.ID, Name: a.Manifest.Name, URL: a.ListenerURL(name, host)})
				break
			}
		}
	}
	return list
}
