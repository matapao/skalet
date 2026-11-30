package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/server"
	"skalet.app/skalet/internal/settings"
	"skalet.app/skalet/internal/system"
)

// asUser makes this process, for one test, the user name on a Linux computer whose Skalet folders are a test's own,
// and a standard user's whatever runs the tests: CI's Windows runners are elevated administrators, whom serve refuses
// before it looks at who it runs as (main_test.go tests that refusal).
func asUser(t *testing.T, name string) system.Layout {
	t.Helper()
	l := system.LayoutFor("linux", func(string) string { return "" })
	dir := t.TempDir()
	l.OwnerHash, l.Launcher = filepath.Join(dir, owner.HashFile), filepath.Join(dir, "launcher")
	layout, who, rights := systemLayout, currentUser, privileged
	t.Cleanup(func() { systemLayout, currentUser, privileged = layout, who, rights })
	privileged = func() string { return "" }
	systemLayout = func() system.Layout { return l }
	currentUser = func() (string, string, string, error) { return name, "1000", "1000", nil }
	return l
}

func TestServeRefusesAnyoneButSkaletsOwnUserUnlessTheyChooseIt(t *testing.T) {
	asUser(t, "me")
	data := filepath.Join(t.TempDir(), "data")
	var out, errs bytes.Buffer
	if code := run([]string{"serve", "--data", data, "--port", "0", "--door-port", "0"}, &out, &errs); code != 1 {
		t.Fatalf("exit %d", code)
	}
	install := "sudo skalet system install" // as each system sets Skalet's user up
	if runtime.GOOS == "windows" {
		install = "skalet system install, from a terminal run as administrator"
	}
	for _, want := range []string{"won't run as me: Skalet runs as its own user, skalet, which " + install + " sets up",
		"skalet serve --as-me, or SKALET_AS_ME=1, which Skalet logs at every start"} {
		if !strings.Contains(errs.String(), want) {
			t.Errorf("no %q in %q", want, errs.String())
		}
	}
	if _, err := os.Stat(data); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("it made its data folder: %v", err)
	}
}

func TestRunningAsThePersonIsSaidAndLoggedAtEveryStart(t *testing.T) {
	asUser(t, "me")
	data := t.TempDir()
	for range 2 {
		o := server.Options{Data: data}
		var errs bytes.Buffer
		if err := ownUser(&o, true, &errs); err != nil {
			t.Fatal(err)
		}
		if o.Owner != nil {
			t.Fatal("Skalet run as the person asks for an owner's token")
		}
		if errs.String() != "skalet: running as me, not Skalet's own user: the owner's choice\n" {
			t.Fatalf("said %q", errs.String())
		}
	}
	logged, err := os.ReadFile(filepath.Join(data, "logs", skaletLog)) // #nosec G304 -- the test's own log, in its folder
	if err != nil || strings.Count(string(logged), "running as me, not Skalet's own user: the owner's choice") != 2 {
		t.Fatalf("Skalet's own log: %q %v", logged, err)
	}
	if asMeAsked(false) {
		t.Fatal("chosen with neither --as-me nor SKALET_AS_ME")
	}
	t.Setenv("SKALET_AS_ME", "1")
	if !asMeAsked(false) {
		t.Fatal("SKALET_AS_ME=1 isn't the choice")
	}
}

