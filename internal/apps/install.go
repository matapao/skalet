package apps

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"skalet.app/skalet/internal/install"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/web"
)

// Install installs a package, or updates the installed app with the same id to a newer version (any version with
// force). Its data stays across an update; its old version stays until the new one is in place.
func (m *Manager) Install(ctx context.Context, source string, force bool) (*App, error) {
	return m.install(ctx, source, force, false)
}

// InstallSystem installs one of Skalet's own apps from Skalet's own bundle, whatever version is there.
func (m *Manager) InstallSystem(ctx context.Context, source string) (*App, error) {
	return m.install(ctx, source, true, true)
}

func (m *Manager) install(ctx context.Context, source string, force, system bool) (*App, error) {
	if err := os.MkdirAll(m.o.Data.Staging(), 0o700); err != nil {
		return nil, err
	}
	staging := filepath.Join(m.o.Data.Staging(), randomToken()[:16])
	read, err := install.Unpack(source, staging)
	if err != nil {
		return nil, web.Fail(http.StatusUnprocessableEntity, err.Error())
	}
	defer func() { _ = os.RemoveAll(staging) }()
	if m.system(read.ID) != system {
		return nil, web.Fail(http.StatusForbidden, "The id "+read.ID+" is Skalet's own.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.apps[read.ID]
	record, installed := m.records.Apps[read.ID]
	if installed && !force && manifest.Compare(read.Version, record.Version) <= 0 {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("%s %s is installed; this package is %s. Install a newer "+
			"version, or force it.", read.Name, record.Version, read.Version))
	}
	next := Record{Version: read.Version, Installed: time.Now().UTC().Format(time.RFC3339), Always: record.Always,
		Tools: record.Tools}
	if installed && record.Version != read.Version {
		next.Previous = record.Version
	}
	// The installed version serves on until the new one is in place and recorded, and stays as it was when anything
	// before that fails. Only the same version installed again, which takes its folder, stops first, and comes back.
	target := m.o.Data.App(read.ID, read.Version)
	wasRunning, same := false, old != nil && old.Dir == target
	if old != nil {
		state, _ := old.State()
		wasRunning = state == Running && old.Manifest.Run.Static == nil
	}
	if same {
		_ = old.Stop(ctx)
		old.closeFronts(ctx, "")
	}
	app, err := m.commit(ctx, read, staging, target, next)
	if err != nil {
		if same {
			m.resume(ctx, old, wasRunning)
		}
		return nil, err
	}
	if old != nil {
		if m.o.Changed != nil {
			m.o.Changed(read.ID, false)
		}
		_ = old.Stop(ctx)
		old.closeFronts(ctx, "")
		old.log.close()
	}
	m.apps[read.ID] = app
	m.pruneVersions(read.ID, next)
	if err := m.openFronts(ctx, app); err != nil {
		app.frontErr = err.Error()
	}
	switch {
	case system:
	case installed:
		m.note(read.ID, read.Name, "updated", fmt.Sprintf("Updated from %s to %s.", record.Version, read.Version))
	default:
		m.note(read.ID, read.Name, "installed", fmt.Sprintf("Installed %s %s.", read.Name, read.Version))
	}
	if wasRunning || next.Always {
		go func() { _ = app.Ensure(context.WithoutCancel(ctx)) }()
	}
	return app, nil
}

// commit puts a new version in place, gives it its ports and records it, apps.json last: that write is the install.
// Until it is made, a failure puts back the folder, the ports and the record as they were. m.mu is held.
func (m *Manager) commit(ctx context.Context, read *manifest.Manifest, staging, target string, next Record) (*App, error) {
	aside, err := m.place(staging, target, read.ID)
	if err != nil {
		return nil, err
	}
	ports, hadPorts := m.ports.Ports[read.ID]
	record, hadRecord := m.records.Apps[read.ID]
	undo := func(savedPorts bool) {
		restore(m.ports.Ports, read.ID, ports, hadPorts)
		restore(m.records.Apps, read.ID, record, hadRecord)
		if savedPorts {
			_ = m.savePorts()
		}
		unplace(target, aside)
	}
	app, err := m.newApp(ctx, read, target)
	if err != nil {
		undo(false)
		return nil, err
	}
	m.records.Apps[read.ID] = next
	if err := m.savePorts(); err != nil {
		app.log.close()
		undo(false)
		return nil, err
	}
	if err := m.saveApps(); err != nil {
		app.log.close()
		undo(true)
		return nil, err
	}
	_ = os.RemoveAll(aside)
	return app, nil
}

func restore[V any](values map[string]V, id string, value V, had bool) {
	if had {
		values[id] = value
	} else {
		delete(values, id)
	}
}

// resume brings back an app that stopped for an install of its own version that failed: its fronts, and its service if
// it ran.
func (m *Manager) resume(ctx context.Context, a *App, wasRunning bool) {
	if err := m.openFronts(ctx, a); err != nil {
		a.mu.Lock()
		a.frontErr = err.Error()
		a.mu.Unlock()
	}
	if wasRunning {
		go func() { _ = a.Ensure(context.WithoutCancel(ctx)) }()
	}
}

// place moves an unpacked package into apps/<id>/<version>, and whatever was there aside, whose path it returns ("" for
// nothing) until the install keeps the one or the other; and it makes the app's data and private folders.
func (m *Manager) place(staging, target, id string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return "", err
	}
	aside := ""
	if _, err := os.Lstat(target); err == nil {
		aside = target + ".aside-" + randomToken()[:8]
		if err := os.Rename(target, aside); err != nil {
			return "", err
		}
	}
	err := os.Rename(staging, target)
	if err == nil {
		err = paths.Folder(m.o.Data.AppData(id))
	}
	if err == nil {
		err = paths.Private(m.o.Account.AppPrivate(id))
	}
	if err != nil {
		unplace(target, aside)
		return "", err
	}
	return aside, nil
}

// unplace takes a placed package away, and puts back what place moved aside.
func unplace(target, aside string) {
	_ = os.RemoveAll(target)
	if aside != "" {
		_ = os.Rename(aside, target)
	}
}

// pruneVersions removes an app's versions but the current one and the one before it.
func (m *Manager) pruneVersions(id string, record Record) {
	entries, _ := os.ReadDir(filepath.Join(m.o.Data.Apps(), id))
	for _, entry := range entries {
		if entry.Name() != record.Version && entry.Name() != record.Previous {
			_ = os.RemoveAll(filepath.Join(m.o.Data.Apps(), id, entry.Name()))
		}
	}
}
