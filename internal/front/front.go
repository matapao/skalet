// Package front serves one of an app's listeners on an origin of its own: a port Skalet binds itself, on loopback for
// the owner or on the network for guests. A front checks the audience, the Host header and requests from other
// origins, answers /.well-known/skalet and /.skalet/ itself, and serves everything else from the app's files.
package front

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/discovery"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/internal/webui"
)

// Target is the app a front serves.
type Target interface {
	// Static is the folder the app's files are in.
	Static() string
	// Info is /.skalet/app.json: the app as pages of this audience see it.
	Info(audience, host string) any
	// Format is one of the app's payload formats, a JSON Schema, by its name; an error when it has none by that name.
	Format(name string) ([]byte, error)
}

// Options are what a front reads from the running Skalet.
type Options struct {
	Browsers       *owner.Browsers
	BrowserAPI     http.Handler // available in the owner editor of a browser app
	FrameScope     string
	LauncherOrigin string
	// Siblings are the origins of the app's other owner listeners, whose pages may embed this one's, as the
	// launcher's may: one app's owner listeners open together (web/launcher/app-frame.ts).
	Siblings []string
	Door     *appdoor.Gate // set only on an opted-in app’s external front
	Name     func() string // this Skalet's name, for /.well-known/skalet
	Spaces   http.Handler  // /.skalet/spaces and below, once Spaces runs; nil before
	// Owner asks every request to an owner front for the owner's token while Skalet runs as its own user (nil: none).
	Owner *owner.Gate
}

// Audience is how the fronts of one audience listen and whom they let in. The owner's (Owner) is every build's; a part
// of a build that serves another audience gives that audience's own (apps.Manager.Serve).
type Audience struct {
	Bind  string          // the address its fronts listen on
	Hosts func() []string // the names its fronts answer by
	// Admit refuses a request before anything else reads it, saying why; nil lets every request on to the host check.
	Admit func(r *http.Request) error
	// OwnerOnly asks every request for the owner's token, where Skalet runs as its own user (Options.Owner).
	OwnerOnly bool
	// Reach is the host other devices reach this one by, for the links a page of this audience hands on; nil for none.
	Reach func() string
}

// Owner is the owner's audience: on loopback, answering by loopback's names only, and every request asked for the
// owner's token where Skalet runs as its own user.
var Owner = Audience{Bind: "127.0.0.1", Hosts: func() []string { return []string{"127.0.0.1", "localhost"} },
	OwnerOnly: true}

// Front is one listener of one app.
type Front struct {
	App      string
	Listener string
	Audience string // the listener's audience, as its manifest names it
	Port     int
	who      Audience
	target   Target
	o        Options
	server   *http.Server
	conns    *web.Tracked // every connection, the WebSockets among them, which Close ends too
}

// Open binds the front's port and serves it, as its audience (who) listens and lets requests in.
func Open(ctx context.Context, app, listener, audience string, who Audience, port int, target Target,
	o Options) (*Front, error) {
	socket, got, err := web.Listen(ctx, who.Bind, port)
	if err != nil {
		return nil, err
	}
	f := &Front{App: app, Listener: listener, Audience: audience, who: who, Port: got, target: target, o: o,
		conns: web.Track(web.Limit(socket, 256))}
	f.server = &http.Server{Handler: f, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	go func() { _ = f.server.Serve(f.conns) }()
	return f, nil
}

// Close stops the front, letting requests in flight finish for a moment, then ends every connection it still has:
// a WebSocket (Spaces') goes with it, as Shutdown leaves those open: whoever is connected
// over an audience's front is disconnected once that audience is served no more. Its port is free once Close returns:
// the listener is closed
// here too, as a Shutdown that ran before Serve's goroutine began leaves it to that goroutine, to close it later.
func (f *Front) Close(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if f.server.Shutdown(ctx) != nil {
		_ = f.server.Close()
	}
	_ = f.conns.Close() // closed already when Serve had begun; that second close does nothing
	f.conns.CloseAll()
}

func (f *Front) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	web.Secure(w)
	if f.who.Admit != nil {
		if err := f.who.Admit(r); err != nil {
			web.ReplyError(w, err)
			return
		}
	}
	if err := web.CheckHost(r, f.Port, f.who.Hosts()); err != nil {
		web.ReplyError(w, err)
		return
	}
	pathname := r.URL.Path
	if pathname == discovery.Path && r.Method == http.MethodGet {
		discovery.Reply(w, f.o.Name())
		return
	}
	if f.who.OwnerOnly && f.o.Browsers != nil && pathname == "/.skalet/listener" {
		f.proveListener(w, r)
		return
	}
	if f.who.OwnerOnly && f.o.Browsers != nil && pathname == "/.skalet/open" {
		f.openFrame(w, r)
		return
	}
	if f.who.OwnerOnly && !f.o.Owner.Allows(r) && !f.framed(r) {
		owner.Refuse(w)
		return
	}
	owner.StripBrowser(r.Header)
	owner.Strip(r.Header) // the owner's token is never the app's
	if f.o.Door != nil {
		f.o.Door.HTTP(f.App, f.Listener, http.HandlerFunc(f.serveApp)).ServeHTTP(w, r)
		return
	}
	f.serveApp(w, r)
}

