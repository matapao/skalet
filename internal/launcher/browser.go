package launcher

import (
	"encoding/json"
	"net/http"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
	"strings"
)

const BrowserTicketPath = "/api/browser/ticket"
const BrowserRedeemPath = "/api/browser/redeem"

func (l *Launcher) browserRoutes() {
	l.Handle("POST "+installPath+"prepare", l.installRoute)
	l.Handle("POST "+installPath+"redeem", l.installRoute)
	l.Handle("GET /launcher/manifest.webmanifest", launcherManifest)
	l.Handle("POST "+BrowserTicketPath, func(w http.ResponseWriter, r *http.Request) {
		if !l.o.Owner.Allows(r) {
			owner.Refuse(w)
			return
		}
		if l.o.Owner == nil {
			web.Reply(w, 200, map[string]string{"ticket": ""})
			return
		}
		if l.o.Browsers == nil {
			web.ReplyError(w, web.Fail(503, "Browser grants unavailable."))
			return
		}
		token, err := l.o.Browsers.Ticket("launcher")
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		web.Reply(w, 200, map[string]string{"ticket": token})
	})
	l.Handle("GET /api/browser/status", func(w http.ResponseWriter, r *http.Request) {
		web.Reply(w, 200, map[string]bool{"ready": l.o.Owner.Allows(r) || l.o.Browsers.Allows(r), "managed": l.o.Owner != nil})
	})
	l.Handle("POST "+BrowserRedeemPath, func(w http.ResponseWriter, r *http.Request) {
		if l.o.Browsers == nil || l.o.Owner == nil {
			owner.Refuse(w)
			return
		}
		if err := web.CheckOrigin(r, true); err != nil {
			web.ReplyError(w, err)
			return
		}
		raw, err := web.ReadJSON(r, pairingRequest)
		var body struct {
			Ticket string `json:"ticket"`
		}
		if err != nil || !valid("browser-redeem", raw) || json.Unmarshal(raw, &body) != nil {
			owner.Refuse(w)
			return
		}
		key, err := l.o.Browsers.Redeem(body.Ticket)
		if err != nil {
			owner.Refuse(w)
			return
		}
		web.Reply(w, 200, map[string]string{"credential": key})
	})
}

// pairingRequest bounds a browser's pairing request: a ticket or a selector, each at most 128 characters
// (schemas/browser-redeem, browser-install), with room for its JSON.
const pairingRequest = 512

// valid says whether a browser's request body is what the named schema allows.
func valid(schema string, body []byte) bool {
	_, err := schemas.Parse(schema, body)
	return err == nil
}

func publicShell(r *http.Request) bool {
	if r.Method == http.MethodPost {
		return r.URL.Path == BrowserRedeemPath || r.URL.Path == installPath+"redeem"
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	return r.URL.Path == "/" || r.URL.Path == "/workspace-worker.js" || r.URL.Path == "/api/browser/status" || r.URL.Path == "/.skalet/view-host" || strings.HasPrefix(r.URL.Path, "/launcher/")
}
func (l *Launcher) browserAllows(r *http.Request) bool {
	if r.URL.Path == BrowserTicketPath || r.Header.Get("Upgrade") != "" {
		return false
	}
	return l.o.Browsers.Allows(r)
}
