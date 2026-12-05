//go:build !windows

package tasksandbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeFile puts a synthetic file at name below folder.
func writeFile(t *testing.T, folder, name, text string) {
	t.Helper()
	path := filepath.Join(folder, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil { // #nosec G703 -- a synthetic file in the test's own folder.
		t.Fatal(err)
	}
}

// bindSession opens app's folder key on a turn, binds the runtime's session to it, and answers the folder.
func bindSession(t *testing.T, r *Runner, app, key, id string) string {
	t.Helper()
	w, err := r.OpenWorkspace(t.Context(), app, "codex", key, "")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.Bind(id); err != nil {
		t.Fatal(err)
	}
	return w.Folder
}

// An app removes one of its named folders outright: its files, the runtime's home beside it with its runtimes' state,
// and the records of its sessions go, a link in them goes as a link, and nothing the runner keeps names it after. Its
// sessions resume nowhere, and the name makes a new, empty folder. Another app's folder by the same name, the app's
// other folders, their homes and their sessions, and what a link led to, all stay.
func TestAnAppRemovesItsNamedFolderAndAllKeptForIt(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{home: home}
	folder := bindSession(t, r, "notes", "report:7", "session-1")
	if again := bindSession(t, r, "notes", "report:7", "session-2"); again != folder {
		t.Fatal("a second session of the folder worked elsewhere")
	}
	kept := bindSession(t, r, "notes", "report:8", "session-3")
	task := filepath.Join(home, "tasks", folder)
	writeFile(t, task, "out.md", "# Result")
	writeFile(t, task, "kept/mail.pdf", "%PDF")
	writeFile(t, homeOf(task), ".config/codex/sessions/rollout.jsonl", "{}")
	writeFile(t, homeOf(filepath.Join(home, "tasks", kept)), ".config/codex/sessions/rollout.jsonl", "{}")
	writeFile(t, home, "outside/secret", "not the app's")
	for link, target := range map[string]string{"escape": "../../outside/secret", "kept/away": filepath.Join(home, "outside"),
		filepath.Join("..", folder+".home", "away"): filepath.Join(home, "outside")} {
		if err := os.Symlink(target, filepath.Join(task, link)); err != nil {
			t.Fatal(err)
		}
	}
	other, err := r.MakeFolder(t.Context(), "other", "report:7")
	if err != nil {
		t.Fatal(err)
	}
	if err := other.WriteFile("brief.md", []byte("# Brief"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = other.Close()

	if err := r.RemoveFolder(t.Context(), "notes", "report:7", nil); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{task, homeOf(task)} {
		if _, err := os.Lstat(gone); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("the folder or its home stayed", err)
		}
	}
	if _, err := os.Stat(filepath.Join(homeOf(filepath.Join(home, "tasks", kept)), ".config")); err != nil {
		t.Fatal("the app's other folder lost its runtime's home", err)
	}
	if data, err := os.ReadFile(filepath.Join(home, "outside", "secret")); err != nil || string(data) != "not the app's" { // #nosec G304 -- the test's own file
		t.Fatal("removing the folder followed a link out of it", err)
	}
	records := filepath.Join(home, ".skalet-task-records")
	entries, err := os.ReadDir(records)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, _ := os.ReadFile(filepath.Join(records, entry.Name())) // #nosec G304 -- the test's own records
		if strings.Contains(entry.Name(), folder) || strings.Contains(string(data), folder) ||
			entry.Name() == namedRecord("notes", "report:7") || entry.Name() == namedRecord("notes", "report:7")+".lock" {
			t.Error("a record of the removed folder stayed:", entry.Name())
		}
	}
	if _, err := r.OpenWorkspace(t.Context(), "notes", "codex", "report:7", "session-1"); !errors.Is(err, ErrUnknownSession) {
		t.Fatal("a session of the removed folder resumed:", err)
	}
	if _, err := r.OpenFolder("notes", "report:7"); !errors.Is(err, ErrUnknownSession) {
		t.Fatal("the removed folder was found:", err)
	}
	if err := r.RemoveFolder(t.Context(), "notes", "report:7", nil); !errors.Is(err, ErrUnknownSession) {
		t.Fatal("a folder removed twice:", err)
	}
	if w, err := r.OpenWorkspace(t.Context(), "notes", "codex", "report:8", "session-3"); err != nil || w.Folder != kept {
		t.Fatal("the app's other folder lost its session", err)
	} else {
		w.Close()
	}
	other, err = r.OpenFolder("other", "report:7")
	if err != nil {
		t.Fatal("another app's folder by the same name went", err)
	}
	if _, err := other.Stat("brief.md"); err != nil {
		t.Fatal("another app's folder lost its file", err)
	}
	_ = other.Close()
	w, err := r.OpenWorkspace(t.Context(), "notes", "codex", "report:7", "")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if w.Folder == folder {
		t.Fatal("the name found its removed folder again")
	}
	if _, err := os.Stat(filepath.Join(home, "tasks", w.Folder, "out.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the name's new folder holds the removed one's files", err)
	}
	for _, bad := range [][2]string{{"", "report:8"}, {"notes", ""}, {"notes", "../report:8"}} {
		if err := r.RemoveFolder(t.Context(), bad[0], bad[1], nil); !errors.Is(err, ErrUnknownSession) {
			t.Errorf("%q's folder %q: %v", bad[0], bad[1], err)
		}
	}
}

// A turn whose request still goes keeps its folder: removing it is refused at once. One whose request was cancelled
// is waited for while its runtime stops, and the folder goes once it has let it go; one that hasn't within the wait,
// and a runtime still running there, refuse it.
func TestRemovingAFolderWaitsForATurnEndingThereAndRefusesALiveOne(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{home: home}
	request, cancel := context.WithCancel(t.Context())
	defer cancel()
	w, err := r.OpenWorkspace(request, "notes", "codex", "draft", "")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := r.RemoveFolder(t.Context(), "notes", "draft", nil); !errors.Is(err, ErrWorkspaceBusy) || time.Since(start) >= folderStopWait {
		t.Fatal("a live turn's folder:", err, time.Since(start))
	}
	cancel()
	time.AfterFunc(100*time.Millisecond, w.Close) // its runtime stops a moment after its request was cancelled
	start = time.Now()
	if err := r.RemoveFolder(t.Context(), "notes", "draft", nil); err != nil || time.Since(start) < 100*time.Millisecond {
		t.Fatal("an ending turn wasn't waited for:", err, time.Since(start))
	}
	if _, err := os.Stat(filepath.Join(home, "tasks", w.Folder)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the folder stayed", err)
	}

	ended, stop := context.WithCancel(t.Context())
	stop()
	w, err = r.OpenWorkspace(ended, "notes", "codex", "draft", "")
	if err != nil {
		t.Fatal(err)
	}
	soon, done := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer done()
	if err := r.RemoveFolder(soon, "notes", "draft", nil); !errors.Is(err, ErrWorkspaceBusy) {
		t.Fatal("a turn that didn't end in time:", err)
	}
	w.Close()
	running, err := lockWorkspace(filepath.Join(home, ".skalet-task-records", w.Folder+".launch.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveFolder(t.Context(), "notes", "draft", nil); !errors.Is(err, ErrWorkspaceBusy) {
		t.Fatal("a runtime still running there:", err)
	}
	_ = running.Close()
	if err := r.RemoveFolder(t.Context(), "notes", "draft", nil); err != nil {
		t.Fatal(err)
	}
}