func (f *Front) serveApp(w http.ResponseWriter, r *http.Request) {
	pathname := r.URL.Path
	if pathname == "/.skalet" || strings.HasPrefix(pathname, "/.skalet/") {
		f.serveSkalet(w, r, strings.TrimPrefix(pathname, "/.skalet"))
		return
	}
	if web.CrossOriginWrite(r) {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "Requests from other origins may not change anything here."))
		return
	}
	f.frameHeaders(w.Header())
	f.serveStatic(w, r, f.target.Static())
}

// serveSkalet answers Skalet's own paths on every front.
func (f *Front) serveSkalet(w http.ResponseWriter, r *http.Request, rest string) {
	switch {
	case strings.HasPrefix(rest, "/host/") && f.o.BrowserAPI != nil && f.who.OwnerOnly:
		if web.CrossOriginWrite(r) {
			web.ReplyError(w, web.Fail(http.StatusForbidden, "Open the app in its own workspace to change it."))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		f.o.BrowserAPI.ServeHTTP(w, r)
	case rest == "/app.json" && r.Method == http.MethodGet:
		web.Reply(w, http.StatusOK, f.target.Info(f.Audience, r.Host))
	case (rest == "/spaces.js" || rest == "/net.js") && r.Method == http.MethodGet:
		// Pages in an opaque-origin sandbox import these modules too: a CORS request.
		w.Header().Set("access-control-allow-origin", "*")
		webui.Serve(w, r, strings.TrimPrefix(rest, "/"))
	case strings.HasPrefix(rest, formats) && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		f.serveFormat(w, r, strings.TrimPrefix(rest, formats))
	case (rest == "/spaces" || strings.HasPrefix(rest, "/spaces/")) && f.o.Spaces != nil:
		f.o.Spaces.ServeHTTP(w, r)
	default:
		web.ReplyError(w, web.Fail(http.StatusNotFound, "Skalet has no such path."))
	}
}

// formats is where, below /.skalet, every front serves its app's payload formats: <name>.json.
const formats = "/spaces/formats/"

// formatName is a payload format's name, as the manifest's schema allows it.
var formatName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// serveFormat serves one of the app's payload formats, a JSON Schema for agents and clients to read: same-origin (no
// CORS headers), and cacheable as long as its bytes, which change only with the app, are the same.
func (f *Front) serveFormat(w http.ResponseWriter, r *http.Request, file string) {
	name, ok := strings.CutSuffix(file, ".json")
	var data []byte
	err := errors.New("no such format")
	if ok && formatName.MatchString(name) {
		data, err = f.target.Format(name)
	}
	if err != nil {
		web.ReplyError(w, web.Fail(http.StatusNotFound, "This app has no such format."))
		return
	}
	sum := sha256.Sum256(data)
	w.Header().Set("content-type", "application/json")
	w.Header().Set("cache-control", "no-cache")
	w.Header().Set("etag", `"`+hex.EncodeToString(sum[:16])+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

// serveStatic serves the app's folder. A folder without index.html is not listed. Every file is no-cache: the browser
// asks on each load and keeps its copy only while the file's time, which an install writes anew, is the same; a
// reinstalled app shows at once, its scripts and styles with its pages.
func (f *Front) serveStatic(w http.ResponseWriter, r *http.Request, root string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		web.ReplyError(w, web.Fail(http.StatusMethodNotAllowed, "An app's pages only answer GET."))
		return
	}
	files := os.DirFS(root) // fs.FS takes clean relative paths only: nothing outside root
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "."
	}
	if info, err := fs.Stat(files, name); err == nil && info.IsDir() {
		if _, err := fs.Stat(files, path.Join(name, "index.html")); err != nil {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.FileServerFS(files).ServeHTTP(w, r)
}
