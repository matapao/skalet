package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"time"

	"skalet.app/skalet/internal/engine"
	"skalet.app/skalet/internal/web"
)

// appSessionFor answers an app's page (browser_api.go), when its manifest names a runtime: its runtimes and the tools a
// turn may ask for, a turn of its own, its folders' files, or a folder's removal. Only the engine ever sees provider
// credentials.
func (s *Server) appSessionFor(w http.ResponseWriter, r *http.Request, id string) {
	a, err := s.Apps.Get(id)
	if err != nil || len(a.Manifest.Runtimes) == 0 {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "This app has no managed runtimes."))
		return
	}
	if r.Method == http.MethodDelete {
		s.removeFolder(w, r, id)
		return
	}
	if r.URL.Query().Has("op") {
		s.folderFiles(w, r, id)
		return
	}
	if r.Method == http.MethodGet {
		names := []string{}
		for _, tool := range s.owner.catalog(id) {
			names = append(names, tool.name)
		}
		problem := s.taskRuntimeProblem()
		ready := map[string]readiness{}
		for _, id := range a.Manifest.Runtimes {
			ready[id] = s.runtimeReady(id)
		}
		info := map[string]any{"isolatedRunnerAvailable": problem == "", "problem": problem, "runtimes": a.Manifest.Runtimes, "ready": ready, "tools": names}
		if s.taskRunner != nil {
			info["folders"] = s.taskRunner.Folders()
		}
		web.Reply(w, http.StatusOK, info)
		return
	}
	s.sessionTurn(w, r, id)
}

func (s *Server) sessionRuntimeAllowed(id, runtime string) bool {
	a, err := s.Apps.Get(id)
	return err == nil && a != nil && slices.Contains(a.Manifest.Runtimes, runtime)
}

// These headers are constructed here for one turn. Nothing supplied by an app is copied into them.
func (s *Server) turnHeaders(ctx context.Context, app, runtime, capability string) (http.Header, error) {
	h := make(http.Header)
	h.Set("X-Skalet-Session-Capability", capability)
	id := engine.ID
	if app != "" {
		id = app
		h.Set("X-Skalet-Session-App", app)
	}
	if s.taskRunner != nil {
		// The gateway resolves credentials after it authenticates the engine and binds a
		// private listener to this turn. No provider credential enters the engine request.
		return h, nil
	}
	env := map[string]string{}
	if a, err := s.Apps.Get(id); err == nil {
		s.each(func(p *Part) {
			if p.runtimeEnv != nil {
				maps.Copy(env, p.runtimeEnv(ctx, id, a.Manifest.Runtimes))
			}
		})
		if app != "" && a.Manifest.Door {
			var err error
			env, err = s.modelSettings(ctx, app, runtime, env)
			if err != nil {
				return nil, err
			}
		}
	} else if app != "" {
		return nil, err
	}
	if len(env) != 0 {
		settings, err := json.Marshal(env)
		if err != nil {
			return nil, err
		}
		h.Set("X-Skalet-Session-Settings", base64.RawStdEncoding.EncodeToString(settings))
	}
	return h, nil
}

type toolSource struct {
	revision string        // the connector's revision when the turn was granted it
	folder   string        // that turn's folder, which a held call keeps
	hold     bool          // the app's own mode, ask: each call is held for the person (held_calls.go)
	wait     time.Duration // how long a held call waits for the person's decision before it answers
}

type availableTool struct {
	name   string
	spec   map[string]any
	source toolSource
}

// catalog is every tool the owner offers turns: the connectors' tools the owner hasn't turned off.
func (o *ownerTools) catalog(app string) []availableTool {
	if o.s.Connectors == nil {
		return nil
	}
	return o.s.connectorCatalog(app)
}

// A turn may narrow the current owner-enabled catalog, each tool granted with the turn's folder. Omission grants no
// external tools, and a tool that isn't there refuses the turn.
func (o *ownerTools) selectTools(app, folder string, names []string) (map[string]toolSource, error) {
	selected, unavailable, err := o.grantTools(app, folder, names)
	if err == nil && len(unavailable) > 0 {
		return nil, web.Fail(http.StatusForbidden, "A requested tool is unavailable or has not been enabled.")
	}
	return selected, err
}

// grantTools grants those of names the catalog has now, each with the turn's folder, and answers the others: a page's
// view of the catalog may be a moment old.
func (o *ownerTools) grantTools(app, folder string, names []string) (map[string]toolSource, []string, error) {
	selected := make(map[string]toolSource, len(names))
	catalog := make(map[string]toolSource)
	if len(names) > 0 {
		for _, tool := range o.catalog(app) {
			catalog[tool.name] = tool.source
		}
	}
	var unavailable []string
	for _, name := range names {
		if _, duplicate := selected[name]; duplicate || slices.Contains(unavailable, name) {
			return nil, nil, web.Fail(http.StatusBadRequest, "A tool was requested twice.")
		}
		source, ok := catalog[name]
		if !ok {
			unavailable = append(unavailable, name)
			continue
		}
		source.folder = folder // a connector call the owner holds keeps it
		selected[name] = source
	}
	return selected, unavailable, nil
}

// listedTools is the catalog's tools, or with grants only those granted, as they were when granted.
func (o *ownerTools) listedTools(app string, grants map[string]toolSource) []map[string]any {
	list := []map[string]any{}
	for _, tool := range o.catalog(app) {
		if grants != nil {
			source, ok := grants[tool.name]
			source.folder, source.hold, source.wait = "", false, 0 // a grant carries its turn's folder and mode; the tool is the same
			if !ok || source != tool.source {
				continue
			}
		}
		list = append(list, tool.spec)
	}
	return list
}
