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

// Folders is the folder that holds apps' folders, each with its runtime's home beside it (homeOf), as it is now: for a
// page to show, as nothing finds a folder by it.
func (r *Runner) Folders() string { return filepath.Join(r.home, "tasks") }

// PageWritable says whether an app's page may write name, a relative path, in one of its folders: nothing hidden,
// where runtimes find settings for the folder they work in (.claude, .codex, .agents, .mcp.json), which a page would
// otherwise set for the runtimes its turns start. Their state, and their home's settings, are beside the folder, in
// the runtime's home, which no page reaches.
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
// the same app and folder. The caller closes the root, and goes through it, so nothing outside the folder is reached,
// the runtime's home beside it included.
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

// RemoveFolder removes an app's named folder outright, with all the runner keeps for it: its files, the runtime's home
// beside it, what the runtimes keep in their own folders (own, by runtime) of its sessions on their own sign-in
// (ownSessions), the records of its sessions, which no turn resumes after, and the record of its name, which a later
// turn or page makes anew. Nothing is followed out of it: the folder and its home go through a root at the runner's
// folders, a link in them as a link, and what a runtime keeps through a root at its own folder. A turn ending there is
// waited for (folderStopWait); one whose request still goes, or a runtime another service runs there, refuses it
// (ErrWorkspaceBusy). A name the app has no folder by is ErrUnknownSession. What fails part way leaves the name and its
// sessions' records, and removing it again goes on.
func (r *Runner) RemoveFolder(ctx context.Context, app, key string, own map[string]string) error {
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
	err = errors.Join(tasks.RemoveAll(folder), tasks.RemoveAll(homeOf(folder)))
	_ = tasks.Close()
	if err != nil {
		return err
	}
	sessions, owned, err := boundSessions(records, app, key, folder)
	if err != nil {
		return err
	}
	for runtime, ids := range owned {
		if err := forgetOwn(own[runtime], ownSessions[runtime], ids); err != nil {
			return err
		}
	}
	for _, record := range append(sessions, folder+".json", name) {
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

// boundSessions are the records of the sessions bound to folder, app's key (Bind), by name: their ids' digests. Those
// on a runtime's own sign-in are also by that runtime, which their scope says (scopeOf).
func boundSessions(records, app, key, folder string) ([]string, map[string]map[string]bool, error) {
	entries, err := os.ReadDir(records)
	if err != nil {
		return nil, nil, err
	}
	var bound []string
	own := map[string]map[string]bool{}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !sessionRecord.MatchString(entry.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(records, entry.Name())) // #nosec G304 -- a session's record, by its digest, in the private service records.
		if err != nil {
			return nil, nil, err
		}
		scope, rest, _ := strings.Cut(string(data), "\n") // its scope, then its folder, then whether it is its runtime's own
		at, mark, _ := strings.Cut(rest, "\n")
		if at != folder {
			continue
		}
		bound = append(bound, entry.Name())
		for runtime := range ownSessions {
			if mark == ownSession && scope+"\n" == scopeOf(app, runtime, key) {
				if own[runtime] == nil {
					own[runtime] = map[string]bool{}
				}
				own[runtime][entry.Name()] = true
			}
		}
	}
	return bound, own, nil
}
