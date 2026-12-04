package server

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/paths"
)

// Each call of a connector's tool a turn's agents make reaches the turn's page once it ends, as a `tool` event: its
// name as the turn grants it, its connection, the tool's own name and _meta, what it was given and what came back, as
// the agent got it, and the run whose agent made it. A call held for the person goes as what its agent heard, and a
// call outside any turn tells no page.
func TestATurnsPageHearsEachConnectorCall(t *testing.T) {
	f := newHeldFixture(t)
	var failing atomic.Bool
	store, err := gateway.Open(paths.Account(t.TempDir()), func(_ context.Context, r gateway.Request) (json.RawMessage, error) {
		if r.Action == "call" {
			if failing.Load() {
				return json.RawMessage(`{"content":[{"type":"text","text":"No such mailbox"}],"isError":true}`), nil
			}
			return json.RawMessage(`{"content":[{"type":"text","text":"Sent"}],"structuredContent":{"sent":1}}`), nil
		}
		return json.Marshal(gateway.Catalog{Fingerprint: strings.Repeat("a", 64), Tools: []gateway.Tool{{Name: "send",
			Input: json.RawMessage(`{"type":"object"}`), Meta: json.RawMessage(`{"ui":{"resourceUri":"ui://mail/sent"}}`)}}})
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	row, err := store.Add(t.Context(), "", gateway.Definition{ID: "mail", Kind: "http", URL: "https://example.invalid/mail"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Change(row.ID, row.Revision, true, false); err != nil {
		t.Fatal(err)
	}
	f.s.Connectors = store
	grants, err := f.s.owner.selectTools(f.app.ID(), "report:7", []string{heldTool})
	if err != nil {
		t.Fatal(err)
	}
	type toolEvent struct {
		ID, Ask, Name, Connection, Tool string
		Meta                            struct{ UI struct{ ResourceURI string } }
		Arguments                       map[string]string
		OK                              bool
		Result                          struct {
			Content           []struct{ Text string }
			StructuredContent map[string]any
			IsError           bool
		}
	}
	events := make(chan viewEvent, 1)
	call := func(access *turnAccess) toolEvent {
		t.Helper()
		result, failure := f.s.owner.call(t.Context(), "turn", access, &jsonrpc.Message{Method: "tools/call",
			Params: []byte(`{"name":"` + heldTool + `","arguments":{"to":"sample@example.invalid"}}`)})
		if failure != nil {
			t.Fatal(failure)
		}
		item := <-events
		data, _ := json.Marshal(item.value)
		var heard toolEvent
		if item.name != "tool" || json.Unmarshal(data, &heard) != nil {
			t.Fatal(item)
		}
		if agent, _ := json.Marshal(result); !strings.Contains(string(data), string(agent)) {
			t.Fatal("the page heard other than the agent got", string(data), string(agent))
		}
		return heard
	}
	app := f.app.ID()
	heard := call(&turnAccess{app: app, grants: grants, events: events})
	if heard.ID == "" || heard.Ask != "" || heard.Name != heldTool || heard.Connection != "mail" || heard.Tool != "send" ||
		heard.Meta.UI.ResourceURI != "ui://mail/sent" || heard.Arguments["to"] != "sample@example.invalid" || !heard.OK ||
		heard.Result.Content[0].Text != "Sent" || heard.Result.StructuredContent["sent"] != 1.0 {
		t.Fatalf("%+v", heard)
	}
	failing.Store(true)
	if heard := call(&turnAccess{app: app, grants: grants, events: events, ask: "ask-1"}); heard.Ask != "ask-1" || heard.OK || !heard.Result.IsError {
		t.Fatalf("a node's agent's failed call: %+v", heard)
	}
	failing.Store(false)
	holding(grants, map[string]time.Duration{heldTool: 0}, "report:7")
	if heard := call(&turnAccess{app: app, grants: grants, events: events}); !heard.OK || heard.Result.StructuredContent["held"] == nil {
		t.Fatalf("a held call: %+v", heard)
	}
	if result, failure := f.s.owner.call(t.Context(), "", &turnAccess{app: app, grants: grants}, &jsonrpc.Message{Method: "tools/call",
		Params: []byte(`{"name":"` + heldTool + `","arguments":{}}`)}); failure != nil || result == nil || len(events) != 0 {
		t.Fatal("a call outside any turn", result, failure)
	}
}
