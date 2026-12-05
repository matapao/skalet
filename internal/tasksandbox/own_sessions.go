package tasksandbox

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// sessionEntries is where a runtime keeps entries of a session on its own sign-in in its own folder (CLAUDE_CONFIG_DIR,
// CODEX_HOME), which go with the folder the session was bound to (RemoveFolder): in dir, depth folders down, each by a
// name whose first group is the session's id as the runtime gave it (Bind). Pruned, the folder an entry is in goes
// once its last entry has gone.
type sessionEntries struct {
	dir   string
	depth int
	name  *regexp.Regexp
	prune bool
}

// runtimeID is a session's id where its runtime names its files: Claude Code's, which the turn gives it, and Codex's
// thread's, each a UUID in lower case.
const runtimeID = `([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`

// alone is an entry named by its session's id alone.
var alone = regexp.MustCompile(`^` + runtimeID + `$`)

// rollout is a Codex thread's rollout, named by when it began and its id, then the id of one a revert made, plain or
// compressed (codex-rs/rollout/src/rollout_file_name.rs, compression.rs).
var rollout = regexp.MustCompile(`^rollout-\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2}-` + runtimeID + `(?:_[0-9a-f-]{36})?\.jsonl(?:\.zst)?$`)

// ownSessions is what each runtime keeps of a session in its own folder, by runtime. What it keeps of its sessions
// together stays: Claude Code's prompt history and its record of its projects (.claude.json), whose lines its
// documentation doesn't give, and Codex's threads in its SQLite databases, their conversations too since 0.148, which
// it passes over once a thread's rollout is gone; Codex's prompt history and its threads' names, which its turns don't
// write, too.
var ownSessions = map[string][]sessionEntries{
	// Claude Code's application data, as its documentation lists it (code.claude.com/docs/en/claude-directory). In the
	// folder of the session's project, which is its working folder's and so the removed folder's alone: its transcript,
	// those it set aside, and its folder of subagents', tool results and MCP tasks. Then its files' snapshots, its
	// environment, and its images (2.1.274 and earlier), uploads and mods.
	"claude-code": {
		{dir: "projects", depth: 1, prune: true, name: regexp.MustCompile(`^` + runtimeID + `(?:\.jsonl|\.orphaned-.+\.jsonl|\.jsonl\.superseded-.+)?$`)},
		{dir: "file-history", name: alone}, {dir: "session-env", name: alone}, {dir: "image-cache", name: alone},
		{dir: "uploads", name: alone}, {dir: "dev-mods", name: alone},
	},
	// Codex's, as its source has them from 0.113 to 0.174 (codex-rs/rollout, codex-rs/core/src/shell_snapshot.rs): the
	// thread's rollouts, in the folder of the day it began (shared with the day's other threads, which keep it) and
	// archived; its shell's snapshots, which a crash leaves; its writer's lock.
	"codex": {
		{dir: "sessions", depth: 3, name: rollout}, {dir: "archived_sessions", name: rollout},
		{dir: "shell_snapshots", name: regexp.MustCompile(`^` + runtimeID + `\.(?:\d+\.(?:sh|ps1)|tmp-\d+|sh)$`)},
		{dir: "thread-writer-locks", name: regexp.MustCompile(`^` + runtimeID + `\.lock$`)},
	},
}

// forgetOwn removes, from a runtime's own folder, what the runtime keeps there of sessions, named by their records (their
// ids' digests): through a root at the folder, so nothing outside it is reached, no link is followed and a link goes
// as a link. What isn't there is gone already.
func forgetOwn(folder string, entries []sessionEntries, sessions map[string]bool) error {
	if !filepath.IsAbs(folder) {
		return errors.New("a runtime's own folder is named in full")
	}
	root, err := os.OpenRoot(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for _, e := range entries {
		if err := e.forget(root, e.dir, e.depth, sessions); err != nil {
			return err
		}
	}
	return nil
}

// forget removes the sessions' entries depth folders below dir, through folders only, and dir when it is pruned and
// they leave it empty.
func (e sessionEntries) forget(root *os.Root, dir string, depth int, sessions map[string]bool) error {
	listed, err := list(root, dir, -1)
	if err != nil {
		return err
	}
	removed := false
	for _, entry := range listed {
		name := filepath.Join(dir, entry.Name())
		if depth > 0 {
			if err := e.forget(root, name, depth-1, sessions); err != nil {
				return err
			}
			continue
		}
		if id := e.name.FindStringSubmatch(entry.Name()); len(id) > 1 && sessions[digest(id[1])] {
			if err := root.RemoveAll(name); err != nil {
				return err
			}
			removed = true
		}
	}
	if !removed || !e.prune {
		return nil
	}
	if left, err := list(root, dir, 1); err != nil || len(left) > 0 {
		return err
	}
	return root.Remove(dir)
}

// list is what dir, below root, holds, up to n entries (all for n < 1): nothing when it is no folder, not there, a file
// or a link, which isn't followed.
func list(root *os.Root, dir string, n int) ([]fs.DirEntry, error) {
	info, err := root.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f, err := root.Open(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	entries, err := f.ReadDir(n)
	if errors.Is(err, io.EOF) {
		err = nil // an empty folder, asked for n > 0
	}
	return entries, err
}
