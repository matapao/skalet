package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
)

// The owner adds a REST API by its description, fills in its inputs (a secret one never shown again), signs in to it
// in the browser, back on the launcher without their token, and its operations are tools; and signs out.
func TestTheOwnerAddsAnAPIByItsDescription(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/token" {
			_ = r.ParseForm()
			if r.PostForm.Get("code") != "code-1" || r.PostForm.Get("client_secret") != "cs-secret" || r.PostForm.Get("code_verifier") == "" {
				w.WriteHeader(400)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"a1","expires_in":3600}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"credential": r.Header.Get("Authorization"), "path": r.URL.Path})
	}))
	defer provider.Close()
	store, err := gateway.Open(paths.Account(t.TempDir()), gateway.TransportRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	gate, err := owner.NewGate(owner.HashOf("test-owner"))
	if err != nil {
		t.Fatal(err)
	}
	browsers, err := owner.BrowserStore(filepath.Join(t.TempDir(), "browsers.json"), gate)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Connectors: store, launcherPort: 4100, Launcher: launcher.New(launcher.Options{Owner: gate, Browsers: browsers, Port: func() int { return 4100 }})}
	s.connectorRoutes()
	call := func(method, path, body string, header map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:4100"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://127.0.0.1:4100")
		for name, value := range header {
			r.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		s.Launcher.ServeHTTP(w, r)
		return w
	}
	asTheOwner := map[string]string{owner.Header: "test-owner"}
	description := `{"name":"Books","description":"A small ledger.","api":{"baseUrl":"` + provider.URL + `/v1","operations":[{"name":"whoami","method":"GET","path":"/me/{company}"}]},
	"inputs":[{"name":"company","label":"Company","pattern":"[a-z]+"},{"name":"client_secret","label":"Client secret","secret":true}],
	"auth":{"grant":"code","authorizationUrl":"https://books.example/authorize","tokenUrl":"` + provider.URL + `/token","clientId":"cid","clientSecret":"client_secret","tokenAuth":"post","clientPage":"https://books.example/clients"}}`
	for _, refused := range []string{`{"id":"books","kind":"api"}`, `{"id":"books","kind":"api","url":"https://x.example","api":` + description + `}`,
		`{"id":"books","kind":"http","url":"https://x.example","api":` + description + `}`, `{"id":"books","kind":"api","api":{"name":"x"}}`} {
		if w := call("POST", "/api/connectors", refused, asTheOwner); w.Code != 400 {
			t.Fatal("took", refused, w.Code, w.Body.String())
		}
	}
	add := `{"id":"books","kind":"api","api":` + description + `}`
	if w := call("POST", "/api/connectors", add, nil); w.Code != http.StatusUnauthorized {
		t.Fatal("a connector was added without the owner's token", w.Code)
	}
	w := call("POST", "/api/connectors", add, asTheOwner)
	var entry gateway.Entry
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &entry) != nil || entry.Kind != "api" || entry.URL != provider.URL+"/v1" || len(entry.Tools) != 1 || entry.HasSignIn {
		t.Fatal(w.Code, w.Body.String())
	}
	inputs := func(revision, values string) *httptest.ResponseRecorder {
		return call("POST", "/api/connectors/books/inputs", `{"revision":"`+revision+`","values":`+values+`}`, asTheOwner)
	}
	for values, status := range map[string]int{`{"company":"ACME"}`: 400, `{"company":"a\u0000"}`: 400, `{"nobody":"x"}`: 400} {
		if w := inputs(entry.Revision, values); w.Code != status {
			t.Fatal(values, w.Code, w.Body.String())
		}
	}
	if w := inputs("stale", `{"company":"acme"}`); w.Code != 409 {
		t.Fatal(w.Code)
	}
	if w := call("POST", "/api/connectors/other/inputs", `{"revision":"r","values":{}}`, asTheOwner); w.Code != 404 {
		t.Fatal(w.Code)
	}
	w = inputs(entry.Revision, `{"company":"acme","client_secret":"cs-secret"}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), "cs-secret") || json.Unmarshal(w.Body.Bytes(), &entry) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call("GET", "/api/connectors", "", map[string]string{owner.Header: "test-owner", "Accept": "text/vnd.skalet.fragment+html"})
	panel := w.Body.String()
	for _, want := range []string{`type="password" data-secret placeholder="Saved, type to replace it"`, `value="acme"`, `pattern="[a-z]&#43;"`, `data-sign-in`, `A small ledger.`,
		`<a href="https://books.example/clients" target="_blank" rel="noopener noreferrer">Make your own client</a>`} {
		if !strings.Contains(panel, want) {
			t.Fatal("the panel lacks", want, panel)
		}
	}
	if strings.Contains(panel, "cs-secret") || strings.Contains(call("GET", "/api/connectors", "", asTheOwner).Body.String(), "cs-secret") {
		t.Fatal("a secret input was shown")
	}
	if w := call("POST", "/api/connectors/books/sign-in", `{"revision":"stale"}`, asTheOwner); w.Code != 409 {
		t.Fatal(w.Code)
	}
	w = call("POST", "/api/connectors/books/sign-in", `{"revision":"`+entry.Revision+`"}`, asTheOwner)
	var begun struct{ URL string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &begun) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	page, err := url.Parse(begun.URL)
	if err != nil || page.Query().Get("redirect_uri") != "http://127.0.0.1:4100"+connectorSignedIn {
		t.Fatal("the provider doesn't send the owner back to the launcher", begun.URL)
	}
	back := connectorSignedIn + "?state=" + page.Query().Get("state") + "&code=code-1"
	if w := call("POST", connectorSignedIn, `{"revision":"r","action":"remove"}`, nil); w.Code != http.StatusMethodNotAllowed {
		t.Fatal("the sign-in's route takes more than its callback", w.Code)
	}
	if w := call("GET", back, "", map[string]string{"Origin": ""}); w.Code != 200 || !strings.Contains(w.Body.String(), "Signed in.") {
		t.Fatal("the browser sent back wasn't signed in", w.Code, w.Body.String())
	}
	entry = store.List(false)[0]
	if !entry.HasSignIn {
		t.Fatal("not signed in")
	}
	if w := call("POST", "/api/connectors/books", `{"revision":"`+entry.Revision+`","action":"enable"}`, asTheOwner); w.Code != 204 {
		t.Fatal(w.Code)
	}
	entry = store.List(true)[0]
	offered, _ := json.Marshal(s.connectorTools(""))
	if !strings.Contains(string(offered), `"annotations":{"openWorldHint":true,"readOnlyHint":true}`) {
		t.Fatal("an operation's tool doesn't say it only reads", string(offered))
	}
	resolve := httptest.NewRecorder()
	query := url.Values{"endpoint": {provider.URL + "/v1"}, "kind": {"api"}}
	s.listAppConnectorTools(resolve, httptest.NewRequestWithContext(t.Context(), "GET", "/.skalet/host/connectors?"+query.Encode(), nil), "")
	if resolve.Code != 200 || !strings.Contains(resolve.Body.String(), `"gatewayName":"`+connectorName("books", "whoami")+`"`) {
		t.Fatal("a page doesn't find the API by its base address", resolve.Code, resolve.Body.String())
	}
	result, err := s.dispatchConnector(t.Context(), "", "", connectorName("books", "whoami"), json.RawMessage(`{}`), entry.Revision, nil)
	answer, _ := json.Marshal(result)
	if err != nil || !strings.Contains(string(answer), `"credential":"Bearer a1"`) || !strings.Contains(string(answer), `/v1/me/acme`) {
		t.Fatal(string(answer), err)
	}
	if w := call("POST", "/api/connectors/books", `{"revision":"`+entry.Revision+`","action":"sign-out"}`, asTheOwner); w.Code != 204 || store.List(false)[0].HasSignIn {
		t.Fatal("not signed out", w.Code)
	}
	entry = store.List(true)[0]
	if _, err := s.dispatchConnector(t.Context(), "", "", connectorName("books", "whoami"), json.RawMessage(`{}`), entry.Revision, nil); err == nil {
		t.Fatal("a call went signed out")
	}
	if w := call("POST", "/api/connectors/books", `{"revision":"`+entry.Revision+`","action":"remove"}`, asTheOwner); w.Code != 204 || len(store.List(false)) != 0 {
		t.Fatal("not removed", w.Code)
	}
}

// A connection's tool reaches agents as its provider gives it: its result's structure and its own _meta too.
func TestAConnectionsToolIsOfferedAsItsProviderGivesIt(t *testing.T) {
	store, err := gateway.Open(paths.Account(t.TempDir()), func(_ context.Context, r gateway.Request) (json.RawMessage, error) {
		return json.Marshal(gateway.Catalog{Fingerprint: strings.Repeat("a", 64), Tools: []gateway.Tool{{Name: "find", Input: json.RawMessage(`{"type":"object"}`),
			Output: json.RawMessage(`{"type":"object","properties":{"hits":{"type":"integer"}}}`), Meta: json.RawMessage(`{"example.com/hint":"keep"}`)}}})
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	row, err := store.Add(t.Context(), "", gateway.Definition{ID: "search", Kind: "http", URL: "https://example.invalid/search"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Change(row.ID, row.Revision, true, false); err != nil {
		t.Fatal(err)
	}
	offered, _ := json.Marshal((&Server{Connectors: store}).connectorTools(""))
	if !strings.Contains(string(offered), `"outputSchema":{"type":"object","properties":{"hits":{"type":"integer"}}}`) || !strings.Contains(string(offered), `"_meta":{"example.com/hint":"keep"}`) {
		t.Fatal("a tool lost what its provider gave it", string(offered))
	}
}
