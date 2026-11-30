package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/server"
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
func TestTheCommandFindsSkaletsServiceAndSendsTheOwnersToken(t *testing.T) {
	l := asUser(t, "me")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SKALET_DATA", "")
	read, token := systemRead, ownerToken
	t.Cleanup(func() { systemRead, ownerToken = read, token })
	ownerToken = func() string { return "the-owners-token" }
	seen := ""
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get(owner.Header)
		_ = json.NewEncoder(w).Encode(map[string]any{"skalet": "test", "boot": "service", "pid": 1})
	}))
	t.Cleanup(service.Close)
	record, _ := json.Marshal(server.Existing{Existing: true, Skalet: "test", Launcher: service.URL, PID: 1})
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
	address, ok := running(context.Background(), paths.Data(usual))
	if !ok || address != service.URL || seen != "the-owners-token" {
		t.Fatalf("found %q %v, the service saw %q", address, ok, seen)
	}
	if _, ok := running(context.Background(), paths.Data(filepath.Join(home, "elsewhere"))); ok {
		t.Fatal("a data folder named elsewhere found the service")
	}
	t.Setenv("SKALET_DATA", usual)
	if _, ok := running(context.Background(), paths.Data(usual)); ok {
		t.Fatal("SKALET_DATA named a folder, and the service was found in its place")
	}
}
