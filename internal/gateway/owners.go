package gateway

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"

	"skalet.app/skalet/internal/appdoor"
)

// A connection is the owner's, added in Skalet's Settings, or an app's, added by its page (an app whose manifest asks
// for connections, which the owner granted by installing it). An app sees and changes its own connections alone, and
// they are its alone to use, with Skalet's own turns; the owner's are every app's. The owner sees and controls every
// connection, and their word is a floor: an app's rule for a tool only tightens the owner's (Entry.Rule), and an app's
// connection the owner turned off stays off until they turn it on.

// appConnections bounds one app's connections, so one app leaves room in the catalog (catalogConnections) for the
// owner's and other apps': as many accounts with providers as an app that arranges a whole office keeps.
const appConnections = 32

var (
	ErrTaken    = errors.New("another connection has this id: choose another")
	ErrOwnerOff = errors.New("the owner turned this connection off, and only they turn it on")
	// validApp is an app's id, as its manifest gives it (schemas/app.v0).
	validApp = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
)

// UsableBy says whether app's calls and turns may use the connection: the owner's are every app's, an app's its own,
// and Skalet's own ("") use every one.
func (e Entry) UsableBy(app string) bool {
	return app == "" || e.App == "" || e.App == app
}

// admits says why app may not add a connection of id, or nil: another's has it, the catalog is full, or app has as
// many as it may. The caller holds s.mu.
func (s *Store) admits(app, id string) error {
	if before, ok := s.records[id]; ok {
		if before.App != app {
			return ErrTaken
		}
		return nil // app's own, updated
	}
	if len(s.records) >= catalogConnections {
		return errors.New("the connector catalog is full")
	}
	mine := 0
	for _, r := range s.records {
		if r.App == app {
			mine++
		}
	}
	if app != "" && mine >= appConnections {
		return errors.New("this app has as many connections as an app may: remove one first")
	}
	return nil
}

// Owned is app's own connections, enabled or not, as List gives them.
func (s *Store) Owned(app string) []Entry {
	return slices.DeleteFunc(s.List(false), func(e Entry) bool { return e.App != app })
}

// OwnedBy says whether connection id is app's own.
func (s *Store) OwnedBy(app, id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[id]
	return ok && r.App == app
}

// SwitchFor turns app's own connection on or off, as app saw it at expected: one the owner turned off stays off.
func (s *Store) SwitchFor(app, id, expected string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[id]
	if !ok || r.App != app || app == "" {
		return ErrUnavailable
	}
	if r.Revision != expected {
		return ErrChanged
	}
	if on && r.OwnerOff {
		return ErrOwnerOff
	}
	r.Enabled, r.Revision = on, appdoor.ID()
	return s.keep(id, &r)
}

// SetAppRules are app's own rules for tools of its connection, as app saw it at expected, each only tightening the
// owner's: rules names tools, and def, when given, is the app's rule for every tool it names none for, those its server
// adds later too. Like the owner's, they change no revision and stop no call.
func (s *Store) SetAppRules(app, id, expected string, rules map[string]string, def string) error {
	valid := func(rule string) bool { return rule == RuleOn || rule == RuleAsk || rule == RuleOff }
	if def != "" && !valid(def) || slices.ContainsFunc(slices.Collect(maps.Values(rules)), func(rule string) bool { return !valid(rule) }) {
		return errors.New("a tool's rule is on, ask or off")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[id]
	if !ok || r.App != app || app == "" {
		return ErrUnavailable
	}
	for tool := range rules {
		if !slices.ContainsFunc(r.Tools, func(t Tool) bool { return t.Name == tool }) {
			return ErrUnavailable
		}
	}
	if r.Revision != expected {
		return ErrChanged
	}
	if def != "" {
		r.AppDefault = def
	}
	if r.AppDefault == RuleOn {
		r.AppDefault = ""
	}
	next := maps.Clone(r.AppRules)
	if next == nil {
		next = map[string]string{}
	}
	maps.Copy(next, rules)
	maps.DeleteFunc(next, func(_, rule string) bool { return rule == cmp.Or(r.AppDefault, RuleOn) })
	if len(next) == 0 {
		next = nil
	}
	r.AppRules = next
	return s.write(id, &r)
}

// Forget removes every connection of app's, a removed app's, now, and then tells each provider the token it held is no
// longer wanted, where its description says how, each within its own time: the caller doesn't wait on providers. It
// answers the first removal that failed; the rest go on.
func (s *Store) Forget(ctx context.Context, app string) error {
	var failed error
	var gone []*saved
	for _, e := range s.Owned(app) {
		r, err := s.change(e.ID, e.Revision, false, true)
		if err != nil && failed == nil {
			failed = err
		}
		if r != nil {
			gone = append(gone, r)
		}
	}
	for _, r := range gone {
		go r.revoke(context.WithoutCancel(ctx))
	}
	return failed
}
