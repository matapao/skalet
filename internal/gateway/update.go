package gateway

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"

	"skalet.app/skalet/internal/appdoor"
)

// A connection changes in place, keeping what it holds, where adding it again would start it over: an api connection
// takes a new description at the same address, and one that calls with a bearer token a new token.

// Update gives app's api connection (the owner's for "") a new description at the same address, as it was seen at
// expected: the inputs the description still has keep their values where they still fit, the token stays while its
// sign-in is described as before and the inputs it reads are kept, and whether it is on and its rules stay, but for
// tools it no longer has.
func (s *Store) Update(ctx context.Context, app, id, expected string, d Definition) (Entry, error) {
	ctx = forApp(ctx, app)
	if d.Kind != "api" || d.ID != id {
		return Entry{}, errors.New("an update gives an api connection a new description: add another kind again")
	}
	spec, err := parseSpec(d.API)
	if err != nil {
		return Entry{}, err
	}
	d.URL = spec.API.BaseURL
	if err := validate(d, ""); err != nil {
		return Entry{}, err
	}
	s.mu.Lock()
	r, ok := s.records[id]
	s.mu.Unlock()
	if !ok || r.App != app || r.Kind != "api" {
		return Entry{}, ErrUnavailable
	}
	if r.Revision != expected {
		return Entry{}, ErrChanged
	}
	if d.URL != r.URL {
		return Entry{}, errors.New("an update keeps the connection's address: add one at the new address")
	}
	raw, err := s.send(ctx, Request{Action: "discover", Kind: d.Kind, URL: d.URL, API: d.API})
	if err != nil {
		return Entry{}, err
	}
	c, err := readCatalog(raw)
	if err != nil {
		return Entry{}, err
	}
	before, err := parseSpec(r.API)
	if err != nil {
		return Entry{}, err
	}
	s.mu.Lock()
	current, ok := s.records[id]
	if !ok || current.Revision != expected {
		s.mu.Unlock()
		return Entry{}, ErrChanged
	}
	next := current
	next.API, next.Catalog = d.API, c
	next.Inputs = nil
	for name, value := range current.Inputs {
		if kept, err := spec.set(next.Inputs, map[string]string{name: value}); err == nil {
			next.Inputs = kept
		}
	}
	signedOut := next.Token != nil && !sameSignIn(before, spec, current.Inputs, next.Inputs)
	if signedOut {
		next.Token = nil
	}
	next.Filled, next.Values = spec.view(next.Inputs)
	next.HasSignIn = spec.signedIn(next.Inputs, next.Token)
	next.Rules, next.AppRules = toolsOf(current.Rules, c.Tools), toolsOf(current.AppRules, c.Tools)
	next.Revision = appdoor.ID()
	err = s.keep(id, &next)
	s.mu.Unlock()
	if err == nil && signedOut {
		current.revoke(ctx)
	}
	return next.Entry, err
}

// SetBearer gives a connection that calls with a bearer token, an MCP server or a REST endpoint, a new one, as it was
// seen at expected: an MCP server's tools are found again with it, which it must take. Whether it is on and its rules
// stay, but for tools it no longer has.
func (s *Store) SetBearer(ctx context.Context, id, expected, bearer string) (Entry, error) {
	ctx = s.reachOf(ctx, id)
	s.mu.Lock()
	r, ok := s.records[id]
	s.mu.Unlock()
	if !ok || r.Kind == "api" || r.SignIn != nil {
		return Entry{}, ErrUnavailable
	}
	if r.Revision != expected {
		return Entry{}, ErrChanged
	}
	if bearer == "" || validate(r.Definition, bearer) != nil {
		return Entry{}, errors.New("a bearer token is 1 to 4096 visible ASCII characters")
	}
	raw, err := s.send(ctx, Request{Action: "discover", Kind: r.Kind, URL: r.URL, Bearer: bearer})
	if isChallenge(err) {
		return Entry{}, errors.New("the MCP server refused the bearer token")
	}
	if err != nil {
		return Entry{}, err
	}
	c, err := readCatalog(raw)
	if err != nil {
		return Entry{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.records[id]
	if !ok || current.Revision != expected {
		return Entry{}, ErrChanged
	}
	next := current
	next.Bearer, next.Catalog, next.HasSignIn = bearer, c, true
	next.Rules, next.AppRules = toolsOf(current.Rules, c.Tools), toolsOf(current.AppRules, c.Tools)
	next.Revision = appdoor.ID()
	if err := s.keep(id, &next); err != nil {
		return Entry{}, err
	}
	return next.Entry, nil
}

// sameSignIn is whether a token got under description before, with inputs was, serves description after, with inputs
// kept: both sign in alike, and each input the sign-in reads is as it was.
func sameSignIn(before, after *apiSpec, was, kept map[string]string) bool {
	if after.Auth == nil || !reflect.DeepEqual(before.Auth, after.Auth) {
		return false
	}
	for name := range after.Auth.reads() {
		if was[name] != kept[name] {
			return false
		}
	}
	return true
}

// toolsOf is rules without those for tools not in tools.
func toolsOf(rules map[string]string, tools []Tool) map[string]string {
	kept := maps.Clone(rules)
	maps.DeleteFunc(kept, func(tool, _ string) bool {
		return !slices.ContainsFunc(tools, func(t Tool) bool { return t.Name == tool })
	})
	if len(kept) == 0 {
		return nil
	}
	return kept
}
