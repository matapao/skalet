package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The engine's proxy token never leaves with a redirect: the client hands the redirect back unfollowed, so its target
// never hears from Skalet, let alone the token.
func TestTheEngineClientNeverFollowsARedirectWithItsToken(t *testing.T) {
	reached := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	defer elsewhere.Close()
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/took", http.StatusTemporaryRedirect)
	}))
	defer engine.Close()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, engine.URL+"/turns", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("x-skalet-proxy", "stand-in-proxy-token")
	response, err := engineClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusTemporaryRedirect || reached {
		t.Fatalf("status %d, redirect followed: %v", response.StatusCode, reached)
	}
}
