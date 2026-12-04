package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// The limits of a sign-in in the browser (grant code), each with its reason.
const (
	// signInTime is how long a sign-in the owner began waits for the provider to send them back: the provider's own
	// sign-in, a second factor and its consent fit in ten minutes, and the sign-in's state is no use after.
	signInTime = 10 * time.Minute
	// signInsAtOnce bounds the sign-ins waiting at once: the owner begins one for a connector at a time, and a few at
	// once is every owner's; past it, each would be a state kept for nothing.
	signInsAtOnce = 8
	// callbackRead bounds the read of a request's headers on a sign-in's own loopback listener: the browser sends them
	// at once.
	callbackRead = 10 * time.Second
)

// signIn is a sign-in the owner began: its state, its PKCE verifier, where the provider sends the browser back, and
// the loopback listener there when the provider wants its own port; mcp is an MCP connection's.
type signIn struct {
	id, revision, state, verifier, redirect string
	listener                                *loopback
	mcp                                     *pendingMCP
	timer                                   *time.Timer
}

// loopback is a sign-in's own listener: its server, and the sockets it serves on, which it closes itself, served yet
// or not.
type loopback struct {
	server  *http.Server
	sockets []net.Listener
}

func (l *loopback) close() {
	for _, socket := range l.sockets {
		_ = socket.Close()
	}
	_ = l.server.Close()
}

// SignIn begins the owner's sign-in to a connection in the browser (grant code, PKCE S256), as they saw it at
// expected: the answer is the provider's page to open. The provider sends the browser back to callback (the
// launcher's; for an MCP connection, at the host its owner chose), or, when an api connector's provider wants a
// loopback port of its own (redirectPort), to a listener there that serves this one sign-in's /callback alone: on
// 127.0.0.1, or for localhost (redirectHost) on 127.0.0.1 and ::1, either one enough.
func (s *Store) SignIn(ctx context.Context, id, expected, callback string) (string, error) {
	ctx = s.reachOf(ctx, id)
	s.mu.Lock()
	r, ok := s.records[id]
	s.mu.Unlock()
	if !ok || r.Kind != "api" && r.SignIn == nil {
		return "", ErrUnavailable
	}
	if r.Revision != expected {
		return "", ErrChanged
	}
	if r.SignIn != nil {
		return s.signInMCP(ctx, r, callback)
	}
	spec, err := parseSpec(r.API)
	if err != nil {
		return "", err
	}
	a := spec.Auth
	if a == nil || a.Grant != "code" {
		return "", errors.New("this connector has no sign-in in the browser")
	}
	query := url.Values{}
	for key, template := range a.AuthParams {
		value, err := spec.expand(template, r.Inputs)
		if err != nil {
			return "", err
		}
		query.Set(key, value)
	}
	client, err := spec.expand(a.ClientID, r.Inputs)
	if err != nil {
		return "", err
	}
	p := &signIn{id: id, revision: r.Revision, state: rand.Text(), verifier: rand.Text() + rand.Text(), redirect: callback}
	s.mu.Lock()
	s.endSignIns(id)
	s.mu.Unlock()
	if a.RedirectPort != 0 {
		host, addresses := a.redirect()
		if p.listener, err = s.listen(ctx, a.RedirectPort, addresses); err != nil {
			return "", fmt.Errorf("port %d on %s, where this API sends its sign-in back, is in use", a.RedirectPort, strings.Join(addresses, " and "))
		}
		p.redirect = "http://" + net.JoinHostPort(host, strconv.Itoa(a.RedirectPort)) + "/callback"
	}
	challenge := sha256.Sum256([]byte(p.verifier))
	query.Set("response_type", "code")
	query.Set("client_id", client)
	query.Set("redirect_uri", p.redirect)
	query.Set("state", p.state)
	query.Set("code_challenge", base64.RawURLEncoding.EncodeToString(challenge[:]))
	query.Set("code_challenge_method", "S256")
	if len(a.Scopes) > 0 {
		query.Set("scope", strings.Join(a.Scopes, " "))
	}
	if err := s.await(p); err != nil {
		return "", err
	}
	return a.AuthorizationURL + "?" + query.Encode(), nil
}

// await keeps a sign-in waiting for the provider to send the browser back, signInTime at most, in place of any other
// of its connection's.
func (s *Store) await(p *signIn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endSignIns(p.id)
	if len(s.signIns) >= signInsAtOnce {
		p.close()
		return errors.New("too many sign-ins are waiting: finish one, or wait ten minutes")
	}
	s.signIns = append(s.signIns, p)
	delete(s.signInEnds, p.id) // what came of the last one is past
	p.timer = time.AfterFunc(signInTime, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if i := slices.Index(s.signIns, p); i >= 0 {
			s.signIns = slices.Delete(s.signIns, i, i+1)
			s.signInEnds[p.id] = "The sign-in wasn't finished within ten minutes: begin it again."
			p.close()
		}
	})
	return nil
}

// endSignIns ends the sign-ins waiting for id, or every one for "". The caller holds s.mu.
func (s *Store) endSignIns(id string) {
	s.signIns = slices.DeleteFunc(s.signIns, func(p *signIn) bool {
		if id != "" && p.id != id {
			return false
		}
		p.close()
		return true
	})
}

