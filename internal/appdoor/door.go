// Package appdoor holds an app's external traffic until the owner decides whether these exact bytes may cross.
package appdoor

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync"
	"time"

	"skalet.app/skalet/internal/files"
)

type Direction string

const (
	In  Direction = "in"
	Out Direction = "out"
	// The launcher can preview individual packets without holding an unbounded stream or body in memory.
	MaxPacket = 4 << 20
	// Transfers waiting for the owner's decision, on every app and on one: more than a person decides at a sitting, and
	// no app's share crowds out the others'. Past them the Door refuses rather than queues.
	maxPending    = 64
	maxPendingApp = 16
	// maxResident bounds the bytes of the waiting transfers, which stay in memory until decided: four of the largest.
	maxResident = 16 << 20
	// maxHistory bounds the journal the launcher lists, the oldest decided first to go: recent decisions to look back
	// on, in a file small enough to rewrite whole with each change.
	maxHistory = 512
	// A disconnected or abandoned client can never leave a transferable approval behind.
	lifetime = 10 * time.Minute
)

var (
	ErrDenied      = errors.New("the Door declined this transfer")
	ErrUnavailable = errors.New("the Door cannot accept this transfer")
	ErrChanged     = errors.New("this transfer is no longer awaiting that decision")
	ErrLarge       = errors.New("the transfer is too large for the Door")
)

// Route names a crossing from the app's perspective. Exchange pairs a request with its response.
type Route struct {
	App       string    `json:"app"`
	Direction Direction `json:"direction"`
	Peer      string    `json:"peer"`
	Operation string    `json:"operation"`
	Exchange  string    `json:"exchange"`
}

type Entry struct {
	Route
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	State  string    `json:"state"`
	Bytes  int       `json:"bytes"`
	Digest string    `json:"digest"`
}

type waiting struct {
	body    []byte
	done    chan struct{}
	allowed bool
}

type Gate struct {
	mu       sync.Mutex
	path     string
	history  []Entry
	wait     map[string]*waiting
	resident int
	closed   bool
	changed  chan struct{}
}

func ID() string { return rand.Text() }

func Open(path string) (*Gate, error) {
	g := &Gate{path: path, wait: make(map[string]*waiting), changed: make(chan struct{})}
	data, err := os.ReadFile(path) // #nosec G304 -- the host's Door history file
	if errors.Is(err, os.ErrNotExist) {
		return g, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &g.history); err != nil {
		return nil, err
	}
	recovered := false
	for i := range g.history {
		if g.history[i].State == "pending" {
			g.history[i].State = "interrupted"
			recovered = true
		}
	}
	if recovered {
		if err := g.save(g.history); err != nil {
			return nil, err
		}
	}
	return g, nil
}

func (g *Gate) save(rows []Entry) error { return files.WriteJSON(g.path, rows) }
func (g *Gate) signal()                 { close(g.changed); g.changed = make(chan struct{}) }

// List returns newest first, optionally scoped to one app or direction. Watching the returned channel cannot miss
// a decision between reading the list and waiting for its next change.
func (g *Gate) List(app string, dir Direction) ([]Entry, <-chan struct{}) {
	g.mu.Lock()
	defer g.mu.Unlock()
	rows := []Entry{}
	for _, r := range slices.Backward(g.history) {
		if (app == "" || r.App == app) && (dir == "" || r.Direction == dir) {
			rows = append(rows, r)
		}
	}
	return rows, g.changed
}

// Preview is private to the owner and only available while a decision is pending.
func (g *Gate) Preview(id string) (Entry, []byte, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if w := g.wait[id]; w != nil {
		for _, r := range g.history {
			if r.ID == id {
				return r, bytes.Clone(w.body), true
			}
		}
	}
	return Entry{}, nil, false
}

// Pass returns the approved snapshot. The caller dispatches it once. Nothing in the journal can replay it.
func (g *Gate) Pass(ctx context.Context, route Route, packet []byte) ([]byte, error) {
	if len(packet) > MaxPacket {
		return nil, ErrLarge
	}
	if route.App == "" || route.Peer == "" || route.Operation == "" || route.Exchange == "" || (route.Direction != In && route.Direction != Out) {
		return nil, ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	frozen := bytes.Clone(packet)
	hash := sha256.Sum256(frozen)
	row := Entry{Route: route, ID: ID(), At: time.Now().UTC(), State: "pending", Bytes: len(frozen), Digest: hex.EncodeToString(hash[:])}
	w := &waiting{body: frozen, done: make(chan struct{})}
	if err := g.enqueue(row, w); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, lifetime)
	defer cancel()
	select {
	case <-w.done:
	case <-ctx.Done():
		g.mu.Lock()
		if g.wait[row.ID] == w {
			_ = g.resolve(row.ID, "cancelled")
		}
		g.mu.Unlock()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !w.allowed {
		return nil, ErrDenied
	}
	return frozen, nil
}

func (g *Gate) enqueue(row Entry, w *waiting) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || len(g.wait) >= maxPending || g.resident+row.Bytes > maxResident {
		return ErrUnavailable
	}
	n := 0
	for _, r := range g.history {
		if r.App == row.App && r.State == "pending" {
			n++
		}
	}
	if n >= maxPendingApp {
		return ErrUnavailable
	}
	next := make([]Entry, 0, len(g.history)+1)
	drop := len(g.history) >= maxHistory
	for _, r := range g.history {
		if drop && r.State != "pending" {
			drop = false
			continue
		}
		next = append(next, r)
	}
	next = append(next, row)
	if err := g.save(next); err != nil {
		return err
	}
	g.history = next
	g.wait[row.ID] = w
	g.resident += row.Bytes
	g.signal()
	return nil
}

// Decide is a compare-and-set on an immutable preview, reachable only from the owner's control surface.
func (g *Gate) Decide(id, digest string, allow bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, row := range g.history {
		if row.ID == id && row.Digest == digest && g.wait[id] != nil {
			if allow {
				return g.resolve(id, "approved")
			}
			return g.resolve(id, "declined")
		}
	}
	return ErrChanged
}

func (g *Gate) resolve(id, state string) error {
	w := g.wait[id]
	if w == nil {
		return ErrChanged
	}
	for i := range g.history {
		if g.history[i].ID != id {
			continue
		}
		g.history[i].State = state
		err := g.save(g.history)
		if err != nil && state != "cancelled" {
			g.history[i].State = "pending"
			return err
		}
		w.allowed = state == "approved"
		delete(g.wait, id)
		g.resident -= len(w.body)
		close(w.done)
		g.signal()
		return err
	}
	return ErrChanged
}

// Interrupt invalidates waiting approvals when an app is removed or its installation changes.
func (g *Gate) Interrupt(app string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.interrupt(app)
}

func (g *Gate) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	g.interrupt("")
}

func (g *Gate) interrupt(app string) {
	changed := false
	for i := range g.history {
		id := g.history[i].ID
		if w := g.wait[id]; w != nil && (app == "" || g.history[i].App == app) {
			changed = true
			g.resident -= len(w.body)
			g.history[i].State = "interrupted"
			close(w.done)
			delete(g.wait, id)
		}
	}
	if changed {
		_ = g.save(g.history)
		g.signal()
	}
}
