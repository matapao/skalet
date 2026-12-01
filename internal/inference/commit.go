//go:build !first

package inference

import (
	"context"
	"net/http"

	"skalet.app/skalet/internal/web"
)

// snapshot is one revision of an endpoint's configuration, as one check uses it: the endpoint, its key, read together,
// and the revision they are.
type snapshot struct {
	e   Endpoint
	key string
	rev uint64
}

// snapshotOf is endpoint id's configuration as it is now; s.mu is held.
func (s *Store) snapshotOf(id string) (snapshot, error) {
	i, err := s.at(id)
	if err != nil {
		return snapshot{}, err
	}
	return snapshot{e: s.state.Endpoints[i], key: s.key(id), rev: s.revs[id]}, nil
}

// errChanged refuses a change made from a revision another change has since replaced.
var errChanged = web.Fail(http.StatusConflict, "The endpoint changed while it was being checked: look at it again, "+
	"and change it then.")

// Change renames an endpoint, moves it, or replaces or removes its key, and checks it again: the new configuration is
// checked as it will be (its address with its key, never one with the other's), and kept whole, the key and the state
// together, only when no other change came first.
func (s *Store) Change(ctx context.Context, id string, data []byte) (Endpoint, error) {
	in, err := readInput(data, false)
	if err != nil {
		return Endpoint{}, err
	}
	s.mu.Lock()
	was, err := s.snapshotOf(id)
	s.mu.Unlock()
	if err != nil {
		return Endpoint{}, err
	}
	next := was
	if in.Name != nil {
		next.e.Name = *in.Name
	}
	if in.URL != nil {
		if next.e.URL, err = endpointURL(*in.URL); err != nil {
			return Endpoint{}, err
		}
		if err := checkScheme(ctx, next.e.URL); err != nil {
			return Endpoint{}, err
		}
	}
	if in.Key != nil {
		next.key = *in.Key
	}
	next.e = s.checked(ctx, next.e, next.key)
	s.mu.Lock()
	defer s.mu.Unlock()
	i, err := s.at(id)
	if err != nil {
		return Endpoint{}, err
	}
	if s.revs[id] != was.rev {
		return Endpoint{}, errChanged
	}
	if next.key != was.key {
		if err := s.setKey(id, next.key); err != nil {
			return Endpoint{}, err
		}
	}
	before := s.state.Endpoints[i]
	s.state.Endpoints[i] = next.e
	if err := s.save(); err != nil {
		s.state.Endpoints[i] = before
		if next.key != was.key {
			_ = s.setKey(id, was.key)
		}
		return Endpoint{}, err
	}
	s.revs[id]++
	next.e.Key = next.key != ""
	return next.e, nil
}

// Recheck asks an endpoint again what it speaks and its models, as the owner asks: its configuration as it is now,
// address and key together. What it finds is kept only if the endpoint wasn't changed meanwhile; else the endpoint is
// as that change left it, checked with its own configuration.
func (s *Store) Recheck(ctx context.Context, id string) (Endpoint, error) {
	s.mu.Lock()
	was, err := s.snapshotOf(id)
	s.mu.Unlock()
	if err != nil {
		return Endpoint{}, err
	}
	found := s.checked(ctx, was.e, was.key)
	s.mu.Lock()
	defer s.mu.Unlock()
	i, err := s.at(id)
	if err != nil {
		return Endpoint{}, err
	}
	if s.revs[id] != was.rev {
		now := s.state.Endpoints[i]
		now.Key = s.key(id) != ""
		return now, nil
	}
	before := s.state.Endpoints[i]
	s.state.Endpoints[i] = found
	if err := s.save(); err != nil {
		s.state.Endpoints[i] = before
		return Endpoint{}, err
	}
	found.Key = was.key != ""
	return found, nil
}
