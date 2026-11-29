// Package standalone is Spaces for an app that hosts itself (`skalet spaces`): Skalet's network layer, without its
// launcher, door or apps. The app starts it as a child, keeps its own listeners and doors, and passes /.skalet/* to
// it (HTTP and the WebSocket), saying which of its listeners each request came by; its service reaches the kernel's
// local socket, as under a Skalet. So one app's code runs on its own and inside a Skalet, whose fronts answer
// /.skalet/* themselves.
package standalone

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/spaces"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/internal/webui"
	"skalet.app/skalet/schemas"
	"skalet.app/skalet/skills"
)

// Options are the app's, as its skalet.json and its start say.
type Options struct {
	Manifest *manifest.Manifest
	// URLs are listeners' public addresses (http://host:port), for links to a listener the kernel hasn't heard a
	// request by yet; it learns the rest from the hosts the app's proxy forwards.
	URLs map[string]string
	Out  io.Writer // where the start line goes
	// Root is the app's own folder, where its skalet.json is: its skills, which the MCP door serves beside Skalet's.
	// nil: none.
	Root fs.FS
}

// appGuides are the app's own skills, read from its folder, as the MCP door serves them.
func appGuides(o Options) func(string) []spaces.Guide {
	if o.Root == nil {
		return nil
	}
	return func(string) []spaces.Guide {
		list := []spaces.Guide{}
		for _, text := range o.Manifest.SkillTexts(o.Root) {
			list = append(list, spaces.Guide{URI: text.URI, Name: o.Manifest.ID + "/" + text.Skill + "/" + text.File,
				Description: text.Description, Text: text.Text})
		}
		return list
	}
}

// Started is the kernel's start line, its first on stdout.
type Started struct {
	Spaces string `json:"spaces"` // where the app's proxy passes /.skalet/*
	Socket string `json:"socket"` // the local socket, for SKALET_SPACES
	Token  string `json:"token"`  // x-skalet-proxy on every request, and SKALET_SPACES_TOKEN
	MCP    string `json:"mcp"`    // the door agents' grants open
	PID    int    `json:"pid"`
}

// app is the one app the kernel serves: the local socket's view of it, and its links.
type app struct {
	spaces.App
	urls map[string]string
	mu   sync.Mutex
	seen map[string]string // each listener's host, as the app's proxy last forwarded it
}

func (a *app) Lookup(id string) (spaces.App, bool) { return a.App, id == a.ID }

