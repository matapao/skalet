package apps

import (
	"context"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
)

// unwritable has apps.json refuse every write, as a full disk would: an install fails at the very end, its record.
func unwritable(t *testing.T, data paths.Data) {
	t.Helper()
	state := data.State("apps.json")
	if err := os.Remove(state); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(state, "in-the-way"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func page(t *testing.T, a *App) string {
	t.Helper()
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
		"http://127.0.0.1:"+strconv.Itoa(a.Ports["main"])+"/", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set(owner.Header, ownersToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err.Error()
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(response.Body)
	return string(body)
}

// An update that fails, however late, leaves the version that worked as it was: installed, recorded, in its folder,
// with its ports, and serving. The same version installed again, which closes its fronts first, opens them again.
func TestAFailedUpdateLeavesTheVersionThatWorks(t *testing.T) {
	m, data := manager(t)
	a, err := m.Install(context.Background(), staticApp(t, "page", "1.0.0", "one"), false)
	if err != nil {
		t.Fatal(err)
	}
	if got := page(t, a); got != "one" {
		t.Fatal(got)
	}
	ports := maps.Clone(a.Ports)
	unwritable(t, data)
	for _, update := range []struct {
		version, page string
		force         bool
	}{{"2.0.0", "two", false}, {"1.0.0", "uno", true}} {
		if _, err := m.Install(context.Background(), staticApp(t, "page", update.version, update.page), update.force); err == nil {
			t.Fatal(update.version, "installed without its record")
		}
		if now, err := m.Get("page"); err != nil || now != a || m.records.Apps["page"].Version != "1.0.0" {
			t.Fatalf("%s: the installed app is %v, recorded as %q (%v)", update.version, now, m.records.Apps["page"].Version, err)
		}
		if !maps.Equal(m.ports.Ports["page"], ports) || !maps.Equal(a.Ports, ports) {
			t.Fatalf("%s: the ports are %v, were %v", update.version, m.ports.Ports["page"], ports)
		}
		if entries, _ := os.ReadDir(filepath.Join(data.Apps(), "page")); len(entries) != 1 || entries[0].Name() != "1.0.0" {
			t.Fatalf("%s: the app's folders are %v", update.version, entries)
		}
		if got := page(t, a); got != "one" {
			t.Fatalf("%s: the app serves %q", update.version, got)
		}
	}
	if err := os.RemoveAll(data.State("apps.json")); err != nil {
		t.Fatal(err)
	}
	updated, err := m.Install(context.Background(), staticApp(t, "page", "2.0.0", "two"), false)
	if err != nil {
		t.Fatal(err)
	}
	if got := page(t, updated); got != "two" || !maps.Equal(updated.Ports, ports) {
		t.Fatalf("the update serves %q on %v", got, updated.Ports)
	}
}
