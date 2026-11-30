package apps

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"skalet.app/skalet/internal/paths"
)

// staticApp writes a package of one static page under id, on every platform.
func staticApp(t *testing.T, id, version, page string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	if err := os.MkdirAll(filepath.Join(dir, "web"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{"manifest":"app.v0","id":"` + id + `","name":"A page","version":"` + version + `","description":"A test app.",
"requires":{"skalet":">=0.1.0"},"run":{"static":{"root":"web"}},"listeners":{"main":{"audience":"owner"}}}`
	if err := os.WriteFile(filepath.Join(dir, "skalet.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "web", "index.html"), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The engine's id is Skalet's own in every manager, the one the skalet command opens when no Skalet runs among them,
// which is told of no own apps: no package takes it there, to wait for Skalet to start it with the owner's tools.
func TestNoManagerInstallsAPackageAsTheEngine(t *testing.T) {
	data := paths.Data(filepath.Join(t.TempDir(), "data"))
	account := paths.Account(filepath.Join(t.TempDir(), "account"))
	if err := paths.Private(string(account)); err != nil {
		t.Fatal(err)
	}
	offline, err := Open(context.Background(), Options{Data: data, Account: account, Version: "0.1.0",
		Name: func() string { return "" }, Hosts: func() []string { return nil }, Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { offline.Close(context.Background()) })
	online, _ := manager(t)
	for name, m := range map[string]*Manager{"offline": offline, "online": online} {
		for _, force := range []bool{false, true} {
			if _, err := m.Install(context.Background(), staticApp(t, EngineID, "9.9.9", "hi"), force); err == nil {
				t.Fatalf("%s, force=%v: a package installed as Skalet's engine", name, force)
			}
		}
		if _, err := m.Get(EngineID); err == nil {
			t.Fatal(name, "has an engine")
		}
		if entries, _ := os.ReadDir(filepath.Join(m.o.Data.Apps(), EngineID)); len(entries) != 0 {
			t.Fatal(name, "left the package in the engine's folder")
		}
		if err := m.Remove(context.Background(), EngineID, true); err == nil {
			t.Fatal(name, "removed the engine")
		}
	}
	if _, err := offline.Install(context.Background(), staticApp(t, "a-page", "9.9.9", "hi"), false); err != nil {
		t.Fatal("the offline manager installs no other app either:", err)
	}
}
