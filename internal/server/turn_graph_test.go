package server

import (
	"encoding/json"
	"strings"
	"testing"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/schemas"
)

// An app's turn arranges what its agent may call in nodes: the agent is told the outline in the app's words and the
// instructions of the nodes it sees, lists every tool it sees and calls them as they are, and has no tool of
// Skalet's own. Only an app's turn arranges its tools, every one of them, and none it wasn't given.
func TestAnAppsTurnArrangesItsTools(t *testing.T) {
	f := newHeldFixture(t)
	app := f.app.ID()
	o := f.s.owner
	grants, err := o.selectTools(app, "report:7", []string{heldTool})
	if err != nil {
		t.Fatal(err)
	}
	fns, err := o.turnFunctions(app, functions(labelTask))
	if err != nil {
		t.Fatal(err)
	}
	graph := `{"entry":"desk","nodes":[{"id":"desk","title":"Front desk","exports":["mail","static-hello__label_task"]},{"id":"mail","title":"Mail","description":"What goes out.","instructions":["Sign as the desk."],"exports":["` + heldTool + `"]}]}`
	if _, err := schemas.Parse("assistant-turn", []byte(`{"runtime":"codex","prompt":"Sort the desk.","graph":`+graph+`}`)); err != nil {
		t.Fatal(err)
	}
	for _, refused := range []struct{ app, graph string }{
		{"", graph},
		{app, strings.Replace(graph, `,"static-hello__label_task"`, "", 1)},
		{app, strings.Replace(graph, heldTool, "gw___mail__forward", 1)},
		{app, `{"entry":"desk","nodes":[]`},
	} {
		if _, err := o.turnGraph(refused.app, json.RawMessage(refused.graph), grants, fns); err == nil {
			t.Fatalf("%q arranged %s", refused.app, refused.graph)
		}
	}
	compiled, err := o.turnGraph(app, json.RawMessage(graph), grants, fns)
	if err != nil {
		t.Fatal(err)
	}
	o.watch(t.Context(), "turn", app, grants)
	defer o.release("turn")
	o.offer("turn", fns, compiled)
	o.mu.Lock()
	access := o.opens["turn"]
	o.mu.Unlock()
	if access == nil {
		t.Fatal("the turn was not offered")
	}
	call := func(method, params string) string {
		t.Helper()
		result, failure := o.call(t.Context(), "turn", access, &jsonrpc.Message{Method: method, Params: []byte(params)})
		if failure != nil {
			t.Fatal(failure)
		}
		data, _ := json.Marshal(result)
		return string(data)
	}
	if got := call("initialize", `{"protocolVersion":"2025-11-25"}`); !strings.Contains(got, `"instructions":"Front desk\n- Mail: What goes out.\n  - `+heldTool+`\n- static-hello__label_task"`) {
		t.Fatal("the agent isn't told the outline", got)
	}
	if got := call("tools/list", `{}`); !strings.Contains(got, `"name":"`+heldTool+`"`) || !strings.Contains(got, `"name":"static-hello__label_task"`) ||
		strings.Contains(got, `"name":"discover"`) || strings.Contains(got, `"name":"invoke"`) {
		t.Fatal("the agent's menu isn't every tool it sees, alone", got)
	}
	if got := call("tools/call", `{"name":"`+heldTool+`","arguments":{"to":"sample@example.invalid"}}`); f.sends.Load() != 1 || strings.Contains(got, `"isError":true`) {
		t.Fatal("the agent couldn't call a tool it sees", got)
	}
	for _, name := range []string{"discover", "invoke"} {
		if got := call("tools/call", `{"name":"`+name+`","arguments":{}}`); !strings.Contains(got, "unavailable") {
			t.Fatal("the turn has a tool of Skalet's own", name, got)
		}
	}
	if words := compiled.Context(compiled.Entry()); strings.Join(words, "|") != "Sign as the desk." {
		t.Fatal("the turn's agent isn't told the words of the nodes it sees", words)
	}

	plain := &turnAccess{app: app, grants: grants}
	result, _ := o.call(t.Context(), "turn", plain, &jsonrpc.Message{Method: "tools/call", Params: []byte(`{"name":"discover","arguments":{}}`)})
	if data, _ := json.Marshal(result); !strings.Contains(string(data), "unavailable") {
		t.Fatal("a turn with no graph has discover", string(data))
	}
	result, _ = o.call(t.Context(), "turn", plain, &jsonrpc.Message{Method: "initialize", Params: []byte(`{}`)})
	if data, _ := json.Marshal(result); strings.Contains(string(data), "instructions") {
		t.Fatal("a turn with no graph is told something", string(data))
	}
}
