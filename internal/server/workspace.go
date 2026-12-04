package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"regexp"
	"skalet.app/skalet/internal/files"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/internal/workspace"
	"skalet.app/skalet/schemas"
	"strconv"
)

// The owner’s tabs and installed PWA share layouts and explicitly kept views. Temporary views stay in their window.
type workspaceState struct {
	Revision uint64                     `json:"revision"`
	Layout   json.RawMessage            `json:"layout"`
	Views    map[string]json.RawMessage `json:"views"`
}

var viewID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)

// The workspace's record bounds what it keeps, as it is read and written whole at every change: a layout far larger
// than a screen's arrangement, and views kept for the person to come back to, more than they keep and each a page's
// worth.
const (
	layoutBytes   = 128 << 10
	keptViews     = 128
	keptViewBytes = 16 << 20
)

func (s *Server) workspaceRoutes() {
	s.Launcher.Handle("GET /api/workspace", s.workspace)
	s.Launcher.Handle("POST /api/workspace/actions", s.workspace)
	s.Launcher.Handle("PUT /api/workspace/layout", s.workspace)
	s.Launcher.Handle("PUT /api/workspace/views/{id}", s.workspace)
	s.Launcher.Handle("DELETE /api/workspace/views/{id}", s.workspace)
}
func (s *Server) workspace(w http.ResponseWriter, r *http.Request) {
	var payload json.RawMessage
	var edit struct {
		workspace.Action
		Legacy json.RawMessage
	}
	if r.Method == http.MethodPost {
		body, err := web.ReadJSON(r, layoutBytes)
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		if _, err = schemas.Parse("workspace-action", body); err != nil {
			web.ReplyError(w, web.Fail(400, err.Error()))
			return
		}
		if json.Unmarshal(body, &edit) != nil {
			web.ReplyError(w, web.Fail(400, "Invalid workspace edit."))
			return
		}
	}
	id := r.PathValue("id")
	if id != "" && !viewID.MatchString(id) {
		web.ReplyError(w, web.Fail(400, "Invalid view ID."))
		return
	}
	if r.Method == http.MethodPut {
		schema, limit := "workspace-layout", int64(layoutBytes)
		if id != "" {
			schema, limit = "temporary-view", 2<<20
		}
		body, err := web.ReadJSON(r, limit)
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		if _, err = schemas.Parse(schema, body); err != nil {
			web.ReplyError(w, web.Fail(400, err.Error()))
			return
		}
		payload = body
	}
	s.workspaceMu.Lock()
	defer s.workspaceMu.Unlock()
	path := s.Data.State("workspace.json")
	state := workspaceState{Views: map[string]json.RawMessage{}}
	data, err := os.ReadFile(path) // #nosec G304 -- fixed owner workspace record in the service’s data directory
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		web.ReplyError(w, err)
		return
	}
	if len(data) > 0 {
		if err = json.Unmarshal(data, &state); err != nil {
			web.ReplyError(w, err)
			return
		}
	}
	if r.Method == http.MethodGet {
		web.Reply(w, 200, state)
		return
	}
	switch {
	case id == "":
		if r.Header.Get("If-Match") != strconv.Quote(strconv.FormatUint(state.Revision, 10)) {
			web.Reply(w, 409, state)
			return
		}
		if r.Method == http.MethodPost {
			base := state.Layout
			if (len(base) == 0 || string(base) == "null") && edit.Scope == "workspace" && edit.Do == "boot" {
				base = edit.Legacy
			}
			next, err := workspace.Apply(base, edit.Action, s.workspaceOrigins())
			if err != nil {
				web.ReplyError(w, web.Fail(400, err.Error()))
				return
			}
			payload, err = json.Marshal(next)
			if err != nil {
				web.ReplyError(w, err)
				return
			}
			if len(payload) > layoutBytes {
				web.ReplyError(w, web.Fail(413, "The workspace layout is too large."))
				return
			}
			var current bytes.Buffer
			if json.Compact(&current, state.Layout) == nil && bytes.Equal(current.Bytes(), payload) {
				replyLayout(w, state)
				return
			}
		}
		state.Layout = payload
		state.Revision++
	case r.Method == http.MethodDelete:
		delete(state.Views, id)
	default:
		if state.Views == nil {
			state.Views = map[string]json.RawMessage{}
		}
		state.Views[id] = payload
		size := 0
		for _, v := range state.Views {
			size += len(v)
		}
		if len(state.Views) > keptViews || size > keptViewBytes {
			web.ReplyError(w, web.Fail(413, "Remove a kept view before saving another."))
			return
		}
	}
	if err := files.WriteJSON(path, state); err != nil {
		web.ReplyError(w, err)
		return
	}
	if r.Method == http.MethodPost {
		replyLayout(w, state)
		return
	}
	web.Reply(w, 200, map[string]uint64{"revision": state.Revision})
}

func replyLayout(w http.ResponseWriter, state workspaceState) {
	web.Reply(w, 200, struct {
		Revision uint64          `json:"revision"`
		Layout   json.RawMessage `json:"layout"`
	}{state.Revision, state.Layout})
}

func (s *Server) workspaceOrigins() map[string]bool {
	origins := map[string]bool{}
	if s.Apps != nil {
		for _, app := range s.Apps.List() {
			for _, l := range app.View().Listeners {
				if l.Audience == "owner" && l.URL != nil {
					origins[*l.URL] = true
				}
			}
		}
	}
	return origins
}
