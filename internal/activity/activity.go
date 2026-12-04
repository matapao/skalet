// Package activity keeps what happened on this Skalet as sessions, each with its thread: one for Skalet itself, one for
// the runtimes, and one for each app (installed, updated, removed). The launcher shows them behind its sessions
// button. They are kept in state/activity.json, bounded.
package activity

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"sync"
	"time"

	"skalet.app/skalet/internal/files"
)

// Bounds on what is kept, all of it in one file read whole at start and written again with each entry.
const (
	// maxSessions are Skalet's, the runtimes' and each app's: more apps than a person keeps. The longest unchanged go.
	maxSessions = 64
	// maxEntries are a thread's latest, as the launcher shows it: older entries are what nobody reads again.
	maxEntries = 100
	maxText    = 2000 // a reply in Skalet's thread is kept whole, up to this
)

// Entry is one thing that happened.
type Entry struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"` // an app's or a runtime's (installed, updated, removed, signed-in, ...), or Skalet's
	Text string    `json:"text"`
}

// Session is one thread of entries.
type Session struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Updated time.Time `json:"updated"`
	Entries []Entry   `json:"entries"`
}

type file struct {
	Version  int        `json:"version"`
	Sessions []*Session `json:"sessions"`
}

// Store keeps the sessions in memory and on disk.
type Store struct {
	path     string
	mu       sync.Mutex
	sessions map[string]*Session
	now      func() time.Time
}

// Open reads the sessions at path; a damaged file starts empty rather than stopping Skalet.
func Open(path string) *Store {
	s := &Store{path: path, sessions: map[string]*Session{}, now: time.Now}
	data, err := os.ReadFile(path) // #nosec G304 -- state/activity.json in the data folder
	if err != nil {
		return s
	}
	var kept file
	if json.Unmarshal(data, &kept) == nil && kept.Version == 1 {
		for _, session := range kept.Sessions {
			if session != nil && session.ID != "" {
				s.sessions[session.ID] = session
			}
		}
	}
	return s
}

// Note adds an entry to a session, making the session when it is new, and saves.
func (s *Store) Note(id, title, kind, text string) {
	if len(text) > maxText {
		text = text[:maxText]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	session := s.sessions[id]
	if session == nil {
		session = &Session{ID: id}
		s.sessions[id] = session
	}
	if title != "" {
		session.Title = title
	}
	session.Updated = now
	session.Entries = append(session.Entries, Entry{At: now, Kind: kind, Text: text})
	if len(session.Entries) > maxEntries {
		session.Entries = session.Entries[len(session.Entries)-maxEntries:]
	}
	s.trim()
	_ = s.save()
}

// trim drops the sessions longest unchanged once there are too many; s.mu is held.
func (s *Store) trim() {
	for len(s.sessions) > maxSessions {
		oldest, since := "", time.Time{}
		for id, session := range s.sessions {
			if oldest == "" || session.Updated.Before(since) {
				oldest, since = id, session.Updated
			}
		}
		delete(s.sessions, oldest)
	}
}

func (s *Store) save() error {
	if s.path == "" {
		return errors.New("no file")
	}
	return files.WriteJSON(s.path, file{Version: 1, Sessions: s.sortedLocked()})
}

func (s *Store) sortedLocked() []*Session {
	list := make([]*Session, 0, len(s.sessions))
	for _, session := range s.sessions {
		list = append(list, session)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Updated.After(list[j].Updated) })
	return list
}

// Sessions are every session, the most recently changed first, each a copy.
func (s *Store) Sessions() []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []Session{}
	for _, session := range s.sortedLocked() {
		copied := *session
		copied.Entries = append([]Entry{}, session.Entries...)
		list = append(list, copied)
	}
	return list
}
