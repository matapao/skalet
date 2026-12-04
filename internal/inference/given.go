//go:build !first

package inference

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
)

// Given is one model as an app is given it (SKALET_INFERENCE): its endpoint, by id (provider) and name, the endpoint's
// address, the model, its context where the endpoint says it, whether the runtime's maker supports the runtime on it,
// and the variable the endpoint's key is in, when it has one: never the key itself.
type Given struct {
	Provider      string `json:"provider"`
	Name          string `json:"name"`
	URL           string `json:"url"`
	Model         string `json:"model"`
	ContextTokens int    `json:"contextTokens,omitempty"`
	Supported     bool   `json:"supported"`
	KeyVariable   string `json:"keyVariable,omitempty"`
}

// GivenRuntime is one runtime's entry in SKALET_INFERENCE: its default's fields, when it has one, and the models
// allowed, of which a node picks one.
type GivenRuntime struct {
	*Given
	Allowed []Given `json:"allowed"`
}

// KeyVariable is the variable an endpoint's key is given in, beside SKALET_INFERENCE: SKALET_INFERENCE_KEY_<ID>.
func KeyVariable(endpoint string) string { return "SKALET_INFERENCE_KEY_" + strings.ToUpper(endpoint) }

// given is c as its runtime is given it; s.mu is held. ok is false for an endpoint since removed.
func (s *Store) given(runtime string, c Choice) (Given, bool) {
	i := slices.IndexFunc(s.state.Endpoints, func(e Endpoint) bool { return e.ID == c.Endpoint })
	if i < 0 {
		return Given{}, false
	}
	e := s.state.Endpoints[i]
	g := Given{Provider: e.ID, Name: e.Name, URL: e.URL, Model: c.Model, Supported: Supported(runtime, c.Model)}
	if at := slices.IndexFunc(e.Models, func(m Model) bool { return m.ID == c.Model }); at >= 0 {
		g.ContextTokens = e.Models[at].ContextTokens
	}
	if s.key(e.ID) != "" {
		g.KeyVariable = KeyVariable(e.ID)
	}
	return g, true
}

// Given is what an app's runtimes may use, for those its manifest asks for (asks), by runtime id.
func (s *Store) Given(id string, asks []string) map[string]GivenRuntime {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.givenNow(id, asks)
}

// givenNow is Given; s.mu is held.
func (s *Store) givenNow(id string, asks []string) map[string]GivenRuntime {
	out := map[string]GivenRuntime{}
	for runtime, choice := range s.state.Apps[id] {
		if !slices.Contains(asks, runtime) {
			continue
		}
		entry := GivenRuntime{Allowed: []Given{}}
		for _, c := range choice.Allowed {
			if g, ok := s.given(runtime, c); ok {
				entry.Allowed = append(entry.Allowed, g)
			}
		}
		if len(entry.Allowed) == 0 {
			continue
		}
		if choice.Default != nil {
			if d, ok := s.given(runtime, *choice.Default); ok {
				entry.Given = &d
			}
		}
		out[runtime] = entry
	}
	return out
}

// RuntimeEnv is what a runtime's turn is given of inference, for the runtimes an app's manifest asks for:
// SKALET_INFERENCE, JSON keyed by runtime id (GivenRuntime), and the key of each endpoint allowed there in its own
// variable (KeyVariable): only for the apps that ask for that runtime, and only the endpoints the owner allowed for that
// app. Nothing when the owner set nothing, and the runtimes keep their own defaults. Each endpoint's address and key are
// read together, within the lifetime of the request starting the runtime, and a plain http address is given pinned to
// where its name leads now (pinned), or not at all.
func (s *Store) RuntimeEnv(ctx context.Context, id string, asks []string) map[string]string {
	s.mu.Lock()
	given := s.givenNow(id, asks)
	keys := map[string]string{}
	for _, entry := range given {
		for _, g := range entry.Allowed {
			if g.KeyVariable != "" {
				keys[g.Provider] = s.key(g.Provider)
			}
		}
	}
	s.mu.Unlock()
	given = s.pinnedAll(ctx, given) // the name server asked with no lock held
	if len(given) == 0 {
		return nil
	}
	data, _ := json.Marshal(given)
	env := map[string]string{"SKALET_INFERENCE": string(data)}
	for _, entry := range given {
		for _, g := range entry.Allowed {
			if g.KeyVariable != "" {
				env[g.KeyVariable] = keys[g.Provider]
			}
		}
	}
	return env
}

// pinnedAll is given with every endpoint's address as a runtime is given it (pinned): an endpoint whose plain http
// name leads anywhere but this computer or a private network now is left out, with a runtime left nothing to use.
func (s *Store) pinnedAll(ctx context.Context, given map[string]GivenRuntime) map[string]GivenRuntime {
	ctx, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	addresses := map[string]string{} // an endpoint's address, pinned, or "" where it can't be
	pin := func(g Given) (Given, bool) {
		at, seen := addresses[g.URL]
		if !seen {
			at, _ = pinned(ctx, s.resolve, g.URL)
			addresses[g.URL] = at
		}
		g.URL = at
		return g, at != ""
	}
	out := map[string]GivenRuntime{}
	for runtime, entry := range given {
		kept := GivenRuntime{Allowed: []Given{}}
		for _, g := range entry.Allowed {
			if p, ok := pin(g); ok {
				kept.Allowed = append(kept.Allowed, p)
			}
		}
		if len(kept.Allowed) == 0 {
			continue
		}
		if entry.Given != nil {
			if d, ok := pin(*entry.Given); ok {
				kept.Given = &d
			}
		}
		out[runtime] = kept
	}
	return out
}
