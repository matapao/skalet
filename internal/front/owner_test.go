package front

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"skalet.app/skalet/internal/owner"
)

// openGated is an owner front, or a lan one, that asks for the owner's token, before an app that says which owner
// header reached it.
func openGated(t *testing.T, audience string, reached *string) (*Front, string) {
	t.Helper()
	token, hash, err := owner.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	gate, err := owner.NewGate(hash)
	if err != nil {
		t.Fatal(err)
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*reached = r.Header.Get(owner.Header)
		_, _ = w.Write([]byte("the app"))
	}))
	t.Cleanup(backend.Close)
	o := Options{Name: func() string { return "skalet-test" }, Owner: gate,
		Hosts: func() []string { return []string{"127.0.0.1"} }}
	f, err := Open(context.Background(), "test", "main", audience, 0, &service{backend}, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close(context.Background()) })
	return f, token
}

func TestAnOwnerFrontAsksForTheOwnersTokenAndNeverPassesItOn(t *testing.T) {
	reached := "unset"
	f, token := openGated(t, "owner", &reached)
	if code, body := get(t, f, "/", nil); code != http.StatusUnauthorized || body != "" {
		t.Fatalf("no token: %d %q", code, body)
	}
	if code, _ := get(t, f, "/", map[string]string{owner.Header: "someone else's"}); code != http.StatusUnauthorized {
		t.Fatalf("a wrong token: %d", code)
	}
	if code, _ := get(t, f, "/.skalet/app.json", nil); code != http.StatusUnauthorized {
		t.Fatalf("Skalet's own paths without the token: %d", code)
	}
	if code, body := get(t, f, "/", map[string]string{owner.Header: token}); code != http.StatusOK || body != "the app" {
		t.Fatalf("the token: %d %q", code, body)
	}
	if reached != "" {
		t.Fatalf("the app was handed the owner's token: %q", reached)
	}
	if code, _ := get(t, f, "/.well-known/skalet", nil); code != http.StatusOK {
		t.Fatalf("the discovery document, which holds nothing of the owner's: %d", code)
	}
}

func TestALanFrontIsTheGuestsAsBefore(t *testing.T) {
	reached := "unset"
	f, _ := openGated(t, "lan", &reached)
	if code, body := get(t, f, "/", nil); code != http.StatusOK || body != "the app" {
		t.Fatalf("a guest, with no token: %d %q", code, body)
	}
}
