//go:build !windows

package tasksandbox

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// An app reaches the files of its own named folders only, through a root that holds them in: another app's folder, a
// folder no turn has used, and a link out of the folder are all refused.
func TestFolderFilesAreTheAppsOwnNamedFoldersOnly(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := Runner{home: home}
	w, err := r.OpenWorkspace(t.Context(), "notes", "codex", "report:7", "")
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(home, "tasks", w.Folder)
	if err := os.WriteFile(filepath.Join(folder, "out.md"), []byte("# Result"), 0o600); err != nil { // #nosec G703 -- a synthetic file in the test's own task folder.
		t.Fatal(err)
	}
	secret := filepath.Join(home, "secret")
	if err := os.WriteFile(secret, []byte("not the app's"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(folder, "escape")); err != nil {
		t.Fatal(err)
	}
	// The runtime's home beside the folder, with its state.
	kept, err := runtimeHome(t.Context(), folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, "state"), []byte("the runtime's"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.Close()

	root, err := r.OpenFolder("notes", "report:7")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if data, err := root.ReadFile("out.md"); err != nil || string(data) != "# Result" {
		t.Fatal("the task's own file is unreadable", err)
	}
	if _, err := root.ReadFile("escape"); err == nil {
		t.Fatal("a link out of the task's folder was followed")
	}
	for _, out := range []string{"../secret", "../" + filepath.Base(kept) + "/state"} {
		if _, err := root.ReadFile(out); err == nil {
			t.Fatal("a path out of the task's folder was followed:", out)
		}
	}
	for _, other := range [][2]string{{"other", "report:7"}, {"notes", "report:8"}, {"notes", "../report:7"}, {"", "report:7"}} {
		if root, err := r.OpenFolder(other[0], other[1]); !errors.Is(err, ErrUnknownSession) {
			if root != nil {
				_ = root.Close()
			}
			t.Fatalf("opened %q's task %q", other[0], other[1])
		}
	}
}

// A page writes in its task folders only what no runtime keeps or reads as its settings: nothing hidden, at any depth.
// And the task folders are where the runner keeps them.
func TestAPageWritesNothingHiddenInATask(t *testing.T) {
	for name, ok := range map[string]bool{"report.pdf": true, "kept/mail/report.pdf": true, "notes.v2.md": true,
		".config/codex/config.toml": false, ".claude/settings.json": false, ".mcp.json": false, "kept/.codex/config.toml": false,
		"kept/.agents": false, ".skalet-pending": false} {
		if PageWritable(name) != ok {
			t.Errorf("%s: writable %t", name, !ok)
		}
	}
	home := t.TempDir()
	if got := (&Runner{home: home}).Folders(); got != filepath.Join(home, "tasks") {
		t.Error(got)
	}
}

// A page that puts files in a named folder before its first turn makes the folder, recorded as a turn records it: its
// first turn, on either runtime, works there and finds them, and the page reaches the same folder after. Another app's
// folder by the same name is a folder of its own, and a folder with no name or an invalid one is made by nothing.
func TestAPageMakesANamedFolderBeforeItsFirstTurn(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := Runner{home: home}
	root, err := r.MakeFolder(t.Context(), "notes", "report:7")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("brief.md", []byte("# Brief"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = root.Close()
	w, err := r.OpenWorkspace(t.Context(), "notes", "claude-code", "report:7", "")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(home, "tasks", w.Folder, "brief.md")); err != nil || string(data) != "# Brief" { // #nosec G304 G703 -- the test's own task folder
		t.Fatal("the first turn didn't find what the page put there", err)
	}
	w.Close()
	for _, app := range []string{"notes", "other"} {
		root, err := r.MakeFolder(t.Context(), app, "report:7")
		if err != nil {
			t.Fatal(err)
		}
		_, err = root.Stat("brief.md")
		if (err == nil) != (app == "notes") {
			t.Errorf("%s's task report:7: %v", app, err)
		}
		_ = root.Close()
	}
	for _, bad := range [][2]string{{"notes", ""}, {"notes", "../report:7"}, {"", "report:7"}} {
		if root, err := r.MakeFolder(t.Context(), bad[0], bad[1]); !errors.Is(err, ErrUnknownSession) {
			if root != nil {
				_ = root.Close()
			}
			t.Errorf("%q's task %q was made", bad[0], bad[1])
		}
	}
	if folders, err := os.ReadDir(filepath.Join(home, "tasks")); err != nil || len(folders) != 2 {
		t.Fatal("tasks made besides the two named", folders, err)
	}
}

// A page's write goes through no link in its task's folder: a link a runtime made to where the runtime keeps its
// settings is refused at any depth, and a path through folders, or to a file not there yet, is not.
func TestAPageWritesThroughNoLink(t *testing.T) {
	dir := t.TempDir()
	for _, folder := range []string{".codex", "kept/mail"} {
		if err := os.MkdirAll(filepath.Join(dir, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"cfg": ".codex", "kept/cfg": "../.codex", "kept/file": "mail"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for name, linked := range map[string]bool{"cfg/config.toml": true, "kept/cfg/config.toml": true, "kept/file/x": true,
		"kept/mail/report.pdf": false, "report.pdf": false, "cfg": false, "missing/report.pdf": false} {
		if Linked(root, name) != linked {
			t.Errorf("%s: linked %t", name, !linked)
		}
	}
}
