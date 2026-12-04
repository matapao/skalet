package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"skalet.app/skalet/internal/appdoor"
)

// dispatch sends a call: an MCP connection that signs in with the token it holds, refreshed and sent once more when
// the server refuses it, and then as not sent, the owner asked to sign in again.
func (s *Store) dispatch(ctx context.Context, r saved, req Request) (json.RawMessage, error) {
	ctx = forApp(ctx, r.App)
	if r.SignIn == nil {
		return s.send(ctx, req)
	}
	stale := ""
	for range 2 {
		token, err := s.token(ctx, r.ID, stale)
		if err != nil {
			return nil, notSent(err)
		}
		req.Bearer = token
		result, err := s.send(ctx, req)
		if _, refused := errors.AsType[*challenged](err); !refused {
			return result, err
		}
		stale = token
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return nil, notSent(errors.Join(errSignInAgain, s.signOff(r.ID, stale)))
}

// token is the access token an MCP connection's calls carry: refreshed first when it lapses within tokenEarly, or is
// stale (the server refused it), and kept sealed, a refresh token that comes in place of the one sent kept too. One
// token request at a time for each connection.
func (s *Store) token(ctx context.Context, id, stale string) (string, error) {
	lock := s.signer(id)
	lock.Lock()
	defer lock.Unlock()
	s.mu.Lock()
	r, ok := s.records[id]
	s.mu.Unlock()
	if !ok {
		return "", ErrUnavailable
	}
	held, g := r.Token, r.MCP
	if held == nil || g == nil || g.Server == nil || g.Client == nil {
		return "", errors.New("sign in to this connection in Skalet's Settings first")
	}
	now := time.Now()
	if held.Access != stale && now.Add(tokenEarly).Before(held.Until) {
		return held.Access, nil
	}
	if held.Refresh == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		return "", errors.Join(errSignInAgain, s.signOff(id, held.Access))
	}
	refreshing, cancel := context.WithTimeout(ctx, tokenTime)
	defer cancel()
	token, err := g.refresh(refreshing, held.Refresh, now)
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.records[id]
	if !ok || current.Token != held {
		return "", ErrChanged
	}
	if refused, ok := errors.AsType[refusal](err); ok && (refused.status == 400 || refused.status == 401) {
		return "", errors.Join(errSignInAgain, s.signOff(id, held.Access))
	}
	if err != nil {
		return "", err
	}
	token.Refresh = cmp.Or(token.Refresh, held.Refresh)
	current.Token = token
	if err := s.write(id, &current); err != nil {
		return "", err
	}
	return token.Access, nil
}

// refresh asks the authorization server for a token for the refresh token, for the resource the sign-in asked for.
func (g *mcpGrant) refresh(ctx context.Context, refresh string, now time.Time) (*apiToken, error) {
	body, err := g.Client.post(ctx, g.Server.Token, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "resource": {g.Resource}})
	if err != nil {
		return nil, err
	}
	return readToken(body, now)
}

// signOff drops the token an MCP connection holds while it is still access, which its server or provider no longer
// takes: Settings then ask the owner to sign in again. The caller holds s.mu.
func (s *Store) signOff(id, access string) error {
	current, ok := s.records[id]
	if !ok || current.Token == nil || current.Token.Access != access {
		return nil
	}
	current.Token, current.HasSignIn = nil, false
	return s.write(id, &current)
}

// revokeMCP tells the authorization server that the token an MCP connection held is no longer wanted (RFC 7009), where
// it has a revocation endpoint; one that doesn't answer leaves the token to lapse.
func (r *saved) revokeMCP(ctx context.Context) {
	g := r.MCP
	if r.Token == nil || g == nil || g.Server == nil || g.Client == nil || g.Server.Revocation == "" {
		return
	}
	token, hint := r.Token.Refresh, "refresh_token"
	if token == "" {
		token, hint = r.Token.Access, "access_token"
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tokenTime)
	defer cancel()
	_, _ = g.Client.post(ctx, g.Server.Revocation, url.Values{"token": {token}, "token_type_hint": {hint}})
}

// maxClientID bounds a client's ID at a provider: far past the tens of characters providers give.
const maxClientID = 512

