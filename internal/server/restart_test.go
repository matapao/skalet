package server

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"skalet.app/skalet/internal/launcher"
)

// The owner's restart ends Run with ErrRestart once everything stopped as on a signal, the data folder's claim
// released, so the Skalet that starts again from its program takes the folder. Asked again, it never blocks.
func TestARestartEndsRunWithTheFolderReleased(t *testing.T) {
	t.Setenv("SKALET_ACCOUNT_DIR", filepath.Join(t.TempDir(), "account"))
	data := filepath.Join(t.TempDir(), "data")
	ctx := t.Context()
	ready := make(chan *Server, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{Data: data, PortSet: true, Out: io.Discard, Owner: ownersGate(t)}, func(s *Server) { ready <- s })
	}()
	var s *Server
	select {
	case s = <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(10 * time.Second):
		t.Fatal("Skalet did not start")
	}
	r := &running{server: s}
	if response, body := send(t, "POST", r.url(launcher.RestartPath), "", nil); response.StatusCode != 202 ||
		body != "{\"restarting\":true}\n" {
		t.Fatalf("the restart: %d %q", response.StatusCode, body)
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrRestart) {
			t.Fatalf("Run ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run went on after the restart")
	}
	if _, err := os.Stat(filepath.Join(data, "service.json")); !os.IsNotExist(err) {
		t.Fatal("the claim stayed for the Skalet that starts again")
	}
	s.Restart()
	s.Restart()
}

// A browser that --open could not open ends nothing: Skalet serves on, until the owner restarts it.
func TestABrowserThatCouldNotOpenLeavesSkaletServing(t *testing.T) {
	t.Setenv("SKALET_ACCOUNT_DIR", filepath.Join(t.TempDir(), "account"))
	ready, opened := make(chan *Server, 1), make(chan struct{})
	done := make(chan error, 1)
	open := func(context.Context, string) error {
		close(opened)
		return errors.New("no browser here")
	}
	go func() {
		done <- Run(t.Context(), Options{Data: filepath.Join(t.TempDir(), "data"), PortSet: true, Out: io.Discard, Open: open,
			Owner: ownersGate(t)}, func(s *Server) { ready <- s })
	}()
	var s *Server
	select {
	case s = <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(10 * time.Second):
		t.Fatal("Skalet did not start")
	}
	<-opened
	r := &running{server: s}
	if response, _ := send(t, "POST", r.url(launcher.RestartPath), "", nil); response.StatusCode != 202 {
		t.Fatal("Skalet stopped serving once the browser could not open", response.StatusCode)
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrRestart) {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Skalet did not stop for its restart")
	}
}
