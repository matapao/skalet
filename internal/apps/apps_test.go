package apps

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"skalet.app/skalet/internal/device"
	"skalet.app/skalet/internal/paths"
)

// scriptApp writes a package whose service is a shell script, for this platform.
func scriptApp(t *testing.T, id, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the test apps are shell scripts")
	}
	dir := filepath.Join(t.TempDir(), id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`{"manifest":"app.v0","id":%q,"name":%q,"version":"0.1.0","description":"A test app.",
"requires":{"skalet":">=0.1.0"},"run":{"service":[{"native":{%q:"run.sh"}}]},
"listeners":{"main":{"audience":"owner"}}}`, id, id, device.Platform())
	if err := os.WriteFile(filepath.Join(dir, "skalet.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run.sh"), []byte("#!/bin/sh\n"+script), 0o700); err != nil { // #nosec G306 -- the test app's program
		t.Fatal(err)
	}
	return dir
}

func manager(t *testing.T) (*Manager, paths.Data) {
	t.Helper()
	data := paths.Data(filepath.Join(t.TempDir(), "data"))
	account := paths.Account(filepath.Join(t.TempDir(), "account"))
	if err := paths.Private(string(account)); err != nil {
		t.Fatal(err)
	}
	m, err := Open(context.Background(), Options{Data: data, Account: account, Version: "0.1.0",
		Name: func() string { return "skalet-test" }, Hosts: func() []string { return []string{"127.0.0.1"} }})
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

func TestACrashingServiceBacksOffThenStops(t *testing.T) {
	saved := backoff
	backoff = []time.Duration{10 * time.Millisecond}
	t.Cleanup(func() { backoff = saved })
	m, _ := manager(t)
	noted := notes(m)
	a, err := m.Install(context.Background(), scriptApp(t, "crasher", "exit 3\n"), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Ensure(context.Background()); err == nil {
		t.Fatal("a service that ends at once came up healthy")
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		state, problem := a.State()
		if state == Crashed {
			if !strings.Contains(problem, "stopped after") {
				t.Fatal(problem)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("still %s: %s", state, problem)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := a.Ensure(context.Background()); err == nil || !strings.Contains(err.Error(), "stopped after crashing") {
		t.Fatal("a crashed app started again without its owner:", err)
	}
	if !strings.HasPrefix(noted(), "crasher:installed,crasher:crashed") { // it never answered, so never started
		t.Fatal("the sessions heard:", noted())
	}
	// The owner's start counts again from nothing.
	_ = a.Start(context.Background())
	if state, _ := a.State(); state == Crashed {
		t.Fatal("the owner's start didn't reset the crashes")
	}
}

func TestStoppingEndsTheWholeProcessGroup(t *testing.T) {
	m, data := manager(t)
	noted := notes(m)
	marker := filepath.Join(t.TempDir(), "child.pid")
	script := "sleep 300 &\necho $! > " + marker + "\nexec python3 -I -c 'import http.server,os;" +
		"a=os.environ[\"SKALET_LISTEN_MAIN\"].rsplit(\":\",1);" +
		"http.server.HTTPServer((a[0],int(a[1])),http.server.SimpleHTTPRequestHandler).serve_forever()'\n"
	a, err := m.Install(context.Background(), scriptApp(t, "group", script), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(marker) // #nosec G304 -- the test's marker
	if err != nil {
		t.Fatal(err)
	}
	child, _ := strconv.Atoi(strings.TrimSpace(string(text)))
	if !alive(child) {
		t.Fatal("the service's child isn't running")
	}
	if err := a.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for alive(child) {
		if time.Now().After(deadline) {
			t.Fatal("the service's child outlived it")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if state, _ := a.State(); state != Stopped {
		t.Fatal(state)
	}
	if log, _ := os.ReadFile(filepath.Join(data.Logs(), "group.log")); !strings.Contains(string(log), "stopped") { // #nosec G304 -- the test's log
		t.Fatal(string(log))
	}
	if noted() != "group:installed,group:started,group:stopped" {
		t.Fatal("the sessions heard:", noted())
	}
}

func TestPortsAreAnAppsForGood(t *testing.T) {
	m, data := manager(t)
	first, err := m.Install(context.Background(), scriptApp(t, "first", "sleep 1\n"), false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Install(context.Background(), scriptApp(t, "second", "sleep 1\n"), false)
	if err != nil {
		t.Fatal(err)
	}
	if first.Ports["main"] == second.Ports["main"] {
		t.Fatal("two apps share a port")
	}
	port := first.Ports["main"]
	m.Close(context.Background())
	again, err := Open(context.Background(), Options{Data: data, Account: m.o.Account, Version: "0.1.0",
		Name: func() string { return "" }, Hosts: func() []string { return nil }, Offline: true})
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
	third, err := again.Install(context.Background(), scriptApp(t, "third", "sleep 1\n"), false)
	if err != nil {
		t.Fatal(err)
	}
	if third.Ports["main"] == port {
		t.Fatal("a removed app's port, and so its origin, went to another app")
	}
}

func TestSkaletsOwnAppsAreItsAlone(t *testing.T) {
	data := paths.Data(filepath.Join(t.TempDir(), "data"))
	account := paths.Account(filepath.Join(t.TempDir(), "account"))
	if err := paths.Private(string(account)); err != nil {
		t.Fatal(err)
	}
	m, err := Open(context.Background(), Options{Data: data, Account: account, Version: "0.1.0", System: []string{"own"},
		Name: func() string { return "skalet-test" }, Hosts: func() []string { return []string{"127.0.0.1"} }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(context.Background()) })
	noted := notes(m)
	source := scriptApp(t, "own", "sleep 300\n")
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
	if _, err := m.InstallSystem(context.Background(), scriptApp(t, "theirs", "sleep 300\n")); err == nil {
		t.Fatal("a package became one of Skalet's own")
	}
	// Closing stops Skalet's own app with the rest, and lets go of its log (which Windows can't delete while open).
	starting, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_ = a.Start(starting) // it never answers: it runs on, starting
	m.Close(context.Background())
	if state, _ := a.State(); state != Stopped {
		t.Fatal("Skalet's own app outlived its Skalet:", state)
	}
	a.log.mu.Lock()
	open := a.log.file != nil
	a.log.mu.Unlock()
	if open {
		t.Fatal("Skalet's own app's log stayed open")
	}
}

// alive reports whether the process is still there: signal 0 on Unix. The tests that ask skip on Windows, where it
// says false.
func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}

// TestAnOwnAppSkaletCantReadIsInstalledAgain leaves Skalet's own app as an earlier Skalet might have left it, with a
// manifest this one can't read: Skalet still opens, and installs its own app again; another app's stops it.
func TestAnOwnAppSkaletCantReadIsInstalledAgain(t *testing.T) {
	data := paths.Data(filepath.Join(t.TempDir(), "data"))
	account := paths.Account(filepath.Join(t.TempDir(), "account"))
	if err := paths.Private(string(account)); err != nil {
		t.Fatal(err)
	}
	open := func() (*Manager, error) {
		return Open(context.Background(), Options{Data: data, Account: account, Version: "0.1.0", System: []string{"own"},
			Name: func() string { return "skalet-test" }, Hosts: func() []string { return []string{"127.0.0.1"} }})
	}
	m, err := open()
	if err != nil {
		t.Fatal(err)
	}
	own, err := m.InstallSystem(context.Background(), scriptApp(t, "own", "sleep 300\n"))
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := m.Install(context.Background(), scriptApp(t, "theirs", "sleep 300\n"), false)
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
	if _, err := m.InstallSystem(context.Background(), scriptApp(t, "own", "sleep 300\n")); err != nil {
		t.Fatal("Skalet didn't install its own app again:", err)
	}
	if _, err := m.Get("own"); err != nil {
		t.Fatal("Skalet's own app isn't there again:", err)
	}
	m.Close(context.Background())
	if err := os.WriteFile(filepath.Join(theirDir, "skalet.json"), unreadable, 0o600); err != nil {
		t.Fatal(err)
	}
	if m, err := open(); err == nil {
		m.Close(context.Background())
		t.Fatal("Skalet opened over another app's copy it can't read")
	}
}
