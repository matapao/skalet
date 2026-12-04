package server

import (
	"net/http"
	"os"

	"skalet.app/skalet/internal/resource"
	"skalet.app/skalet/internal/tasksandbox"
	"skalet.app/skalet/internal/web"
)

// taskFiles lets an app's page reach its own named tasks' folders, for what their runtimes wrote and what the page puts
// there for them: GET /.skalet/host/session?task=KEY&op=list|read&path=REL, and POST with op=write|mkdir, a write's
// body the file's bytes. Below the task's folder only, a file 8 MiB at most (resource), and nothing hidden written
// (tasksandbox.PageWritable). A task the app never ran is not found to read, and a change makes its folder, for the
// files a person gives a task before its first turn.
func (s *Server) taskFiles(w http.ResponseWriter, r *http.Request, app string) {
	query := r.URL.Query()
	for name := range query {
		if name != "task" && name != "op" && name != "path" {
			web.ReplyError(w, web.Fail(http.StatusBadRequest, "Ask for a task, an operation and a path only."))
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
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "A page changes a task's folder with write or mkdir."))
		return
	}
	if change && !tasksandbox.PageWritable(name) {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "A page writes nothing hidden in a task's folder: runtimes keep their state and settings there."))
		return
	}
	var root *os.Root
	var err error
	if change {
		root, err = s.taskRunner.MakeTaskFiles(r.Context(), app, query.Get("task"))
	} else {
		root, err = s.taskRunner.OpenTaskFiles(app, query.Get("task"))
	}
	if err != nil {
		web.ReplyError(w, web.Fail(http.StatusNotFound, "This app has no task by that name."))
		return
	}
	defer func() { _ = root.Close() }()
	if change && tasksandbox.Linked(root, name) {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "A page writes through no link in a task's folder."))
		return
	}
	if !change {
		resource.ServeReadOnly(w, root, op, name)
		return
	}
	resource.ServeChange(w, root, op, name, r.Body)
}
