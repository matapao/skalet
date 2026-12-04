package owner

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestATokenIsRandomAndOnlyItsHashOpensTheGate(t *testing.T) {
	token, hash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if token == other || len(token) != 43 || strings.ContainsAny(token, "+/=") {
		t.Fatalf("tokens %q and %q", token, other)
	}
	if hash != HashOf(token) || strings.Contains(hash, token) || len(hash) != 64 {
		t.Fatalf("hash %q of %q", hash, token)
	}
	gate, err := NewGate(hash + "\n")
	if err != nil {
		t.Fatal(err)
	}
	ask := func(value string) bool {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		if value != "" {
			r.Header.Set(Header, value)
		}
		return gate.Allows(r)
	}
	if !ask(token) {
		t.Fatal("the token didn't open the gate")
	}
	for _, wrong := range []string{"", other, hash, token + "x", strings.Repeat("a", 4096)} {
		if ask(wrong) {
			t.Fatalf("%.20q opened the gate", wrong)
		}
	}
	// No gate holds no hash: it lets nothing through, the token included.
	var none *Gate
	for _, value := range []string{"", token, hash} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		r.Header.Set(Header, value)
		if none.Allows(r) {
			t.Fatalf("no gate let %.20q through", value)
		}
	}
}

func TestAHashFileIsAHashOrNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, HashFile)
	if _, err := LoadGate(path); err == nil {
		t.Fatal("a missing hash file made a gate")
	}
	for _, bad := range []string{"", "not hex", strings.Repeat("ab", 16)} {
		if _, err := NewGate(bad); err == nil {
			t.Fatalf("%q made a gate", bad)
		}
	}
	_, hash, _ := NewToken()
	if err := os.WriteFile(path, []byte(hash+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadGate(path); err != nil {
		t.Fatal(err)
	}
}

func TestTheTokenIsReadFromTheAccountFolderAndTakenOffRequests(t *testing.T) {
	dir := t.TempDir()
	if ReadToken(dir) != "" {
		t.Fatal("a token where there is none")
	}
	if err := os.WriteFile(filepath.Join(dir, TokenFile), []byte(" the-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ReadToken(dir); got != "the-token" {
		t.Fatalf("read %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, TokenFile), []byte(strings.Repeat("x", 500)), 0o600); err != nil {
		t.Fatal(err)
	}
	if ReadToken(dir) != "" {
		t.Fatal("a file far longer than a token was read as one")
	}
	h := http.Header{}
	h.Set(Header, "the-token")
	Strip(h)
	if h.Get(Header) != "" {
		t.Fatal("the token stayed on the request")
	}
	w := httptest.NewRecorder()
	Refuse(w)
	if w.Code != http.StatusUnauthorized || w.Body.Len() != 0 {
		t.Fatalf("refused with %d %q", w.Code, w.Body.String())
	}
}
