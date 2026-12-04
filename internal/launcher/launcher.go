// Package launcher is the owner's side of Skalet, on loopback only: the launcher's page, and the API the page and
// the skalet command use. Every request must name the launcher in its Host header (DNS rebinding), and a browser's
// request that changes anything must come from the launcher's own origin. While Skalet runs as its own user, every
// request also carries the owner's token (internal/owner), but those of programs with tokens of their own, and the
// health and discovery documents, which hold nothing of the owner's.
package launcher

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync"

	"skalet.app/skalet/internal/discovery"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/settings"
	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/internal/webui"
)

// Options are what the launcher reads from the running Skalet.
type Options struct {
	Boot     string
	Port     func() int
	Settings *settings.Store
	// Status adds the build's parts' own fields to GET /api/settings; nil for none.
	Status func(status map[string]any)
	// Changed applies what the parts' fields of an update ask, once the update is kept; nil for none.
	Changed func(ctx context.Context, update settings.Update) error
	// Owner asks every request for the owner's token while Skalet runs as its own user; nil when it runs as the person.
	Browsers *owner.Browsers
	Owner    *owner.Gate
	// Restart has Skalet stop as on a signal and start again from its program (RestartPath); nil where it can't.
	Restart func()
}

// RestartPath is where the owner asks Skalet to start again from its program: POST, with the owner's token where Skalet
// runs as its own user, once the owner replaced the program with a newer one. It answers 202, then stops.
const RestartPath = "/api/owner/restart"

// Launcher is the owner's handler. Other parts of Skalet add their API routes to it with Handle.
type Launcher struct {
	o       Options
	mux     *http.ServeMux
	tokened sync.Map // the paths HandleTokened added
}

// Health is GET /api/health: which Skalet answers, so a second start can tell it is the one that owns the folder.
type Health struct {
	Skalet string `json:"skalet"`
	Boot   string `json:"boot"`
	PID    int    `json:"pid"`
	Name   string `json:"name"`
}

// New makes the launcher.
func New(o Options) *Launcher {
	l := &Launcher{o: o, mux: http.NewServeMux()}
	l.browserRoutes()
	l.mux.HandleFunc("GET /.skalet/view-host", viewHost)
	l.mux.HandleFunc("GET /workspace-worker.js", func(w http.ResponseWriter, r *http.Request) { webui.Serve(w, r, "launcher/worker.js") })
	l.mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(strings.ToLower(r.Host), "localhost:") {
			target := web.Loopback(o.Port()) + "/"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusTemporaryRedirect) // #nosec G710 -- the target origin is the canonical loopback launcher and the path is fixed.
			return
		}
		w.Header().Set("content-security-policy", web.LauncherPolicy)
		webui.Serve(w, r, "launcher/index.html")
	})
	l.mux.HandleFunc("GET /launcher/{file}", func(w http.ResponseWriter, r *http.Request) {
		webui.Serve(w, r, "launcher/"+r.PathValue("file"))
	})
	l.mux.HandleFunc("GET "+discovery.Path, discovery.Handler(func() string { return o.Settings.Get().Name }))
	l.mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		web.Reply(w, http.StatusOK, Health{version.Version, o.Boot, os.Getpid(), o.Settings.Get().Name})
	})
	l.mux.HandleFunc("GET "+owner.ProofPath, l.prove)
	l.mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, _ *http.Request) {
		web.Reply(w, http.StatusOK, l.status())
	})
	l.mux.HandleFunc("POST /api/settings", l.changeSettings)
	l.mux.HandleFunc("POST "+RestartPath, l.restart)
	return l
}

// Handle adds a route, as http.ServeMux patterns write it ("GET /api/apps").
func (l *Launcher) Handle(pattern string, handler http.HandlerFunc) {
	l.mux.HandleFunc(pattern, handler)
}

// HandleTokened adds a route that a bearer token of its own guards: an MCP door, which programs call. The origin check
// is for pages, and a page can't send another origin that header without a preflight, which the launcher never
// allows; a program's fetch may look like a page's (Node's sends Sec-Fetch-Mode), so these routes go without it.
func (l *Launcher) HandleTokened(pattern string, handler http.HandlerFunc) {
	l.mux.HandleFunc(pattern, handler)
	_, path, _ := strings.Cut(pattern, " ")
	l.tokened.Store(path, true)
}

// status is GET and POST /api/settings: the name, the suggestions, and the build's parts' own fields.
func (l *Launcher) status() map[string]any {
	current := l.o.Settings.Get()
	status := map[string]any{"name": current.Name, "suggestions": current.Suggestions}
	if l.o.Status != nil {
		l.o.Status(status)
	}
	return status
}

func (l *Launcher) changeSettings(w http.ResponseWriter, r *http.Request) {
	data, err := web.ReadJSON(r, 4096)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	_, update, err := l.o.Settings.Apply(data)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	if l.o.Changed != nil {
		if err := l.o.Changed(r.Context(), update); err != nil {
			web.ReplyError(w, err)
			return
		}
	}
	web.Reply(w, http.StatusOK, l.status())
}

// restart answers that Skalet starts again, then asks it to: it stops once this answer is sent, as on a signal.
func (l *Launcher) restart(w http.ResponseWriter, r *http.Request) {
	if l.o.Restart == nil {
		http.NotFound(w, r)
		return
	}
	web.Reply(w, http.StatusAccepted, map[string]bool{"restarting": true})
	l.o.Restart()
}

// prove answers a client that will send the owner's token only to the Skalet that holds its hash: an HMAC of its nonce
// and this launcher's port (owner.Gate.Prove). A Skalet run as the person has no hash, and nothing to prove.
func (l *Launcher) prove(w http.ResponseWriter, r *http.Request) {
	if l.o.Owner == nil {
		http.NotFound(w, r)
		return
	}
	answer := l.o.Owner.Prove(r.URL.Query().Get("nonce"), l.o.Port())
	if answer == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("cache-control", "no-store")
	web.Reply(w, http.StatusOK, owner.Proof{Boot: l.o.Boot, Proof: answer})
}

// open is whether a request needs no owner's token: Skalet's health, which a second start asks to tell which Skalet
// owns a data folder, its discovery document, and its proof that it holds the token's hash, which a client asks for
// before it sends the token. All are read-only and hold nothing of the owner's.
func open(r *http.Request) bool {
	return r.Method == http.MethodGet &&
		(r.URL.Path == "/api/health" || r.URL.Path == discovery.Path || r.URL.Path == owner.ProofPath)
}

func (l *Launcher) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	web.Secure(w)
	if err := web.CheckHost(r, l.o.Port(), []string{"127.0.0.1", "localhost"}); err != nil {
		web.ReplyError(w, err)
		return
	}
	_, tokened := l.tokened.Load(r.URL.Path)
	if !tokened && !open(r) && !publicShell(r) && !l.o.Owner.Allows(r) && !l.browserAllows(r) {
		owner.Refuse(w)
		return
	}
	if !tokened && r.Method != http.MethodGet && r.Method != http.MethodHead {
		if err := web.CheckOrigin(r, false); err != nil {
			web.ReplyError(w, err)
			return
		}
	}
	l.mux.ServeHTTP(w, r)
}
