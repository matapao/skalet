// Package settings keeps Skalet's own settings, state/settings.json in the data folder: this Skalet's name, and
// whether guests on the network reach it.
package settings

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync"

	"skalet.app/skalet/internal/device"
	"skalet.app/skalet/internal/files"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// Settings are what state/settings.json holds (schemas/settings.schema.json).
type Settings struct {
	Version     int    `json:"version"`
	Name        string `json:"name"`
	LAN         bool   `json:"lan"`
	Suggestions bool   `json:"suggestions,omitempty"`
}

// Update is what the owner changes (schemas/settings-update.schema.json).
type Update struct {
	Name        *string `json:"name,omitempty"`
	LAN         *bool   `json:"lan,omitempty"`
	Suggestions *bool   `json:"suggestions,omitempty"`
}

// Store keeps the settings in memory and on disk.
type Store struct {
	path    string
	mu      sync.Mutex
	current Settings
}

// Open reads the settings at path, or starts from the defaults where there are none yet.
func Open(path string) (*Store, error) {
	store := &Store{path: path, current: Settings{Version: 1, Name: device.DefaultName()}}
	data, err := os.ReadFile(path) // #nosec G304 -- state/settings.json in the data folder
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := schemas.Parse("settings", data); err != nil {
		return nil, errors.New("state/settings.json is damaged: " + err.Error())
	}
	if err := json.Unmarshal(data, &store.current); err != nil {
		return nil, err
	}
	return store, nil
}

// Get returns the settings now.
func (s *Store) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

// Apply validates an update's JSON, applies it, and saves the settings.
func (s *Store) Apply(data []byte) (Settings, Update, error) {
	var update Update
	if _, err := schemas.Parse("settings-update", data); err != nil {
		return Settings{}, update, web.Fail(http.StatusBadRequest, err.Error())
	}
	if err := json.Unmarshal(data, &update); err != nil {
		return Settings{}, update, web.Fail(http.StatusBadRequest, "Invalid settings.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.current
	if update.Name != nil {
		next.Name = *update.Name
	}
	if update.LAN != nil {
		next.LAN = *update.LAN
	}
	if update.Suggestions != nil {
		next.Suggestions = *update.Suggestions
	}
	if err := files.WriteJSON(s.path, next); err != nil {
		return Settings{}, update, err
	}
	s.current = next
	return next, update, nil
}
