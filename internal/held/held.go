// Package held keeps the connector calls an owner's rule holds for the person. A call is on disk from the moment it
// is held, goes at most once, and only when the person approves it: the attempt is recorded before the call leaves,
// and only an outcome removes it. A restart that finds an attempt still recorded cannot know whether the call arrived,
// so the call becomes uncertain, and nothing sends it again: the person says whether it arrived.
package held

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/files"
	"skalet.app/skalet/internal/paths"
)

// Status is where a held call is. Pending waits for the person; Sending has an attempt that has not come back. The
// others are ends, except Uncertain, which ends when the person says whether the call arrived.
type Status string

const (
	Pending   Status = "pending"
	Declined  Status = "declined"
	Sending   Status = "sending"
	Sent      Status = "sent"
	NotSent   Status = "not-sent"
	Uncertain Status = "uncertain"
)

// Outcome is what came of an attempt: certainly never left, arrived with an answer, or nobody knows.
type Outcome int

const (
	Refused Outcome = iota
	Answered
	Unknown
)

const (
	// MaxArguments is the gateway's own limit on a call's arguments: a larger call could never be sent.
	MaxArguments = 1 << 20
	// MaxResult is the gateway's limit on a reply it releases (appdoor.MaxPacket): what came back is kept whole.
	MaxResult = 4 << 20
	// maxPendingApp keeps an agent that calls in a loop from filling the disk: the person reviews each call anyway,
	// and more than this waiting is a runaway, not work.
	maxPendingApp = 64
	// maxKeptApp is how many finished calls an app keeps to show what came of them; the oldest go first.
	maxKeptApp = 256
)

var (
	ErrUnknown = errors.New("no such held call")
	ErrDecided = errors.New("this call was already decided")
	ErrFull    = errors.New("too many calls are waiting for the person")
	ErrSettled = errors.New("nothing about this call is uncertain")
	ErrInvalid = errors.New("invalid held call")
	validID    = regexp.MustCompile(`^[A-Z2-7]{26}$`)
	// validKey bounds the key an app names a call by (which two tabs preparing the same call share) to 128 characters,
	// as long as any id an app would make.
	validKey = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
)

// Call is one held connector call: what it sends, for which app and folder, and what became of it.
type Call struct {
	ID        string `json:"id"`
	App       string `json:"app"`
	Folder    string `json:"folder,omitempty"`
	Tool      string `json:"tool"`
	Connector string `json:"connector"`
	Name      string `json:"name"`
	Revision  string `json:"revision"`
	// Arguments are the call as it was asked for; Sent, when the approval gave them, what went instead.
	Arguments json.RawMessage `json:"arguments"`
	Sent      json.RawMessage `json:"sent,omitempty"`
	// Key is the app's own name for the call: holding it again under the same key is the same call.
	Key string `json:"key,omitempty"`
	// Owner says only the owner decides the call, in Skalet: their own rule for its tool asks first.
	Owner     bool       `json:"owner,omitempty"`
	Status    Status     `json:"status"`
	HeldAt    time.Time  `json:"heldAt"`
	DecidedAt *time.Time `json:"decidedAt,omitempty"`
	EndedAt   *time.Time `json:"endedAt,omitempty"`
	// Result is the connector's reply to a call that was sent and answered.
	Result json.RawMessage `json:"result,omitempty"`
	// Attempt names the attempt that is out, so only its own outcome closes it.
	Attempt string `json:"attempt,omitempty"`
	// Settled says the person, not an answer, ended an uncertain call.
	Settled bool `json:"settled,omitempty"`
}

func (c Call) finished() bool { return c.Status == Declined || c.Status == Sent || c.Status == NotSent }

// Store keeps the held calls, one file each, in a folder of Skalet's own.
type Store struct {
	mu    sync.Mutex
	dir   string
	calls map[string]*Call
	// changed is closed, and replaced, at every change: what Wait watches.
	changed chan struct{}
	// forgotten are the calls Forget found out, which their outcomes remove.
	forgotten map[string]bool
}