func TestSkaletsOwnUserRunsOnlyWithTheOwnersTokensHash(t *testing.T) {
	l := asUser(t, "skalet")
	var o server.Options
	if err := ownUser(&o, false, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "run skalet system install again") {
		t.Fatalf("no hash: %v", err)
	}
	token, hash, err := owner.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.OwnerHash, []byte(hash+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ownUser(&o, false, &bytes.Buffer{}); err != nil || o.Owner == nil {
		t.Fatalf("with the hash: %v %v", o.Owner, err)
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	r.Header.Set(owner.Header, token)
	if !o.Owner.Allows(r) {
		t.Fatal("the owner's token doesn't open the gate")
	}
}

// The person's skalet command finds Skalet's service by the launcher it announces, when no Skalet of their own runs
// on their default data folder, and sends it the owner's token; a data folder named means that folder only.
// gatedService is a launcher as Skalet's service runs it, with the owner's gate for hash, on a loopback port of its
// own; seen is the owner's header on each path it was asked, in order.
func gatedService(t *testing.T, hash string) (string, *[]string) {
	t.Helper()
	gate, err := owner.NewGate(hash)
	if err != nil {
		t.Fatal(err)
	}
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := httptest.NewUnstartedServer(nil)
	address, ok := service.Listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("a test server on %v", service.Listener.Addr())
	}
	port := address.Port
	l := launcher.New(launcher.Options{Boot: "service", Port: func() int { return port }, Settings: store, Owner: gate,
		SetLAN: func(context.Context, bool) error { return nil }, Door: func() string { return "" }})
	l.Handle("GET /api/apps", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"apps":[]}`)) })
	var seen []string
	var mu sync.Mutex
	service.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path+" "+r.Header.Get(owner.Header))
		mu.Unlock()
		l.ServeHTTP(w, r)
	})
	service.Start()
	t.Cleanup(service.Close)
	return service.URL, &seen
}

func TestTheCommandFindsSkaletsServiceAndSendsTheOwnersTokenOnlyOnceItProvesItHoldsItsHash(t *testing.T) {
	l := asUser(t, "me")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SKALET_DATA", "")
	read, token := systemRead, ownerToken
	t.Cleanup(func() { systemRead, ownerToken = read, token })
	mine, hash, err := owner.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	ownerToken = func() string { return mine }
	address, seen := gatedService(t, hash)
	record, _ := json.Marshal(server.Existing{Existing: true, Skalet: "test", Launcher: address, PID: 1})
	systemRead = func(path string) ([]byte, error) {
		if path != l.Launcher {
			return nil, os.ErrNotExist
		}
		return record, nil
	}
	usual, err := paths.DataDir("")
	if err != nil {
		t.Fatal(err)
	}
	found, ok := running(context.Background(), paths.Data(usual))
	if !ok || found != address || strings.Join(*seen, ",") != "/api/health " {
		t.Fatalf("found %q %v; the service saw %q: health asks for no token, and gets none", found, ok, *seen)
	}
	var listed struct{ Apps []any }
	if err := call(context.Background(), http.MethodGet, address+"/api/apps", nil, "", &listed); err != nil {
		t.Fatal(err)
	}
	if want := "/api/health ,/api/owner/proof ,/api/apps " + mine; strings.Join(*seen, ",") != want {
		t.Fatalf("the service saw %q, not %q: the token goes only after the proof", *seen, want)
	}

	// Another Skalet's service, or a program in its place, can't prove this owner's hash: it never sees the token.
	_, otherHash, err := owner.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	other, otherSeen := gatedService(t, otherHash)
	err = call(context.Background(), http.MethodGet, other+"/api/apps", nil, "", &listed)
	if err == nil || !strings.Contains(err.Error(), "couldn't prove") || strings.Contains(strings.Join(*otherSeen, ","), mine) {
		t.Fatalf("a Skalet with another hash: %v, it saw %q", err, *otherSeen)
	}
	if _, ok := running(context.Background(), paths.Data(filepath.Join(home, "elsewhere"))); ok {
		t.Fatal("a data folder named elsewhere found the service")
	}
	t.Setenv("SKALET_DATA", usual)
	if _, ok := running(context.Background(), paths.Data(usual)); ok {
		t.Fatal("SKALET_DATA named a folder, and the service was found in its place")
	}
}

func TestOwnerTokenGivesTheTokenToAProgramAndSaysWhenThereIsNone(t *testing.T) {
	saved := ownerToken
	t.Cleanup(func() { ownerToken = saved })
	ownerToken = func() string { return "" }
	var out, errs bytes.Buffer
	if code := run([]string{"owner-token"}, &out, &errs); code != 1 || out.Len() != 0 ||
		!strings.Contains(errs.String(), "holds no owner's token") {
		t.Fatalf("no token: %d %q %q", code, out.String(), errs.String())
	}
	ownerToken = func() string { return "the-owners-token" }
	out.Reset()
	errs.Reset()
	if code := run([]string{"owner-token"}, &out, &errs); code != 0 || out.String() != "the-owners-token\n" {
		t.Fatalf("to a program: %d %q %q", code, out.String(), errs.String())
	}
	if code := run([]string{"owner-token", "extra"}, &out, &errs); code != 1 {
		t.Fatalf("an argument: %d", code)
	}
}
