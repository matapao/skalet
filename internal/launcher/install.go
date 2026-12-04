package launcher

import (
	"encoding/json"
	"net/http"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/internal/webui"
	"strconv"
)

const installPath = "/api/browser/install/"

func (l *Launcher) installRoute(w http.ResponseWriter, r *http.Request) {
	if err := web.CheckOrigin(r, true); err != nil {
		web.ReplyError(w, err)
		return
	}
	if l.o.Owner == nil || l.o.Browsers == nil {
		owner.Refuse(w)
		return
	}
	raw, err := web.ReadJSON(r, pairingRequest)
	var body struct {
		Selector string `json:"selector"`
	}
	if err != nil || !valid("browser-install", raw) || json.Unmarshal(raw, &body) != nil {
		owner.Refuse(w)
		return
	}
	name := owner.InstallCookiePrefix + strconv.Itoa(l.o.Port())
	var cookie string
	if c, e := r.Cookie(name); e == nil {
		cookie = c.Value
	}
	if r.URL.Path == installPath+"redeem" {
		grant, e := l.o.Browsers.InstallBrowser(body.Selector, cookie)
		if e != nil {
			owner.Refuse(w)
			return
		}
		web.Reply(w, 200, map[string]string{"credential": grant})
		return
	}
	selector, value, err := l.o.Browsers.PrepareInstall(body.Selector, cookie)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: installPath, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 7 * 24 * 3600}) // #nosec G124 -- HTTP loopback only; a matching independent install selector is required
	web.Reply(w, 200, map[string]string{"selector": selector})
}

func launcherManifest(w http.ResponseWriter, r *http.Request) {
	file, ok := webui.Get("launcher/manifest.webmanifest")
	if !ok || file == nil {
		http.NotFound(w, r)
		return
	}
	selector := r.URL.Query().Get("install")
	if selector == "" {
		webui.Serve(w, r, "launcher/manifest.webmanifest")
		return
	}
	if len(selector) > 128 {
		http.NotFound(w, r)
		return
	}
	for _, c := range selector {
		if (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			http.NotFound(w, r)
			return
		}
	}
	var manifest map[string]any
	if err := json.Unmarshal(file.Bytes, &manifest); err != nil {
		web.ReplyError(w, err)
		return
	}
	manifest["start_url"] = "/#install=" + selector
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "private, no-store")
	_ = json.NewEncoder(w).Encode(manifest)
}
