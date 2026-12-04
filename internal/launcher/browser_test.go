package launcher

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"skalet.app/skalet/internal/owner"
	"strings"
	"testing"
)

func TestBrowserAndInstalledWindowHandoffs(t *testing.T) {
	l, master := gated(t)
	var err error
	l.o.Browsers, err = owner.BrowserStore(filepath.Join(t.TempDir(), "grants"), l.o.Owner)
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://127.0.0.1:4100"
	post := func(path, body, from, credential string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
		req.Host = "127.0.0.1:4100"
		req.Header.Set("Origin", from)
		req.Header.Set("Content-Type", "application/json")
		if credential != "" {
			req.Header.Set(owner.BrowserHeader, credential)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		l.ServeHTTP(w, req)
		return w
	}
	value := func(w *httptest.ResponseRecorder, field string) string {
		t.Helper()
		var m map[string]string
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &m) != nil || m[field] == "" {
			t.Fatalf("%d, missing %s", w.Code, field)
		}
		return m[field]
	}
	ticket := value(ask(l, http.MethodPost, BrowserTicketPath, master), "ticket")
	body := `{"ticket":"` + ticket + `"}`
	if post(BrowserRedeemPath, body, "null", "", nil).Code != 403 {
		t.Fatal("cross-origin redemption")
	}
	grant := value(post(BrowserRedeemPath, body, origin, "", nil), "credential")
	// The page asks whether it is ready: with the owner's token or a browser's grant, and with neither not.
	for credential, ready := range map[string]string{"": `{"ready":false}`, grant: `{"ready":true}`} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/browser/status", nil)
		req.Host = "127.0.0.1:4100"
		req.Header.Set(owner.BrowserHeader, credential)
		w := httptest.NewRecorder()
		l.ServeHTTP(w, req)
		if strings.TrimSpace(w.Body.String()) != ready {
			t.Fatalf("the status with %.8q: %d %s", credential, w.Code, w.Body.String())
		}
	}
	if w := ask(l, http.MethodGet, "/api/browser/status", master); strings.TrimSpace(w.Body.String()) != `{"ready":true}` {
		t.Fatalf("the status with the owner's token: %d %s", w.Code, w.Body.String())
	}
	if post(BrowserRedeemPath, body, origin, "", nil).Code != 401 || post(BrowserTicketPath, "{}", origin, grant, nil).Code != 401 {
		t.Fatal("ticket replay or native route")
	}
	prepared := post(installPath+"prepare", `{"selector":""}`, origin, grant, nil)
	selector := value(prepared, "selector")
	response := prepared.Result()
	defer func() { _ = response.Body.Close() }()
	cookies := response.Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Path != installPath {
		t.Fatal("install cookie")
	}
	manifest := ask(l, http.MethodGet, "/launcher/manifest.webmanifest?install="+selector, "")
	if manifest.Code != 200 || !strings.Contains(manifest.Body.String(), "/#install="+selector) || strings.Contains(manifest.Body.String(), cookies[0].Value) {
		t.Fatal("invalid install manifest")
	}
	body = `{"selector":"` + selector + `"}`
	if post(installPath+"redeem", body, origin, "", nil).Code != 401 {
		t.Fatal("selector alone")
	}
	installed := value(post(installPath+"redeem", body, origin, "", cookies[0]), "credential")
	if grant == installed {
		t.Fatal("expected a fresh installed-app credential")
	}
	if post(installPath+"redeem", body, origin, "", cookies[0]).Code != 401 {
		t.Fatal("install replay")
	}
}
