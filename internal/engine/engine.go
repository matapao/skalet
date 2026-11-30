// Package engine is Skalet's engine for its sidebar: a Node service, built from engine/ with the core inside, that runs
// the owner's requests on Claude Code or Codex. Skalet carries its bundle and installs it as an app of its own, which
// gets the runtimes' hand-over as any app that asks for them does, and which Skalet reaches itself: no front, no
// listing. A Skalet built without the bundle has no engine, and its sidebar answers by rule.
package engine

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/paths"
)

// ID is the engine's id among the apps: one of Skalet's own, which every app manager keeps for it.
const ID = apps.EngineID

// entry is the bundle's name in the engine's package.
const entry = "engine.mjs"

//go:embed all:dist
var dist embed.FS

// Bundle is the engine's bundle in this binary, or nil when it was built without one.
func Bundle() []byte {
	data, err := dist.ReadFile("dist/" + entry)
	if err != nil {
		return nil
	}
	return data
}

// manifest is the engine's skalet.json: a Node service on the owner's side, asking for both runtimes.
func manifest(version string) []byte {
	data, _ := json.Marshal(map[string]any{
		"manifest": "app.v0", "id": ID, "name": "Skalet's engine", "version": version,
		"description": "Runs the owner's requests in the sidebar on Claude Code or Codex, through the core.",
		"requires":    map[string]string{"skalet": ">=0.1.0"},
		"run":         map[string]any{"service": []any{map[string]any{"node": map[string]string{"entry": entry, "engine": ">=24.11.0"}}}},
		"listeners":   map[string]any{"main": map[string]string{"audience": "owner", "health": "/health"}},
		"runtimes":    []string{"claude-code", "codex"},
	})
	return data
}

// Install puts the engine, as bundle holds it, among the apps, unless the same engine is there already: the same
// skalet.json, which says what program starts, and the same bundle, byte for byte. Anything else there is replaced
// before the engine starts or is handed the owner's tools.
func Install(ctx context.Context, m *apps.Manager, data paths.Data, version string, bundle []byte) error {
	if len(bundle) == 0 {
		return errors.New("this Skalet was built without its engine")
	}
	if a, err := m.Get(ID); err == nil && a.Manifest.Version == version && same(a.Dir, version, bundle) {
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
	if err := os.WriteFile(filepath.Join(dir, entry), bundle, 0o600); err != nil {
		return err
	}
	_, err = m.InstallSystem(ctx, dir)
	return err
}

// same is whether the engine installed in dir is this binary's: its manifest and its bundle, byte for byte.
func same(dir, version string, bundle []byte) bool {
	installed, err := os.ReadFile(filepath.Join(dir, "skalet.json")) // #nosec G304 -- the engine's own folder
	if err != nil || !bytes.Equal(installed, manifest(version)) {
		return false
	}
	installed, err = os.ReadFile(filepath.Join(dir, entry)) // #nosec G304 -- the engine's own folder
	return err == nil && bytes.Equal(installed, bundle)
}
