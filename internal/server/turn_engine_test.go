package server

import (
	"net/http"
	"testing"

	"skalet.app/skalet/internal/tasksandbox"
)

func TestGoTurnRequiresLiveCapability(t *testing.T) {
	s := &Server{taskRunner: &tasksandbox.Runner{}, turnSlots: make(chan struct{}, 1)}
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
