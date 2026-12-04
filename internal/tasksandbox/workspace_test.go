//go:build !windows

package tasksandbox

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceBindings(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := Runner{home: home}
	w, err := r.OpenWorkspace(t.Context(), "notes", "codex", "draft", "")
	if err != nil {
		t.Fatal(err)
	}
	id := w.Folder
	if _, err := r.OpenWorkspace(t.Context(), "notes", "codex", "draft", ""); err == nil {
		t.Fatal("concurrent task admitted")
	}
	if err := w.Bind("session-1"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	w, err = r.OpenWorkspace(t.Context(), "notes", "codex", "draft", "session-1")
	if err != nil {
		t.Fatal(err)
	}
	if w.Folder != id || w.Session != "session-1" {
		t.Fatal("lost binding")
	}
	w.Close()
	if _, err := r.OpenWorkspace(t.Context(), "other", "codex", "draft", "session-1"); !errors.Is(err, ErrUnknownSession) {
		t.Fatal("cross-app resume", err)
	}
	w, err = r.OpenWorkspace(t.Context(), "notes", "codex", "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.Bind("session-1"); err == nil {
		t.Fatal("duplicate vendor session reassigned")
	}
}

// A session resumes as it began, on its runtime's own sign-in or on an endpoint's model: its record keeps which, and a
// record that says anything else opens nothing.
func TestASessionKeepsWhatItRunsOn(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := Runner{home: home}
	for session, own := range map[string]bool{"session-own": true, "session-endpoint": false} {
		w, err := r.OpenWorkspace(t.Context(), "notes", "codex", "", "")
		if err != nil {
			t.Fatal(err)
		}
		w.Own = own
		if err := w.Bind(session); err != nil {
			t.Fatal(err)
		}
		w.Close()
		if w, err = r.OpenWorkspace(t.Context(), "notes", "codex", "", session); err != nil || w.Own != own {
			t.Fatalf("%s resumed with own %t: %v", session, !own, err)
		}
		w.Close()
	}
	record := filepath.Join(home, ".skalet-task-records", digest("session-own"))
	data, err := os.ReadFile(record) // #nosec G304 -- the test's own record
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G703 -- the test's own record, in its temporary folder
	if err := os.WriteFile(record, []byte(strings.Replace(string(data), "\n"+ownSession, "\nother", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.OpenWorkspace(t.Context(), "notes", "codex", "", "session-own"); !errors.Is(err, ErrUnknownSession) {
		t.Fatal("a record of something else resumed:", err)
	}
}
