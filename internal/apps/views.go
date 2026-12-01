package apps

import (
	"net"
	"strconv"
	"strings"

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

// ListenerView is one listener of an app: its address, or none while its front isn't open (its audience not served).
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

// ListenerURL is where people reach a listener: on loopback for the owner; for another audience, on the host its
// request named, or where its audience says other devices reach this one (front.Audience.Reach), else loopback.
func (a *App) ListenerURL(name, host string) string {
	port := a.Ports[name]
	audience := a.Manifest.Listeners[name].Audience
	if audience == manifest.Owner {
		return web.Loopback(port)
	}
	if who, served := a.m.audience(audience); host == "" && served && who.Reach != nil {
		host = who.Reach()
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
		// Another audience's pages see their own audience's listeners only; the owner's see every one.
		if audience != manifest.Owner && l.Audience != audience {
			continue
		}
		reach := ""
		if l.Audience != manifest.Owner {
			reach = host
		}
		listeners[name] = listener{l.Audience, a.ListenerURL(name, reach)}
	}
	return map[string]any{"id": a.Manifest.ID, "name": a.Manifest.Name, "version": a.Manifest.Version,
		"listeners": listeners}
}
