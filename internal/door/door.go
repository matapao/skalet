//go:build !first

// Package door is the guests' side of Skalet, on the local network while the LAN is on: a page listing the apps that
// have lan listeners, and joining a room by its code. It answers only private and loopback addresses, only by the
// names this device has on its network, and changes nothing for a browser's request from another origin.
package door

import (
	"net/http"

	"skalet.app/skalet/internal/discovery"
	"skalet.app/skalet/internal/settings"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/internal/webui"
)

// App is one app a guest may open, as the door lists it.
type App struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Options are what the door reads from the running Skalet.
type Options struct {
	Port     func() int
	Settings *settings.Store
	// Hosts are the names this device answers by on its network: its LAN addresses, skalet.local, loopback.
	Hosts func() []string
	// Apps lists the apps with lan listeners, by the host name the guest reached the door by.
	Apps func(host string) []App
}

// Door is the guests' handler. Spaces adds its joining route with Handle.
type Door struct {
	o   Options
	mux *http.ServeMux
}

// Listing is GET /api/door.
type Listing struct {
	Name string `json:"name"`
	Apps []App  `json:"apps"`
}

// New makes the door.
func New(o Options) *Door {
	d := &Door{o: o, mux: http.NewServeMux()}
	d.mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-security-policy", web.PagePolicy)
		webui.Serve(w, r, "door/index.html")
	})
	d.mux.HandleFunc("GET /door/{file}", func(w http.ResponseWriter, r *http.Request) {
		webui.Serve(w, r, "door/"+r.PathValue("file"))
	})
	d.mux.HandleFunc("GET "+discovery.Path, discovery.Handler(func() string { return o.Settings.Get().Name }))
	d.mux.HandleFunc("GET /api/door", func(w http.ResponseWriter, r *http.Request) {
		apps := []App{}
		if o.Apps != nil {
			apps = o.Apps(hostnameOf(r.Host))
		}
		web.Reply(w, http.StatusOK, Listing{Name: o.Settings.Get().Name, Apps: apps})
	})
	return d
}

// Handle adds a route.
func (d *Door) Handle(pattern string, handler http.HandlerFunc) { d.mux.HandleFunc(pattern, handler) }

func (d *Door) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	web.Secure(w)
	if !web.Private(r.RemoteAddr) {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "Skalet answers devices on its own network only."))
		return
	}
	if err := web.CheckHost(r, d.o.Port(), d.o.Hosts()); err != nil {
		web.ReplyError(w, err)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if err := web.CheckOrigin(r, true); err != nil {
			web.ReplyError(w, err)
			return
		}
	}
	d.mux.ServeHTTP(w, r)
}

// hostnameOf is a Host header's name without its port, an IPv6 address in its brackets.
func hostnameOf(host string) string {
	if len(host) > 0 && host[0] == '[' {
		for i := range host {
			if host[i] == ']' {
				return host[:i+1]
			}
		}
	}
	for i := len(host) - 1; i >= 0; i-- {
		if host[i] == ':' {
			return host[:i]
		}
	}
	return host
}
