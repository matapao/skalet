package tasksandbox

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Folders is the folder that holds apps' folders, as it is now: for a page to show, as nothing finds a folder by it.
func (r *Runner) Folders() string { return filepath.Join(r.home, "tasks") }

// PageWritable says whether an app's page may write name, a relative path, in one of its folders: nothing hidden,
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

// OpenFolder opens an app's named folder, for its files to be reached: found only by the records the runner
// wrote when a turn made it (OpenWorkspace with that key), never made here, and only when the folder's own record names
// the same app and folder. The caller closes the root, and goes through it, so nothing outside the folder is reached.
func (r *Runner) OpenFolder(app, key string) (*os.Root, error) {
	if app == "" || !sessionID.MatchString(key) {
		return nil, ErrUnknownSession
	}
	records := filepath.Join(r.home, ".skalet-task-records")
	folder, err := os.ReadFile(filepath.Join(records, namedRecord(app, key))) // #nosec G304 -- private service records are addressed by validated UUIDs or hashes.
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

// MakeFolder is OpenFolder for a page that puts files in a named folder, before its first turn too: a folder no turn
// has used yet is made, recorded as a turn records it (OpenWorkspace with that key), bound to the app with no runtime
// yet, and its first turn finds the files there.
func (r *Runner) MakeFolder(ctx context.Context, app, key string) (*os.Root, error) {
	if root, err := r.OpenFolder(app, key); err == nil {
		return root, nil
	}
	if app == "" || key == "" {
		return nil, ErrUnknownSession
	}
	if w, err := r.openWorkspace(ctx, app, "", key, ""); err == nil {
		w.Close() // a named workspace stays when closed
	}
	return r.OpenFolder(app, key) // made here, or by a first turn made at the same time
}

// folderStopWait is how long removing a folder waits for a turn ending there: its request was cancelled, and its
// runtime is stopping. Run kills the runtime's process tree at once and gives its output 2 seconds to close
// (processTree's WaitDelay); the rest is the turn's own end. A turn whose request still goes is not waited for.
const folderStopWait = 5 * time.Second

// sessionRecord is the name of a session's record: its id's digest (Bind).
var sessionRecord = regexp.MustCompile(`^[0-9a-f]{64}$`)

// RemoveFolder removes an app's named folder outright, with all the runner keeps for it: its files, the records of its
// sessions, which no turn resumes after, and the record of its name, which a later turn or page makes anew. Nothing is
// followed out of it: the folder goes through a root at the runner's folders, a link in it as a link. A turn ending
// there is waited for (folderStopWait); one whose request still goes, or a runtime another service runs there, refuses
// it (ErrWorkspaceBusy). A name the app has no folder by is ErrUnknownSession. What fails part way leaves the name, and
// removing it again goes on.
func (r *Runner) RemoveFolder(ctx context.Context, app, key string) error {
	if app == "" || !sessionID.MatchString(key) {
		return ErrUnknownSession
	}
	records := filepath.Join(r.home, ".skalet-task-records")
	name := namedRecord(app, key)
	raw, err := os.ReadFile(filepath.Join(records, name)) // #nosec G304 -- private service records are addressed by validated UUIDs or hashes.
	if err != nil || !taskID.Match(raw) {
		return ErrUnknownSession
	}
	folder := string(raw)
	// A folder named before its first turn failed to make it has no record of its own yet: its name goes all the same.
	if data, err := os.ReadFile(filepath.Join(records, folder+".json")); err == nil { // #nosec G304 G703 -- a validated UUID in the private service records.
		var owner workspaceOwner
		if json.Unmarshal(data, &owner) != nil || owner.App != app || owner.Key != key {
			return ErrUnknownSession
		}
	}
	if err := r.stopped(ctx, folder); err != nil {
		return err
	}
	locks := []string{name + ".lock", folder + ".owner.lock", folder + ".launch.lock"}
	var held []*os.File
	defer func() {
		for _, f := range held {
			_ = f.Close()
		}
	}()
	for _, lock := range locks {
		f, err := lockWorkspace(filepath.Join(records, lock))
		if err != nil {
			return ErrWorkspaceBusy // a turn opening the name, working there, or its runtime still running
		}
		held = append(held, f)
	}
	if !names(records, app, key, folder) {
		return ErrUnknownSession // removed, or named anew, before its locks were taken
	}
	tasks, err := os.OpenRoot(filepath.Join(r.home, "tasks"))
	if err != nil {
		return err
	}
	err = tasks.RemoveAll(folder)
	_ = tasks.Close()
	if err != nil {
		return err
	}
	if err := forgetSessions(records, folder); err != nil {
		return err
	}
	for _, record := range []string{folder + ".json", name} {
		if err := os.Remove(filepath.Join(records, record)); err != nil && !errors.Is(err, fs.ErrNotExist) { // #nosec G703 -- a validated UUID's or a hash's record in the private service records.
			return err
		}
	}
	// Its locks go while they are held: a turn that opened one before finds it held, and one that opens one after finds
	// no name (openWorkspace). Windows keeps a lock open no one may remove, and runs no turn.
	for _, lock := range locks {
		_ = os.Remove(filepath.Join(records, lock)) // #nosec G703 -- a validated UUID's or a hash's lock in the private service records.
	}
	return nil
}

// stopped waits for the turn that holds folder when it is ending, its request cancelled and its runtime stopping, until
// it lets the folder go, within folderStopWait and while ctx goes. One whose request still goes is not waited for.
func (r *Runner) stopped(ctx context.Context, folder string) error {
	r.mu.Lock()
	h := r.open[folder]
	r.mu.Unlock()
	if h == nil {
		return nil
	}
	if h.turn && h.ctx.Err() == nil {
		return ErrWorkspaceBusy
	}
	wait, cancel := context.WithTimeout(ctx, folderStopWait)
	defer cancel()
	select {
	case <-h.free:
		return nil
	case <-wait.Done():
		return ErrWorkspaceBusy
	}
}

// forgetSessions removes the records of the sessions bound to folder (Bind): none resumes there after.
func forgetSessions(records, folder string) error {
	entries, err := os.ReadDir(records)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !sessionRecord.MatchString(entry.Name()) {
			continue
		}
		record := filepath.Join(records, entry.Name())
		data, err := os.ReadFile(record) // #nosec G304 -- a session's record, by its digest, in the private service records.
		if err != nil {
			return err
		}
		_, bound, _ := strings.Cut(string(data), "\n") // its scope, then its folder, then whether it is its runtime's own
		if bound, _, _ = strings.Cut(bound, "\n"); bound == folder {
			if err := os.Remove(record); err != nil {
				return err
			}
		}
	}
	return nil
}
