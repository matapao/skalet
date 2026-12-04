package gateway

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/schemas"
)

// MCPSignIn is what Settings show of an MCP connection whose server asks for a sign-in (OAuth, as MCP's authorization
// describes it): the owner's own client at its provider when they made one (its ID, and whether they gave its secret),
// the host of the address the provider sends the browser back to (127.0.0.1 or localhost), and that address, which
// the launcher fills in (Redirect).
type MCPSignIn struct {
	ClientID     string `json:"clientId,omitempty"`
	HasSecret    bool   `json:"hasSecret,omitempty"`
	RedirectHost string `json:"redirectHost"`
	Redirect     string `json:"redirect,omitempty"`
}

// mcpGrant is the sealed part of an MCP connection's sign-in: the owner's own client's secret, the client Skalet
// registered (RFC 7591), and where and as which client the token held was got, for the resource it was asked for.
type mcpGrant struct {
	Secret     string      `json:"secret,omitempty"`
	Registered *mcpClient  `json:"registered,omitempty"`
	Server     *authServer `json:"server,omitempty"`
	Client     *mcpClient  `json:"client,omitempty"`
	Resource   string      `json:"resource,omitempty"`
}

// mcpClient is a client at an authorization server: its ID, its secret if it has one, and how it sends them to the
// token endpoint (none, client_secret_basic or client_secret_post). A registered one also has the issuer and redirect
// it was registered for, and when its secret lapses (seconds since 1970, 0 for never).
type mcpClient struct {
	ID       string `json:"id"`
	Secret   string `json:"secret,omitempty"`
	Method   string `json:"method"`
	Issuer   string `json:"issuer,omitempty"`
	Redirect string `json:"redirect,omitempty"`
	Expires  int64  `json:"expires,omitempty"`
}

// pendingMCP is what a sign-in to an MCP server goes on with once the browser is back: the authorization server it
// went to, the client it went as, and the resource it asked for.
type pendingMCP struct {
	server   *authServer
	client   *mcpClient
	resource string
}

var errSignInAgain = errors.New("the MCP server no longer takes this connection's sign-in: sign in again in Skalet's Settings")

// Redirect is the address a provider sends the owner's browser back to after an MCP connection's sign-in: the
// launcher's callback, at host, 127.0.0.1 or localhost.
func Redirect(callback, host string) string {
	u, err := url.Parse(callback)
	if err != nil || host != "localhost" {
		return callback
	}
	port := u.Port()
	u.Host = "localhost"
	if port != "" {
		u.Host = net.JoinHostPort("localhost", port)
	}
	return u.String()
}

// signInMCP begins the owner's sign-in to an MCP connection's server: it finds how the server signs in and the client
// to go as, and answers the authorization server's page (code, PKCE S256, the resource and the server's scopes).
func (s *Store) signInMCP(ctx context.Context, r saved, callback string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTime)
	defer cancel()
	f, err := s.discover(ctx, r.Kind, r.URL)
	if err != nil {
		return "", err
	}
	redirect := Redirect(callback, r.SignIn.RedirectHost)
	client, err := s.client(ctx, r, f.server, redirect)
	if err != nil {
		return "", err
	}
	p := &signIn{id: r.ID, revision: r.Revision, state: rand.Text(), verifier: rand.Text() + rand.Text(), redirect: redirect,
		mcp: &pendingMCP{server: f.server, client: client, resource: f.resource}}
	challenge := sha256.Sum256([]byte(p.verifier))
	query := url.Values{"response_type": {"code"}, "client_id": {client.ID}, "redirect_uri": {redirect}, "state": {p.state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}, "resource": {f.resource}}
	if f.scope != "" {
		query.Set("scope", f.scope)
	}
	if err := s.await(p); err != nil {
		return "", err
	}
	return f.server.Authorization + "?" + query.Encode(), nil
}

// client is the client a sign-in goes as: the owner's own, or the one Skalet registered at the server for redirect,
// registered now (and kept sealed) when it has none that fits.
func (s *Store) client(ctx context.Context, r saved, server *authServer, redirect string) (*mcpClient, error) {
	held := cmp.Or(r.MCP, &mcpGrant{})
	if id := r.SignIn.ClientID; id != "" {
		method, err := ownMethod(server, held.Secret)
		return &mcpClient{ID: id, Secret: held.Secret, Method: method}, err
	}
	if c := held.Registered; c != nil && c.Issuer == server.Issuer && c.Redirect == redirect && (c.Expires == 0 || time.Now().Add(tokenEarly).Unix() < c.Expires) {
		return c, nil
	}
	if server.Registration == "" {
		return nil, errors.New("the provider registers no client itself: make your own there, with the redirect address Settings show, and enter its ID")
	}
	c, err := register(ctx, server, redirect)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.records[r.ID]
	if !ok || current.Revision != r.Revision {
		return nil, ErrChanged
	}
	grant := *cmp.Or(current.MCP, &mcpGrant{})
	grant.Registered = c
	current.MCP = &grant
	return c, s.write(r.ID, &current)
}