// Open reads the held calls in dir. Any attempt still recorded is uncertain from now on, and written so before the
// store answers anything. An unreadable record stops Open: a store that lost one could send it twice.
func Open(dir string) (*Store, error) {
	if err := paths.Private(dir); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, calls: map[string]*Call{}, changed: make(chan struct{})}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !validID.MatchString(id) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name())) // #nosec G304 -- a validated id in Skalet's own folder.
		var c Call
		if err != nil || json.Unmarshal(raw, &c) != nil || c.ID != id {
			return nil, errors.New("a held call could not be read: " + id)
		}
		if c.Status == Sending {
			c.Status, c.Attempt = Uncertain, ""
			if err := s.write(&c); err != nil {
				return nil, err
			}
		}
		s.calls[id] = &c
	}
	return s, nil
}

// write saves c. Its callers hold s.mu until they have changed c in memory too, so a waiter woken here sees it.
func (s *Store) write(c *Call) error {
	if err := files.WriteJSON(filepath.Join(s.dir, c.ID+".json"), c); err != nil {
		return err
	}
	s.wake()
	return nil
}

// wake tells Wait something changed. The caller holds s.mu.
func (s *Store) wake() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// Wait is call id once its decision has an outcome (declined, sent, not sent or uncertain), or as it is when ctx ends
// first, with ctx's error.
func (s *Store) Wait(ctx context.Context, id string) (Call, error) {
	for {
		s.mu.Lock()
		held, ok := s.calls[id]
		changed := s.changed
		var now Call
		if ok {
			now = *held
		}
		s.mu.Unlock()
		if !ok {
			return Call{}, ErrUnknown
		}
		if now.Status != Pending && now.Status != Sending {
			return now, nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return now, ctx.Err()
		}
	}
}

