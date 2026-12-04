package server

// A turn's graph may export a connection's resources as it exports tools (internal/toolgraph): a whole connection,
// skalet://connections/<id>, or one of its resources, skalet://connections/<id>/<its server's address, whole>, as
// skalet mcp names them. An agent lists and reads those in its view through its MCP server's resources, on the
// connection as it was when the turn began: one the owner changed or turned off since reads nothing. A question its
// server asks in the middle of a read is declined.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/toolgraph"
)

// resourceAddress is the connection and its server's address a resource's name stands for: no address for a whole
// connection.
func resourceAddress(name string) (connection, address string, ok bool) {
	rest, ok := strings.CutPrefix(name, gateway.ConnectionResources)
	if !ok {
		return "", "", false
	}
	connection, address, _ = strings.Cut(rest, "/")
	return connection, address, connection != ""
}

// turnReadable is which of g's exports name an enabled connection's resources that app may use and its server lets be
// read, each with the connection's revision now.
func (s *Server) turnReadable(app string, g toolgraph.Graph) map[string]string {
	readable := map[string]string{}
	if s.Connectors == nil {
		return readable
	}
	revisions := map[string]string{}
	for _, e := range s.Connectors.List(true) {
		if e.Readable && e.UsableBy(app) {
			revisions[e.ID] = e.Revision
		}
	}
	for _, node := range g.Nodes {
		for _, name := range node.Exports {
			if id, _, ok := resourceAddress(name); ok && revisions[id] != "" {
				readable[name] = revisions[id]
			}
		}
	}
	return readable
}

// turnResources are the resources, or the templates, the turn's agent sees: each whole connection's as its server
// lists them now, under the connection's name, and each resource it sees alone, as its server lists it or by its
// address. A connection that can't be listed now is left out.
func (o *ownerTools) turnResources(ctx context.Context, access *turnAccess, templates bool) map[string]any {
	field, kind, items := "uri", "resources", []map[string]any{}
	if templates {
		field, kind = "uriTemplate", "resourceTemplates"
	}
	if access.graph == nil || o.s.Connectors == nil {
		return map[string]any{kind: items}
	}
	// Each connection the turn sees is listed once, all of them at once: each listing is a session with its server.
	listed := map[string]map[string]map[string]any{} // each connection's, by its server's address
	started := map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, name := range access.graph.Resources() {
		revision, _ := access.graph.Reads(name)
		id, _, _ := resourceAddress(name)
		if started[id] {
			continue
		}
		started[id] = true
		wg.Go(func() {
			byAddress := o.resourcesOf(ctx, id, revision, field, templates)
			mu.Lock()
			listed[id] = byAddress
			mu.Unlock()
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	add := func(item map[string]any) {
		if name, _ := item[field].(string); !seen[name] {
			seen[name] = true
			items = append(items, item)
		}
	}
	for _, name := range access.graph.Resources() {
		id, address, _ := resourceAddress(name)
		byAddress := listed[id]
		switch {
		case address == "":
			for _, item := range byAddress {
				add(item)
			}
		case byAddress[address] != nil:
			add(byAddress[address])
		case !templates && byAddress != nil:
			add(map[string]any{"uri": name, "name": address})
		}
	}
	return map[string]any{kind: items}
}

// resourcesOf lists a connection's resources, or its templates, now, by its server's address, each under the
// connection's name; nil when the connection can't be listed.
func (o *ownerTools) resourcesOf(ctx context.Context, id, revision, field string, templates bool) map[string]map[string]any {
	l, err := o.s.Connectors.Resources(ctx, id, revision)
	if err != nil {
		return nil
	}
	list := l.Resources
	if templates {
		list = l.Templates
	}
	byAddress := map[string]map[string]any{}
	for _, raw := range list {
		var item map[string]any
		if json.Unmarshal(raw, &item) == nil && item != nil {
			if address, _ := item[field].(string); address != "" {
				item[field] = gateway.ConnectionResources + id + "/" + address
				byAddress[address] = item
			}
		}
	}
	return byAddress
}

// readResource reads one resource the turn's agent sees, alone or in a whole connection, through the connection.
func (o *ownerTools) readResource(ctx context.Context, access *turnAccess, params json.RawMessage) (any, *jsonrpc.Error) {
	var p struct {
		URI string `json:"uri"`
	}
	_ = json.Unmarshal(params, &p)
	id, address, ok := resourceAddress(p.URI)
	notFound := jsonrpc.Invalid(jsonrpc.InvalidParams, "No resource "+p.URI+" is where you are.")
	if !ok || address == "" || access.graph == nil {
		return nil, notFound
	}
	revision, ok := access.graph.Reads(p.URI)
	for _, whole := range []string{gateway.ConnectionResources + id, gateway.ConnectionResources + id + "/"} {
		if !ok {
			revision, ok = access.graph.Reads(whole)
		}
	}
	if !ok {
		return nil, notFound
	}
	caller, door, err := o.s.connectorCaller(access.app)
	if err != nil {
		return nil, jsonrpc.Invalid(jsonrpc.InvalidRequest, err.Error())
	}
	raw, err := o.s.Connectors.Read(ctx, id, address, caller, door, revision, nil)
	var answered *gateway.RPCError
	switch {
	case errors.As(err, &answered):
		return nil, &jsonrpc.Error{Code: answered.Code, Message: answered.Message}
	case err != nil:
		return nil, jsonrpc.Invalid(jsonrpc.InvalidRequest, p.URI+" could not be read: "+err.Error())
	}
	return raw, nil
}
