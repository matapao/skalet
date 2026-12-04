package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"sync"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/engine"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/resource"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

var resourceName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

type resourceSpec struct {
	Method string            `json:"method,omitempty"`
	URL    string            `json:"url,omitempty"`
	Folder *resource.Binding `json:"folder,omitempty"`
}
type resourceGrant struct {
	resourceSpec
	app            *apps.App
	name, revision string
	client         *http.Client
	life           context.Context
	cancel         context.CancelFunc
}
type resourceID struct{ app, name string }
type resourceSet struct {
	mu     sync.Mutex
	grants map[resourceID]*resourceGrant
	slots  map[string]chan struct{} // each app's own, so one app's pending requests hold up no other's
}

// resourceGrants bounds the owner's resource grants, each a folder or an HTTPS route an app reaches, held in memory with
// its client: far more than the owner gives their apps.
const resourceGrants = 256

// resourceSlots bounds an app's resource requests under way together, each holding its response, or waiting for the
// Door's decision, in memory: as many as a page reasonably has going at once.
const resourceSlots = 4

// slot takes one of app's request slots, and gives the function that frees it, or reports that all are taken.
func (set *resourceSet) slot(app string) (func(), bool) {
	set.mu.Lock()
	slots := set.slots[app]
	if slots == nil {
		slots = make(chan struct{}, resourceSlots)
		set.slots[app] = slots
	}
	set.mu.Unlock()
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, true
	default:
		return nil, false
	}
}

func (s *Server) resourceRoutes(ctx context.Context) {
	s.resources.grants = make(map[resourceID]*resourceGrant)
	s.resources.slots = make(map[string]chan struct{})
	s.Launcher.Handle("PUT /api/resource-grants/{app}/{name}", func(w http.ResponseWriter, r *http.Request) { s.changeResource(ctx, w, r) })
	s.Launcher.Handle("DELETE /api/resource-grants/{app}/{name}", func(w http.ResponseWriter, r *http.Request) { s.changeResource(ctx, w, r) })
}

func (s *Server) changeResource(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	// Only a proven native owner client can publish a broker running under the person's OS account.
	if s.o.Owner == nil || !s.o.Owner.Allows(r) {
		owner.Refuse(w)
		return
	}
	id := resourceID{r.PathValue("app"), r.PathValue("name")}
	a, err := s.Apps.Get(id.app)
	if err != nil || a.ID() == engine.ID || !resourceName.MatchString(id.name) {
		http.Error(w, "Unknown app or invalid resource name", http.StatusBadRequest)
		return
	}
	set := &s.resources
	if r.Method == "DELETE" {
		set.mu.Lock()
		defer set.mu.Unlock()
		if old := set.grants[id]; old != nil {
			if expected := r.Header.Get("If-Match"); expected != "" && expected != old.revision {
				w.WriteHeader(http.StatusPreconditionFailed)
				return
			}
			old.cancel()
			delete(set.grants, id)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	b, err := web.ReadJSON(r, 8192)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	if _, err := schemas.Parse("resource-grant", b); err != nil {
		http.Error(w, "Invalid resource grant", http.StatusBadRequest)
		return
	}
	var spec resourceSpec
	if json.Unmarshal(b, &spec) != nil {
		http.Error(w, "Invalid resource grant", http.StatusBadRequest)
		return
	}
	var client *http.Client
	switch {
	case spec.Folder != nil && spec.URL == "" && spec.Method == "":
		client, err = resource.FolderClient(spec.Folder.Certificate)
	case spec.Folder == nil && resource.HTTPS(spec.Method, spec.URL):
		client = resource.PublicClient()
	}
	if err != nil || client == nil {
		http.Error(w, "Choose one HTTPS route or folder", http.StatusBadRequest)
		return
	}
	set.mu.Lock()
	defer set.mu.Unlock()
	if old := set.grants[id]; old != nil {
		old.cancel()
	} else if len(set.grants) >= resourceGrants {
		http.Error(w, "Resource grant limit reached", http.StatusConflict)
		return
	}
	life, cancel := context.WithCancel(ctx)
	revision := rand.Text()
	set.grants[id] = &resourceGrant{spec, a, id.name, revision, client, life, cancel}
	web.Reply(w, 200, map[string]string{"revision": revision})
}

func (set *resourceSet) forget(app string) {
	set.mu.Lock()
	defer set.mu.Unlock()
	for id, g := range set.grants {
		if id.app == app {
			g.cancel()
			delete(set.grants, id)
		}
	}
}

type resourceView struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Write bool   `json:"write,omitempty"`
}

func (set *resourceSet) list(a *apps.App) []resourceView {
	set.mu.Lock()
	defer set.mu.Unlock()
	rows := []resourceView{}
	for _, g := range set.grants {
		if g.app != a {
			continue
		}
		v := resourceView{Name: g.name, Kind: "https"}
		if g.Folder != nil {
			v.Kind = "folder"
			v.Write = g.Folder.Write
		}
		rows = append(rows, v)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows
}
