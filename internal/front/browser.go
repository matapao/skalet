package front

import (
	_ "embed"
	"io"
	"net/http"
	"strings"

	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/web"
)

//go:embed frame-bootstrap.js
var frameBootstrap string

// bootstrapHash names the bootstrap's script in its page's content security policy.
var bootstrapHash = web.ScriptHash(frameBootstrap)

// Only the workspace page may check this front. The response and the random challenge are public to that page.
func (f *Front) proveListener(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || f.o.LauncherOrigin == "" || r.Header.Get("Origin") != f.o.LauncherOrigin {
		owner.Refuse(w)
		return
	}
	answer := f.o.Browsers.ListenerProof(f.o.FrameScope, r.URL.Query().Get("nonce"))
	if answer == "" {
		owner.Refuse(w)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", f.o.LauncherOrigin)
	w.Header().Set("Vary", "Origin")
	web.Reply(w, http.StatusOK, map[string]string{"proof": answer})
}

// A new frame first loads a fixed, public bootstrap on its own listener. Its one-use ticket arrives in a URL fragment
// and redeems with a same-origin POST, for an HttpOnly cookie and the secret the frame's pages send in
// owner.FrameHeader, which the bootstrap keeps in its origin's session storage. App JavaScript never receives the
// ticket or the cookie.
func (f *Front) openFrame(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src "+bootstrapHash+"; connect-src 'self'; base-uri 'none'; frame-ancestors "+f.o.LauncherOrigin)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><body><script>`+frameBootstrap+`</script>`)
		return
	}
	if r.Method != http.MethodPost || web.CheckOrigin(r, true) != nil {
		owner.Refuse(w)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		owner.Refuse(w)
		return
	}
	cookie, page, err := f.o.Browsers.OpenFrame(r.PostForm.Get("ticket"), f.o.FrameScope)
	if err != nil {
		owner.Refuse(w)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: owner.AppCookiePrefix + f.o.FrameScope, Value: cookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 86400}) // #nosec G124 -- Skalet owner fronts bind exclusively to HTTP loopback.
	web.Reply(w, http.StatusOK, map[string]string{"page": page})
}

// hostModule is the page SDK's module, which pages import, and so load with no header of their own.
const hostModule = "/.skalet/host/browser.js"

// framed says whether r comes from a frame the launcher opened. Its cookie alone admits what pages load as documents,
// scripts and images, which can send no header (the app's files and the page SDK's module), and the Spaces socket,
// which needs a space's credential besides. What a page asks of Skalet, and any change, needs the frame's secret too:
// the browser sends the cookie to every loopback port, and a program on another one could replay it.
func (f *Front) framed(r *http.Request) bool {
	cookie, page := f.o.Browsers.Frame(r, f.o.FrameScope)
	reads := r.Method == http.MethodGet || r.Method == http.MethodHead
	asks := !reads || (strings.HasPrefix(r.URL.Path, "/.skalet/host") && r.URL.Path != hostModule)
	return cookie && (page || !asks)
}

// frameHeaders lets the launcher and the app's other owner listeners frame an owner front's pages.
func (f *Front) frameHeaders(h http.Header) {
	if f.who.OwnerOnly && f.o.LauncherOrigin != "" {
		h.Set("Content-Security-Policy", strings.Join(append([]string{"frame-ancestors 'self'", f.o.LauncherOrigin},
			f.o.Siblings...), " "))
	}
}
