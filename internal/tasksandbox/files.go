package tasksandbox

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Tasks is the folder that holds the task folders, as it is now: for a page to show, as nothing finds a task by it.
func (r *Runner) Tasks() string { return filepath.Join(r.home, "tasks") }

// PageWritable says whether an app's page may write name, a relative path, in one of its task folders: nothing hidden,
// where runtimes keep their state and find their settings (.config, .claude, .codex, .agents, .mcp.json), which a page
// would otherwise set for the runtimes its turns start.
func PageWritable(name string) bool {
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

// Linked says whether name, below root, goes through a symbolic link in a folder on its way: a page's write never does,
// as a link a runtime made there could lead it where PageWritable refuses. Each folder on the way is looked at in turn,
// so the first link found is the one that would be followed.
func Linked(root *os.Root, name string) bool {
	parts := strings.Split(name, "/")
	for i := 1; i < len(parts); i++ {
		info, err := root.Lstat(strings.Join(parts[:i], "/"))
		if err != nil {
			return false // nothing there: the write fails on its own
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

// OpenTaskFiles opens an app's named task workspace, for its files to be reached: found only by the records the runner
// wrote when a turn made it (OpenWorkspace with that key), never made here, and only when the folder's own record names
// the same app and task. The caller closes the root, and goes through it, so nothing outside the folder is reached.
func (r *Runner) OpenTaskFiles(app, key string) (*os.Root, error) {
	if app == "" || !sessionID.MatchString(key) {
		return nil, ErrUnknownSession
	}
	records := filepath.Join(r.home, ".skalet-task-records")
	pair, _ := json.Marshal([]string{app, key})
	folder, err := os.ReadFile(filepath.Join(records, "named-"+digest(string(pair)))) // #nosec G304 -- private service records are addressed by validated UUIDs or hashes.
	if err != nil || !taskID.Match(folder) {
		return nil, ErrUnknownSession
	}
	raw, err := os.ReadFile(filepath.Join(records, string(folder)+".json")) // #nosec G304 G703 -- a validated UUID in the private service records.
	var owner workspaceOwner
	if err != nil || json.Unmarshal(raw, &owner) != nil || owner.App != app || owner.Key != key {
		return nil, ErrUnknownSession
	}
	root, err := os.OpenRoot(filepath.Join(r.home, "tasks", string(folder)))
	if err != nil {
		return nil, ErrUnknownSession
	}
	return root, nil
}

// MakeTaskFiles is OpenTaskFiles for a page that puts files in a named task, before its first turn too: a task never run
// gets its folder, recorded as a turn records it (OpenWorkspace with that key), bound to the app and the task with no
// runtime yet, and its first turn finds the files there.
func (r *Runner) MakeTaskFiles(ctx context.Context, app, key string) (*os.Root, error) {
	if root, err := r.OpenTaskFiles(app, key); err == nil {
		return root, nil
	}
	if app == "" || key == "" {
		return nil, ErrUnknownSession
	}
	if w, err := r.openWorkspace(ctx, app, "", key, ""); err == nil {
		w.Close() // a named workspace stays when closed
	}
	return r.OpenTaskFiles(app, key) // made here, or by a first turn made at the same time
}
