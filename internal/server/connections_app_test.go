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
	if code, body := connections(t, page, "POST", "/work-mail/rules", `{"revision":"`+mine.Revision+`","rules":{"send":"ask"}}`); code != 204 {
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

// An app changes its own connections in place: rules for many tools at once and a default for the rest, an api
// connection's new description, a new bearer token. Each tool it lists comes with the name a turn is granted it by.
func TestAnAppChangesItsOwnConnectionsInPlace(t *testing.T) {
	f := newHeldFixture(t)
	page := f.s.browserAPI(connectionsApp(t, f))
	if code, body := connections(t, page, "POST", "", `{"id":"work-mail","kind":"http","url":"https://example.invalid/mail","bearer":"token-1"}`); code != 200 ||
		!strings.Contains(body, `"hasBearer":true`) || strings.Contains(body, "token-1") {
		t.Fatal("an app's connection with a bearer token:", code, body)
	}
	var listed struct {
		Connections []struct {
			ID    string
			Tools []struct{ Name, GatewayName string }
		}
	}
	if code, body := connections(t, page, "GET", "", ""); code != 200 || json.Unmarshal([]byte(body), &listed) != nil || len(listed.Connections) != 1 ||
		len(listed.Connections[0].Tools) != 1 || listed.Connections[0].Tools[0].GatewayName != connectorName("work-mail", "send") {
		t.Fatal("a tool isn't listed with the name a turn is granted it by:", code, body)
	}
	mine := f.connection(t, "work-mail")
	for body, want := range map[string]int{
		`{"revision":"` + mine.Revision + `","rules":{"archive":"off"}}`:  http.StatusNotFound,
		`{"revision":"stale","default":"off"}`:                            http.StatusConflict,
		`{"revision":"` + mine.Revision + `","rules":{"send":"maybe"}}`:   http.StatusBadRequest,
		`{"revision":"` + mine.Revision + `","tool":"send","rule":"ask"}`: http.StatusBadRequest,
	} {
		if code, _ := connections(t, page, "POST", "/work-mail/rules", body); code != want {
			t.Fatal("rules", body, "answered", code, "not", want)
		}
	}
	if code, body := connections(t, page, "POST", "/work-mail/rules", `{"revision":"`+mine.Revision+`","rules":{"send":"ask"},"default":"off"}`); code != 204 {
		t.Fatal("an app couldn't set its rules:", code, body)
	}
	if got := f.connection(t, "work-mail"); got.Rule("send") != gateway.RuleAsk || got.Rule("later") != gateway.RuleOff || got.AppDefault != gateway.RuleOff {
		t.Fatal("an app's rules weren't kept", got.AppRules, got.AppDefault)
	}
	if code, _ := connections(t, page, "POST", "/mail/bearer", `{"revision":"`+f.entry.Revision+`","bearer":"token-2"}`); code != http.StatusNotFound {
		t.Fatal("an app gave the owner's connection a bearer token:", code)
	}
	code, body := connections(t, page, "POST", "/work-mail/bearer", `{"revision":"`+mine.Revision+`","bearer":"token-2"}`)
	if code != 200 || !strings.Contains(body, `"hasBearer":true`) || !strings.Contains(body, `"gatewayName"`) || strings.Contains(body, "token-2") ||
		f.connection(t, "work-mail").Revision == mine.Revision || f.connection(t, "work-mail").Rule("send") != gateway.RuleAsk {
		t.Fatal("an app's new bearer token:", code, body)
	}
	if code, _ := connections(t, page, "POST", "/work-mail/bearer", `{"revision":"`+mine.Revision+`","bearer":"token-3"}`); code != http.StatusConflict {
		t.Fatal("a bearer token for a revision seen before:", code)
	}
	description := func(operation string) string {
		return `{"name":"Books","api":{"baseUrl":"https://books.example/v1","operations":[{"name":"` + operation + `","method":"GET","path":"/me"}]},
		"inputs":[{"name":"key","label":"Key","secret":true}],"auth":{"header":"X-Key","value":"{key}"}}`
	}
	if code, body := connections(t, page, "POST", "", `{"id":"books","kind":"api","api":`+description("whoami")+`}`); code != 200 {
		t.Fatal("an app's api connection:", code, body)
	}
	books := f.connection(t, "books")
	if code, _ := connections(t, page, "POST", "/books/inputs", `{"revision":"`+books.Revision+`","values":{"key":"k-1"}}`); code != 200 {
		t.Fatal("an app's inputs:", code)
	}
	books = f.connection(t, "books")
	if code, body := connections(t, page, "POST", "/books/update", `{"revision":"`+books.Revision+`","api":`+description("whoareyou")+`}`); code != 200 ||
		!strings.Contains(body, `"filled":["key"]`) || f.connection(t, "books").Revision == books.Revision {
		t.Fatal("an app couldn't update its api connection, keeping its inputs:", code, body)
	}
	if code, _ := connections(t, page, "POST", "/work-mail/update", `{"revision":"`+f.connection(t, "work-mail").Revision+`","api":`+description("whoami")+`}`); code != http.StatusNotFound {
		t.Fatal("an update gave an MCP connection a description:", code)
	}
}
