package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// An endpoint's key never leaves with a redirect: the client hands the redirect back unfollowed, so its target never
// hears from Skalet, let alone the key.
func TestTheModelClientNeverFollowsARedirectWithItsKey(t *testing.T) {
	reached := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	defer elsewhere.Close()
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/took", http.StatusTemporaryRedirect)
	}))
	defer endpoint.Close()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint.URL+"/v1/messages", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Api-Key", "stand-in-key")
	response, err := modelClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusTemporaryRedirect || reached {
		t.Fatalf("status %d, redirect followed: %v", response.StatusCode, reached)
	}
}
