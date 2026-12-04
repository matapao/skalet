package server

// An app's turn may arrange what its agents work with in nodes (internal/toolgraph): each agent is told the outline
// from its node as its MCP server's instructions, in the app's words alone, and lists every tool it sees, however
// many: how it finds among them is its runtime's. A node that answers on its own is one of the app's tools,
// <app>__<id>, as its functions are (turn_asks.go). Skalet's own turns arrange nothing.

import (
	"encoding/json"
	"net/http"

	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/toolgraph"
	"skalet.app/skalet/internal/web"
)

// turnGraph is an app's turn's graph, checked against what its agents may call (the tools its grants give, and its
// functions) and what its nodes that answer on their own may have.
func (o *ownerTools) turnGraph(app string, raw json.RawMessage, grants map[string]toolSource, functions map[string]*turnFunction) (*toolgraph.Compiled, error) {
	if app == "" {
		return nil, web.Fail(http.StatusBadRequest, "Only an app's turn arranges its tools.")
	}
	var g toolgraph.Graph
	if len(raw) > toolgraph.MaxBytes || json.Unmarshal(raw, &g) != nil {
		return nil, web.Fail(http.StatusBadRequest, "Invalid graph.")
	}
	list := o.turnList(app, &turnAccess{app: app, grants: grants, functions: functions})
	ownNames(app, &g, list)
	g.ToolPrefix, g.Readable = app+"__", o.s.turnReadable(app, g)
	c, err := toolgraph.Compile(g, list)
	if err != nil {
		return nil, web.Fail(http.StatusBadRequest, err.Error())
	}
	for _, node := range g.Nodes {
		if node.Run == nil {
			continue
		}
		if manifest.ReservedTool(node.ID) {
			return nil, web.Fail(http.StatusBadRequest, "A node may not be called "+node.ID+": the name is reserved.")
		}
		if _, ok := objectSchema(node.Input); len(node.Input) > 0 && (len(node.Input) > functionInputBytes || !ok) {
			return nil, web.Fail(http.StatusBadRequest, "The input of "+node.ID+" must be an object's JSON Schema that Skalet compiles.")
		}
	}
	if err := o.checkRuns(app, g, c); err != nil {
		return nil, err
	}
	return c, nil
}

// turnList is what a turn's agents may call now: Skalet's own tools in its own turns, its grants' tools, and its
// functions.
func (o *ownerTools) turnList(app string, access *turnAccess) []map[string]any {
	list := o.listedTools(access.app, access.grants)
	if app == "" && access.grants == nil {
		list = append(o.list(), list...)
	}
	for _, f := range access.functions {
		list = append(list, f.spec)
	}
	return list
}

// ownNames lets g's exports name the app's functions and tools by its own names, as its page gives them, so
// a page needn't know its app's id: a name that is no node and no tool, whose <app>__ form is one of the turn's tools,
// is that tool.
func ownNames(app string, g *toolgraph.Graph, list []map[string]any) {
	tools, nodes := map[string]bool{}, map[string]bool{}
	for _, spec := range list {
		name, _ := spec["name"].(string)
		tools[name] = true
	}
	for _, node := range g.Nodes {
		nodes[node.ID] = true
	}
	named := func(names []string) []string {
		out := make([]string, 0, len(names))
		for _, name := range names {
			if !nodes[name] && !tools[name] && tools[app+"__"+name] {
				name = app + "__" + name
			}
			out = append(out, name)
		}
		return out
	}
	for i := range g.Nodes {
		g.Nodes[i].Exports = named(g.Nodes[i].Exports)
	}
}
