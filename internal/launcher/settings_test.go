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

// The settings the launcher shows are the name and the suggestions, with what the build's parts add; an update is kept,
// then handed to the parts, whose refusal the owner hears.
func TestTheSettingsGoThroughTheParts(t *testing.T) {
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var heard []settings.Update
	refuse := false
	gate, token := ownerGate(t)
	l := New(Options{Boot: "boot", Port: func() int { return 4100 }, Settings: store, Owner: gate,
		Status: func(status map[string]any) { status["a-part"] = "its own" },
		Changed: func(_ context.Context, update settings.Update) error {
			heard = append(heard, update)
			if refuse {
				return http.ErrNotSupported
			}
			return nil
		}})
	w := ask(l, http.MethodGet, "/api/settings", token)
	var status map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil || status["a-part"] != "its own" || status["name"] == nil ||
		status["suggestions"] == nil {
		t.Fatal(w.Body.String(), err)
	}
	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/settings", strings.NewReader(body))
		r.Host = "127.0.0.1:4100"
		r.Header.Set("content-type", "application/json")
		r.Header.Set(owner.Header, token)
		w := httptest.NewRecorder()
		l.ServeHTTP(w, r)
		return w
	}
	if w := post(`{"suggestions":{"app":"notes","on":false}}`); w.Code != http.StatusOK || len(heard) != 1 ||
		heard[0].Suggestions == nil || heard[0].Suggestions.App != "notes" {
		t.Fatalf("%d %s %+v", w.Code, w.Body.String(), heard)
	}
	if store.Get().Suggestions.For("notes") {
		t.Fatal("the update wasn't kept")
	}
	refuse = true
	if w := post(`{"name":"skalet-box"}`); w.Code == http.StatusOK {
		t.Fatalf("a part's refusal wasn't heard: %d", w.Code)
	}
}
