package apps

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/front"
	"skalet.app/skalet/internal/install"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/web"
)

// Options are what the manager reads from the running Skalet.
type Options struct {
	Browsers       *owner.Browsers
	BrowserAPI     func(*App) http.Handler
	LauncherOrigin string
	Door           *appdoor.Gate
	Data           paths.Data
	Account        paths.Account // where a removal with its data finds the private folder an earlier Skalet gave the app
	Version        string
	Name           func() string // this Skalet's name, for /.well-known/skalet on every front
	// Spaces serves /.skalet/spaces on every front, once Spaces runs.
	Spaces func(a *App, audience, listener string) http.Handler
	// Changed follows an app that is updated or removed: its spaces close.
	Changed func(id string, removed bool)
	// Note records what happened to an app, for the launcher's sessions: kind is installed, updated or removed.
	Note func(id, name, kind, text string)
	// System are the ids of Skalet's own apps, as its engine: InstallSystem installs them, as Skalet's binary writes them.
	// No package installs over one, and none is removed, listed or given a front.
	System []string
	// Offline: only installs and removes, with no fronts, as the skalet command does when no Skalet runs.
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
	// served are the audiences beyond the owner's whose fronts are open now, as a part asked (Serve), under servedMu:
	// a lock of their own, as fronts open while an install holds mu.
	served   map[string]front.Audience
	servedMu sync.Mutex
	// serving is held through a whole Serve or Withdraw, so two at once apply one after the other.
	serving sync.Mutex
}

// Open reads the installed apps and opens their owner fronts.
func Open(ctx context.Context, o Options) (*Manager, error) {
	m := &Manager{o: o, records: appsFile{Version: 1, Apps: map[string]Record{}},
		ports: portsFile{Version: 1, Ports: map[string]map[string]int{}}, apps: map[string]*App{},
		served: map[string]front.Audience{}}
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
		read, err := recorded(os.DirFS(dir), id, record.Version)
		if err != nil && m.system(id) {
			// Skalet's own apps come from its binary, which installs them again after this (InstallSystem): a copy
			// an earlier Skalet left, which this one can't read, never stops Skalet. Its record and ports stay.
			continue
		}
		if err != nil {
			// An app an earlier Skalet took, which this one can't read, never stops Skalet: it stays listed with
			// what's wrong, opens nothing, and is updated or removed as any app is.
			m.apps[id] = &App{m: m, Manifest: &manifest.Manifest{ID: id, Name: id, Version: record.Version}, Dir: dir,
				Ports: map[string]int{}, fronts: map[string]*front.Front{},
				frontErr: "This Skalet can't read it (" + err.Error() + "): install a version made for it, or remove it."}
			continue
		}
		app, err := m.newApp(ctx, read, dir)
		if err != nil {
			return nil, err
		}
		if err := m.openFronts(ctx, app); err != nil {
			app.frontErr = err.Error() // the app stays installed and says why it can't be reached
		}
		m.apps[id] = app
	}
	return m, nil
}

// recorded is the app Skalet's record names, read from its folder: an error when it can't be read, or isn't the app
// and version the record names.
func recorded(folder fs.FS, id, version string) (*manifest.Manifest, error) {
	read, err := install.ReadFS(folder)
	if err != nil {
		return nil, err
	}
	if read.ID != id || read.Version != version {
		return nil, errors.New("its manifest does not match Skalet's record of it")
	}
	return read, nil
}

func (m *Manager) newApp(ctx context.Context, read *manifest.Manifest, dir string) (*App, error) {
	ports, err := assignPorts(ctx, &m.ports, read.ID, read.ListenerNames())
	if err != nil {
		return nil, err
	}
	return &App{m: m, frameID: randomToken()[:24], Manifest: read, Dir: dir, Ports: ports,
		fronts: map[string]*front.Front{}}, nil
}

// EngineID is Skalet's engine's id: Skalet's own whatever a manager is told, so no package takes it, offline either.
const EngineID = "skalet-engine"

// system is whether an id is one of Skalet's own apps: the engine's always, and those the manager is told of.
func (m *Manager) system(id string) bool { return id == EngineID || slices.Contains(m.o.System, id) }

// audience is how the fronts of an audience listen and let in, while they are open: the owner's always, another's
// while a part serves it (Serve).
func (m *Manager) audience(name string) (front.Audience, bool) {
	if name == manifest.Owner {
		return front.Owner, true
	}
	m.servedMu.Lock()
	defer m.servedMu.Unlock()
	who, ok := m.served[name]
	return who, ok
}

