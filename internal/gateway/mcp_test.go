package gateway

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
)

func TestMCPRefreshesTheListingBeforeDispatch(t *testing.T) {
	for _, kind := range []string{"http", "sse"} {
		t.Run(kind, func(t *testing.T) {
			var calls atomic.Int32
			var changed atomic.Bool
			var streams sync.Map
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer secret" {
					t.Error("missing bearer")
				}
				if r.Method == "DELETE" {
					w.WriteHeader(204)
					return
				}
				if r.Method == "GET" {
					w.Header().Set("Content-Type", "text/event-stream")
					id := rand.Text()
					events := make(chan []byte, 1)
					streams.Store(id, events)
					defer streams.Delete(id)
					_, _ = fmt.Fprintf(w, "event: endpoint\ndata: /messages?id=%s\n\n", id)
					if err := http.NewResponseController(w).Flush(); err != nil {
						return
					}
					for {
						select {
						case <-r.Context().Done():
							return
						case b := <-events:
							_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
							if err := http.NewResponseController(w).Flush(); err != nil {
								return
							}
						}
					}
				}
				var msg struct {
					Method string
					ID     int
					Params json.RawMessage
				}
				if json.NewDecoder(r.Body).Decode(&msg) != nil {
					t.Error("bad message")
					return
				}
				var result any
				switch msg.Method {
				case "server/discover": // as an older server answers a method it doesn't have
					_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32601, "message": "Method not found"}})
					return
				case "initialize":
					result = map[string]string{"protocolVersion": "2025-06-18", "instructions": "trusted"}
				case "notifications/initialized":
					w.WriteHeader(202)
					return
				case "tools/list":
					name := "first"
					if changed.Load() {
						name = "other"
					}
					result = map[string]any{"tools": []any{map[string]any{"name": name, "inputSchema": map[string]string{"type": "object"}}}}
				case "tools/call":
					calls.Add(1)
					result = map[string]any{"content": []any{}}
				default:
					t.Error(msg.Method)
					return
				}
				reply, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
				if kind == "sse" {
					w.WriteHeader(202)
					ch, ok := streams.Load(r.URL.Query().Get("id"))
					if !ok {
						t.Error("unknown SSE session")
						return
					}
					events, ok := ch.(chan []byte)
					if !ok {
						t.Error("invalid test stream")
						return
					}
					events <- reply
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprintf(w, "data: %s\n\n", reply)
			}))
			defer server.Close()
			req := Request{Kind: kind, Action: "discover", URL: server.URL, Bearer: "secret"}
			raw, err := TransportRequest(t.Context(), req)
			var c Catalog
			if err != nil || json.Unmarshal(raw, &c) != nil || len(c.Tools) != 1 || c.Instructions != "trusted" {
				t.Fatal(c, err)
			}
			req.Action, req.Fingerprint, req.Tool, req.Arguments = "call", c.Fingerprint, "first", json.RawMessage("{}")
			if _, err := TransportRequest(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			changed.Store(true)
			if _, err := TransportRequest(t.Context(), req); err == nil || calls.Load() != 1 {
				t.Fatal("changed catalog dispatched")
			}
		})
	}
}