// SetClient keeps the owner's own client at an MCP connection's provider, as they saw the connection at expected: its
// ID ("" for none, and Skalet registers its own), its secret (nil keeps the one held for the same ID), and the host
// the provider sends the browser back to, 127.0.0.1 or localhost. Another client ends the sign-in held, revoked.
func (s *Store) SetClient(ctx context.Context, id, expected, clientID string, secret *string, host string) (Entry, error) {
	ctx = s.reachOf(ctx, id)
	if host != "127.0.0.1" && host != "localhost" || len(clientID) > maxClientID || strings.ContainsFunc(clientID, func(r rune) bool { return r < 32 || r == 127 }) ||
		secret != nil && !wellFormed(*secret) {
		return Entry{}, errors.New("a client is its ID, its secret if it has one, and a redirect host of 127.0.0.1 or localhost")
	}
	s.mu.Lock()
	r, ok := s.records[id]
	if !ok || r.SignIn == nil {
		s.mu.Unlock()
		return Entry{}, ErrUnavailable
	}
	if r.Revision != expected {
		s.mu.Unlock()
		return Entry{}, ErrChanged
	}
	before := r
	grant := *cmp.Or(r.MCP, &mcpGrant{})
	next := ""
	switch {
	case clientID == "":
	case secret != nil:
		next = *secret
	case clientID == r.SignIn.ClientID:
		next = grant.Secret
	}
	signedOut := r.Token != nil && (clientID != r.SignIn.ClientID || next != grant.Secret)
	grant.Secret = next
	r.MCP, r.SignIn = &grant, &MCPSignIn{ClientID: clientID, HasSecret: next != "", RedirectHost: host}
	if signedOut {
		r.Token, r.HasSignIn = nil, false
	}
	r.Revision = appdoor.ID()
	err := s.keep(id, &r)
	s.mu.Unlock()
	if err == nil && signedOut {
		before.revoke(ctx)
	}
	return r.Entry, err
}

// signsIn is whether an MCP server's discovery asked for a sign-in the owner gave no bearer token for: the connection
// is then added without tools, which its sign-in lists.
func signsIn(d Definition, bearer string, err error) bool {
	return bearer == "" && (d.Kind == "http" || d.Kind == "sse") && isChallenge(err)
}

// isChallenge is whether err is an MCP server's 401.
func isChallenge(err error) bool {
	_, asked := errors.AsType[*challenged](err)
	return asked
}

// carried is what an MCP connection that signs in keeps of the one of its id that it replaces, at the same server: the
// owner's own client and the client Skalet registered, but no sign-in.
func (s *Store) carried(d Definition) (*MCPSignIn, *mcpGrant) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prior, ok := s.records[d.ID]
	if !ok || prior.SignIn == nil || prior.Kind != d.Kind || prior.URL != d.URL {
		return &MCPSignIn{RedirectHost: "127.0.0.1"}, nil
	}
	view := *prior.SignIn
	if prior.MCP == nil {
		return &view, nil
	}
	return &view, &mcpGrant{Secret: prior.MCP.Secret, Registered: prior.MCP.Registered}
}

// keptMCP is whether a record read from disk holds only what Skalet writes of an MCP connection's sign-in: none for
// one that doesn't sign in, and for one that does, no bearer token, a token only with where it was got, and addresses
// Skalet reaches.
func (r *saved) keptMCP() bool {
	if r.SignIn == nil {
		return r.Token == nil && r.MCP == nil
	}
	g := cmp.Or(r.MCP, &mcpGrant{})
	host := r.SignIn.RedirectHost
	if r.Bearer != "" || r.Kind != "http" && r.Kind != "sse" || host != "127.0.0.1" && host != "localhost" || r.SignIn.HasSecret != (g.Secret != "") {
		return false
	}
	if t := r.Token; t != nil && (!wellFormed(t.Access) || t.Refresh != "" && !wellFormed(t.Refresh) || g.Server == nil || g.Client == nil) {
		return false
	}
	if g.Server != nil {
		for _, address := range g.Server.addresses() {
			if address != "" && fixed(address) == nil {
				return false
			}
		}
	}
	return true
}
