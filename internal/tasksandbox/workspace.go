package tasksandbox

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var ErrUnknownSession = errors.New("this session has no workspace for this app and runtime")

// ErrWorkspaceBusy is a workspace another turn holds: one turn at a time works in it.
var ErrWorkspaceBusy = errors.New("this workspace already has an active turn")

type workspaceOwner struct {
	App     string `json:"app"`
	Runtime string `json:"runtime"`
	Key     string `json:"key,omitempty"`
}

type Workspace struct {
	Folder, Session string
	// Own is whether the session runs on its runtime's own sign-in, in that runtime's sandbox, rather than on an
	// endpoint's model in Skalet's: kept with the session when it is bound, so it resumes as it began.
	Own                   bool
	bound, records, scope string
	lock                  *os.File
	unboundDir            string
	free                  func() // lets the folder go, for RemoveFolder (holding)
}

func uuid() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

// writeOnce publishes a complete private record. A racing writer cannot replace it.
func writeOnce(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, "pending-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Link(f.Name(), filepath.Join(dir, name))
}

// OpenWorkspace opens a session's workspace, bound to its app and runtime by a record named by the session's digest. A
// named workspace (key) is found again by the record its app and key name (namedFolder).
func (r *Runner) OpenWorkspace(ctx context.Context, app, runtime, key, session string) (*Workspace, error) {
	if runtime != "codex" && runtime != "claude-code" {
		return nil, ErrUnknownSession
	}
	return r.openWorkspace(ctx, app, runtime, key, session)
}

// openWorkspace is OpenWorkspace for any runtime: none, for a named folder a page makes before its first turn.
func (r *Runner) openWorkspace(ctx context.Context, app, runtime, key, session string) (*Workspace, error) {
	if (key != "" && !sessionID.MatchString(key)) || (session != "" && !sessionID.MatchString(session)) {
		return nil, ErrUnknownSession
	}
	if err := checkWorkspaceDir(ctx, r.home, "parent"); err != nil {
		return nil, err
	}
	root, records := filepath.Join(r.home, "tasks"), filepath.Join(r.home, ".skalet-task-records")
	for _, dir := range []string{root, records} {
		if err := checkWorkspaceDir(ctx, dir, "create"); err != nil {
			return nil, err
		}
	}
	owner := workspaceOwner{App: app, Runtime: runtime, Key: key}
	w := &Workspace{Folder: uuid(), Session: session, bound: session, records: records, scope: scopeOf(app, runtime, key)}
	if session != "" {
		raw, err := os.ReadFile(filepath.Join(records, digest(session))) // #nosec G304 -- private service records are addressed by validated UUIDs or hashes.
		if err != nil || !strings.HasPrefix(string(raw), w.scope) {
			return nil, ErrUnknownSession
		}
		folder, own, _ := strings.Cut(strings.TrimPrefix(string(raw), w.scope), "\n")
		w.Folder, w.Own = folder, own == ownSession
		if !taskID.MatchString(w.Folder) || (own != "" && !w.Own) {
			return nil, ErrUnknownSession
		}
	}
	if key != "" {
		named, err := namedFolder(records, owner, session == "")
		if err != nil {
			return nil, err
		}
		if session != "" && named != w.Folder {
			return nil, ErrUnknownSession
		}
		w.Folder = named
	}
	lock, err := lockWorkspace(filepath.Join(records, w.Folder+".owner.lock"))
	if err != nil {
		return nil, ErrWorkspaceBusy
	}
	w.lock = lock
	w.free = r.holding(ctx, w.Folder, runtime != "") // a page making the folder has no runtime, and holds it a moment
	if key != "" && !names(records, app, key, w.Folder) {
		w.Close() // RemoveFolder took the name away, with its folder, before the folder's lock was taken here
		return nil, ErrUnknownSession
	}
	if err := w.prepare(ctx, root, owner); err != nil {
		w.Close()
		return nil, err
	}
	if w.Session == "" {
		w.Session = uuid()
	}
	return w, nil
}