// Hold keeps c, pending, and returns it with its id. Nothing is sent. A call held again under the app's same key is
// the one already held, whatever became of it.
func (s *Store) Hold(c Call, now time.Time) (Call, error) {
	if c.App == "" || c.Tool == "" || !object(c.Arguments) || (c.Key != "" && !validKey.MatchString(c.Key)) {
		return Call{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	waiting := 0
	for _, other := range s.calls {
		if c.Key != "" && other.App == c.App && other.Key == c.Key {
			return *other, nil
		}
		if other.App == c.App && other.Status == Pending {
			waiting++
		}
	}
	if waiting >= maxPendingApp {
		return Call{}, ErrFull
	}
	c.ID, c.Status, c.HeldAt = rand.Text(), Pending, now.UTC()
	c.Sent, c.DecidedAt, c.EndedAt, c.Result, c.Attempt, c.Settled = nil, nil, nil, nil, "", false
	if err := s.write(&c); err != nil {
		return Call{}, err
	}
	s.calls[c.ID] = &c
	return c, nil
}

// List is app's held calls, or every app's when app is "", for folder alone when folder is given, oldest first.
func (s *Store) List(app, folder string) []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []Call{}
	for _, c := range s.calls {
		if (app == "" || c.App == app) && (folder == "" || c.Folder == folder) {
			list = append(list, *c)
		}
	}
	slices.SortFunc(list, func(a, b Call) int {
		if n := a.HeldAt.Compare(b.HeldAt); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	return list
}

// Get is one held call.
func (s *Store) Get(id string) (Call, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.calls[id]
	if !ok {
		return Call{}, false
	}
	return *c, true
}

// Decide records the person's answer to a pending call. Approving it records an attempt, and sent when given (what
// goes in place of the arguments asked for), before anything is sent, and only the request that moved the call from
// pending gets send true: an answer given twice, or from two windows at once, sends once. The same answer again is
// what was done; the other answer is too late.
func (s *Store) Decide(id string, approve bool, sent json.RawMessage, now time.Time) (c Call, send bool, err error) {
	if sent != nil && (!approve || !object(sent)) {
		return Call{}, false, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	held, ok := s.calls[id]
	if !ok {
		return Call{}, false, ErrUnknown
	}
	if held.Status != Pending {
		if (held.Status == Declined) == !approve {
			return *held, false, nil
		}
		return *held, false, ErrDecided
	}
	next := *held
	at := now.UTC()
	next.DecidedAt = &at
	if approve {
		next.Status, next.Attempt, next.Sent = Sending, rand.Text(), sent
	} else {
		next.Status, next.EndedAt = Declined, &at
	}
	if err := s.write(&next); err != nil {
		return *held, false, err
	}
	*held = next
	s.prune(held.App)
	return next, approve, nil
}

// Escalate makes a pending call the owner's to decide, as their rule for its tool now asks first. A call already
// decided is what it was.
func (s *Store) Escalate(id string) (Call, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held, ok := s.calls[id]
	if !ok {
		return Call{}, ErrUnknown
	}
	if held.Status != Pending || held.Owner {
		return *held, nil
	}
	next := *held
	next.Owner = true
	if err := s.write(&next); err != nil {
		return *held, err
	}
	*held = next
	return next, nil
}

// Shown is the call as a page or the owner sees it: without the attempt that is out, which only its sender closes.
func (c Call) Shown() Call {
	c.Attempt = ""
	return c
}

// Going is what an approved call sends: what the approval gave, or else the arguments asked for.
func (c Call) Going() json.RawMessage {
	if c.Sent != nil {
		return c.Sent
	}
	return c.Arguments
}

// object says raw is one JSON object within the gateway's limit, as a call's arguments must be.
func object(raw json.RawMessage) bool {
	var fields map[string]json.RawMessage
	return len(raw) <= MaxArguments && json.Unmarshal(raw, &fields) == nil && fields != nil
}

// Delivered records what came of attempt. A write that fails leaves the attempt on disk, which the next Open reads as
// uncertain: never as unsent.
func (s *Store) Delivered(id, attempt string, o Outcome, result json.RawMessage, now time.Time) (Call, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held, ok := s.calls[id]
	if !ok {
		return Call{}, ErrUnknown
	}
	if held.Status != Sending || held.Attempt != attempt {
		return *held, ErrDecided
	}
	next := *held
	at := now.UTC()
	next.Attempt, next.EndedAt = "", &at
	switch {
	case o == Answered && len(result) <= MaxResult && json.Valid(result):
		next.Status, next.Result = Sent, result
	case o == Answered:
		next.Status = Sent
	case o == Refused:
		next.Status = NotSent
	default:
		next.Status, next.EndedAt = Uncertain, nil
	}
	if s.forgotten[id] {
		if err := os.Remove(filepath.Join(s.dir, id+".json")); err != nil {
			return *held, err
		}
		delete(s.forgotten, id)
		delete(s.calls, id)
		s.wake()
		return next, nil
	}
	if err := s.write(&next); err != nil {
		return *held, err
	}
	*held = next
	s.prune(held.App)
	return next, nil
}

// Settle is the person's word on a call nobody knew arrived. It sends nothing: a call that did not arrive is not
// done, and goes again only when the app asks for it again, as a new call.
func (s *Store) Settle(id string, arrived bool, now time.Time) (Call, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held, ok := s.calls[id]
	if !ok {
		return Call{}, ErrUnknown
	}
	if held.Status != Uncertain {
		return *held, ErrSettled
	}
	next := *held
	at := now.UTC()
	next.Status, next.EndedAt, next.Settled = NotSent, &at, true
	if arrived {
		next.Status = Sent
	}
	if err := s.write(&next); err != nil {
		return *held, err
	}
	*held = next
	s.prune(held.App)
	return next, nil
}

// Forget removes app's calls, of every folder or of folder alone: an app that is gone, or a folder it removed, has
// nobody to show them to. A call still sending stays until its outcome, which removes it.
func (s *Store) Forget(app, folder string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var failed error
	for id, c := range s.calls {
		if c.App != app || (folder != "" && c.Folder != folder) {
			continue
		}
		if c.Status == Sending {
			if s.forgotten == nil {
				s.forgotten = map[string]bool{}
			}
			s.forgotten[id] = true
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, id+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = err
			continue
		}
		delete(s.calls, id)
	}
	s.wake() // a turn waiting for one hears it is gone
	return failed
}

// prune keeps app's newest finished calls, maxKeptApp of them. A call that is pending, out or uncertain always stays.
// The caller holds s.mu.
func (s *Store) prune(app string) {
	var done []*Call
	for _, c := range s.calls {
		if c.App == app && c.finished() {
			done = append(done, c)
		}
	}
	if len(done) <= maxKeptApp {
		return
	}
	slices.SortFunc(done, func(a, b *Call) int { return a.HeldAt.Compare(b.HeldAt) })
	for _, c := range done[:len(done)-maxKeptApp] {
		if os.Remove(filepath.Join(s.dir, c.ID+".json")) == nil {
			delete(s.calls, c.ID)
		}
	}
}