// register registers Skalet as a client at the authorization server, for redirect (RFC 7591): a public one, unless the
// server issues a secret, which it then sends as the server says.
func register(ctx context.Context, server *authServer, redirect string) (*mcpClient, error) {
	data, err := json.Marshal(map[string]any{"client_name": "Skalet", "redirect_uris": []string{redirect}, "grant_types": []string{"authorization_code", "refresh_token"},
		"response_types": []string{"code"}, "token_endpoint_auth_method": "none"})
	if err != nil {
		return nil, err
	}
	call, err := http.NewRequestWithContext(ctx, http.MethodPost, server.Registration, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	call.Header.Set("Content-Type", "application/json")
	call.Header.Set("Accept", "application/json")
	reply, err := tokenHTTP.Do(call) // #nosec G704 -- the authorization server's fixed registration endpoint, redirects refused
	if err != nil {
		return nil, errors.New("the provider's registration could not be reached")
	}
	defer func() { _ = reply.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(reply.Body, metadataMax+1))
	if reply.StatusCode < 200 || reply.StatusCode >= 300 {
		return nil, fmt.Errorf("the provider's registration answered %d %s", reply.StatusCode, http.StatusText(reply.StatusCode))
	}
	var answer struct {
		ID      string `json:"client_id"`
		Secret  string `json:"client_secret"`
		Expires int64  `json:"client_secret_expires_at"`
		Method  string `json:"token_endpoint_auth_method"`
	}
	if err != nil || len(body) > metadataMax || json.Unmarshal(body, &answer) != nil {
		return nil, errors.New("the provider registered no client Skalet reads")
	}
	if _, err := schemas.Parse("connector-mcp-registration", body); err != nil {
		return nil, errors.New("the provider registered no client Skalet reads")
	}
	method := "none"
	if answer.Secret != "" {
		method = cmp.Or(answer.Method, "client_secret_basic")
	}
	if method != "none" && method != "client_secret_basic" && method != "client_secret_post" || answer.Secret == "" && cmp.Or(answer.Method, "none") != "none" {
		return nil, errors.New("the provider registered a client that sends its secret in a way Skalet doesn't")
	}
	return &mcpClient{ID: answer.ID, Secret: answer.Secret, Method: method, Issuer: server.Issuer, Redirect: redirect, Expires: answer.Expires}, nil
}

// ownMethod is how the owner's own client sends its secret: HTTP Basic, unless the token endpoint takes it in the form
// alone (RFC 8414's default is Basic); without a secret, none.
func ownMethod(server *authServer, secret string) (string, error) {
	switch {
	case secret == "":
		return "none", nil
	case len(server.AuthMethods) == 0 || slices.Contains(server.AuthMethods, "client_secret_basic"):
		return "client_secret_basic", nil
	case slices.Contains(server.AuthMethods, "client_secret_post"):
		return "client_secret_post", nil
	}
	return "", errors.New("the provider's token endpoint takes no client secret the way Skalet sends one")
}

// post posts a form to the authorization server's token or revocation endpoint as the client (RFC 6749 section 2.3.1).
func (c *mcpClient) post(ctx context.Context, address string, form url.Values) ([]byte, error) {
	if fixed(address) == nil {
		return nil, errors.New("the provider's token endpoint is not one Skalet reaches")
	}
	form = maps.Clone(form)
	if c.Method != "client_secret_basic" {
		form.Set("client_id", c.ID)
	}
	if c.Method == "client_secret_post" {
		form.Set("client_secret", c.Secret)
	}
	call, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	call.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	call.Header.Set("Accept", "application/json")
	if c.Method == "client_secret_basic" {
		pair := url.QueryEscape(c.ID) + ":" + url.QueryEscape(c.Secret)
		call.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(pair)))
	}
	return tokenPost(call)
}

// issuer holds the browser sent back to the issuer it names (RFC 9207): a server that says it names one must, and one
// that names another isn't the server the sign-in went to.
func (m *pendingMCP) issuer(values url.Values) error {
	iss, named := values["iss"]
	switch {
	case named && iss[0] != m.server.Issuer:
		return errors.New("the sign-in came back from another authorization server than it went to")
	case !named && m.server.IssParameter:
		return errors.New("the authorization server didn't say it sent the sign-in back")
	}
	return nil
}

// finishMCP exchanges a sign-in's code for its token, lists the server's tools with it, and keeps both: the connection
// gets a new revision, is turned off when its tools changed (the owner reviews them first), and a token it held before
// is revoked.
func (s *Store) finishMCP(ctx context.Context, p *signIn, code string) error {
	s.mu.Lock()
	r, ok := s.records[p.id]
	s.mu.Unlock()
	if !ok || r.Revision != p.revision {
		return ErrChanged
	}
	m := p.mcp
	exchange, cancel := context.WithTimeout(ctx, tokenTime)
	defer cancel()
	body, err := m.client.post(exchange, m.server.Token, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {p.redirect},
		"code_verifier": {p.verifier}, "resource": {m.resource}})
	if err != nil {
		return err
	}
	token, err := readToken(body, time.Now())
	if err != nil {
		return err
	}
	signed := saved{Definition: r.Definition, Token: token, MCP: &mcpGrant{Server: m.server, Client: m.client, Resource: m.resource}}
	raw, err := s.send(ctx, Request{Action: "discover", Kind: r.Kind, URL: r.URL, Bearer: token.Access})
	var c Catalog
	if err == nil {
		c, err = readCatalog(raw)
	}
	if err != nil {
		signed.revoke(ctx)
		return errors.New("the MCP server listed no tools with the sign-in")
	}
	s.mu.Lock()
	current, ok := s.records[p.id]
	if !ok || current.Revision != p.revision {
		s.mu.Unlock()
		signed.revoke(ctx)
		return ErrChanged
	}
	before := current
	grant := *cmp.Or(current.MCP, &mcpGrant{})
	grant.Server, grant.Client, grant.Resource = m.server, m.client, m.resource
	current.MCP, current.Token, current.HasSignIn = &grant, token, true
	if current.Fingerprint != c.Fingerprint {
		current.Catalog, current.Enabled = c, false
	}
	current.Revision = appdoor.ID()
	err = s.keep(p.id, &current)
	s.mu.Unlock()
	if err == nil {
		before.revoke(ctx)
	}
	return err
}
