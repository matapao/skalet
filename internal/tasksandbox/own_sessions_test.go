//go:build !windows

package tasksandbox

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// bindOwn binds a session of app's runtime to its folder key, on the runtime's own sign-in or an endpoint's model, and
// answers the folder.
func bindOwn(t *testing.T, r *Runner, app, runtime, key, id string, own bool) string {
	t.Helper()
	w, err := r.OpenWorkspace(t.Context(), app, runtime, key, "")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	w.Own = own
	if err := w.Bind(id); err != nil {
		t.Fatal(err)
	}
	return w.Folder
}

// ownFixture is a runner with sessions of three folders, on both runtimes' own sign-in, and those runtimes' own
// folders laid out as Claude Code's documentation and Codex's source say: two sessions of each runtime in the folder
// to remove, a session there on an endpoint's model, and sessions of the app's other folder and of another app's
// folder by the same name, with links out of the own folders and a file outside they lead to.
type ownFixture struct {
	r                   *Runner
	home, claude, codex string
	gone, kept, outside []string
	unchanged           map[string]string
}

func newOwnFixture(t *testing.T) ownFixture {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := ownFixture{r: &Runner{home: home}, home: home, claude: filepath.Join(home, "claude"), codex: filepath.Join(home, "codex")}
	id := map[string]string{}
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		id[name] = uuid()
	}
	for _, s := range []struct {
		app, runtime, key, name string
		own                     bool
	}{
		{"notes", "claude-code", "report:7", "a", true}, {"notes", "claude-code", "report:7", "b", true},
		{"notes", "codex", "report:7", "c", true}, {"notes", "codex", "report:7", "d", true},
		{"notes", "claude-code", "report:7", "e", false},
		{"notes", "claude-code", "report:8", "f", true}, {"notes", "codex", "report:8", "g", true},
		{"other", "claude-code", "report:7", "h", true}, {"other", "codex", "report:7", "i", true},
	} {
		bindOwn(t, f.r, s.app, s.runtime, s.key, id[s.name], s.own)
	}
	a, b, c, d, e := id["a"], id["b"], id["c"], id["d"], id["e"]
	f.gone = []string{
		"claude/projects/-tasks-7/" + a + ".jsonl", "claude/projects/-tasks-7/" + a + "/subagents/agent-1.jsonl",
		"claude/projects/-tasks-7/" + a + "/tool-results/out.txt", "claude/projects/-tasks-7/" + a + ".orphaned-1764900000-x1.jsonl",
		"claude/projects/-tasks-7b/" + b + ".jsonl", "claude/projects/-tasks-7b/" + b + ".jsonl.superseded-1764900000",
		"claude/projects/-tasks-7b/" + b + "/mcp-tasks/task.json", "claude/file-history/" + a + "/snapshot@v1",
		"claude/session-env/" + b + "/env", "claude/image-cache/" + a + "/1.png", "claude/uploads/" + b + "/photo.jpg",
		"codex/sessions/2026/12/04/rollout-2026-12-04T10-00-00-" + c + ".jsonl",
		"codex/sessions/2026/12/05/rollout-2026-12-05T09-00-00-" + d + ".jsonl.zst",
		"codex/sessions/2026/12/05/rollout-2026-12-05T09-30-00-" + d + "_" + uuid() + ".jsonl",
		"codex/archived_sessions/rollout-2026-12-01T08-00-00-" + c + ".jsonl",
		"codex/shell_snapshots/" + c + ".1764900000000000000.sh", "codex/shell_snapshots/" + d + ".tmp-1764900000",
		"codex/shell_snapshots/" + c + ".sh", "codex/thread-writer-locks/" + d + ".lock",
	}
	f.kept = []string{
		"claude/projects/-tasks-7b/memory/MEMORY.md", "claude/projects/-tasks-7b/" + uuid() + ".jsonl",
		"claude/file-history/" + e + "/snapshot@v1", "claude/projects/-tasks-8/" + id["f"] + ".jsonl",
		"claude/projects/-tasks-8/" + id["f"] + "/subagents/agent-1.jsonl", "claude/file-history/" + id["f"] + "/snapshot@v1",
		"claude/projects/-other-7/" + id["h"] + ".jsonl", "claude/session-env/" + id["h"] + "/env",
		"claude/projects/-tasks-7b/" + a + ".txt", "claude/plans/" + a + ".md",
		"codex/sessions/2026/12/05/rollout-2026-12-05T11-00-00-" + id["g"] + ".jsonl",
		"codex/sessions/2026/12/05/rollout-2026-12-05T12-00-00-" + id["i"] + ".jsonl",
		"codex/shell_snapshots/" + id["g"] + ".1764900000000000000.sh", "codex/thread-writer-locks/.coordination.lock",
		"codex/state_5.sqlite", "codex/sessions/" + c + ".jsonl", "codex/sessions/2026/12/rollout-2026-12-05T09-00-00-" + c + ".jsonl",
	}
	f.outside = []string{"outside/" + a + ".jsonl", "outside/history/snapshot@v1", "outside/uploads/" + a + "/photo.jpg",
		"outside/rollout-2026-12-06T08-00-00-" + d + ".jsonl", "outside/secret"}
	for _, name := range append(append(append([]string{}, f.gone...), f.kept...), f.outside...) {
		writeFile(t, home, name, name)
	}
	for link, target := range map[string]string{
		"claude/projects/-linked":   filepath.Join(home, "outside"),            // a project's folder that leads out: not followed
		"claude/file-history/" + b:  filepath.Join(home, "outside", "history"), // a session's entry that does: goes as a link
		"claude/dev-mods":           filepath.Join(home, "outside", "uploads"), // a place of sessions that does: not followed
		"codex/sessions/2026/12/06": filepath.Join(home, "outside"),            // a day's folder that does: not followed
		"codex/sessions/2026/12/04/rollout-2026-12-04T11-00-00-" + d + ".jsonl": filepath.Join(home, "outside", "secret"),
	} {
		if err := os.Symlink(target, filepath.Join(home, link)); err != nil {
			t.Fatal(err)
		}
		if filepath.Base(link) == b || filepath.Ext(link) == ".jsonl" {
			f.gone = append(f.gone, link)
		} else {
			f.kept = append(f.kept, link)
		}
	}
	// What a runtime keeps of its sessions together stays as it is (ownSessions): prompt histories, Claude Code's record
	// of its projects, Codex's threads' names and its database.
	f.unchanged = map[string]string{
		"claude/history.jsonl":       `{"display":"Draft the report","project":"/tasks/7","sessionId":"` + a + `"}` + "\n" + `{"display":"Keep","sessionId":"` + id["f"] + `"}` + "\n",
		"codex/history.jsonl":        `{"session_id":"` + c + `","ts":1764900000,"text":"Draft the report"}` + "\n",
		"codex/session_index.jsonl":  `{"id":"` + c + `","thread_name":"Report","updated_at":"2026-12-05T09:00:00Z"}` + "\n",
		"claude/.claude.json":        `{"projects":{"/tasks/7":{}}}`,
		"codex/sessions/2026/README": "not a day's folder",
	}
	for name, text := range f.unchanged {
		writeFile(t, home, name, text)
	}
	return f
}

