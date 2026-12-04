package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/settings"
)

// connectionsApp installs, beside the fixture's app, one whose manifest asks for connections of its own.
func connectionsApp(t *testing.T, f heldFixture) *apps.App {
	t.Helper()
	pkg := t.TempDir()
	if err := os.CopyFS(pkg, os.DirFS(examples(t, "static-hello"))); err != nil {
		t.Fatal(err)
	}
	manifest := `{"$schema":"https://skalet.app/schemas/app.v0.json","manifest":"app.v0","id":"notes","name":"Notes",
"version":"0.1.0","description":"Notes kept beside a person's mail.","requires":{"skalet":">=0.1.0"},
"run":{"static":{"root":"web"}},"listeners":{"main":{"audience":"owner"}},"connections":true}`
	if err := os.WriteFile(filepath.Join(pkg, "skalet.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := f.s.Apps.Install(t.Context(), pkg, false)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// connections sends a request to an app's page API for its connections, as its front passes it on.
func connections(t *testing.T, h http.Handler, method, target, body string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), method, "/.skalet/host/connections"+target, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func (f heldFixture) connection(t *testing.T, id string) gateway.Entry {
	t.Helper()
	list := f.s.Connectors.List(false)
	i := slices.IndexFunc(list, func(e gateway.Entry) bool { return e.ID == id })
	if i < 0 {
		t.Fatal("no connection", id)
	}
	return list[i]
}

// An app whose manifest asks for connections adds as many of one connector as it wants, each its own: it lists and
// changes its own alone, its rule only tightens the owner's, what the owner turned off stays off, and only it and Skalet
// use them. An app that didn't ask has none of this.
func TestAnAppKeepsItsOwnConnections(t *testing.T) {
	f := newHeldFixture(t)
	notes := connectionsApp(t, f)
	page, plain := f.s.browserAPI(notes), f.s.browserAPI(f.app)
	if code, _ := connections(t, plain, "GET", "", ""); code != http.StatusForbidden {
		t.Fatal("an app that didn't ask listed connections:", code)
	}
	if code, _ := connections(t, plain, "POST", "", `{"id":"theirs","kind":"http","url":"https://example.invalid/mail"}`); code != http.StatusForbidden {
		t.Fatal("an app that didn't ask added a connection:", code)
	}
	for _, id := range []string{"work-mail", "home-mail"} {
		if code, body := connections(t, page, "POST", "", `{"id":"`+id+`","kind":"http","url":"https://example.invalid/mail"}`); code != 200 ||
			!strings.Contains(body, `"app":"notes"`) {
			t.Fatal("an app couldn't add its own:", code, body)
		}
	}
	if code, _ := connections(t, page, "POST", "", `{"id":"mail","kind":"http","url":"https://example.invalid/mail"}`); code != http.StatusConflict {
		t.Fatal("an app took the owner's connection's id:", code)
	}
	var listed struct{ Connections []gateway.Entry }
	if code, body := connections(t, page, "GET", "", ""); code != 200 || json.Unmarshal([]byte(body), &listed) != nil || len(listed.Connections) != 2 {
		t.Fatal("an app's own connections:", code, body)
	}
	owners := f.connection(t, "mail")
	if code, _ := connections(t, page, "POST", "/mail", `{"revision":"`+owners.Revision+`","action":"disable"}`); code != http.StatusNotFound ||
		!f.connection(t, "mail").Enabled {
		t.Fatal("an app changed the owner's connection:", code)
	}
	mine := f.connection(t, "work-mail")
	if code, body := connections(t, page, "POST", "/work-mail", `{"revision":"`+mine.Revision+`","action":"enable"}`); code != 204 {
		t.Fatal("an app couldn't turn on its own:", code, body)
	}
	mine = f.connection(t, "work-mail")
	if code, body := connections(t, page, "POST", "/work-mail/rules", `{"revision":"`+mine.Revision+`","tool":"send","rule":"ask"}`); code != 204 {
		t.Fatal("an app couldn't set its own rule:", code, body)
	}
	if got := f.connection(t, "work-mail"); got.Rule("send") != gateway.RuleAsk || got.OwnerRule("send") != gateway.RuleOn {
		t.Fatal("an app's rule set the owner's, or nothing", got.Rules, got.AppRules)
	}
	names := func(app string) (seen []string) {
		for _, tool := range f.s.connectorCatalog(app) {
			seen = append(seen, tool.name)
		}
		return seen
	}
	if mailTool := connectorName("work-mail", "send"); !slices.Contains(names("notes"), mailTool) || slices.Contains(names(f.app.ID()), mailTool) ||
		!slices.Contains(names(""), mailTool) || !slices.Contains(names("notes"), connectorName("mail", "send")) {
		t.Fatal("an app's connection is used by another app, or not by it or Skalet:", names("notes"), names(f.app.ID()))
	}
	theirs := httptest.NewRecorder()
	plain.ServeHTTP(theirs, httptest.NewRequestWithContext(t.Context(), "GET", "/.skalet/host/connectors/resources?connection=work-mail", nil))
	if theirs.Code != http.StatusNotFound {
		t.Fatal("another app read an app's connection:", theirs.Code)
	}
	owner := httptest.NewRecorder()
	off := httptest.NewRequestWithContext(t.Context(), "POST", "/api/connectors/work-mail", strings.NewReader(`{"revision":"`+f.connection(t, "work-mail").Revision+`","action":"disable"}`))
	off.Header.Set("Content-Type", "application/json")
	off.SetPathValue("id", "work-mail")
	if f.s.changeConnection(owner, off, ""); owner.Code != 204 {
		t.Fatal("the owner couldn't turn off an app's connection:", owner.Code)
	}
	if code, _ := connections(t, page, "POST", "/work-mail", `{"revision":"`+f.connection(t, "work-mail").Revision+`","action":"enable"}`); code != http.StatusConflict {
		t.Fatal("an app turned on what the owner turned off:", code)
	}
	if f.s.Settings, _ = settings.Open(filepath.Join(t.TempDir(), "settings.json")); f.s.Settings == nil {
		t.Fatal("no settings")
	}
	f.s.appChanged("notes", true)
	if len(f.s.Connectors.Owned("notes")) != 0 || !f.connection(t, "mail").Enabled {
		t.Fatal("a removed app's connections stayed, or the owner's went")
	}
}