// link is a listener's address with its join path: its given URL, else the host its requests came by, else none, and
// the link is the path alone, for the app to put its own address before.
func (a *app) link(listener string) string {
	join := "/"
	if a.Spaces != nil && a.Spaces.Join[listener] != "" {
		join = a.Spaces.Join[listener]
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if base := a.urls[listener]; base != "" {
		return strings.TrimSuffix(base, "/") + join
	}
	if host := a.seen[listener]; host != "" {
		return "http://" + host + join
	}
	return join
}

func (a *app) heard(listener, host string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.seen[listener] = host
}

// local is the app, as Spaces' local socket asks for it.
type local struct{ a *app }

func (l local) App(id string) (spaces.App, bool) { return l.a.Lookup(id) }
func (l local) Link(_, listener string) string   { return l.a.link(listener) }
func (l local) Busy(string, int)                 {}

// Run serves Spaces for the app until ctx ends.
func Run(ctx context.Context, o Options) error {
	m := o.Manifest
	if m == nil || m.Spaces == nil {
		return errors.New("the app's skalet.json has no spaces block")
	}
	a := &app{ID: m.ID, Spaces: m.Spaces, Listeners: m.Listeners, urls: o.URLs, seen: map[string]string{}}
	k := spaces.New()
	defer k.Dispose()
	folder, err := os.MkdirTemp("", "skalet-spaces-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	listener, port, err := web.Listen(ctx, "127.0.0.1", 0)
	if err != nil {
		return err
	}
	base := web.Loopback(port)
	sockets, err := k.Listen(ctx, folder, local{a}, func() string { return base + "/.skalet/mcp" })
	if err != nil {
		_ = listener.Close()
		return err
	}
	defer sockets.Close()
	h := &handler{k: k, a: a, token: sockets.Token(m.ID), fronts: map[string]*spaces.Front{},
		door: &spaces.MCPDoor{K: k, Guides: skills.Guides(), AppGuides: appGuides(o)}}
	for name, l := range m.Listeners {
		h.fronts[name] = &spaces.Front{K: k, App: func() spaces.App { return a.App }, Audience: l.Audience, Listener: name,
			Link: func(listener, _ string) string { return a.link(listener) }}
	}
	server := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	line, _ := json.Marshal(Started{Spaces: base, Socket: sockets.Address(), Token: h.token, MCP: base + "/.skalet/mcp", PID: os.Getpid()})
	_, _ = fmt.Fprintln(o.Out, string(line))
	<-ctx.Done()
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return server.Shutdown(stop)
}

type handler struct {
	k      *spaces.Kernel
	a      *app
	token  string
	fronts map[string]*spaces.Front
	door   *spaces.MCPDoor
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	web.Secure(w)
	switch r.URL.Path {
	case "/health":
		web.Reply(w, http.StatusOK, map[string]bool{"ok": true})
		return
	case "/.skalet/mcp":
		// Agents reach it on loopback, each with the grant the app's service asked for.
		h.door.ServeHTTP(w, r)
		return
	}
	given := r.Header.Get("x-skalet-proxy")
	if subtle.ConstantTimeCompare([]byte(given), []byte(h.token)) != 1 {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "Spaces answers through the app's own proxy only."))
		return
	}
	name := r.Header.Get("x-skalet-listener")
	front, ok := h.fronts[name]
	if !ok {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "Name the app's listener the request came by (x-skalet-listener)."))
		return
	}
	// The request as the app's page made it: to the app's own address, from the client's.
	if host := r.Header.Get("x-forwarded-host"); host != "" {
		r.Host = host
		h.a.heard(name, host)
	}
	if client, _, _ := strings.Cut(r.Header.Get("x-forwarded-for"), ","); net.ParseIP(strings.TrimSpace(client)) != nil {
		r.RemoteAddr = net.JoinHostPort(strings.TrimSpace(client), "0")
	}
	switch path := strings.TrimPrefix(r.URL.Path, "/.skalet"); {
	case (path == "/spaces.js" || path == "/net.js") && r.Method == http.MethodGet:
		w.Header().Set("access-control-allow-origin", "*")
		webui.Serve(w, r, strings.TrimPrefix(path, "/"))
	case path == "/spaces/join" && r.Method == http.MethodPost:
		h.join(w, r, name)
	case path == "/spaces" || strings.HasPrefix(path, "/spaces/"):
		front.ServeHTTP(w, r)
	default:
		web.ReplyError(w, web.Fail(http.StatusNotFound, "Spaces has no such path."))
	}
}

// codeTicket is how long a place a code gives waits: someone may read out the code before going in. The door's value.
const codeTicket = 5 * time.Minute

// join is the app's own code box: a code finds one of the app's open spaces for this listener, and the answer is its
// join page with a one-time ticket.
func (h *handler) join(w http.ResponseWriter, r *http.Request, listener string) {
	data, err := web.ReadJSON(r, 1024)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	if _, err := schemas.Parse("door-join", data); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, err.Error()))
		return
	}
	var body struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	_ = json.Unmarshal(data, &body)
	address, _, _ := net.SplitHostPort(r.RemoteAddr)
	space, failure := h.k.ByCode(body.Code, address)
	if failure != nil || space.App != h.a.ID || space.Listener != listener {
		web.ReplyError(w, web.Fail(http.StatusNotFound, "No space has that code."))
		return
	}
	ticket, err := space.Ticket(strings.TrimSpace(body.Name), spaces.Participant, spaces.Person, codeTicket)
	if err != nil {
		ticket, err = space.Ticket(strings.TrimSpace(body.Name), spaces.Observer, spaces.Person, codeTicket)
	}
	if err != nil {
		web.ReplyError(w, web.Fail(http.StatusConflict, "That space is full."))
		return
	}
	web.Reply(w, http.StatusOK, map[string]string{"url": space.TicketLink(h.a.link(listener), ticket)})
}
