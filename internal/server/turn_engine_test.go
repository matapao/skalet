package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/runtimes"
	"skalet.app/skalet/internal/tasksandbox"
	"skalet.app/skalet/internal/web"
)

func TestGoTurnRequiresLiveCapability(t *testing.T) {
	s := &Server{taskRunner: &tasksandbox.Runner{}, turnSlots: make(chan struct{}, 1), Runtimes: runtimes.New(runtimes.Options{Account: paths.Account(t.TempDir())})}
	s.owner = &ownerTools{s: s}
	_, cap := s.owner.watch(t.Context(), "turn", "", nil)
	defer s.owner.release("turn")

	body := []byte(`{"runtime":"codex","turn":"turn","prompt":"hello"}`)
	h := make(http.Header)
	post := func() error {
		r, err := s.nativeEngineRequest(t.Context(), http.MethodPost, "/turns", body, h)
		if r != nil {
			_ = r.Body.Close()
		}
		return err
	}
	if err := post(); err == nil {
		t.Fatal("accepted a missing grant")
	}
	h.Set("X-Skalet-Session-Capability", cap)
	h.Set("X-Skalet-Session-App", "other")
	if err := post(); err == nil {
		t.Fatal("accepted another app's grant")
	}
	h.Del("X-Skalet-Session-App")
	s.turnSlots <- struct{}{}
	if err := post(); err == nil {
		t.Fatal("exceeded turn limit")
	}
	access, ok := s.owner.authorized("turn", cap)
	if !ok || access == nil || access.native.Load() {
		t.Fatal("busy engine consumed the grant")
	}
	r, err := s.nativeEngineRequest(t.Context(), http.MethodDelete, "/turns/turn", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	if r.StatusCode != http.StatusNoContent || access.life.Err() == nil {
		t.Fatal("turn was not cancelled")
	}
	if err := post(); err == nil {
		t.Fatal("accepted cancelled grant")
	}
}

// A runtime whose program can't run in a turn says why to the launcher and to an app's page alike, and a turn on it is
// refused before it starts, saying why, its slot left free.
func TestATurnOnARuntimeNotReadyIsRefusedWithWhy(t *testing.T) {
	account := paths.Account(t.TempDir())
	program := filepath.Join(t.TempDir(), "codex.exe")                          // a program, but not where a runtime's installer puts it
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"), 0o700); err != nil { // #nosec G306 -- a fixture program, which runs
		t.Fatal(err)
	}
	chosen, _ := json.Marshal(map[string]string{"codex": program})
	if err := os.MkdirAll(filepath.Dir(account.Programs()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(account.Programs(), chosen, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{taskRunner: &tasksandbox.Runner{}, turnSlots: make(chan struct{}, 1), Runtimes: runtimes.New(runtimes.Options{Account: account}), o: Options{TaskHome: t.TempDir()}}
	s.owner = &ownerTools{s: s}
	if got := s.runtimeReady("codex"); got.Ready || !strings.Contains(got.Detail, "standalone runtime executable") {
		t.Fatal("a runtime that can't run is said to be ready", got)
	}
	listed, err := s.nativeEngineRequest(t.Context(), http.MethodGet, "/runtimes", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(listed.Body)
	_ = listed.Body.Close()
	if !strings.Contains(string(data), `"detail":"a standalone runtime executable`) {
		t.Fatal("the launcher isn't told why", string(data))
	}
	_, capability := s.owner.watch(t.Context(), "turn", "", nil)
	defer s.owner.release("turn")
	h := http.Header{"X-Skalet-Session-Capability": {capability}}
	r, err := s.nativeEngineRequest(t.Context(), http.MethodPost, "/turns", []byte(`{"runtime":"codex","turn":"turn","prompt":"hello"}`), h)
	if r != nil {
		_ = r.Body.Close()
	}
	var refused *web.Error
	if !errors.As(err, &refused) || refused.Status != http.StatusServiceUnavailable || !strings.HasPrefix(refused.Message, "Codex isn't ready: a standalone runtime executable") || len(s.turnSlots) != 0 {
		t.Fatal("a turn on a runtime that can't run wasn't refused saying why", err)
	}
}
