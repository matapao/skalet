package apps

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
)

// ownersToken is the owner's token in these tests, whose hash the owner's fronts of manager's apps hold.
const ownersToken = "the-owners-token"

func manager(t *testing.T) (*Manager, paths.Data) {
	t.Helper()
	data := paths.Data(filepath.Join(t.TempDir(), "data"))
	gate, err := owner.NewGate(owner.HashOf(ownersToken))
	if err != nil {
		t.Fatal(err)
	}
	m, err := Open(context.Background(), Options{Data: data, Version: "0.1.0",
		Name: func() string { return "skalet-test" }, Owner: gate})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(context.Background()) })
	return m, data
}

// notes has the manager keep what it notes, as the launcher's sessions get it, as id:kind in order.
func notes(m *Manager) func() string {
	var mu sync.Mutex
	var noted []string
	m.o.Note = func(id, _, kind, _ string) {
		mu.Lock()
		defer mu.Unlock()
		noted = append(noted, id+":"+kind)
	}
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(noted, ",")
	}
}

func TestPortsAreAnAppsForGood(t *testing.T) {
	m, data := manager(t)
	first, err := m.Install(context.Background(), staticApp(t, "first", "0.1.0", "first"), false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Install(context.Background(), staticApp(t, "second", "0.1.0", "second"), false)
	if err != nil {
		t.Fatal(err)
	}
	if first.Ports["main"] == second.Ports["main"] {
		t.Fatal("two apps share a port")
	}
	port := first.Ports["main"]
	m.Close(context.Background())
	again, err := Open(context.Background(), Options{Data: data, Version: "0.1.0",
		Name: func() string { return "" }, Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := again.Get("first")
	if err != nil || reopened.Ports["main"] != port {
		t.Fatalf("the app's port moved: %d, was %d (%v)", reopened.Ports["main"], port, err)
	}
	if err := again.Remove(context.Background(), "first", true); err != nil {
		t.Fatal(err)
	}
	third, err := again.Install(context.Background(), staticApp(t, "third", "0.1.0", "third"), false)
	if err != nil {
		t.Fatal(err)
	}
	if third.Ports["main"] == port {
		t.Fatal("a removed app's port, and so its origin, went to another app")
	}
}

func TestSkaletsOwnAppsAreItsAlone(t *testing.T) {
	data := paths.Data(filepath.Join(t.TempDir(), "data"))
	m, err := Open(context.Background(), Options{Data: data, Version: "0.1.0", System: []string{"own"},
		Name: func() string { return "skalet-test" }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(context.Background()) })
	noted := notes(m)
	source := staticApp(t, "own", "0.1.0", "own")
	if _, err := m.Install(context.Background(), source, true); err == nil {
		t.Fatal("a package installed over one of Skalet's own")
	}
	a, err := m.InstallSystem(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.List()) != 0 || a.View().Open != nil || noted() != "" {
		t.Fatalf("Skalet's own app was listed, given a front, or noted: %d %v %q", len(m.List()), a.View().Open, noted())
	}
	if found, err := m.Get("own"); err != nil || found != a {
		t.Fatal("Skalet couldn't find its own app:", err)
	}
	if err := m.Remove(context.Background(), "own", false); err == nil {
		t.Fatal("Skalet's own app was removed")
	}
	if _, err := m.InstallSystem(context.Background(), staticApp(t, "theirs", "0.1.0", "theirs")); err == nil {
		t.Fatal("a package became one of Skalet's own")
	}
}

// TestAnOwnAppSkaletCantReadIsInstalledAgain leaves Skalet's own app as an earlier Skalet might have left it, with a
// manifest this one can't read: Skalet still opens, and installs its own app again; another app's stops it.
// An app Skalet can't read stops nothing: its own is installed again, and another stays listed with what's wrong,
// opening nothing, to be updated or removed; and what an earlier Skalet recorded of apps, or gave them, it reads and
// removes.
func TestAnAppSkaletCantReadStopsNothing(t *testing.T) {
	data := paths.Data(filepath.Join(t.TempDir(), "data"))
	account := paths.Account(filepath.Join(t.TempDir(), "account"))
	open := func() (*Manager, error) {
		return Open(context.Background(), Options{Data: data, Account: account, Version: "0.1.0", System: []string{"own"},
			Name: func() string { return "skalet-test" }})
	}
	m, err := open()
	if err != nil {
		t.Fatal(err)
	}
	own, err := m.InstallSystem(context.Background(), staticApp(t, "own", "0.1.0", "own"))
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := m.Install(context.Background(), staticApp(t, "theirs", "0.1.0", "theirs"), false)
	if err != nil {
		t.Fatal(err)
	}
	ownDir, theirDir := own.Dir, theirs.Dir
	m.Close(context.Background())
	unreadable := []byte(`{"manifest": "app.v0", "id": "own", "unknown": true}`)
	if err := os.WriteFile(filepath.Join(ownDir, "skalet.json"), unreadable, 0o600); err != nil {
		t.Fatal(err)
	}
	m, err = open()
	if err != nil {
		t.Fatal("Skalet didn't open over a copy of its own app it can't read:", err)
	}
	if _, err := m.Get("own"); err == nil {
		t.Fatal("Skalet took an own app it can't read")
	}
	if _, err := m.InstallSystem(context.Background(), staticApp(t, "own", "0.1.0", "own")); err != nil {
		t.Fatal("Skalet didn't install its own app again:", err)
	}
	if _, err := m.Get("own"); err != nil {
		t.Fatal("Skalet's own app isn't there again:", err)
	}
	m.Close(context.Background())
	if err := os.WriteFile(filepath.Join(theirDir, "skalet.json"), unreadable, 0o600); err != nil {
		t.Fatal(err)
	}
	records, err := os.ReadFile(data.State("apps.json")) // #nosec G304 -- the test's data folder
	if err != nil {
		t.Fatal(err)
	}
	earlier := strings.Replace(string(records), `"installed"`, `"always":true,"tools":true,"installed"`, 1)
	if err := os.WriteFile(data.State("apps.json"), []byte(earlier), 0o600); err != nil { // #nosec G703 -- the test's data folder
		t.Fatal(err)
	}
	private := account.AppPrivate("theirs")
	if err := os.MkdirAll(private, 0o700); err != nil {
		t.Fatal(err)
	}
	m, err = open()
	if err != nil {
		t.Fatal("Skalet didn't open over another app's copy it can't read, or an earlier Skalet's records:", err)
	}
	defer m.Close(context.Background())
	a, err := m.Get("theirs")
	if err != nil || a.View().Problem == nil || len(a.fronts) != 0 {
		t.Fatal("an app Skalet can't read isn't listed with what's wrong, or opened", err)
	}
	if err := m.Remove(context.Background(), "theirs", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(private); !os.IsNotExist(err) {
		t.Fatal("the private folder an earlier Skalet gave the app outlived its removal with its data:", err)
	}
}
