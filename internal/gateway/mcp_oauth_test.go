package gateway

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"skalet.app/skalet/internal/paths"
)

// oauthMCP is an MCP server that takes calls with the access tokens its authorization server issued, and that
// authorization server: each says of itself what the test sets, and keeps what it was sent.
type oauthMCP struct {
	t         *testing.T
	mcp, auth *httptest.Server
	mu        sync.Mutex
	// What the MCP server says: its 401's WWW-Authenticate, where its resource metadata is and the resource it names,
	// and whether it takes calls without a token at all, or no token at all.
	challenge, resourceAt, resource string
	open, refuse                    bool
	// What the authorization server says: its issuer, where its metadata is, what of it the test changes (nil drops
	// a field), its answer to a registration, how long its tokens live, and the client it expects.
	issuer, metadataAt string
	metadata           map[string]any
	registration       map[string]any
	expires            int
	client             [2]string
	// What they were sent, and what the token endpoint issued.
	page          url.Values
	registrations []map[string]any
	tokens        []url.Values
	revoked       []string
	calls         []string
	access        map[string]bool
	refresh       string
	issued        int
}

func newOAuthMCP(t *testing.T) *oauthMCP {
	t.Helper()
	o := &oauthMCP{t: t, access: map[string]bool{}, expires: 3600, client: [2]string{"dyn-1", ""}, registration: map[string]any{"client_id": "dyn-1"}}
	o.mcp = httptest.NewServer(http.HandlerFunc(o.serveMCP))
	o.auth = httptest.NewServer(http.HandlerFunc(o.serveAuth))
	t.Cleanup(o.mcp.Close)
	t.Cleanup(o.auth.Close)
	o.resourceAt, o.resource = "/.well-known/oauth-protected-resource/mcp", o.mcp.URL+"/mcp"
	o.challenge = `Bearer error="invalid_token", resource_metadata="` + o.mcp.URL + o.resourceAt + `", scope="files:read offline_access"`
	o.issuer, o.metadataAt = o.auth.URL, "/.well-known/oauth-authorization-server"
	return o
}

func (o *oauthMCP) set(change func(o *oauthMCP)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	change(o)
}