// own are the fixture's runtimes' own folders, by runtime.
func (f ownFixture) own() map[string]string {
	return map[string]string{"claude-code": f.claude, "codex": f.codex}
}

// check says what of the runtimes' own folders went and what stayed.
func (f ownFixture) check(t *testing.T) {
	t.Helper()
	for _, name := range f.gone {
		if _, err := os.Lstat(filepath.Join(f.home, name)); !errors.Is(err, os.ErrNotExist) {
			t.Error("stayed:", name, err)
		}
	}
	for _, name := range append(append([]string{}, f.kept...), f.outside...) {
		if _, err := os.Lstat(filepath.Join(f.home, name)); err != nil {
			t.Error("went:", name, err)
		}
	}
	for name, text := range f.unchanged {
		if data, err := os.ReadFile(filepath.Join(f.home, name)); err != nil || string(data) != text { // #nosec G304 -- the test's own file
			t.Error("changed:", name, err)
		}
	}
}

// Removing a folder removes what each runtime keeps in its own folder of the folder's sessions on its own sign-in,
// found by each session's id: Claude Code's transcripts, those set aside and each one's folder, its files' snapshots,
// environment, images, uploads and mods, and the project's folder once they leave it empty; Codex's rollouts, plain,
// compressed, of a revert and archived, its shell's snapshots and its writer's lock. Only those go: the folder's
// session on an endpoint's model, sessions of the app's other folder and of another app's folder by the same name,
// what isn't an entry of a session, a day's folder and the histories all stay. A link goes as a link, and none is
// followed: what it led to stays.
func TestRemovingAFolderRemovesWhatTheRuntimesKeepOfItsSessionsInTheirOwnFolders(t *testing.T) {
	f := newOwnFixture(t)
	if err := f.r.RemoveFolder(t.Context(), "notes", "report:7", f.own()); err != nil {
		t.Fatal(err)
	}
	f.check(t)
	for name, gone := range map[string]bool{"claude/projects/-tasks-7": true, "claude/projects/-tasks-7b": false,
		"codex/sessions/2026/12/04": false, "claude/projects": false} {
		if _, err := os.Lstat(filepath.Join(f.home, name)); errors.Is(err, os.ErrNotExist) != gone {
			t.Error(name, "gone:", !gone, err)
		}
	}
}

// What fails part way in a runtime's own folder leaves the folder's name and its sessions, and removing it again goes
// on where it stopped. A runtime's own folder that isn't there holds nothing to remove.
func TestRemovingAFolderGoesOnWhereARuntimesOwnFolderFailed(t *testing.T) {
	f := newOwnFixture(t)
	unnamed := map[string]string{"claude-code": f.claude, "codex": "runtimes/codex"}
	if err := f.r.RemoveFolder(t.Context(), "notes", "report:7", unnamed); err == nil {
		t.Fatal("a runtime's own folder by a relative name was taken")
	}
	if err := f.r.RemoveFolder(t.Context(), "notes", "report:7", f.own()); err != nil {
		t.Fatal("removing it again:", err)
	}
	f.check(t)
	missing := map[string]string{"claude-code": filepath.Join(f.home, "no-such"), "codex": filepath.Join(f.home, "no-such")}
	if err := f.r.RemoveFolder(t.Context(), "notes", "report:8", missing); err != nil {
		t.Fatal("runtimes' own folders that aren't there:", err)
	}
}
