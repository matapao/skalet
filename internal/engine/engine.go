// Package engine maintains the reserved sidebar identity used by model grants.
package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/paths"
)

// ID is the engine's id among the apps: one of Skalet's own, which every app manager keeps for it.
const ID = apps.EngineID

// The reserved identity's one page; its turns run inside the Go host.
const entry = "index.html"
const page = "<!doctype html><title>Skalet</title>"

func manifest(version string) []byte {
	data, _ := json.Marshal(map[string]any{
		"manifest": "app.v0", "id": ID, "name": "Skalet's engine", "version": version,
		"description": "Represents the sidebar for runtime and model grants.",
		"requires":    map[string]string{"skalet": ">=0.1.0"},
		"run":         map[string]any{"static": map[string]string{"root": "web"}},
		"listeners":   map[string]any{"main": map[string]string{"audience": "owner"}},
		"runtimes":    []string{"claude-code", "codex"},
	})
	return data
}

// Install installs the sidebar's identity, unless this binary's is installed already.
func Install(ctx context.Context, m *apps.Manager, data paths.Data, version string) error {
	if a, err := m.Get(ID); err == nil && a.Manifest.Version == version && same(a.Dir, version) {
		return nil
	}
	if err := os.MkdirAll(data.Staging(), 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(data.Staging(), "engine-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := os.WriteFile(filepath.Join(dir, "skalet.json"), manifest(version), 0o600); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(dir, "web"), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "web", entry), []byte(page), 0o600); err != nil {
		return err
	}
	_, err = m.InstallSystem(ctx, dir)
	return err
}

// same is whether the engine installed in dir is this binary's: its manifest and its page, byte for byte.
func same(dir, version string) bool {
	installed, err := os.ReadFile(filepath.Join(dir, "skalet.json")) // #nosec G304 -- the engine's own folder
	if err != nil || !bytes.Equal(installed, manifest(version)) {
		return false
	}
	installed, err = os.ReadFile(filepath.Join(dir, "web", entry)) // #nosec G304 -- the engine's own folder
	return err == nil && string(installed) == page
}
