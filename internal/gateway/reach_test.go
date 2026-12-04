package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"skalet.app/skalet/internal/paths"
)

// An app's connection is added only at an address on the internet, and what it sends is dialled only there: a request of
// its own to this computer never connects, while the owner's still reach their own server on loopback.
func TestAnAppsConnectionReachesOnlyTheInternet(t *testing.T) {
	for address, ok := range map[string]bool{"https://mail.example/mcp": true, "https://93.184.216.34/mcp": true, "https://[2606:4700::1]/mcp": true,
		"http://127.0.0.1:9000/mcp": false, "https://127.0.0.1/mcp": false, "https://localhost/mcp": false, "https://api.localhost/mcp": false,
		"https://10.0.0.5/mcp": false, "https://192.168.1.2/mcp": false, "https://[::1]/mcp": false, "https://[fe80::1]/mcp": false, "https://169.254.169.254/mcp": false} {
		if appAddress(address) != ok {
			t.Error("an app's connection at", address, "allowed:", !ok)
		}
	}
	var connected atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connected.Add(1)
		}
	}
	server.Start()
	defer server.Close()
	send := func(ctx context.Context) error {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := restHTTP.Do(r) // #nosec G704 -- the test's own loopback server
		if err == nil {
			_ = response.Body.Close()
		}
		return err
	}
	if err := send(forApp(t.Context(), "notes")); !errors.Is(err, errNotPublic) || connected.Load() != 0 {
		t.Fatal("an app's request reached this computer:", err, connected.Load())
	}
	if err := send(forApp(t.Context(), "")); err != nil || connected.Load() != 1 {
		t.Fatal("the owner's request didn't reach their own server:", err)
	}
	if err := send(forApp(t.Context(), "notes")); !errors.Is(err, errNotPublic) || connected.Load() != 1 {
		t.Fatal("an app's request went on the owner's connection:", err)
	}
	s, err := Open(paths.Account(t.TempDir()), func(context.Context, Request) (json.RawMessage, error) {
		t.Fatal("an app's connection at this computer was asked for its tools")
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Add(t.Context(), "notes", Definition{ID: "local", Kind: "http", URL: server.URL}, ""); !errors.Is(err, errNotPublic) {
		t.Fatal("an app added a connection at this computer:", err)
	}
}

// What the store sends for an app's connection, its discovery and calls, goes marked as the app's; the owner's doesn't.
func TestAnAppsRequestsAreMarkedAsItsOwn(t *testing.T) {
	marked := map[string]bool{}
	s, err := Open(paths.Account(t.TempDir()), func(ctx context.Context, r Request) (json.RawMessage, error) {
		_, mine := ctx.Value(reachKey{}).(string)
		marked[r.Action+" "+r.URL] = mine
		if r.Action == "call" {
			return json.RawMessage(`{"content":[{"type":"text","text":"Sent"}]}`), nil
		}
		return json.Marshal(Catalog{Tools: []Tool{{Name: "send", Input: json.RawMessage(`{"type":"object"}`)}}, Fingerprint: strings.Repeat("a", 64)})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for app, address := range map[string]string{"notes": "https://notes.example/mcp", "": "https://owner.example/mcp"} {
		e, err := s.Add(t.Context(), app, Definition{ID: cmp.Or(app, "owner") + "-mail", Kind: "http", URL: address}, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Change(e.ID, e.Revision, true, false); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Call(t.Context(), e.ID, "send", nil, app, nil, "", nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Call(t.Context(), "notes-mail", "send", nil, "ledger", nil, "", nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal("another app called an app's connection:", err)
	}
	if !marked["discover https://notes.example/mcp"] || !marked["call https://notes.example/mcp"] || marked["discover https://owner.example/mcp"] ||
		marked["call https://owner.example/mcp"] || len(marked) != 4 {
		t.Fatal("marked as an app's:", marked)
	}
}
