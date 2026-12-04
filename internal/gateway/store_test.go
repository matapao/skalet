package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/paths"
	"strings"
	"sync/atomic"
	"testing"
)

func next(t *testing.T, g *appdoor.Gate, d appdoor.Direction) appdoor.Entry {
	t.Helper()
	for {
		rows, chg := g.List("reports", d)
		for _, r := range rows {
			if r.State == "pending" {
				return r
			}
		}
		select {
		case <-chg:
		case <-t.Context().Done():
			t.Fatal("transfer never appeared")
		}
	}
}
func TestConnectorLifecycleAndDoor(t *testing.T) {
	account := paths.Account(t.TempDir())
	dir := t.TempDir()
	g, err := appdoor.Open(filepath.Join(dir, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	const key = "fixture-gateway-credential"
	var sent atomic.Int32
	transport := func(_ context.Context, r Request) (json.RawMessage, error) {
		if r.Bearer != key {
			t.Error("gateway lost the account")
		}
		if r.Action == "discover" {
			return json.Marshal(Catalog{Tools: []Tool{{Name: "lookup", Description: "Read a record", Input: json.RawMessage(`{"type":"object"}`)}}, Fingerprint: strings.Repeat("a", 64)})
		}
		sent.Add(1)
		if r.Tool != "lookup" || r.URL != "https://records.example/mcp" || string(r.Arguments) != `{"q":"one"}` {
			t.Error("call changed")
		}
		return json.RawMessage(`{"content":[{"type":"text","text":"private result"}]}`), nil
	}
	s, err := Open(account, transport)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	d := Definition{ID: "records", Kind: "http", URL: "https://records.example/mcp"}
	registered, err := s.Add(t.Context(), "", d, key)
	if err != nil {
		t.Fatal(err)
	}
	listed, _ := json.Marshal(s.List(false))
	if strings.Contains(string(listed), key) || len(s.List(true)) != 0 {
		t.Fatal("new catalog was enabled or disclosed the sign-in")
	}
	if err := s.Change(d.ID, registered.Revision, true, false); err != nil {
		t.Fatal(err)
	}
	active := s.List(true)[0]
	if _, err := s.Call(t.Context(), d.ID, "lookup", json.RawMessage("{}"), "reports", nil, registered.Revision, nil); !errors.Is(err, ErrUnavailable) || sent.Load() != 0 {
		t.Fatal("stale task grant reached the connector", err)
	}
	if err := s.Change(d.ID, registered.Revision, false, false); !errors.Is(err, ErrChanged) {
		t.Fatal("accepted stale change")
	}
	call := func(ctx context.Context) <-chan error {
		done := make(chan error, 1)
		go func() {
			_, err := s.Call(ctx, d.ID, "lookup", json.RawMessage(`{"q":"one"}`), "reports", g, active.Revision, nil)
			done <- err
		}()
		return done
	}
	done := call(t.Context())
	out := next(t, g, appdoor.Out)
	_, preview, _ := g.Preview(out.ID)
	if strings.Contains(string(preview), key) || !strings.Contains(string(preview), d.URL) || sent.Load() != 0 {
		t.Fatal("incorrect preview or early dispatch")
	}
	if err := g.Decide(out.ID, out.Digest, false); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, appdoor.ErrDenied) || errors.Is(err, ErrNoReply) || sent.Load() != 0 {
		t.Fatal("outbound refusal dispatched", err)
	}
	done = call(t.Context())
	out = next(t, g, appdoor.Out)
	if err := g.Decide(out.ID, out.Digest, true); err != nil {
		t.Fatal(err)
	}
	in := next(t, g, appdoor.In)
	if in.Exchange != out.Exchange || sent.Load() != 1 {
		t.Fatal("wrong exchange")
	}
	if err := g.Decide(in.ID, in.Digest, false); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, appdoor.ErrDenied) || !errors.Is(err, ErrNoReply) {
		t.Fatal("withheld result released", err)
	}
	done = call(t.Context())
	out = next(t, g, appdoor.Out)
	if err := s.Change(d.ID, active.Revision, false, false); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || sent.Load() != 1 {
		t.Fatal("revoked request was sent", err)
	}
	if err := g.Decide(out.ID, out.Digest, true); err == nil {
		t.Error("revoked approval reusable")
	}
	restart, err := Open(account, transport)
	if err != nil {
		t.Fatal(err)
	}
	defer restart.Close()
	if rows := restart.List(false); len(rows) != 1 || rows[0].Enabled || !rows[0].HasSignIn {
		t.Fatal("lost persisted owner selection")
	}
}
