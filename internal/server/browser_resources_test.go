package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"skalet.app/skalet/internal/resource"
)

// An app's page reaches the owner's grants to its app through its own listener: a shared folder read and written, a
// signed request sent once to the granted address only, another app's page refused, and nothing left once the owner
// revokes.
func TestAnAppsPageUsesItsOwnResourceGrants(t *testing.T) {
	f := setupResource(t)
	dir := t.TempDir()
	folder, stop, err := resource.ListenFolder(t.Context(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	f.change(t, "docs", resourceSpec{Folder: &folder}, 200)
	var hits atomic.Int32
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "Signature page.1.sample" {
			t.Error("the page's signature did not reach the upstream")
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer up.Close()
	f.change(t, "pass", resourceSpec{Method: "POST", URL: up.URL + "/pass"}, 200)
	f.useTestEndpoint(t, "pass", up)

	page := f.s.browserAPI(f.app)
	call := func(h http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), method, "/.skalet/host/resources"+target, strings.NewReader(body))
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := call(page, "GET", "", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"docs"`) || strings.Contains(w.Body.String(), folder.Secret) || strings.Contains(w.Body.String(), dir) {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := call(page, "POST", "?name=docs&op=write&path=note.txt", "from the page", nil); w.Code != 204 || w.Header().Get("X-Skalet-Resource-Response") != "1" {
		t.Fatal(w.Code, w.Body.String())
	}
	if got, err := os.ReadFile(filepath.Join(dir, "note.txt")); err != nil || string(got) != "from the page" { // #nosec G304 -- the test's own temporary folder.
		t.Fatal("the page's write did not land", err)
	}
	if w := call(page, "POST", "?name=docs&op=read&path=note.txt", "", nil); w.Code != 200 || w.Body.String() != "from the page" {
		t.Fatal(w.Code, w.Body.String())
	}
	signed := map[string]string{"X-Skalet-Upstream-URL": up.URL + "/pass", "X-Skalet-Upstream-Method": "POST", "X-Skalet-Upstream-Signature": "Signature page.1.sample"}
	if w := call(page, "POST", "?name=pass&op=fetch", "{}", signed); w.Code != http.StatusAccepted {
		t.Fatal(w.Code, w.Body.String())
	}
	signed["X-Skalet-Upstream-URL"] = up.URL + "/elsewhere"
	if w := call(page, "POST", "?name=pass&op=fetch", "{}", signed); w.Code != 400 || hits.Load() != 1 {
		t.Fatal("a page reached an address the owner did not grant", w.Code, hits.Load())
	}

	pkg := t.TempDir()
	if err := os.CopyFS(pkg, os.DirFS(examples(t, "static-hello"))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "skalet.json"), []byte(`{"manifest":"app.v0","id":"other-page","name":"Other page","description":"Static fixture","version":"0.1.0","requires":{"skalet":">=0.1.0"},"run":{"static":{"root":"web"}},"listeners":{"main":{"audience":"owner"}},"open":"main"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	other, err := f.s.Apps.Install(t.Context(), pkg, false)
	if err != nil {
		t.Fatal(err)
	}
	if w := call(f.s.browserAPI(other), "POST", "?name=docs&op=read&path=note.txt", "", nil); w.Code != 403 {
		t.Fatal("another app's page read this app's folder", w.Code)
	}
	if w := call(f.s.browserAPI(other), "GET", "", "", nil); strings.Contains(w.Body.String(), "docs") {
		t.Fatal("another app's page sees this app's grants", w.Body.String())
	}

	f.change(t, "docs", nil, 204)
	if w := call(page, "POST", "?name=docs&op=read&path=note.txt", "", nil); w.Code != 403 {
		t.Fatal("the page kept a revoked folder", w.Code)
	}
}
