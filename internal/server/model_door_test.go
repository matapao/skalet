package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"skalet.app/skalet/internal/appdoor"
)

func pendingModel(t *testing.T, g *appdoor.Gate, dir appdoor.Direction) appdoor.Entry {
	t.Helper()
	for {
		rows, chg := g.List("reports", dir)
		for _, r := range rows {
			if r.State == "pending" {
				return r
			}
		}
		select {
		case <-chg:
		case <-t.Context().Done():
			t.Fatal("missing model approval")
		}
	}
}
func TestModelDoorKeepsProviderSecretAndHoldsBothDirections(t *testing.T) {
	var calls atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer private-fixture" {
			t.Error("wrong upstream route or account")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: private-fixture-result\n\n"))
	}))
	defer endpoint.Close()
	g, err := appdoor.Open(filepath.Join(t.TempDir(), "door.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	s := &Server{Door: g}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	given, _ := json.Marshal(map[string]any{"codex": map[string]any{"provider": "local", "model": "example", "url": endpoint.URL, "keyVariable": "MODEL_CREDENTIAL", "supported": true, "name": "test"}})
	env, err := s.modelSettings(ctx, "reports", "codex", map[string]string{"SKALET_INFERENCE": string(given), "MODEL_CREDENTIAL": "private-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if len(env) != 2 || strings.Contains(env["SKALET_INFERENCE"], endpoint.URL) || env[modelAccessVar] == "private-fixture" {
		t.Fatal("provider route reached harness")
	}
	req := func() *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), "POST", modelDoorPath+"/v1/responses", strings.NewReader(`{"model":"example","input":"sample"}`))
		r.Header.Set("Authorization", "Bearer "+env[modelAccessVar])
		return r
	}
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); s.modelDoor(w, req()) }()
	out := pendingModel(t, g, appdoor.Out)
	if calls.Load() != 0 {
		t.Fatal("model contacted before release")
	}
	_, raw, _ := g.Preview(out.ID)
	if strings.Contains(string(raw), "private-fixture") || !strings.Contains(string(raw), "sample") {
		t.Fatal("incorrect model preview")
	}
	if err := g.Decide(out.ID, out.Digest, true); err != nil {
		t.Fatal(err)
	}
	in := pendingModel(t, g, appdoor.In)
	if in.Exchange != out.Exchange {
		t.Fatal("changed exchange")
	}
	if err := g.Decide(in.ID, in.Digest, false); err != nil {
		t.Fatal(err)
	}
	<-done
	if w.Code != 403 || strings.Contains(w.Body.String(), "fixture-result") || calls.Load() != 1 {
		t.Fatal("model reply disclosed")
	}
	stop()
	after := httptest.NewRecorder()
	s.modelDoor(after, req())
	if after.Code != 403 {
		t.Fatal("expired model token accepted")
	}
	if _, err = s.modelSettings(t.Context(), "reports", "codex", nil); err == nil {
		t.Fatal("unreviewed provider fallback")
	}
}
