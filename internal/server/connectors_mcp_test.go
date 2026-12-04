package server

import (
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

// signInServer is an MCP server that takes calls with the token its authorization server, which registers no clients,
// issues to the owner's own client, sent back to localhost.
func signInServer(t *testing.T) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource/mcp":
			_ = json.NewEncoder(w).Encode(map[string]any{"resource": server.URL + "/mcp", "authorization_servers": []string{server.URL}})
		case "/.well-known/oauth-authorization-server":
			_ = json.NewEncoder(w).Encode(map[string]any{"issuer": server.URL, "authorization_endpoint": server.URL + "/authorize",
				"token_endpoint": server.URL + "/token", "code_challenge_methods_supported": []string{"S256"}})
		case "/token":
			_ = r.ParseForm()
			id, secret, _ := r.BasicAuth()
			if id != "own-id" || secret != "own-secret" || r.PostForm.Get("redirect_uri") != "http://localhost:4100"+connectorSignedIn || r.PostForm.Get("code") != "code-1" {
				w.WriteHeader(400)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"at-1","expires_in":3600}`))
		case "/mcp":
			if r.Header.Get("Authorization") != "Bearer at-1" {
				w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+server.URL+`/.well-known/oauth-protected-resource/mcp"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var msg struct {
				Method string
				ID     int
			}
			_ = json.NewDecoder(r.Body).Decode(&msg)
			result := map[string]any{"protocolVersion": "2025-11-25"}
			switch msg.Method {
			case "notifications/initialized":
				w.WriteHeader(http.StatusAccepted)
				return
			case "tools/list":
				result = map[string]any{"tools": []any{map[string]any{"name": "files", "inputSchema": map[string]string{"type": "object"}}}}
			case "tools/call":
				result = map[string]any{"content": []any{}, "structuredContent": map[string]string{"signed": "yes"}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// The owner adds an MCP server that asks for a sign-in, gives it their own client with the redirect address Settings
// show at localhost, and signs in, sent back to the launcher at localhost without their token.
func TestTheOwnerSignsAnMCPConnectionInWithTheirOwnClient(t *testing.T) {
	server := signInServer(t)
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
	call := func(method, path, host, body string, header map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		r.Host = host
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://"+host)
		for name, value := range header {
			r.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		s.Launcher.ServeHTTP(w, r)
		return w
	}
	asTheOwner := map[string]string{owner.Header: "test-owner"}
	const launcherAt = "127.0.0.1:4100"
	if w := call("POST", "/api/connectors", launcherAt, `{"id":"files","kind":"http","url":"`+server.URL+`/mcp"}`, asTheOwner); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	panel := func() string {
		return call("GET", "/api/connectors", launcherAt, "", map[string]string{owner.Header: "test-owner", "Accept": "text/vnd.skalet.fragment+html"}).Body.String()
	}
	if p := panel(); !strings.Contains(p, "<code>http://127.0.0.1:4100/api/connector-signed-in</code>") || !strings.Contains(p, "data-client") || !strings.Contains(p, "Not signed in") {
		t.Fatal("the panel doesn't offer the sign-in", p)
	}
	entry := store.List(false)[0]
	if w := call("POST", "/api/connectors/files/sign-in", launcherAt, `{"revision":"`+entry.Revision+`"}`, asTheOwner); w.Code != 400 || !strings.Contains(w.Body.String(), "make your own") {
		t.Fatal("a sign-in began with no client", w.Code, w.Body.String())
	}
	own := `{"revision":"` + entry.Revision + `","clientId":"own-id","clientSecret":"own-secret","redirectHost":"localhost"}`
	for body, status := range map[string]int{own: http.StatusUnauthorized, strings.Replace(own, "localhost", "example.com", 1): 400, strings.Replace(own, entry.Revision, "stale", 1): 409} {
		header := asTheOwner
		if status == http.StatusUnauthorized {
			header = nil
		}
		if w := call("POST", "/api/connectors/files/client", launcherAt, body, header); w.Code != status {
			t.Fatal(body, w.Code, w.Body.String())
		}
	}
	if w := call("POST", "/api/connectors/files/client", launcherAt, own, asTheOwner); w.Code != 200 || strings.Contains(w.Body.String(), "own-secret") || json.Unmarshal(w.Body.Bytes(), &entry) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	p := panel()
	for _, want := range []string{`<code>http://localhost:4100/api/connector-signed-in</code>`, `value="own-id"`, `placeholder="Saved, type to replace it"`, `<option value="localhost" selected>`} {
		if !strings.Contains(p, want) || strings.Contains(p, "own-secret") {
			t.Fatal("the panel lacks", want, p)
		}
	}
	w := call("POST", "/api/connectors/files/sign-in", launcherAt, `{"revision":"`+entry.Revision+`"}`, asTheOwner)
	var begun struct{ URL string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &begun) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	page, err := url.Parse(begun.URL)
	if err != nil || page.Query().Get("redirect_uri") != "http://localhost:4100"+connectorSignedIn || page.Query().Get("client_id") != "own-id" {
		t.Fatal("the provider doesn't send the owner back to the launcher at localhost", begun.URL)
	}
	if w := call("GET", connectorSignedIn+"?state="+page.Query().Get("state")+"&code=code-1", "localhost:4100", "", map[string]string{"Origin": ""}); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Signed in.") {
		t.Fatal("the browser sent back to localhost wasn't signed in", w.Code, w.Body.String())
	}
	entry = store.List(false)[0]
	if !entry.HasSignIn || len(entry.Tools) != 1 || !strings.Contains(panel(), `data-action="sign-out"`) {
		t.Fatal("not signed in with its tools listed", entry)
	}
	if w := call("POST", "/api/connectors/files", launcherAt, `{"revision":"`+entry.Revision+`","action":"enable"}`, asTheOwner); w.Code != 204 {
		t.Fatal(w.Code)
	}
	entry = store.List(true)[0]
	result, err := s.dispatchConnector(t.Context(), "", "", connectorName("files", "files"), json.RawMessage(`{}`), entry.Revision, nil)
	if answer, _ := json.Marshal(result); err != nil || !strings.Contains(string(answer), `"signed":"yes"`) {
		t.Fatal(string(answer), err)
	}
}
