package spaces

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/manifest"
)

func mcpCall(t *testing.T, url, grant string, id int64, method string, params any) map[string]any {
	t.Helper()
	request, err := http.NewRequestWithContext(context.Background(), "POST", url, bytes.NewReader(jsonrpc.Request(id, method, params)))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("authorization", "Bearer "+grant)
	request.Header.Set("content-type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	data, _ := io.ReadAll(response.Body)
	var reply map[string]any
	if response.StatusCode != 200 || json.Unmarshal(data, &reply) != nil {
		t.Fatalf("%d %s", response.StatusCode, data)
	}
	return reply
}

func tool(t *testing.T, url, grant string, name string, arguments any) (map[string]any, bool) {
	t.Helper()
	reply := mcpCall(t, url, grant, 9, "tools/call", map[string]any{"name": name, "arguments": arguments})
	result, _ := reply["result"].(map[string]any)
	structured, _ := result["structuredContent"].(map[string]any)
	isError, _ := result["isError"].(bool)
	return structured, isError
}

func TestAnAgentTakesItsPlaceThroughTheMCPDoor(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{AgentIntervalMs: 1000}))
	space, failure := r.k.Open(testApp(manifest.Limits{AgentIntervalMs: 1000}), Open{Rules: sharedState(), Listener: "main"}, "app")
	if failure != nil {
		t.Fatal(failure)
	}
	door := &MCPDoor{K: r.k, Guides: []Guide{{URI: "skalet://guides/spaces", Name: "spaces", Text: "# Spaces"}}}
	server := httptest.NewServer(door)
	defer server.Close()
	grant := r.k.NewGrant(space, Participant, "Helper", time.Hour)
	init := mcpCall(t, server.URL, grant, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18"})
	if !strings.Contains(asJSON(init), `"protocolVersion":"2025-06-18"`) || !strings.Contains(asJSON(init), "space_join") {
		t.Fatal(init)
	}
	if list := mcpCall(t, server.URL, grant, 2, "tools/list", nil); !strings.Contains(asJSON(list), "space_wait") {
		t.Fatal(list)
	}
	human := dial(t, r)
	human.hello(space, "Kari", Participant)
	joined, isError := tool(t, server.URL, grant, "space_join", map[string]any{})
	member, _ := joined["member"].(map[string]any)
	if isError || member["kind"] != Agent || member["name"] != "Helper" {
		t.Fatal(joined)
	}
	acted, isError := tool(t, server.URL, grant, "space_act", map[string]any{"action": map[string]string{"note": "hi"}})
	if isError || !strings.Contains(asJSON(acted), `"note":"hi"`) {
		t.Fatal(acted)
	}
	human.expect(func(m map[string]any) bool {
		return m["method"] == "space.state" && strings.Contains(asJSON(m), `"note":"hi"`)
	})
	if _, isError := tool(t, server.URL, grant, "space_act", map[string]any{"action": json.RawMessage(strings.Repeat("[", 20) + strings.Repeat("]", 20))}); !isError {
		t.Fatal("a refused action came back as no error")
	}
	read := mcpCall(t, server.URL, grant, 3, "resources/read", map[string]string{"uri": "space://" + space.ID + "/state"})
	if !strings.Contains(asJSON(read), "note") {
		t.Fatal(read)
	}
	if left, isError := tool(t, server.URL, grant, "space_leave", map[string]any{}); isError || left["left"] != true {
		t.Fatal(left)
	}
	request, err := http.NewRequestWithContext(context.Background(), "POST", server.URL, bytes.NewReader(jsonrpc.Request(4, "ping", nil)))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("authorization", "Bearer "+grant)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatal("a spent grant still reached the door:", response.StatusCode)
	}
}
