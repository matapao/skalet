package spaces

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/internal/ws"
	"skalet.app/skalet/schemas"
)

// Front is Spaces on one of an app's fronts: /.skalet/spaces, the WebSocket and opening a space, and
// /.skalet/spaces/<id>, a space's summary for whoever holds a credential for it.
type Front struct {
	K        *Kernel
	App      func() App
	Audience string // the front's, as the manifest names it: the owner's, or another's
	Listener string // the front's listener
	// Link is a listener's address on host ("" for this device's own on its network) with its join path.
	Link       func(listener, host string) string
	handshakes atomic.Int32
}

// reaches reports whether this front may join a space: the app's own, opened for this front's listener, or any of
// the app's when this is an owner front, which only the device reaches.
func (f *Front) reaches(s *Space) bool {
	return s.App == f.App().ID && (s.Listener == f.Listener || f.Audience == manifest.Owner)
}

func (f *Front) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/.skalet/spaces")
	switch {
	case rest == "" && web.Upgrade(r):
		f.upgrade(w, r)
	case rest == "" && r.Method == http.MethodPost:
		f.open(w, r)
	case strings.HasPrefix(rest, "/") && r.Method == http.MethodGet:
		f.summary(w, r, strings.TrimPrefix(rest, "/"))
	default:
		web.ReplyError(w, web.Fail(http.StatusNotFound, "Spaces has no such path."))
	}
}

func (f *Front) upgrade(w http.ResponseWriter, r *http.Request) {
	// A page of this front's own origin, or one in an opaque-origin sandbox ("null"), which then needs a credential
	// as everyone does. Any other origin, another app's too, is refused.
	if origin := r.Header.Get("origin"); origin != "" && origin != "null" && origin != web.OwnOrigin(r) {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "Spaces of other origins are not reachable here."))
		return
	}
	protocol := ""
	for _, offered := range ws.Offered(r) {
		if offered == ProtocolBin || offered == ProtocolJSON {
			protocol = offered
			break
		}
	}
	if protocol == "" {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "Offer skalet.spaces.v1.bin or skalet.spaces.v1.json."))
		return
	}
	if f.handshakes.Add(1) > 32 {
		f.handshakes.Add(-1)
		web.ReplyError(w, web.Fail(http.StatusServiceUnavailable, "Too many connections are joining."))
		return
	}
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(timeZero)
	_ = controller.SetWriteDeadline(timeZero)
	conn, err := ws.Accept(w, r, protocol, int64(Caps.BinaryBytes+65536))
	f.handshakes.Add(-1)
	if err != nil {
		if errors.Is(err, ws.ErrHandshake) {
			web.ReplyError(w, web.Fail(http.StatusBadRequest, "Invalid WebSocket handshake."))
		}
		return
	}
	go f.serve(context.WithoutCancel(r.Context()), conn, f.host(r))
}

// host is the host the page of an audience other than the owner's came by, for links that page hands on; "" on an
// owner front, whose links are where each audience reaches this device.
func (f *Front) host(r *http.Request) string {
	if f.Audience != manifest.Owner {
		return hostnameOf(r.Host)
	}
	return ""
}

// open opens a space from a page, when the app lets this front's audience open them.
func (f *Front) open(w http.ResponseWriter, r *http.Request) {
	if web.CrossOriginWrite(r) || web.CheckOrigin(r, false) != nil {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "Only the app's own pages open its spaces."))
		return
	}
	app := f.App()
	allowed := []string{manifest.Owner}
	if app.Spaces != nil && len(app.Spaces.Open) > 0 {
		allowed = app.Spaces.Open
	}
	if !slices.Contains(allowed, f.Audience) {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "This app's spaces open from its owner's pages only."))
		return
	}
	data, err := web.ReadJSON(r, 64<<10)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	if _, err := schemas.Parse("spaces-open", data); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, err.Error()))
		return
	}
	var o Open
	if err := json.Unmarshal(data, &o); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "Invalid request."))
		return
	}
	by := manifest.Owner
	if f.Audience != manifest.Owner {
		by, _, _ = net.SplitHostPort(r.RemoteAddr)
		if listener, ok := app.Listeners[o.Listener]; !ok || listener.Audience != f.Audience {
			web.ReplyError(w, web.Fail(http.StatusForbidden, "Guests open spaces for guests' listeners only."))
			return
		}
	}
	space, failure := f.K.Open(app, o, by)
	if failure != nil {
		web.ReplyError(w, statusOf(failure))
		return
	}
	web.Reply(w, http.StatusCreated, space.Opened(f.Link(space.Listener, f.host(r))))
}

// Opened is what opening a space answers: its id, its secret link, and its code when it has one.
type Opened struct {
	Space string  `json:"space"`
	Link  string  `json:"link"`
	Code  *string `json:"code,omitempty"`
}

// Opened is the space's opening answer, its link on base (a listener's address with its join path).
func (s *Space) Opened(base string) Opened {
	o := Opened{Space: s.ID, Link: base + "#skalet.space=" + s.ID + "&skalet.invite=" + s.invite}
	if s.Code != "" {
		code := s.Code
		o.Code = &code
	}
	return o
}

// summary is a space's summary, for whoever holds its invite, a ticket or a member's resume token.
func (f *Front) summary(w http.ResponseWriter, r *http.Request, id string) {
	credential := strings.TrimPrefix(r.Header.Get("authorization"), "Bearer ")
	space := f.K.Get(id)
	if space == nil || !f.reaches(space) || credential == "" || !space.Holds(credential) {
		web.ReplyError(w, web.Fail(http.StatusNotFound, "No such space here, or not for this credential."))
		return
	}
	web.Reply(w, http.StatusOK, space.Summary())
}

// Holds reports whether a credential opens the space: its invite while it holds, a ticket, or a member's resume.
func (s *Space) Holds(credential string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if same(credential, s.invite) && timeNow().Before(s.expires) {
		return true
	}
	if _, ok := s.tickets[credential]; ok {
		return true
	}
	for _, m := range s.members {
		if same(m.resume, credential) {
			return true
		}
	}
	return false
}

// Summary is what a space says of itself to a holder of its credential, and to its app.
func (s *Space) Summary() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	summary := map[string]any{"space": s.ID, "listener": s.Listener, "rules": nullable(s.RulesID),
		"members": json.RawMessage(s.membersJSON())}
	if s.Code != "" {
		summary["code"] = s.Code
	}
	return summary
}

func nullable(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// statusOf answers a Spaces error over HTTP.
func statusOf(err *jsonrpc.Error) error {
	status := map[string]int{"forbidden": 403, "full": 429, "unavailable": 503, "expired": 404, "closed": 404,
		"rate": 429}
	code := http.StatusBadRequest
	if err.Data != nil && status[err.Data.Code] != 0 {
		code = status[err.Data.Code]
	}
	return web.Fail(code, err.Message)
}

// hostnameOf is a Host header's name without its port.
func hostnameOf(host string) string {
	if name, _, err := net.SplitHostPort(host); err == nil {
		return name
	}
	return host
}

func trimName(name string) string { return strings.TrimSpace(name) }
