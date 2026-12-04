package server

import (
	"encoding/json"
	"strings"
	"testing"

	"skalet.app/skalet/internal/jsonrpc"
)

// A turn's graph exports a connection's resources, one or the whole connection: its agent's MCP server says it has
// resources, lists those it sees under skalet://connections/, with the whole connection's templates, and reads them
// through the connection, a provider's refusal as its own; what it doesn't see, a connection the graph names that
// isn't there, and a connection changed since the turn began, read nothing.
func TestATurnsAgentReadsTheResourcesItsGraphExports(t *testing.T) {
	f := newConnectionFixture(t)
	f.s.owner = &ownerTools{s: f.s}
	o, app := f.s.owner, f.app.ID()
	open := func(turn, graph string) *turnAccess {
		t.Helper()
		compiled, err := o.turnGraph(app, json.RawMessage(graph), map[string]toolSource{}, map[string]*turnFunction{})
		if err != nil {
			t.Fatal(err)
		}
		o.watch(t.Context(), turn, app, map[string]toolSource{})
		t.Cleanup(func() { o.release(turn) })
		o.offer(turn, map[string]*turnFunction{}, compiled)
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.opens[turn] == nil {
			t.Fatal("the turn was not offered")
		}
		return o.opens[turn]
	}
	call := func(access *turnAccess, method, params string) (string, *jsonrpc.Error) {
		t.Helper()
		result, failure := o.call(t.Context(), "turn", access, &jsonrpc.Message{Method: method, Params: []byte(params)})
		data, _ := json.Marshal(result)
		return string(data), failure
	}
	const today = "skalet://connections/records/records://today"
	one := open("one", `{"entry":"desk","nodes":[{"id":"desk","exports":["`+today+`","skalet://connections/nowhere"]}]}`)
	if got, _ := call(one, "initialize", `{"protocolVersion":"2025-11-25"}`); !strings.Contains(got, `"resources":{}`) || strings.Contains(got, "nowhere") {
		t.Fatal("the agent isn't told it has resources, or is told one that isn't there", got)
	}
	if got, _ := call(one, "resources/list", `{}`); got != `{"resources":[{"name":"Today","uri":"`+today+`"}]}` {
		t.Fatal("the agent doesn't see the resource its graph exports, alone", got)
	}
	if got, _ := call(one, "resources/templates/list", `{}`); got != `{"resourceTemplates":[]}` {
		t.Fatal("one resource gave its connection's templates", got)
	}
	if got, failure := call(one, "resources/read", `{"uri":"`+today+`"}`); failure != nil || !strings.Contains(got, `"text":"hello"`) {
		t.Fatal("the agent couldn't read what it sees", got, failure)
	}
	for _, unseen := range []string{"skalet://connections/records/records://42", "skalet://connections/nowhere/x", "records://today", "skalet://connections/records"} {
		if _, failure := call(one, "resources/read", `{"uri":"`+unseen+`"}`); failure == nil || failure.Code != jsonrpc.InvalidParams {
			t.Fatal("the agent read what it doesn't see", unseen)
		}
	}

	whole := open("whole", `{"entry":"desk","nodes":[{"id":"desk","exports":["skalet://connections/records"]}]}`)
	if got, _ := call(whole, "resources/templates/list", `{}`); !strings.Contains(got, `"uriTemplate":"skalet://connections/records/records://{id}"`) {
		t.Fatal("a whole connection didn't give its templates", got)
	}
	if got, failure := call(whole, "resources/read", `{"uri":"skalet://connections/records/records://42"}`); failure != nil || !strings.Contains(got, `"uri":"records://42"`) {
		t.Fatal("the agent couldn't read in a whole connection", got, failure)
	}
	if _, failure := call(whole, "resources/read", `{"uri":"skalet://connections/records/records://missing"}`); failure == nil || failure.Message != "Resource not found" {
		t.Fatal("the provider's refusal wasn't its own", failure)
	}
	if err := f.s.Connectors.Change("records", f.revision, false, false); err != nil {
		t.Fatal(err)
	}
	if _, failure := call(whole, "resources/read", `{"uri":"`+today+`"}`); failure == nil {
		t.Fatal("a connection turned off since the turn began was read")
	}
	if got, _ := call(whole, "resources/list", `{}`); got != `{"resources":[]}` {
		t.Fatal("a connection that can't be listed was", got)
	}
	none := &turnAccess{app: app}
	if got, _ := call(none, "initialize", `{}`); strings.Contains(got, "resources") {
		t.Fatal("a turn with no graph has resources", got)
	}
}
