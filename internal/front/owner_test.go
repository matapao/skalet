package front

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/web"
)

// openGated is a front of an audience, before an app that says which owner header reached it, where Skalet asks the
// owner's fronts for the owner's token.
// guests is an audience a part might serve: on loopback here, as a test's, asking no one for the owner's token.
var guests = Audience{Bind: "127.0.0.1", Hosts: func() []string { return []string{"127.0.0.1"} }}

func openGated(t *testing.T, audience string, who Audience, reached *string) (*Front, string) {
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
	o := Options{Name: func() string { return "skalet-test" }, Owner: gate}
	f, err := Open(context.Background(), "test", "main", audience, who, 0, &service{backend}, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close(context.Background()) })
	return f, token
}

func TestAnOwnerFrontAsksForTheOwnersTokenAndNeverPassesItOn(t *testing.T) {
	reached := "unset"
	f, token := openGated(t, "owner", Owner, &reached)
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

// Another audience's front asks for no owner's token, and lets in only whom its audience admits.
func TestAnotherAudiencesFrontIsItsOwn(t *testing.T) {
	reached := "unset"
	f, _ := openGated(t, "guests", guests, &reached)
	if code, body := get(t, f, "/", nil); code != http.StatusOK || body != "the app" {
		t.Fatalf("a guest, with no token: %d %q", code, body)
	}
	closed := guests
	closed.Admit = func(*http.Request) error { return web.Fail(http.StatusForbidden, "Not you.") }
	g, _ := openGated(t, "guests", closed, &reached)
	if code, body := get(t, g, "/", nil); code != http.StatusForbidden || !strings.Contains(body, "Not you.") {
		t.Fatalf("refused by its audience: %d %q", code, body)
	}
}
