package apps

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"skalet.app/skalet/internal/device"
	"skalet.app/skalet/internal/front"
	"skalet.app/skalet/internal/install"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/web"
)

// Options are what the manager reads from the running Skalet.
type Options struct {
	Data    paths.Data
	Account paths.Account
	Version string
	Name    func() string   // this Skalet's name, for /.well-known/skalet on every front
	Hosts   func() []string // the names lan fronts answer by
	LANHost func() string   // the address other devices reach this one by, for lan links
	// Env adds to an app's environment: the runtime hand-over, Spaces' local socket.
	Env func(a *App) map[string]string
	// Spaces serves /.skalet/spaces on every front, once Spaces runs.
	Spaces func(a *App, audience, listener string) http.Handler
	// Changed follows an app that is updated or removed: its spaces close.
	Changed func(id string, removed bool)
	// Note records what happened to an app, for the launcher's sessions: kind is installed, updated, removed, started,
	// stopped or crashed.
	Note func(id, name, kind, text string)
	// System are the ids of Skalet's own apps, as its engine: InstallSystem installs them, from Skalet's own bundle.
	// No package installs over one, and none is removed, listed or given a front: Skalet reaches its backend itself.
	System []string
	// Offline: only installs and removes, with no fronts and no processes, as the skalet command does when no Skalet
	// runs.
	Offline bool
	// Owner asks the owner's fronts for the owner's token while Skalet runs as its own user; nil when it runs as the
	// person.
	Owner *owner.Gate
}

// Manager keeps the installed apps.
type Manager struct {
	o       Options
	mu      sync.Mutex
	records appsFile
	ports   portsFile
	apps    map[string]*App
	lan     bool
	busy    map[string]int // work in progress, as each app reports it

	nodeOnce sync.Once
	node     Node
	hasNode  bool
}

// Open reads the installed apps and opens their owner fronts.
func Open(ctx context.Context, o Options) (*Manager, error) {
	m := &Manager{o: o, records: appsFile{Version: 1, Apps: map[string]Record{}},
		ports: portsFile{Version: 1, Ports: map[string]map[string]int{}}, apps: map[string]*App{}, busy: map[string]int{}}
	if err := readState(o.Data.State("apps.json"), "state-apps", &m.records); err != nil {
		return nil, err
	}
	if err := readState(o.Data.State("ports.json"), "state-ports", &m.ports); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(m.records.Apps))
	for id := range m.records.Apps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		record := m.records.Apps[id]
		dir := o.Data.App(id, record.Version)
		read, err := install.Read(dir)
		if err != nil && m.system(id) {
			// Skalet's own apps come from its binary, which installs them again after this (InstallSystem): a copy
			// an earlier Skalet left, which this one can't read, never stops Skalet. Its record and ports stay.
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("the installed %s %s can't be read: %w", id, record.Version, err)
		}
		app, err := m.newApp(ctx, read, dir)
		if err != nil {
			return nil, err
		}
		if err := m.openFronts(ctx, app); err != nil {
			app.frontErr = err.Error() // the app stays installed and says why it can't be reached
		}
		m.apps[id] = app
		if record.Always && !o.Offline {
			go func() { _ = app.Ensure(context.WithoutCancel(ctx)) }()
		}
	}
	return m, nil
}

func (m *Manager) newApp(ctx context.Context, read *manifest.Manifest, dir string) (*App, error) {
	log, err := openLog(m.o.Data.Logs(), read.ID)
	if err != nil {
		return nil, err
	}
	ports, err := assignPorts(ctx, &m.ports, read.ID, read.ListenerNames())
	if err != nil {
		return nil, err
	}
	return &App{m: m, Manifest: read, Dir: dir, Ports: ports, log: log, state: Stopped, fronts: map[string]*front.Front{}}, nil
}

