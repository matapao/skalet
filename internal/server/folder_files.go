package server

import (
	"errors"
	"net/http"
	"os"

	"skalet.app/skalet/internal/resource"
	"skalet.app/skalet/internal/tasksandbox"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// folderFiles lets an app's page reach its own named folders, for what their runtimes wrote and what the page puts there
// for them: GET /.skalet/host/session?folder=NAME&op=list|read&path=REL, and POST with op=write|mkdir, a write's body
// the file's bytes. Below the folder only, a file 8 MiB at most (resource), and nothing hidden written
// (tasksandbox.PageWritable). A folder no turn has used is not found to read, and a change makes it, for the files a
// person gives before its first turn.
func (s *Server) folderFiles(w http.ResponseWriter, r *http.Request, app string) {
	query := r.URL.Query()
	for name := range query {
		if name != "folder" && name != "op" && name != "path" {
			web.ReplyError(w, web.Fail(http.StatusBadRequest, "Ask for a folder, an operation and a path only."))
			return
		}
	}
	if s.taskRunner == nil {
		web.ReplyError(w, web.Fail(http.StatusServiceUnavailable, taskIsolationRequired))
		return
	}
	// Only a POST changes anything: a HEAD, which the GET route also takes and no front refuses from another origin,
	// reads as a GET does.
	op, name, change := query.Get("op"), query.Get("path"), r.Method == http.MethodPost
	if change && op != "write" && op != "mkdir" {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "A page changes a folder with write or mkdir."))
		return
	}
	if change && !tasksandbox.PageWritable(name) {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "A page writes nothing hidden in a folder: runtimes keep their state and settings there."))
		return
	}
	var root *os.Root
	var err error
	if change {
		root, err = s.taskRunner.MakeFolder(r.Context(), app, query.Get("folder"))
	} else {
		root, err = s.taskRunner.OpenFolder(app, query.Get("folder"))
	}
	if err != nil {
		web.ReplyError(w, web.Fail(http.StatusNotFound, "This app has no folder by that name."))
		return
	}
	defer func() { _ = root.Close() }()
	if change && tasksandbox.Linked(root, name) {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "A page writes through no link in a folder."))
		return
	}
	if !change {
		resource.ServeReadOnly(w, root, op, name)
		return
	}
	resource.ServeChange(w, root, op, name, r.Body)
}

// turnFiles checks the files an app's page gives its turn (schemas/assistant-turn): each a regular file in the turn's
// named folder, by a path below it that goes through no link, as folderFiles reaches it. Skalet's own turns, and a
// turn with no named folder, have none.
func (s *Server) turnFiles(app, folder string, files []tasksandbox.File) error {
	switch {
	case app == "":
		return web.Fail(http.StatusBadRequest, "Skalet's own turns take no files: what you ask goes to the runtime as it is.")
	case folder == "" || folder == "none":
		return web.Fail(http.StatusBadRequest, "A turn's files are in its named folder: name the turn's folder.")
	case s.taskRunner == nil:
		return web.Fail(http.StatusServiceUnavailable, taskIsolationRequired)
	}
	root, err := s.taskRunner.OpenFolder(app, folder)
	if err != nil {
		return web.Fail(http.StatusNotFound, "This app has no folder by that name.")
	}
	defer func() { _ = root.Close() }()
	return givenFiles(root, files)
}

// givenFiles refuses files a turn can't be given from the folder root holds, saying which and why.
func givenFiles(root *os.Root, files []tasksandbox.File) error {
	if err := tasksandbox.CheckFiles(root, files); err != nil {
		return web.Fail(http.StatusBadRequest, "A turn is given files of its folder only: "+err.Error()+".")
	}
	return nil
}

// removeFolder removes one of an app's named folders outright, at its page's request: DELETE
// /.skalet/host/session?folder=NAME (schemas/folder-remove), answered 204. All Skalet keeps for it goes with it: its
// files, its sessions, which no turn resumes after, with what the runtimes keep of those on their own sign-in in their
// own folders (tasksandbox.RemoveFolder), and its held calls. A turn ending there is waited for, a few seconds at most;
// one whose request still goes refuses it, 409, as one that hasn't ended by then. Grants are a turn's own, and go with
// it.
func (s *Server) removeFolder(w http.ResponseWriter, r *http.Request, app string) {
	query := map[string]any{}
	for name, values := range r.URL.Query() {
		query[name] = values[0]
		if len(values) != 1 {
			query[name] = nil
		}
	}
	if schemas.Check("folder-remove", query) != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "Name the folder to remove, once, and nothing else."))
		return
	}
	if s.taskRunner == nil {
		web.ReplyError(w, web.Fail(http.StatusServiceUnavailable, taskIsolationRequired))
		return
	}
	folder := r.URL.Query().Get("folder")
	err := s.taskRunner.RemoveFolder(r.Context(), app, folder, s.Runtimes.Folders())
	switch {
	case errors.Is(err, tasksandbox.ErrUnknownSession):
		web.ReplyError(w, web.Fail(http.StatusNotFound, "This app has no folder by that name."))
		return
	case errors.Is(err, tasksandbox.ErrWorkspaceBusy):
		web.ReplyError(w, web.Fail(http.StatusConflict, "A turn is running in this folder: stop it first."))
		return
	case err != nil:
		web.ReplyError(w, web.Fail(http.StatusInternalServerError, "Skalet could not remove the whole folder: remove it again."))
		return
	}
	if s.Held != nil && s.Held.Forget(app, folder) != nil {
		web.ReplyError(w, web.Fail(http.StatusInternalServerError, "Skalet removed the folder, but not all its held calls."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
