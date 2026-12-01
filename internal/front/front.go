// Package front serves one of an app's listeners on an origin of its own: a port Skalet binds itself, on loopback for
// the owner or on the network for guests. A front checks the audience, the Host header and requests from other
// origins, answers /.well-known/skalet and /.skalet/ itself, and passes everything else to the app: its static files,
// or its service behind a proxy.
package front

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"skalet.app/skalet/internal/discovery"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/internal/webui"
)

// Target is the app a front serves.
type Target interface {
	// Static is the folder a static app's files are in, or "" for a service.
	Static() string
	// Backend starts the app's service if it isn't running and returns where the listener's backend is, and the
	// proxy token of this run.
	Backend(ctx context.Context, listener string) (address, token string, err error)
	// Info is /.skalet/app.json: the app as pages of this audience see it.
	Info(audience, host string) any
	// Format is one of the app's payload formats, a JSON Schema, by its name; an error when it has none by that name.
	Format(name string) ([]byte, error)
	// ToolsPath is where the app's service answers its tools, which only Skalet calls ("" for none): no front passes
	// a request there on.
	ToolsPath() string
}

// Options are what a front reads from the running Skalet.
type Options struct {
	Name   func() string // this Skalet's name, for /.well-known/skalet
	Spaces http.Handler  // /.skalet/spaces and below, once Spaces runs; nil before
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
// a WebSocket (Spaces', or one passed on to the app) goes with it, as Shutdown leaves those open: whoever is connected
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
	if f.who.OwnerOnly && !f.o.Owner.Allows(r) {
		owner.Refuse(w)
		return
	}
	if pathname == "/.skalet" || strings.HasPrefix(pathname, "/.skalet/") {
		f.serveSkalet(w, r, strings.TrimPrefix(pathname, "/.skalet"))
		return
	}
	if web.CrossOriginWrite(r) {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "Requests from other origins may not change anything here."))
		return
	}
	if root := f.target.Static(); root != "" {
		f.serveStatic(w, r, root)
		return
	}
	// The path as an app's router may clean it (//x, /a/../x): a tools path reached some other way is still refused.
	if tools, clean := f.target.ToolsPath(), path.Clean("/"+pathname); tools != "" && (clean == tools ||
		strings.HasPrefix(clean, tools+"/")) {
		web.ReplyError(w, web.Fail(http.StatusNotFound, "Not found.")) // an app's tools are Skalet's to call, not a page's
		return
	}
	f.proxy(w, r)
}

// serveSkalet answers Skalet's own paths on every front.
func (f *Front) serveSkalet(w http.ResponseWriter, r *http.Request, rest string) {
	switch {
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

// serveStatic serves the app's folder. A folder without index.html is not listed.
func (f *Front) serveStatic(w http.ResponseWriter, r *http.Request, root string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		web.ReplyError(w, web.Fail(http.StatusMethodNotAllowed, "A static app only answers GET."))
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
	http.FileServerFS(files).ServeHTTP(w, r)
}

// proxy passes the request, or the WebSocket, to the app's service, as sent to the service's own address: its Host,
// and the front's own origin in Origin and Referer made the service's, so a service that guards its Host and Origin
// (as against DNS rebinding) takes what came through the front, which has refused other origins' writes already. Where
// the client was and the host it named are in the forwarded headers, Skalet's own (a client's are dropped), with the
// run's proxy token. Answering, the service's own address becomes the front's: in a redirect, and in a content
// security policy, which may name it for the page's socket.
func (f *Front) proxy(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	address, token, err := f.target.Backend(ctx, f.Listener)
	cancel()
	if err != nil {
		if _, known := errors.AsType[*web.Error](err); !known {
			err = web.Fail(http.StatusServiceUnavailable, err.Error())
		}
		web.ReplyError(w, err)
		return
	}
	own, service := web.OwnOrigin(r), "http://"+address
	proxy := &httputil.ReverseProxy{
		Rewrite: func(out *httputil.ProxyRequest) {
			out.SetURL(&url.URL{Scheme: "http", Host: address})
			out.Out.Host = address
			if out.In.Header.Get("origin") == own {
				out.Out.Header.Set("origin", service)
			}
			if referer := out.In.Header.Get("referer"); referer == own || strings.HasPrefix(referer, own+"/") {
				out.Out.Header.Set("referer", service+strings.TrimPrefix(referer, own))
			}
			owner.Strip(out.Out.Header) // the owner's token is never the app's
			// Who calls a tool is Skalet's to say (apps.App.CallTool), never a client's.
			out.Out.Header.Del("x-skalet-origin")
			out.SetXForwarded()
			out.Out.Header.Set("forwarded", forwarded(out.In))
			out.Out.Header.Set("x-skalet-proxy", token)
			out.Out.Header.Set("x-skalet-audience", f.Audience)
			out.Out.Header.Set("x-skalet-listener", f.Listener)
		},
		ModifyResponse: func(response *http.Response) error {
			if location := response.Header.Get("location"); location == service || strings.HasPrefix(location, service+"/") {
				response.Header.Set("location", own+strings.TrimPrefix(location, service))
			}
			for _, name := range []string{"content-security-policy", "content-security-policy-report-only"} {
				policies := response.Header.Values(name)
				for i, policy := range policies {
					policies[i] = ownAddress(policy, address, r.Host)
				}
			}
			return nil
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			web.ReplyError(w, web.Fail(http.StatusBadGateway, "The app didn't answer."))
		},
	}
	proxy.ServeHTTP(w, r)
}

// ownAddress puts the front's host for the service's own address, as 127.0.0.1 or localhost name it, in a policy's
// sources: only where the address ends there, so 127.0.0.1:41 isn't taken for the start of 127.0.0.1:4110.
func ownAddress(policy, service, front string) string {
	_, port, _ := net.SplitHostPort(service)
	for _, host := range []string{"127.0.0.1:" + port, "localhost:" + port} {
		var out strings.Builder
		for rest := policy; ; {
			at := strings.Index(rest, host)
			if at < 0 {
				out.WriteString(rest)
				break
			}
			end := at + len(host)
			if end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
				out.WriteString(rest[:end])
			} else {
				out.WriteString(rest[:at] + front)
			}
			rest = rest[end:]
		}
		policy = out.String()
	}
	return policy
}

// forwarded is RFC 7239's Forwarded header for a request: who sent it, the host it named, plain http.
func forwarded(r *http.Request) string {
	client, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		client = "unknown"
	} else if strings.Contains(client, ":") {
		client = `"[` + client + `]"`
	}
	return "for=" + client + `;host="` + strings.ReplaceAll(r.Host, `"`, "") + `";proto=http`
}
