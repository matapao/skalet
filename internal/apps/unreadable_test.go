package apps

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Before an install puts a new Skalet in place, it names each installed app the new one can't read, with why: a
// manifest it refuses, a folder gone, or a folder that is a link out of the data folder, which it never follows.
func TestAnInstallNamesTheAppsItCantRead(t *testing.T) {
	if got, err := Unreadable("/nowhere/skalet-data"); err != nil || got != nil {
		t.Fatal("no data folder yet is no app", got, err)
	}
	m, data := manager(t)
	if got, err := Unreadable(data); err != nil || got != nil {
		t.Fatal("no app yet", got, err)
	}
	for _, pkg := range []string{"../../examples/static-hello", "../../examples/shared-notes"} {
		if _, err := m.Install(context.Background(), pkg, false); err != nil {
			t.Fatal(err)
		}
	}
	m.Close(context.Background())
	if got, err := Unreadable(data); err != nil || got != nil {
		t.Fatal("apps this Skalet reads were named", got, err)
	}
	notes, err := m.Get("shared-notes")
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(data.App("static-hello", "0.1.0"), "skalet.json")
	raw, err := os.ReadFile(manifest) // #nosec G304 -- the test's own data folder
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G703 -- the test's own data folder
	if err := os.WriteFile(manifest, []byte(strings.Replace(string(raw), `"main": {`, `"main": { "health": "/up",`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	// the other app's folder becomes a link to a copy of itself outside the data folder
	folder := data.App("shared-notes", notes.Manifest.Version)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.Rename(folder, outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, folder); err != nil {
		t.Skip("this system makes no links here:", err)
	}
	got, err := Unreadable(data)
	if err != nil || len(got) != 2 || !strings.HasPrefix(got[0], "shared-notes "+notes.Manifest.Version+" (its folder is missing") ||
		!strings.HasPrefix(got[1], "static-hello 0.1.0 (") || !strings.Contains(got[1], "health") {
		t.Fatal("the apps this Skalet can't read", got, err)
	}
	if err := os.WriteFile(data.State("apps.json"), []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Unreadable(data); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatal("a damaged record", err)
	}
}