// openFronts opens an app's owner fronts, and those of every other audience served now. Skalet's own apps get none.
func (m *Manager) openFronts(ctx context.Context, a *App) error {
	if m.o.Offline || m.system(a.Manifest.ID) {
		return nil
	}
	for _, name := range a.Manifest.ListenerNames() {
		audience := a.Manifest.Listeners[name].Audience
		who, ok := m.audience(audience)
		if !ok {
			continue
		}
		if err := a.openFront(ctx, name, audience, who); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) openFront(ctx context.Context, name, audience string, who front.Audience) error {
	o := front.Options{Name: a.m.o.Name, Owner: a.m.o.Owner, Browsers: a.m.o.Browsers, LauncherOrigin: a.m.o.LauncherOrigin, FrameScope: a.FrameScope(name)}
	if who.OwnerOnly {
		o.Siblings = a.ownerSiblings(name)
	}
	if a.m.o.BrowserAPI != nil && who.OwnerOnly && name == a.Manifest.OpenListener() {
		o.BrowserAPI = a.m.o.BrowserAPI(a)
	}
	if a.Manifest.Door && audience != "owner" {
		if a.m.o.Door == nil {
			return errors.New("this app needs a Door for its external listener")
		}
		o.Door = a.m.o.Door
	}
	if a.m.o.Spaces != nil {
		o.Spaces = a.m.o.Spaces(a, audience, name)
	}
	f, err := front.Open(ctx, a.Manifest.ID, name, audience, who, a.Ports[name], a, o)
	if err != nil {
		return fmt.Errorf("%s's listener %s can't have its port %d: %w; it keeps that port, as it is its origin",
			a.Manifest.Name, name, a.Ports[name], err)
	}
	a.mu.Lock()
	a.fronts[name] = f
	a.mu.Unlock()
	return nil
}

// ownerSiblings are the origins of the app's owner listeners other than name.
func (a *App) ownerSiblings(name string) []string {
	origins := []string{}
	for _, other := range a.Manifest.ListenerNames() {
		if origin, ok := a.OwnerOrigins()[other]; ok && other != name {
			origins = append(origins, origin)
		}
	}
	return origins
}

// OwnerOrigins are the app's owner listeners that have a port, by name: what its page may frame or link to, each
// opened with it (the launcher authorizes them all when it opens the app).
func (a *App) OwnerOrigins() map[string]string {
	origins := map[string]string{}
	for name, l := range a.Manifest.Listeners {
		if l.Audience == "owner" && a.Ports[name] != 0 {
			origins[name] = web.Loopback(a.Ports[name])
		}
	}
	return origins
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

// Serve opens every app's fronts of an audience other than the owner's, as who listens and lets in, and those of every
// app added while it is served; one Serve or Withdraw at a time. A part of the build that serves that audience asks.
func (m *Manager) Serve(ctx context.Context, audience string, who front.Audience) error {
	if audience == manifest.Owner {
		return errors.New("the owner's fronts are always open")
	}
	m.serving.Lock()
	defer m.serving.Unlock()
	m.servedMu.Lock()
	m.served[audience] = who
	m.servedMu.Unlock()
	m.mu.Lock()
	list := m.sorted()
	m.mu.Unlock()
	for _, a := range list {
		if m.system(a.Manifest.ID) {
			continue
		}
		for _, name := range a.Manifest.ListenerNames() {
			a.mu.Lock()
			_, open := a.fronts[name]
			a.mu.Unlock()
			if a.Manifest.Listeners[name].Audience == audience && !open {
				if err := a.openFront(ctx, name, audience, who); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Withdraw closes every app's fronts of an audience Serve opened, and opens no more of them; whoever was connected
// through them is disconnected.
func (m *Manager) Withdraw(ctx context.Context, audience string) {
	m.serving.Lock()
	defer m.serving.Unlock()
	m.servedMu.Lock()
	delete(m.served, audience)
	m.servedMu.Unlock()
	m.mu.Lock()
	list := m.sorted()
	m.mu.Unlock()
	for _, a := range list {
		a.closeFronts(ctx, audience)
	}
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

func (m *Manager) note(id, name, kind, text string) {
	if m.o.Note != nil {
		m.o.Note(id, name, kind, text)
	}
}

// Remove closes an app's fronts and removes it. Its data moves to removed-app-data/, unless purge removes it too. Its
// ports stay its own.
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
	app.closeFronts(ctx, "")
	delete(m.apps, id)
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
		if m.o.Account != "" {
			if err := os.RemoveAll(m.o.Account.AppPrivate(id)); err != nil { // #nosec G703 -- an installed app's id
				return err
			}
		}
		return os.RemoveAll(data) // #nosec G703 -- an installed app's id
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

// Close closes every app's fronts.
func (m *Manager) Close(ctx context.Context) {
	m.mu.Lock()
	all := m.sorted()
	m.mu.Unlock()
	var wait sync.WaitGroup
	for _, a := range all {
		wait.Go(func() { a.closeFronts(ctx, "") })
	}
	wait.Wait()
}
