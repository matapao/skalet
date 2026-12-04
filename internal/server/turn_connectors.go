package server

// Each call of a connector's tool that a turn's agents make goes to the turn's page once it ends, as a `tool` event on
// the turn's stream: what the tool answered, whole, as its connection's server gave it (bounded by the gateway's
// packet), so the page can show it in a view of its own. A call held for the person goes as what the agent heard: its
// answer when it was decided while the agent waited, else that it was held.

import (
	"context"
	"crypto/rand"
	"encoding/json"
)

// connectorTurnCall makes a call of a connector's tool for access's turn, as its grant says, and tells the turn's page.
func (o *ownerTools) connectorTurnCall(ctx context.Context, access *turnAccess, source toolSource, name string, args json.RawMessage) map[string]any {
	s := o.s
	var result map[string]any
	if source.hold {
		c, err := s.holdConnectorCall(access.app, source.folder, name, args, source.revision, "")
		if err == nil && source.wait > 0 {
			result = s.awaitHeld(ctx, c, source.wait)
		} else {
			result = heldResult(c, err)
		}
	} else {
		result = s.connectorCall(ctx, access.app, source.folder, name, args, source.revision, nil)
	}
	if access.events == nil { // the owner's own tools, outside any turn, have no page
		return result
	}
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	event := map[string]any{"id": rand.Text(), "name": name, "arguments": args, "ok": result["isError"] != true, "result": result}
	if access.ask != "" {
		event["ask"] = access.ask // the agent that answers for a node made it
	}
	if c, t, ok := s.connectorTool(access.app, name); ok {
		event["connection"], event["tool"] = c.ID, t.Name
		if len(t.Meta) > 0 {
			event["meta"] = t.Meta // the tool's _meta, as its server defines it: an MCP App's ui.resourceUri among it
		}
	}
	select {
	case access.events <- viewEvent{name: "tool", value: event}:
	case <-ctx.Done():
	}
	return result
}
