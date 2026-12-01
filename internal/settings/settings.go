// Package settings keeps Skalet's own settings, state/settings.json in the data folder: this Skalet's name, which
// suggestions the launcher shows (Skalet's own, and each app's), and each part's own settings, which the part reads,
// checks and writes itself (Part, SetPart). A build keeps the settings of the parts it doesn't carry as they are.
package settings

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"sync"

	"skalet.app/skalet/internal/device"
	"skalet.app/skalet/internal/files"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// version is the settings file's version: 2 since parts keep their own settings and suggestions are per app.
const version = 2

// Settings are what state/settings.json holds (schemas/settings.schema.json).
type Settings struct {
	Version     int         `json:"version"`
	Name        string      `json:"name"`
	Suggestions Suggestions `json:"suggestions"`
	// Parts are each part's own settings, by its name, as its own schema has them.
	Parts map[string]json.RawMessage `json:"parts,omitempty"`
	// Kept is what a version 1 file held beyond its name and suggestions, until the part that had it takes it (Take).
	Kept map[string]json.RawMessage `json:"kept,omitempty"`
}

// Suggestions say which suggestions the launcher shows: Skalet's own, and every app's but those in Off. A newly added
// app's are on.
type Suggestions struct {
	Skalet bool     `json:"skalet"`
	Off    []string `json:"off"`
}

// For is whether the launcher shows an app's suggestions, or Skalet's own for "".
func (s Suggestions) For(app string) bool {
	if app == "" {
		return s.Skalet
	}
	return !slices.Contains(s.Off, app)
}

// Update is what the owner changes (schemas/settings-update.schema.json, with the parts' fields): the name and the
// suggestions here, and Rest, the fields the parts' own fragments add, which each part applies itself.
type Update struct {
	Name        *string
	Suggestions *SuggestionsUpdate
	Rest        map[string]json.RawMessage
}

// SuggestionsUpdate turns Skalet's own suggestions on or off, or one app's.
type SuggestionsUpdate struct {
	Skalet *bool  `json:"skalet,omitempty"`
	App    string `json:"app,omitempty"`
	On     *bool  `json:"on,omitempty"`
}

// Store keeps the settings in memory and on disk.
type Store struct {
	path    string
	mu      sync.Mutex
	current Settings
	// allOff is a version 1 file's "no suggestions", until the apps it meant are known (Settle).
	allOff bool
}

// Open reads the settings at path, or starts from the defaults where there are none yet: suggestions on, Skalet's own
// and every app's. A version 1 file is read once and written again as version 2.
func Open(path string) (*Store, error) {
	store := &Store{path: path, current: Settings{Version: version, Name: device.DefaultName(),
		Suggestions: Suggestions{Skalet: true, Off: []string{}}}}
	data, err := os.ReadFile(path) // #nosec G304 -- state/settings.json in the data folder
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	var head struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, errors.New("state/settings.json is damaged: " + err.Error())
	}
	if head.Version == 1 {
		if err := store.convert(data); err != nil {
			return nil, err
		}
		return store, files.WriteJSON(path, store.current)
	}
	if _, err := schemas.Parse("settings", data); err != nil {
		return nil, errors.New("state/settings.json is damaged: " + err.Error())
	}
	if err := json.Unmarshal(data, &store.current); err != nil {
		return nil, err
	}
	return store, nil
}

// convert takes a version 1 file: its name; its suggestions, on or off for Skalet and for every app there was (Settle);
// and everything else it held, kept as it was for the part that had it.
func (s *Store) convert(data []byte) error {
	if _, err := schemas.Parse("settings.v1", data); err != nil {
		return errors.New("state/settings.json is damaged: " + err.Error())
	}
	var old map[string]json.RawMessage
	if err := json.Unmarshal(data, &old); err != nil {
		return err
	}
	_ = json.Unmarshal(old["name"], &s.current.Name)
	var on bool
	_ = json.Unmarshal(old["suggestions"], &on) // absent, as version 1 left it when off: off
	s.current.Suggestions.Skalet, s.allOff = on, !on
	for key, value := range old {
		if key != "version" && key != "name" && key != "suggestions" {
			if s.current.Kept == nil {
				s.current.Kept = map[string]json.RawMessage{}
			}
			s.current.Kept[key] = value
		}
	}
	return nil
}

