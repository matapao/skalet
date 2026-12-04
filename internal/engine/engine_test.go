package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/paths"
)

// The engine installed is this binary's, or it is installed again before anything uses it: its manifest and its page
// are checked byte for byte.
func TestAnEngineChangedOnDiskIsInstalledAgain(t *testing.T) {
	data := paths.Data(filepath.Join(t.TempDir(), "data"))
	m, err := apps.Open(context.Background(), apps.Options{Data: data, Version: "0.1.0", Offline: true,
		Name: func() string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(context.Background()) })
	install := func() string {
		t.Helper()
		if err := Install(context.Background(), m, data, "1.2.3"); err != nil {
			t.Fatal(err)
		}
		a, err := m.Get(ID)
		if err != nil {
			t.Fatal(err)
		}
		return a.Dir
	}
	dir := install()
	mark := filepath.Join(dir, "mark")
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if install(); !exists(mark) {
		t.Fatal("the same engine was installed again")
	}
	changes := map[string]func() error{
		"its manifest": func() error {
			changed := bytes.Replace(manifest("1.2.3"), []byte(`"root":"web"`), []byte(`"root":"mark"`), 1)
			return os.WriteFile(filepath.Join(dir, "skalet.json"), changed, 0o600)
		},
		"its page":    func() error { return os.WriteFile(filepath.Join(dir, "web", entry), []byte("<p>another</p>"), 0o600) },
		"no manifest": func() error { return os.Remove(filepath.Join(dir, "skalet.json")) },
	}
	for name, change := range changes {
		if err := os.WriteFile(mark, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := change(); err != nil {
			t.Fatal(name, err)
		}
		dir = install()
		got, err := os.ReadFile(filepath.Join(dir, "skalet.json")) // #nosec G304 -- the test's own folder
		if err != nil || !bytes.Equal(got, manifest("1.2.3")) || exists(mark) {
			t.Fatalf("%s changed, and the engine stayed as it was: %s %v", name, got, err)
		}
		if got, err := os.ReadFile(filepath.Join(dir, "web", entry)); err != nil || string(got) != page { // #nosec G304 -- as above
			t.Fatalf("%s changed, and the page is %q", name, got)
		}
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
