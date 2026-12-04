package launcher

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/settings"
)

// ownerGate is a new owner's token and the gate of its hash, as Skalet holds it.
func ownerGate(t *testing.T) (*owner.Gate, string) {
	t.Helper()
	token, hash, err := owner.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	gate, err := owner.NewGate(hash)
	if err != nil {
		t.Fatal(err)
	}
	return gate, token
}

// gated is a launcher as Skalet runs it: every request asks for the owner's token.
func gated(t *testing.T) (*Launcher, string) {
	t.Helper()
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	gate, token := ownerGate(t)
	l := New(Options{Boot: "boot", Port: func() int { return 4100 }, Settings: store, Owner: gate})
	l.HandleTokened("POST /tokened", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	return l, token
}

func ask(l *Launcher, method, path, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), method, path, nil)
	r.Host = "127.0.0.1:4100"
	if token != "" {
		r.Header.Set(owner.Header, token)
	}
	w := httptest.NewRecorder()
	l.ServeHTTP(w, r)
	return w
}

func TestTheLauncherAsksForTheOwnersToken(t *testing.T) {
	l, token := gated(t)
	for _, path := range []string{"/api/settings", "/api/apps", "/api/connectors"} {
		if w := ask(l, http.MethodGet, path, ""); w.Code != http.StatusUnauthorized || w.Body.Len() != 0 {
			t.Fatalf("%s without the token: %d %q", path, w.Code, w.Body.String())
		}
		if w := ask(l, http.MethodGet, path, "someone else's"); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s with a wrong token: %d", path, w.Code)
		}
	}
	if w := ask(l, http.MethodGet, "/api/settings", token); w.Code != http.StatusOK {
		t.Fatalf("the settings with the token: %d %s", w.Code, w.Body.String())
	}
	for _, path := range []string{"/", "/launcher/manifest.webmanifest", "/api/health", "/.well-known/skalet"} {
		if w := ask(l, http.MethodGet, path, ""); w.Code != http.StatusOK {
			t.Fatalf("%s, which holds nothing of the owner's: %d", path, w.Code)
		}
	}
	if w := ask(l, http.MethodPost, "/tokened", ""); w.Code != http.StatusNoContent {
		t.Fatalf("a route with a token of its own: %d", w.Code)
	}
}

// A launcher without the owner's gate lets no request of the owner's through, with any token or none, proves nothing
// and gives no browser a ticket: there is no owner to let in.
func TestALauncherWithoutTheOwnersGateLetsNothingThrough(t *testing.T) {
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	l := New(Options{Boot: "boot", Port: func() int { return 4100 }, Settings: store})
	_, token := ownerGate(t)
	for _, given := range []string{"", token} {
		for _, path := range []string{"/api/settings", "/api/apps", "/api/connectors"} {
			if w := ask(l, http.MethodGet, path, given); w.Code != http.StatusUnauthorized {
				t.Fatalf("%s with %q: %d", path, given, w.Code)
			}
		}
		if w := ask(l, http.MethodPost, BrowserTicketPath, given); w.Code != http.StatusUnauthorized {
			t.Fatalf("a browser's ticket with %q: %d", given, w.Code)
		}
		if w := ask(l, http.MethodGet, "/api/browser/status", given); strings.TrimSpace(w.Body.String()) != `{"ready":false}` {
			t.Fatalf("the browser's status with %q: %d %s", given, w.Code, w.Body.String())
		}
	}
	nonce, err := owner.NewNonce()
	if err != nil {
		t.Fatal(err)
	}
	if w := ask(l, http.MethodGet, owner.ProofPath+"?nonce="+nonce, ""); w.Code != http.StatusBadRequest {
		t.Fatalf("a launcher with no hash proved: %d %s", w.Code, w.Body.String())
	}
}

func TestTheLauncherProvesItHoldsTheHashBeforeAnyoneSendsTheToken(t *testing.T) {
	l, token := gated(t)
	nonce, err := owner.NewNonce()
	if err != nil {
		t.Fatal(err)
	}
	w := ask(l, http.MethodGet, owner.ProofPath+"?nonce="+nonce, "")
	if w.Code != http.StatusOK {
		t.Fatalf("the proof, asked without the token: %d %s", w.Code, w.Body.String())
	}
	var answer owner.Proof
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	if answer.Boot != "boot" || !owner.Proven(token, nonce, 4100, answer.Proof) {
		t.Fatalf("the proof doesn't prove the hash for this nonce and port: %+v", answer)
	}
	if owner.Proven(token, nonce, 4101, answer.Proof) {
		t.Fatal("a proof for port 4100 passed for 4101: a program there could pass the launcher's answer on as its own")
	}
	for _, bad := range []string{"", "short", strings.Repeat("z", 64)} {
		if w := ask(l, http.MethodGet, owner.ProofPath+"?nonce="+bad, ""); w.Code != http.StatusBadRequest {
			t.Fatalf("a nonce that isn't one, %q: %d", bad, w.Code)
		}
	}
}

func TestViewHostContainsOnlyItsFixedRenderer(t *testing.T) {
	l, token := gated(t)
	response := ask(l, http.MethodGet, "/.skalet/view-host", token)
	policy := response.Header().Get("Content-Security-Policy")
	if response.Code != http.StatusOK || !strings.Contains(policy, "frame-src data:") || !strings.Contains(policy, "connect-src 'none'") || !strings.Contains(policy, "script-src 'sha256-") || !strings.Contains(response.Body.String(), `<iframe sandbox="allow-scripts"`) {
		t.Fatalf("view host: %d %s", response.Code, policy)
	}
}
