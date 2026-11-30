package launcher

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/settings"
)

// The owner, and no one else, has Skalet start again from its program: with the owner's token where Skalet runs as its
// own user, and never from another origin. It answers first, then asks once.
func TestTheOwnerAloneRestartsSkalet(t *testing.T) {
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	token, hash, err := owner.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	gate, err := owner.NewGate(hash)
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	l := New(Options{Boot: "boot", Port: func() int { return 4100 }, Settings: store, Owner: gate,
		SetLAN: func(context.Context, bool) error { return nil }, Door: func() string { return "" },
		Restart: func() { asked++ }})
	if w := ask(l, http.MethodPost, RestartPath, ""); w.Code != http.StatusUnauthorized || asked != 0 {
		t.Fatalf("without the token: %d, asked %d", w.Code, asked)
	}
	if w := ask(l, http.MethodGet, RestartPath, token); w.Code != http.StatusMethodNotAllowed || asked != 0 {
		t.Fatalf("a GET: %d, asked %d", w.Code, asked)
	}
	for _, headers := range []map[string]string{
		{"Origin": "http://127.0.0.1:4110"}, // an app's page
		{"Origin": "null"},                  // an opaque origin
		{"Sec-Fetch-Mode": "cors"},          // a page's fetch with no origin said
	} {
		r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, RestartPath, nil)
		r.Host = "127.0.0.1:4100"
		r.Header.Set(owner.Header, token)
		for name, value := range headers {
			r.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		l.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || asked != 0 {
			t.Fatalf("%v: %d, asked %d", headers, w.Code, asked)
		}
	}
	w := ask(l, http.MethodPost, RestartPath, token)
	if w.Code != http.StatusAccepted || strings.TrimSpace(w.Body.String()) != `{"restarting":true}` || asked != 1 {
		t.Fatalf("the owner's program: %d %q, asked %d", w.Code, w.Body.String(), asked)
	}
	// A fetch that says Sec-Fetch-Mode (Node's, Electron's) names the launcher's own origin, as the desktop app does.
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, RestartPath, nil)
	r.Host = "127.0.0.1:4100"
	r.Header.Set(owner.Header, token)
	r.Header.Set("Sec-Fetch-Mode", "cors")
	r.Header.Set("Origin", "http://127.0.0.1:4100")
	w = httptest.NewRecorder()
	l.ServeHTTP(w, r)
	if w.Code != http.StatusAccepted || asked != 2 {
		t.Fatalf("a fetch from the launcher's own origin: %d, asked %d", w.Code, asked)
	}
	// A launcher that can't restart says there is no such thing.
	none := New(Options{Boot: "boot", Port: func() int { return 4100 }, Settings: store,
		SetLAN: func(context.Context, bool) error { return nil }, Door: func() string { return "" }})
	if w := ask(none, http.MethodPost, RestartPath, ""); w.Code != http.StatusNotFound {
		t.Fatalf("no restart: %d", w.Code)
	}
}
