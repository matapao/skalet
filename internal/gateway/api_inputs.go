package gateway

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"skalet.app/skalet/internal/appdoor"
)

// reads are the inputs an api connector's auth reads: a change to one is another sign-in.
func (a *apiAuth) reads() map[string]bool {
	names := map[string]bool{a.ClientSecret: true, a.RefreshToken: true}
	templates := []string{a.Value, a.ClientID}
	for _, set := range []map[string]string{a.AuthParams, a.TokenParams, a.TokenHeaders, a.TokenBody} {
		templates = append(templates, slices.Collect(maps.Values(set))...)
	}
	for _, t := range templates {
		for _, m := range placeholder.FindAllStringSubmatch(t, -1) {
			names[m[1]] = true
		}
	}
	delete(names, "")
	return names
}

// signedIn is whether an api connector's calls can carry their credential: its value made, its token held, or the
// inputs its grant reads filled in. A browser sign-in is signed in once it holds a token.
func (s *apiSpec) signedIn(inputs map[string]string, token *apiToken) bool {
	a := s.Auth
	switch {
	case a == nil:
		return false
	case token != nil:
		return true
	case a.Value != "":
		_, err := s.expand(a.Value, inputs)
		return err == nil
	case a.Grant == "code":
		return false
	}
	for name := range a.reads() {
		if inputs[name] == "" {
			return false
		}
	}
	return true
}

// plain are the values of the inputs that aren't secret.
func (s *apiSpec) plain(inputs map[string]string) map[string]string {
	out := map[string]string{}
	for name, value := range inputs {
		if in := s.input(name); in != nil && !in.Secret {
			out[name] = value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// kept is whether a record read from disk holds only what Skalet writes: values for its description's inputs, and a
// well-formed token.
func (r *saved) kept() bool {
	if r.Kind != "api" {
		return r.Inputs == nil && r.keptMCP()
	}
	if r.SignIn != nil || r.MCP != nil {
		return false
	}
	spec, err := parseSpec(r.API)
	if err != nil || r.Token != nil && (!wellFormed(r.Token.Access) || r.Token.Refresh != "" && !wellFormed(r.Token.Refresh)) {
		return false
	}
	for name, value := range r.Inputs {
		if spec.input(name) == nil || value == "" || len(value) > inputMax {
			return false
		}
	}
	return true
}

// SetInputs keeps the owner's values for an api connector's inputs, as they saw it at expected: each input named is set,
// to nothing when empty, held to its pattern; one not named keeps its value. The connector gets a new revision, and a
// change to an input its auth reads ends the sign-in it had.
func (s *Store) SetInputs(ctx context.Context, id, expected string, values map[string]string) (Entry, error) {
	ctx = s.reachOf(ctx, id)
	s.mu.Lock()
	r, ok := s.records[id]
	if !ok || r.Kind != "api" {
		s.mu.Unlock()
		return Entry{}, ErrUnavailable
	}
	if r.Revision != expected {
		s.mu.Unlock()
		return Entry{}, ErrChanged
	}
	before := r
	spec, err := parseSpec(r.API)
	if err != nil {
		s.mu.Unlock()
		return Entry{}, err
	}
	if r.Inputs, err = spec.set(r.Inputs, values); err != nil {
		s.mu.Unlock()
		return Entry{}, err
	}
	signedOut := false
	if spec.Auth != nil && r.Token != nil {
		for name := range spec.Auth.reads() {
			signedOut = signedOut || before.Inputs[name] != r.Inputs[name]
		}
	}
	if signedOut {
		r.Token = nil
	}
	r.Filled, r.Values = spec.view(r.Inputs)
	r.HasSignIn = spec.signedIn(r.Inputs, r.Token)
	r.Revision = appdoor.ID()
	err = s.keep(id, &r)
	s.mu.Unlock()
	if err == nil && signedOut {
		before.revoke(ctx)
	}
	return r.Entry, err
}

// set are the inputs with values, each held to its input.
func (s *apiSpec) set(inputs, values map[string]string) (map[string]string, error) {
	next := maps.Clone(inputs)
	if next == nil {
		next = map[string]string{}
	}
	for name, value := range values {
		in := s.input(name)
		if in == nil {
			return nil, fmt.Errorf("this connector has no input %s", name)
		}
		if value == "" {
			delete(next, name)
			continue
		}
		pattern, err := regexp.Compile(whole(in.Pattern))
		if err != nil || len(value) > inputMax || strings.ContainsFunc(value, func(r rune) bool { return r < 32 || r == 127 }) || !pattern.MatchString(value) {
			return nil, fmt.Errorf("%s is not in the form this connector takes", in.Label)
		}
		next[name] = value
	}
	return next, nil
}

// view is what an Entry shows of the inputs: the names of those filled in, and the values of those that aren't secret.
func (s *apiSpec) view(inputs map[string]string) ([]string, map[string]string) {
	filled := slices.Sorted(maps.Keys(inputs))
	if len(filled) == 0 {
		filled = nil
	}
	return filled, s.plain(inputs)
}

// SignOut ends a connection's sign-in (an api connector's, or an MCP server's), as the owner saw it at expected: the
// token it held goes, revoked where the provider says how, and the connection gets a new revision.
func (s *Store) SignOut(ctx context.Context, id, expected string) error {
	ctx = s.reachOf(ctx, id)
	s.mu.Lock()
	r, ok := s.records[id]
	if !ok || r.Kind != "api" && r.SignIn == nil {
		s.mu.Unlock()
		return ErrUnavailable
	}
	if r.Revision != expected {
		s.mu.Unlock()
		return ErrChanged
	}
	before := r
	r.Token, r.HasSignIn = nil, false
	if r.Kind == "api" {
		spec, err := parseSpec(r.API)
		if err != nil {
			s.mu.Unlock()
			return err
		}
		r.HasSignIn = spec.signedIn(r.Inputs, nil)
	}
	r.Revision = appdoor.ID()
	err := s.keep(id, &r)
	s.mu.Unlock()
	if err == nil {
		before.revoke(ctx)
	}
	return err
}

// APIForm is what the owner's Settings show of an api connector: its description's name, words and documentation,
// where the owner makes their own client at the provider, its inputs as fields (a secret one never with its value), and
// whether it signs in in the browser.
type APIForm struct {
	Name, Description, Docs, ClientPage string
	Browser                             bool
	Inputs                              []APIField
}

// APIField is one of an api connector's inputs, as the owner fills it in: Value is a plain input's alone.
type APIField struct {
	Name, Label, Hint, Example, Pattern, Value string
	Secret, Filled                             bool
}

// Form is an api connector's, for the owner's Settings; nil for any other connector.
func (e Entry) Form() *APIForm {
	if e.Kind != "api" {
		return nil
	}
	spec, err := parseSpec(e.API)
	if err != nil {
		return nil
	}
	f := &APIForm{Name: spec.Name, Description: spec.Description, Docs: spec.API.Docs}
	if spec.Auth != nil {
		f.ClientPage, f.Browser = spec.Auth.ClientPage, spec.Auth.Grant == "code"
	}
	for _, in := range spec.Inputs {
		f.Inputs = append(f.Inputs, APIField{Name: in.Name, Label: in.Label, Hint: in.Hint, Example: in.Example, Pattern: in.Pattern,
			Value: e.Values[in.Name], Secret: in.Secret, Filled: slices.Contains(e.Filled, in.Name)})
	}
	return f
}
