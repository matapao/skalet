package owner

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// seen is what a stand-in for a launcher saw: the paths asked and the owner's header on each.
type seen struct {
	mu    sync.Mutex
	paths []string
	token map[string]string
}

func (s *seen) add(r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths = append(s.paths, r.URL.Path)
	if s.token == nil {
		s.token = map[string]string{}
	}
	s.token[r.URL.Path] = r.Header.Get(Header)
}

// launcher is a stand-in for one: it proves with gate (nil: it can't), and answers every other path 200.
func launcher(t *testing.T, gate *Gate, redirect string) (*httptest.Server, *seen) {
	t.Helper()
	s := &seen{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.add(r)
		switch {
		case r.URL.Path == ProofPath && gate == nil:
			http.NotFound(w, r)
		case r.URL.Path == ProofPath:
			u, _ := url.Parse("http://" + r.Host)
			port, _ := strconv.Atoi(u.Port())
			_ = json.NewEncoder(w).Encode(Proof{Boot: "boot", Proof: gate.Prove(r.URL.Query().Get("nonce"), port)})
		case redirect != "":
			http.Redirect(w, r, redirect, http.StatusFound)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(server.Close)
	return server, s
}

func do(t *testing.T, c *Client, address string, credential bool) int {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set(Header, "planted by a caller")
	response, err := c.Do(r, credential)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	return response.StatusCode
}

func TestTheClientSendsTheTokenOnlyToTheSkaletThatProvesItHoldsItsHash(t *testing.T) {
	token, hash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	gate, err := NewGate(hash)
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(token)

	genuine, saw := launcher(t, gate, "")
	do(t, c, genuine.URL+"/api/health", false)
	do(t, c, genuine.URL+"/api/apps", true)
	if saw.token["/api/health"] != "" || saw.token[ProofPath] != "" {
		t.Fatalf("the token went with health or the proof: %v", saw.token)
	}
	if saw.token["/api/apps"] != token {
		t.Fatalf("the Skalet that proved it got %q", saw.token["/api/apps"])
	}

	_, otherHash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	otherGate, err := NewGate(otherHash)
	if err != nil {
		t.Fatal(err)
	}
	for name, impostor := range map[string]*Gate{"one with another hash": otherGate, "one with none": nil} {
		server, saw := launcher(t, impostor, "")
		do(t, c, server.URL+"/api/apps", true)
		if saw.token["/api/apps"] != "" {
			t.Fatalf("%s got the token", name)
		}
	}
}

func TestTheClientFollowsNoRedirect(t *testing.T) {
	token, hash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	gate, err := NewGate(hash)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, sawElsewhere := launcher(t, nil, "")
	redirecting, _ := launcher(t, gate, elsewhere.URL+"/caught")
	if code := do(t, NewClient(token), redirecting.URL+"/api/apps", true); code != http.StatusFound {
		t.Fatalf("a redirect answered %d", code)
	}
	if len(sawElsewhere.paths) != 0 {
		t.Fatalf("the client followed the redirect to %v", sawElsewhere.paths)
	}
}

func TestAClientWithoutATokenAsksForNoProof(t *testing.T) {
	server, saw := launcher(t, nil, "")
	do(t, NewClient(""), server.URL+"/api/apps", true)
	if len(saw.paths) != 1 || saw.token["/api/apps"] != "" {
		t.Fatalf("a client with no token: %v %v", saw.paths, saw.token)
	}
}

func TestAProofServesOnlyItsNonceAndPort(t *testing.T) {
	token, hash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	gate, err := NewGate(hash)
	if err != nil {
		t.Fatal(err)
	}
	nonce, err := NewNonce()
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewNonce()
	if err != nil {
		t.Fatal(err)
	}
	answer := gate.Prove(nonce, 4100)
	if !Proven(token, nonce, 4100, answer) {
		t.Fatal("the proof didn't prove")
	}
	for _, wrong := range []struct {
		token, nonce string
		port         int
		answer       string
	}{
		{token, other, 4100, answer}, {token, nonce, 4101, answer}, {token + "x", nonce, 4100, answer},
		{"", nonce, 4100, answer}, {token, "short", 4100, gate.Prove("short", 4100)}, {token, nonce, 4100, ""},
		{token, nonce, 4100, hash},
	} {
		if Proven(wrong.token, wrong.nonce, wrong.port, wrong.answer) {
			t.Fatalf("%+v proved", wrong)
		}
	}
	var none *Gate
	if none.Prove(nonce, 4100) != "" {
		t.Fatal("no gate proved")
	}
}

// proofVector is the proof both implementations give (this and the desktop app's service.ts), as openssl computes it:
// HMAC-SHA256 keyed by SHA-256("the-token"), of "skalet owner proof", NUL, the nonce, NUL, "4100".
const proofVector = "32da960fb619b4ea75e06eca43fa3a56a0352f5ec8227ac946d53cd4fd5e46bc"

func TestAProofIsTheOneTheDesktopAppChecks(t *testing.T) {
	gate, err := NewGate(HashOf("the-token"))
	if err != nil {
		t.Fatal(err)
	}
	if got := gate.Prove(strings.Repeat("0123456789abcdef", 4), 4100); got != proofVector {
		t.Fatalf("the proof is %s, not %s", got, proofVector)
	}
}