// device is what choosing a way to run needs: the platform, the memory, and the Node there is.
func (m *Manager) device(ctx context.Context) manifest.Device {
	node, ok := m.findNode(ctx)
	d := manifest.Device{Platform: device.Platform(), MemoryMB: device.MemoryMB()}
	if ok {
		d.Node = node.Version
	}
	return d
}

func (m *Manager) findNode(ctx context.Context) (Node, bool) {
	m.nodeOnce.Do(func() { m.node, m.hasNode = FindNode(ctx) })
	return m.node, m.hasNode
}

// system is whether an id is one of Skalet's own apps.
func (m *Manager) system(id string) bool { return slices.Contains(m.o.System, id) }

// openFronts opens an app's owner fronts, and its lan fronts while the LAN is on. Skalet's own apps get none.
func (m *Manager) openFronts(ctx context.Context, a *App) error {
	if m.o.Offline || m.system(a.Manifest.ID) {
		return nil
	}
	for _, name := range a.Manifest.ListenerNames() {
		audience := a.Manifest.Listeners[name].Audience
		if audience == manifest.LAN && !m.lan {
			continue
		}
		if err := a.openFront(ctx, name, audience); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) openFront(ctx context.Context, name, audience string) error {
	o := front.Options{Name: a.m.o.Name, Hosts: a.m.o.Hosts, Owner: a.m.o.Owner}
	if a.m.o.Spaces != nil {
		o.Spaces = a.m.o.Spaces(a, audience, name)
	}
	f, err := front.Open(ctx, a.Manifest.ID, name, audience, a.Ports[name], a, o)
	if err != nil {
		return fmt.Errorf("%s's listener %s can't have its port %d: %w; it keeps that port, as it is its origin",
			a.Manifest.Name, name, a.Ports[name], err)
	}
	a.mu.Lock()
	a.fronts[name] = f
	a.mu.Unlock()
	return nil
}

func (a *App) closeFronts(ctx context.Context, audience string) {
	a.mu.Lock()
	closing := []*front.Front{}
	for name, f := range a.fronts {
		if audience == "" || f.Audience == audience {
			closing = append(closing, f)
			delete(a.fronts, name)
		}
	}
	a.mu.Unlock()
	for _, f := range closing {
		f.Close(ctx)
	}
}

// SetLAN opens or closes every app's lan fronts with the LAN switch.
func (m *Manager) SetLAN(ctx context.Context, on bool) error {
	m.mu.Lock()
	m.lan = on
	list := m.sorted()
	m.mu.Unlock()
	for _, a := range list {
		if !on {
			a.closeFronts(ctx, manifest.LAN)
			continue
		}
		for _, name := range a.Manifest.ListenerNames() {
			a.mu.Lock()
			_, open := a.fronts[name]
			a.mu.Unlock()
			if a.Manifest.Listeners[name].Audience == manifest.LAN && !open {
				if err := a.openFront(ctx, name, manifest.LAN); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (m *Manager) sorted() []*App {
	list := make([]*App, 0, len(m.apps))
	for _, a := range m.apps {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Manifest.ID < list[j].Manifest.ID })
	return list
}

// List is every installed app, by id, but Skalet's own.
func (m *Manager) List() []*App {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.DeleteFunc(m.sorted(), func(a *App) bool { return m.system(a.Manifest.ID) })
}

// Get is an installed app.
func (m *Manager) Get(id string) (*App, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a, ok := m.apps[id]; ok {
		return a, nil
	}
	return nil, web.Fail(http.StatusNotFound, "No app "+id+" is installed.")
}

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
	target := m.o.Data.App(read.ID, read.Version)
	wasRunning := false
	if old != nil {
		if m.o.Changed != nil {
			m.o.Changed(read.ID, false)
		}
		state, _ := old.State()
		wasRunning = state == Running && old.Manifest.Run.Static == nil
		_ = old.Stop(ctx)
		old.closeFronts(ctx, "")
		old.log.close()
	}
	if err := m.place(staging, target, read.ID); err != nil {
		return nil, err
	}
	next := Record{Version: read.Version, Installed: time.Now().UTC().Format(time.RFC3339), Always: record.Always,
		Tools: record.Tools}
	if installed && record.Version != read.Version {
		next.Previous = record.Version
	}
	app, err := m.newApp(ctx, read, target)
	if err != nil {
		return nil, err
	}
	m.records.Apps[read.ID] = next
	if err := m.saveApps(); err != nil {
		return nil, err
	}
	if err := m.savePorts(); err != nil {
		return nil, err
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

func (m *Manager) note(id, name, kind, text string) {
	if m.o.Note != nil {
		m.o.Note(id, name, kind, text)
	}
}

// place moves an unpacked package into apps/<id>/<version>, and makes the app's data and private folders.
func (m *Manager) place(staging, target, id string) error {
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	if err := os.Rename(staging, target); err != nil {
		return err
	}
	if err := paths.Folder(m.o.Data.AppData(id)); err != nil {
		return err
	}
	return paths.Private(m.o.Account.AppPrivate(id))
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

// Remove stops an app and removes it. Its data moves to removed-app-data/, unless purge removes it too. Its ports stay
// its own.
func (m *Manager) Remove(ctx context.Context, id string, purge bool) error {
	if m.system(id) {
		return web.Fail(http.StatusForbidden, id+" is Skalet's own: it goes with Skalet.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	app, ok := m.apps[id]
	if !ok {
		return web.Fail(http.StatusNotFound, "No app "+id+" is installed.")
	}
	if m.o.Changed != nil {
		m.o.Changed(id, true)
	}
	_ = app.Stop(ctx)
	app.closeFronts(ctx, "")
	app.log.close()
	delete(m.apps, id)
	delete(m.busy, id)
	m.note(id, app.Manifest.Name, "removed", "Removed; its data is kept aside.")
	if purge {
		m.note(id, app.Manifest.Name, "removed", "Its data is removed too.")
	}
	delete(m.records.Apps, id)
	if err := m.saveApps(); err != nil {
		return err
	}
	// id is an installed app's, so a checked one: these are its own folders.
	if err := os.RemoveAll(filepath.Join(m.o.Data.Apps(), id)); err != nil { // #nosec G703 -- an installed app's id
		return err
	}
	data := m.o.Data.AppData(id)
	if purge {
		_ = os.RemoveAll(m.o.Account.AppPrivate(id)) // #nosec G703 -- an installed app's id
		return os.RemoveAll(data)                    // #nosec G703 -- an installed app's id
	}
	if _, err := os.Stat(data); errors.Is(err, os.ErrNotExist) { // #nosec G703 -- an installed app's id
		return nil
	}
	if err := os.MkdirAll(m.o.Data.RemovedData(), 0o700); err != nil {
		return err
	}
	aside := filepath.Join(m.o.Data.RemovedData(), id+"."+time.Now().UTC().Format("20060102T150405Z"))
	return os.Rename(data, aside) // #nosec G703 -- an installed app's id
}

// SetBusy records an app's work in progress, as it reports it over the local socket.
func (m *Manager) SetBusy(id string, n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.busy[id] = n
}

// Busy is the work in progress of every app: what the desktop shell asks about before it quits.
func (m *Manager) Busy() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := 0
	for _, n := range m.busy {
		total += n
	}
	return total
}

// Close stops every app, Skalet's own too, and closes every front and log.
func (m *Manager) Close(ctx context.Context) {
	m.mu.Lock()
	all := m.sorted()
	m.mu.Unlock()
	var wait sync.WaitGroup
	for _, a := range all {
		wait.Add(1)
		go func(a *App) {
			defer wait.Done()
			_ = a.Stop(ctx)
			a.closeFronts(ctx, "")
			a.log.close()
		}(a)
	}
	wait.Wait()
}