// Settle turns off the suggestions of the apps there are now, where a version 1 file had them all off; once.
func (s *Store) Settle(apps []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.allOff {
		return nil
	}
	next := s.copied()
	for _, app := range apps {
		if !slices.Contains(next.Suggestions.Off, app) {
			next.Suggestions.Off = append(next.Suggestions.Off, app)
		}
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.allOff = false
	return nil
}

// Get returns the settings now.
func (s *Store) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copied()
}

// copied is the settings now, none of their maps or lists shared with what the store keeps; s.mu is held.
func (s *Store) copied() Settings {
	next := s.current
	next.Suggestions.Off = slices.Clone(s.current.Suggestions.Off)
	next.Parts = cloneMap(s.current.Parts)
	next.Kept = cloneMap(s.current.Kept)
	return next
}

func cloneMap(m map[string]json.RawMessage) map[string]json.RawMessage {
	if m == nil {
		return nil
	}
	next := make(map[string]json.RawMessage, len(m))
	for key, value := range m {
		next[key] = slices.Clone(value)
	}
	return next
}

// save writes the settings and keeps them; s.mu is held.
func (s *Store) save(next Settings) error {
	if err := files.WriteJSON(s.path, next); err != nil {
		return err
	}
	s.current = next
	return nil
}

// Apply validates an update's JSON, applies the name and the suggestions, and saves the settings. The rest of it, the
// fields the parts add, comes back in the update, for each part to apply.
func (s *Store) Apply(data []byte) (Settings, Update, error) {
	var update Update
	if _, err := schemas.Parse("settings-update", data); err != nil {
		return Settings{}, update, web.Fail(http.StatusBadRequest, err.Error())
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return Settings{}, update, web.Fail(http.StatusBadRequest, "Invalid settings.")
	}
	for key, value := range fields {
		switch key {
		case "name":
			update.Name = new(string)
			_ = json.Unmarshal(value, update.Name)
		case "suggestions":
			update.Suggestions = &SuggestionsUpdate{}
			_ = json.Unmarshal(value, update.Suggestions)
		default:
			if update.Rest == nil {
				update.Rest = map[string]json.RawMessage{}
			}
			update.Rest[key] = value
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.copied()
	if update.Name != nil {
		next.Name = *update.Name
	}
	if u := update.Suggestions; u != nil {
		if u.Skalet != nil {
			next.Suggestions.Skalet = *u.Skalet
		}
		if u.On != nil {
			next.Suggestions.Off = slices.DeleteFunc(next.Suggestions.Off, func(app string) bool { return app == u.App })
			if !*u.On {
				next.Suggestions.Off = append(next.Suggestions.Off, u.App)
			}
		}
	}
	if update.Name != nil || update.Suggestions != nil {
		if err := s.save(next); err != nil {
			return Settings{}, update, err
		}
	}
	return s.copied(), update, nil
}

// Forget drops an app removed from the suggestions it had off.
func (s *Store) Forget(app string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.current.Suggestions.Off, app) {
		return nil
	}
	next := s.copied()
	next.Suggestions.Off = slices.DeleteFunc(next.Suggestions.Off, func(id string) bool { return id == app })
	return s.save(next)
}

// Part is a part's own settings, as it wrote them (SetPart); nil while it has none.
func (s *Store) Part(name string) json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.current.Parts[name])
}

// SetPart keeps a part's own settings, which the part has checked against its own schema, and saves them.
func (s *Store) SetPart(name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.copied()
	if next.Parts == nil {
		next.Parts = map[string]json.RawMessage{}
	}
	next.Parts[name] = data
	return s.save(next)
}

// Take hands a part what a version 1 file held under key, and keeps it no more; false where there is none.
func (s *Store) Take(key string) (json.RawMessage, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.current.Kept[key]
	if !ok {
		return nil, false, nil
	}
	next := s.copied()
	delete(next.Kept, key)
	if len(next.Kept) == 0 {
		next.Kept = nil
	}
	return value, true, s.save(next)
}
