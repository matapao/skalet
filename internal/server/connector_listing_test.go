package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/paths"
)

func TestResolvingAnAppConnectorRequiresOneEnabledEndpointAndTransport(t *testing.T) {
	const endpoint = "https://example.invalid/records"
	store, err := gateway.Open(paths.Account(t.TempDir()), func(context.Context, gateway.Request) (json.RawMessage, error) {
		return json.Marshal(gateway.Catalog{Fingerprint: strings.Repeat("a", 64), Instructions: "Look up by ID.", Tools: []gateway.Tool{{Name: "lookup", Input: json.RawMessage(`{"type":"object"}`), Annotations: json.RawMessage(`{"readOnlyHint":true}`)}}})
	})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	s := &Server{Connectors: store}
	add := func(id string) gateway.Entry {
		t.Helper()
		row, err := store.Add(t.Context(), "", gateway.Definition{ID: id, Kind: "http", URL: endpoint}, "private-fixture")
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	enable := func(e gateway.Entry) {
		t.Helper()
		if err := store.Change(e.ID, e.Revision, true, false); err != nil {
			t.Fatal(err)
		}
	}
	list := func(kind string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		query := url.Values{"kind": {kind}, "endpoint": {endpoint}}
		s.listAppConnectorTools(w, httptest.NewRequestWithContext(t.Context(), "GET", "/.skalet/host/connectors?"+query.Encode(), nil), "")
		if w.Code != want || strings.Contains(w.Body.String(), "private-fixture") {
			t.Fatal("unexpected listing", w.Code)
		}
		return w.Body.String()
	}
	row := add("records")
	list("http", 404)
	enable(row)
	list("sse", 404)
	data := list("http", 200)
	var got struct {
		Revision, Instructions string
		Tools                  []struct {
			Name, GatewayName string
			Annotations       struct{ ReadOnlyHint bool }
		}
	}
	if json.Unmarshal([]byte(data), &got) != nil || len(got.Tools) != 1 || got.Revision != store.List(true)[0].Revision || got.Instructions != "Look up by ID." || got.Tools[0].GatewayName != connectorName("records", "lookup") || got.Tools[0].Name != "lookup" || !got.Tools[0].Annotations.ReadOnlyHint {
		t.Fatal("wrong tool or revision", data)
	}
	enable(add("another"))
	list("http", 409)
}