func (p *signIn) close() {
	if p.timer != nil {
		p.timer.Stop()
	}
	if p.listener != nil {
		p.listener.close()
	}
}

// release closes a sign-in's loopback listener once the answer to its one request has gone.
func (p *signIn) release(ctx context.Context) {
	if p.listener == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callbackRead)
		defer cancel()
		for _, socket := range p.listener.sockets {
			_ = socket.Close()
		}
		_ = p.listener.server.Shutdown(ctx)
	}()
}

// listen is a sign-in's own listener, on loopback addresses alone (each one it can bind, one at least), serving GET
// /callback to a request that names it as its Host.
func (s *Store) listen(ctx context.Context, port int, addresses []string) (*loopback, error) {
	l := &loopback{}
	for _, address := range addresses {
		network := "tcp4"
		if strings.Contains(address, ":") {
			network = "tcp6"
		}
		if socket, err := (&net.ListenConfig{}).Listen(ctx, network, net.JoinHostPort(address, strconv.Itoa(port))); err == nil {
			l.sockets = append(l.sockets, socket)
		}
	}
	if len(l.sockets) == 0 {
		return nil, errors.New("no loopback address took the port")
	}
	l.server = &http.Server{ReadHeaderTimeout: callbackRead, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		web.Secure(w)
		if err := web.CheckHost(r, port, []string{"127.0.0.1", "localhost"}); err != nil {
			web.ReplyError(w, err)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}
		s.Callback(w, r)
	})}
	for _, socket := range l.sockets {
		go func() { _ = l.server.Serve(socket) }()
	}
	return l, nil
}

// claim is the sign-in waiting with state, compared in constant time, which it ends: a state is good once.
func (s *Store) claim(state string) *signIn {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, p := range s.signIns {
		if owner.Equal(p.state, state) {
			s.signIns = slices.Delete(s.signIns, i, i+1)
			s.finishing[p.id] = true
			p.timer.Stop()
			return p
		}
	}
	return nil
}

// Callback is where a provider sends the owner's browser back once they signed in (grant code): the launcher's route,
// or a sign-in's own loopback listener. Its state finds the sign-in, which ends whatever came of it, and its code is
// exchanged at the provider's token endpoint with the sign-in's PKCE verifier.
func (s *Store) Callback(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	query := map[string]any{}
	for key, list := range values {
		query[key] = list[0]
		if len(list) != 1 {
			query[key] = nil
		}
	}
	if schemas.Check("connector-api-callback", query) != nil {
		page(w, http.StatusBadRequest, "This is no sign-in Skalet began.")
		return
	}
	p := s.claim(values.Get("state"))
	if p == nil {
		page(w, http.StatusBadRequest, "This sign-in has ended, or Skalet never began it. Sign in again from Skalet's Settings.")
		return
	}
	defer p.release(r.Context())
	ended := "The sign-in was not completed."
	defer func() { s.signInEnded(p.id, ended) }()
	ctx := s.reachOf(r.Context(), p.id)
	if p.mcp != nil {
		if err := p.mcp.issuer(values); err != nil {
			ended = "Skalet did not complete the sign-in: " + err.Error() + "."
			page(w, http.StatusBadRequest, ended+" Sign in again.")
			return
		}
	}
	if values.Get("error") != "" || values.Get("code") == "" {
		ended = providerRefusal(values.Get("error"))
		page(w, http.StatusBadRequest, ended+" Sign in again.")
		return
	}
	if err := s.finish(ctx, p, values.Get("code")); err != nil {
		ended = "Skalet could not complete the sign-in: " + err.Error() + "."
		page(w, http.StatusBadGateway, ended)
		return
	}
	ended = ""
	page(w, http.StatusOK, "Signed in. You can close this tab.")
}

// finish exchanges a sign-in's code for its token, kept sealed: the connector gets a new revision, and a token it held
// before is revoked where the description says how.
func (s *Store) finish(ctx context.Context, p *signIn, code string) error {
	if p.mcp != nil {
		return s.finishMCP(ctx, p, code)
	}
	s.mu.Lock()
	r, ok := s.records[p.id]
	s.mu.Unlock()
	if !ok || r.Revision != p.revision {
		return ErrChanged
	}
	spec, err := parseSpec(r.API)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, tokenTime)
	defer cancel()
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {p.redirect}, "code_verifier": {p.verifier}}
	token, err := spec.grant(ctx, r.Inputs, form, time.Now())
	if err != nil {
		return err
	}
	s.mu.Lock()
	current, ok := s.records[p.id]
	if !ok || current.Revision != p.revision {
		s.mu.Unlock()
		return ErrChanged
	}
	before := current
	current.Token, current.HasSignIn, current.Revision = token, true, appdoor.ID()
	err = s.keep(p.id, &current)
	s.mu.Unlock()
	if err == nil {
		before.revoke(ctx)
	}
	return err
}

// page is the callback's answer: a line for the owner, and nothing else.
func page(w http.ResponseWriter, status int, message string) {
	web.Secure(w)
	w.Header().Set("content-type", "text/html; charset=utf-8")
	w.Header().Set("cache-control", "no-store")
	w.Header().Set("content-security-policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `<!doctype html><html lang="en"><meta charset="utf-8"><title>Skalet</title><p>`+html.EscapeString(message)+"</p></html>")
}