func (w *Workspace) prepare(ctx context.Context, root string, owner workspaceOwner) error {
	meta := filepath.Join(w.records, w.Folder+".json")
	mode := "create"
	if w.bound != "" {
		mode = "resume"
	}
	if raw, err := os.ReadFile(meta); err == nil { // #nosec G304 -- private service records are addressed by validated UUIDs or hashes.
		var existing workspaceOwner
		if json.Unmarshal(raw, &existing) != nil || existing.App != owner.App || existing.Key != owner.Key {
			return ErrUnknownSession
		}
		mode = "resume"
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := checkWorkspaceDir(ctx, filepath.Join(root, w.Folder), mode); err != nil {
		return err
	}
	if mode == "create" {
		if owner.Key == "" && w.bound == "" {
			w.unboundDir = filepath.Join(root, w.Folder)
		}
		data, _ := json.Marshal(owner)
		return writeOnce(w.records, w.Folder+".json", data)
	}
	return nil
}

// scopeOf is the first line of the record of a session of app's runtime in its folder key (Bind): their digest, which
// a session of another app, runtime or folder doesn't resume.
func scopeOf(app, runtime, key string) string {
	scope := runtime
	if key != "" || app != "" {
		fields := []string{app, runtime}
		if key != "" {
			fields = append(fields, key)
		}
		data, _ := json.Marshal(fields)
		scope = string(data)
	}
	return digest(scope) + "\n"
}

// namedRecord is the record that names the folder of app's key.
func namedRecord(app, key string) string {
	pair, _ := json.Marshal([]string{app, key})
	return "named-" + digest(string(pair))
}

// names says whether app's key names folder now.
func names(records, app, key, folder string) bool {
	named, err := os.ReadFile(filepath.Join(records, namedRecord(app, key))) // #nosec G304 -- private service records are addressed by validated UUIDs or hashes.
	return err == nil && string(named) == folder
}

func namedFolder(records string, owner workspaceOwner, create bool) (string, error) {
	name := namedRecord(owner.App, owner.Key)
	lock, err := lockWorkspace(filepath.Join(records, name+".lock"))
	if err != nil {
		return "", ErrWorkspaceBusy // another turn is opening the same named folder
	}
	defer func() { _ = lock.Close() }()
	if raw, err := os.ReadFile(filepath.Join(records, name)); err == nil { // #nosec G304 -- private service records are addressed by validated UUIDs or hashes.
		if !taskID.Match(raw) {
			return "", ErrUnknownSession
		}
		return string(raw), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if !create {
		return "", ErrUnknownSession
	}
	folder := uuid()
	if err := writeOnce(records, name, []byte(folder)); err != nil {
		return "", err
	}
	return folder, nil
}

// holder is a workspace's hold on its folder: a turn's, while the turn's request (ctx) goes, or a page's, making the
// folder, a moment. free is closed once the workspace lets the folder go.
type holder struct {
	ctx  context.Context
	turn bool
	free chan struct{}
}

// holding records that a workspace holds folder, for RemoveFolder to wait for one that is ending, and answers what lets
// it go.
func (r *Runner) holding(ctx context.Context, folder string, turn bool) func() {
	h := &holder{ctx: ctx, turn: turn, free: make(chan struct{})}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.open == nil {
		r.open = map[string]*holder{}
	}
	r.open[folder] = h
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.open[folder] == h {
			delete(r.open, folder)
		}
		close(h.free)
	}
}

// ownSession ends the record of a session on its runtime's own sign-in.
const ownSession = "own"

func (w *Workspace) Bind(id string) error {
	if !sessionID.MatchString(id) || (w.bound != "" && w.bound != id) {
		return ErrUnknownSession
	}
	if w.bound == id {
		return nil
	}
	record := w.scope + w.Folder
	if w.Own {
		record += "\n" + ownSession
	}
	if err := writeOnce(w.records, digest(id), []byte(record)); err != nil {
		return ErrUnknownSession
	}
	w.bound = id
	return nil
}
func (w *Workspace) Close() {
	if w.lock == nil {
		return
	}
	if w.unboundDir != "" && w.bound == "" {
		_ = os.RemoveAll(w.unboundDir)
		_ = os.RemoveAll(homeOf(w.unboundDir))
		_ = os.Remove(filepath.Join(w.records, w.Folder+".json"))
	}
	_ = w.lock.Close()
	w.lock = nil
	w.free()
}
