package front

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"skalet.app/skalet/internal/owner"
)

func TestBrowserFrameBootstrapKeepsCredentialsAtTheFront(t *testing.T) {
	gate, err := owner.NewGate(owner.HashOf("test owner"))
	if err != nil {
		t.Fatal(err)
	}
	grants, err := owner.BrowserStore(filepath.Join(t.TempDir(), "grants"), gate)
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://127.0.0.1:4100"
	app := "http://127.0.0.1:4110"
	f := Front{App: "demo", Listener: "main", Port: 4110, who: Owner, target: folder(t, map[string]string{"index.html": "the app"}), o: Options{Owner: gate, Browsers: grants, FrameScope: "demo_main", LauncherOrigin: origin}}
	page := ""
	request := func(method, path, body, from, cookies string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		req.Host = "127.0.0.1:4110"
		req.Header.Set("Origin", from)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Cookie", cookies)
		req.Header.Set(owner.BrowserHeader, "never-forward-this")
		req.Header.Set(owner.FrameHeader, page)
		w := httptest.NewRecorder()
		f.ServeHTTP(w, req)
		return w
	}
	nonce, err := owner.NewNonce()
	if err != nil {
		t.Fatal(err)
	}
	probe := "/.skalet/listener?nonce=" + nonce
	answer := request("GET", probe, "", origin, "")
	if answer.Code != 200 || answer.Header().Get("Access-Control-Allow-Origin") != origin || !strings.Contains(answer.Body.String(), grants.ListenerProof(f.o.FrameScope, nonce)) {
		t.Fatal("app did not prove its listener to the launcher")
	}
	if request("GET", probe, "", app, "").Code != 401 || request("GET", "/.skalet/listener?nonce=bad", "", origin, "").Code != 401 {
		t.Fatal("invalid listener probe")
	}
	if request("GET", "/", "", "", "").Code != 401 {
		t.Fatal("unpaired app is accessible")
	}
	if w := request("GET", "/.skalet/open", "", "", ""); w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), origin) {
		t.Fatal("missing bootstrap policy")
	}
	ticket, err := grants.Ticket(f.o.FrameScope)
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"ticket": {ticket}}.Encode()
	if request("POST", "/.skalet/open", form, "null", "").Code != 401 {
		t.Fatal("foreign redemption")
	}
	w := request("POST", "/.skalet/open", form, app, "")
	res := w.Result()
	defer func() { _ = res.Body.Close() }()
	cookies := res.Cookies()
	var opened struct{ Page string }
	if w.Code != 200 || len(cookies) != 1 || !cookies[0].HttpOnly || json.Unmarshal(w.Body.Bytes(), &opened) != nil ||
		len(opened.Page) < 32 || strings.Contains(opened.Page, cookies[0].Value) {
		t.Fatal("missing app cookie or page secret", w.Code, w.Body.String())
	}
	cookie := cookies[0].Name + "=" + cookies[0].Value
	w = request("GET", "/", "", "", cookie+"; app_pref=ok")
	if w.Code != 200 || w.Body.String() != "the app" {
		t.Fatal("paired app unavailable", w.Code)
	}
	if w := request("GET", "/.skalet/host/browser.js", "", "", cookie); w.Code == 401 {
		t.Fatal("a page could not import the page SDK, which it loads with no header of its own")
	}
	// The cookie, which the browser sends to every loopback port, asks Skalet for nothing and changes nothing alone.
	for _, ask := range [][2]string{{"GET", "/.skalet/host/session"}, {"POST", "/.skalet/spaces"}, {"PUT", "/.skalet/host/state"}} {
		if w := request(ask[0], ask[1], "", app, cookie); w.Code != 401 {
			t.Fatal("a replayed frame cookie was taken for its page", ask, w.Code)
		}
	}
	page = opened.Page
	if w := request("GET", "/.skalet/host/session", "", app, cookie); w.Code == 401 {
		t.Fatal("the frame's page asked Skalet nothing", w.Code)
	}
	if policy := w.Header().Values("Content-Security-Policy"); len(policy) != 1 || policy[0] != "frame-ancestors 'self' "+origin {
		t.Fatal("invalid app framing policy", policy)
	}
	if request("POST", "/.skalet/open", form, app, "").Code != 401 {
		t.Fatal("replayed frame ticket")
	}
}

// An owner front lets the launcher and the app's other owner listeners frame it; another audience's says nothing.
func TestOwnerFrontIsFramedByTheLauncherAndTheAppsOtherOwnerListeners(t *testing.T) {
	launcher, sibling := "http://127.0.0.1:4100", "http://127.0.0.1:4111"
	for _, siblings := range [][]string{nil, {sibling}} {
		f := Front{who: Owner, o: Options{LauncherOrigin: launcher, Siblings: siblings}}
		h := http.Header{}
		f.frameHeaders(h)
		want := strings.Join(append([]string{"frame-ancestors 'self'", launcher}, siblings...), " ")
		if policies := h.Values("Content-Security-Policy"); len(policies) != 1 || policies[0] != want {
			t.Fatalf("framing policy with siblings %v: %q", siblings, policies)
		}
	}
	h := http.Header{}
	(&Front{who: guests, o: Options{LauncherOrigin: launcher}}).frameHeaders(h)
	if len(h) != 0 {
		t.Fatalf("a guests' front: %v", h)
	}
}
