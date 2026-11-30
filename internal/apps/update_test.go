package apps

import (
	"context"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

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
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err.Error()
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(response.Body)
	return string(body)
}

// An update that fails, however late, leaves the version that worked as it was: installed, recorded, in its folder,
// with its ports, and serving. The same version installed again, which stops it first, brings it back.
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

// A service that runs is not stopped for an update that then fails.
func TestAFailedUpdateLeavesTheServiceRunning(t *testing.T) {
	m, data := manager(t)
	fifo := filepath.Join(t.TempDir(), "pid")
	source := scriptApp(t, "service", "echo $$ > '"+fifo+"'\nexec sleep 300\n")
	// #nosec G204 -- mkfifo, at the test's own path
	if err := exec.CommandContext(context.Background(), "mkfifo", fifo).Run(); err != nil {
		t.Fatal(err)
	}
	a, err := m.Install(context.Background(), source, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = a.Start(ctx) }()  // it never answers: it runs on, starting
	written, err := os.ReadFile(fifo) // #nosec G304 -- the test's own pipe; it waits for the service
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(written)))
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(source, "skalet.json")
	text, err := os.ReadFile(manifest) // #nosec G304 -- the test's own package
	if err != nil {
		t.Fatal(err)
	}
	updated := []byte(strings.Replace(string(text), `"0.1.0"`, `"0.2.0"`, 1))
	if err := os.WriteFile(manifest, updated, 0o600); err != nil { // #nosec G703 -- the test's own package
		t.Fatal(err)
	}
	unwritable(t, data)
	if _, err := m.Install(context.Background(), source, false); err == nil {
		t.Fatal("installed without its record")
	}
	if state, _ := a.State(); state != Starting || !alive(pid) {
		t.Fatalf("the service is %s, its process alive=%v", state, alive(pid))
	}
}