func (o *oauthMCP) serveMCP(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == o.resourceAt {
		// A registration endpoint here is no authorization server's: Skalet takes it from the server's own metadata.
		_ = json.NewEncoder(w).Encode(map[string]any{"resource": o.resource, "authorization_servers": []string{o.issuer},
			"scopes_supported": []string{"files:read"}, "registration_endpoint": o.mcp.URL + "/not-a-registration"})
		return
	}
	if r.URL.Path == "/moved" {
		http.Redirect(w, r, o.resourceAt, http.StatusFound)
		return
	}
	if r.URL.Path != "/mcp" {
		http.NotFound(w, r)
		return
	}
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !o.open && (o.refuse || !o.access[token]) {
		w.Header().Set("WWW-Authenticate", o.challenge)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var msg struct {
		Method string
		ID     int
	}
	if json.NewDecoder(r.Body).Decode(&msg) != nil {
		o.t.Error("not a message")
		return
	}
	var result any
	switch msg.Method {
	case "initialize":
		result = map[string]string{"protocolVersion": "2025-11-25"}
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
		return
	case "tools/list":
		result = map[string]any{"tools": []any{map[string]any{"name": "files", "inputSchema": map[string]string{"type": "object"}}}}
	case "tools/call":
		o.calls = append(o.calls, r.Header.Get("Authorization"))
		result = map[string]any{"content": []any{}}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
}

func (o *oauthMCP) serveAuth(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case o.metadataAt:
		metadata := map[string]any{"issuer": o.issuer, "authorization_endpoint": o.auth.URL + "/authorize", "token_endpoint": o.auth.URL + "/token",
			"registration_endpoint": o.auth.URL + "/register", "revocation_endpoint": o.auth.URL + "/revoke", "code_challenge_methods_supported": []string{"S256"},
			"response_types_supported": []string{"code"}, "token_endpoint_auth_methods_supported": []string{"none", "client_secret_basic", "client_secret_post"},
			"claims_supported": []string{"sub"}}
		for key, value := range o.metadata {
			metadata[key] = value
			if value == nil {
				delete(metadata, key)
			}
		}
		_ = json.NewEncoder(w).Encode(metadata)
	case "/register":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		o.registrations = append(o.registrations, body)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(o.registration)
	case "/token":
		_ = r.ParseForm()
		form := r.PostForm
		form.Set("authorization", r.Header.Get("Authorization"))
		o.tokens = append(o.tokens, form)
		status, body := o.grant(r)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	case "/revoke":
		_ = r.ParseForm()
		o.revoked = append(o.revoked, r.PostForm.Get("token_type_hint")+" "+r.PostForm.Get("token"))
	default:
		http.NotFound(w, r)
	}
}

// grant issues a token for the page's code, sent with its verifier, redirect and resource, or for the refresh token
// issued last; either by the client expected.
func (o *oauthMCP) grant(r *http.Request) (int, string) {
	form := r.PostForm
	id, secret, basic := r.BasicAuth()
	if !basic {
		id, secret = form.Get("client_id"), form.Get("client_secret")
	}
	sum := sha256.Sum256([]byte(form.Get("code_verifier")))
	valid := [2]string{id, secret} == o.client && form.Get("resource") == o.resource
	switch form.Get("grant_type") {
	case "authorization_code":
		valid = valid && o.page != nil && form.Get("code") == "code-1" && form.Get("redirect_uri") == o.page.Get("redirect_uri") &&
			base64.RawURLEncoding.EncodeToString(sum[:]) == o.page.Get("code_challenge")
	case "refresh_token":
		valid = valid && o.refresh != "" && form.Get("refresh_token") == o.refresh
	default:
		valid = false
	}
	if !valid {
		return 400, `{"error":"invalid_grant"}`
	}
	o.issued++
	access, refresh := fmt.Sprintf("access-%d", o.issued), fmt.Sprintf("refresh-%d", o.issued)
	o.access[access], o.refresh = true, refresh
	return 200, fmt.Sprintf(`{"access_token":%q,"refresh_token":%q,"expires_in":%d,"token_type":"Bearer"}`, access, refresh, o.expires)
}

// added is a store in account with the MCP server added as connection files, without a bearer token.
func (o *oauthMCP) added(t *testing.T, account paths.Account) (*Store, Entry) {
	t.Helper()
	s, err := Open(account, TransportRequest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	e, err := s.Add(t.Context(), "", Definition{ID: "files", Kind: "http", URL: o.mcp.URL + "/mcp"}, "")
	if err != nil {
		t.Fatal(err)
	}
	return s, e
}

// signIn begins a sign-in and answers the authorization page's query, which the authorization server now expects.
func (o *oauthMCP) signIn(t *testing.T, s *Store, revision string) url.Values {
	t.Helper()
	page, err := s.SignIn(t.Context(), "files", revision, launcherCallback)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(page)
	if err != nil || u.Scheme+"://"+u.Host != o.auth.URL || u.Path != "/authorize" {
		t.Fatal("not the authorization server's page", page, err)
	}
	q := u.Query()
	o.set(func(o *oauthMCP) { o.page = q })
	return q
}

// signedIn signs in through the authorization server, its iss sent back, and answers the connection as it is then.
func (o *oauthMCP) signedIn(t *testing.T, s *Store, revision string) Entry {
	t.Helper()
	q := o.signIn(t, s, revision)
	if w := back(t, s, "state="+q.Get("state")+"&code=code-1&iss="+url.QueryEscape(o.issuer)); w.Code != 200 {
		t.Fatal("not signed in", w.Code, w.Body.String())
	}
	return s.List(false)[0]
}

// call calls the connection's one tool, turned on first.
func (o *oauthMCP) call(t *testing.T, s *Store) error {
	t.Helper()
	e := s.List(false)[0]
	if !e.Enabled {
		if err := s.Change("files", e.Revision, true, false); err != nil {
			t.Fatal(err)
		}
		e = s.List(false)[0]
	}
	_, err := s.Call(t.Context(), "files", "files", json.RawMessage(`{}`), "reports", nil, e.Revision, nil)
	return err
}

func (o *oauthMCP) sent() (tokens []url.Values, registrations []map[string]any, revoked, calls []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]url.Values{}, o.tokens...), append([]map[string]any{}, o.registrations...), append([]string{}, o.revoked...), append([]string{}, o.calls...)
}

// lapseMCP has the token the connection holds lapse now.
func lapseMCP(s *Store) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records["files"].Token.Until = time.Now()
}
