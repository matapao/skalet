// Package toolgraph lets an app's turn arrange what its agents work with in nodes. A node is a combination of context
// (its title, description and instructions), the tools, resources and other nodes it exports, and a runtime that
// answers for it, and holds at least one of them; the turn names the node its own agent starts in. The graph renders
// what exists for each agent, and nothing else: an agent's view is every tool and resource under its node, and a node
// with a runtime under it is one tool more, the app's, named by its id, its own agent working inside with what the node
// holds, unseen. How an agent finds and uses what it sees is its runtime's own. Instructions flow down: an agent gets
// those of every node above its own, its node's, then those of the nodes in its view. The graph is the app's own
// words: Skalet adds none.
package toolgraph

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	// MaxBytes bounds a graph as a turn sends it: an outline of a few hundred nodes, each described in a paragraph, and
	// the instructions of the nodes it asks, a page or two each.
	MaxBytes = 1 << 20
	// MaxNodes bounds a graph's nodes, as schemas/assistant-turn does, so a compiled graph stays small.
	MaxNodes = 256
	// MaxDepth bounds how deep nodes nest under the entry, as an outline a person reads.
	MaxDepth = 16
	// OutlineChars bounds the outline an agent is told before any tool, cut at a whole line: Claude Code keeps the
	// first 4,096 characters of an MCP server's instructions, Codex shows the first lines.
	OutlineChars = 4096
	// QuestionChars bounds a question one agent puts to a node that answers on its own: a paragraph or two that names
	// what to read.
	QuestionChars = 4000
)

// Node is one node of the graph: its context, the tools and nodes it exports, and the runtime that answers for it.
type Node struct {
	ID          string `json:"id"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	// Instructions are the node's words for the agents at it, under it, and that see it: they flow down.
	Instructions []string `json:"instructions,omitempty"`
	Exports      []string `json:"exports,omitempty"`
	// Run makes the node answer on its own: its own agent works at it, and an agent that sees it calls it as a tool
	// (Tool), without seeing inside.
	Run *Run `json:"run,omitempty"`
	// Input is the JSON Schema of the object a caller gives a node that answers on its own; left out, a question.
	Input json.RawMessage `json:"input,omitempty"`
}

// Run is the runtime that answers for a node, and its model and effort.
type Run struct {
	Runtime string `json:"runtime"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
}

// Graph is what a turn sends: its nodes, and the one its own agent starts in.
type Graph struct {
	Entry string `json:"entry"`
	Nodes []Node `json:"nodes"`
	// MostAsks is the turn's own limit on its asks, by all its agents together, below Skalet's.
	MostAsks int `json:"mostAsks,omitempty"`
	// ToolPrefix is what the host puts before a node's id to name its tool, as before the app's own tools' names.
	ToolPrefix string `json:"-"`
	// Readable are the exports the host knows as resources an agent may read, each with the host's own note on it.
	Readable map[string]string `json:"-"`
}

// tool is one of the turn's tools as the graph knows it: its definition and its title.
type tool struct {
	spec  map[string]any
	title string
}

// Compiled is a graph checked against the turn's tools, as the agent at its entry sees it (At gives another's view).
type Compiled struct {
	entry    string
	nodes    map[string]Node
	tools    map[string]*tool
	order    []string            // what the entry's agent sees, in the order the graph gives it
	above    map[string][]string // each node and tool it sees by the nodes above it, in that order
	parents  map[string][]string // every node by the nodes that export it
	sorted   []string            // every node, each after the nodes above it, in declared order otherwise
	mostAsks int
	asked    map[string]string // the tool of each node that answers on its own, by its name, to its node
	prefix   string
	readable map[string]string
}

// ErrInvalid is any graph Compile refuses; its message says why.
var ErrInvalid = errors.New("invalid tool graph")

func invalid(text string) error { return fmt.Errorf("%w: %s", ErrInvalid, text) }

// toolID is the id of a node that answers on its own, which names its tool as an app's function's name is named.
var toolID = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// Compile checks g against the turn's tools, each as its agent is offered it ({name, description, inputSchema, ...}):
// its nodes' ids are their own, each node holds something, no node exports itself again by any way round, every node
// and tool is under the entry within MaxDepth, and a node that answers on its own says what it is, is named as a tool
// and isn't the entry. An export that is neither a node nor one of the turn's tools is left out: a page may arrange
// more than a turn gives, such as a tool the owner turned off since.
func Compile(g Graph, specs []map[string]any) (*Compiled, error) {
	c := &Compiled{entry: g.Entry, nodes: map[string]Node{}, tools: map[string]*tool{}, parents: map[string][]string{}, mostAsks: g.MostAsks,
		asked: map[string]string{}, prefix: g.ToolPrefix, readable: g.Readable}
	for _, spec := range specs {
		name, _ := spec["name"].(string)
		c.tools[name] = describe(name, spec)
	}
	if len(g.Nodes) > MaxNodes {
		return nil, invalid("A graph has at most " + strconv.Itoa(MaxNodes) + " nodes.")
	}
	ids := map[string]bool{}
	for _, node := range g.Nodes {
		ids[node.ID] = true
	}
	known := func(list []string) []string {
		return slices.DeleteFunc(slices.Clone(list), func(name string) bool { return !ids[name] && c.tools[name] == nil && c.readable[name] == "" })
	}
	kept := make([]Node, 0, len(g.Nodes))
	for _, node := range g.Nodes {
		if c.isNode(node.ID) || c.tools[node.ID] != nil {
			return nil, invalid("A node and a tool, or two nodes, are called " + node.ID + ".")
		}
		if twice, ok := repeated(node.Exports); ok {
			return nil, invalid(node.ID + " exports " + twice + " twice.")
		}
		said := node.Title != "" || node.Description != ""
		if !said && len(node.Instructions) == 0 && len(node.Exports) == 0 && node.Run == nil {
			return nil, invalid(node.ID + " holds nothing: give it context, tools, nodes or a runtime.")
		}
		if node.Run != nil && (!said || node.ID == g.Entry) {
			return nil, invalid(node.ID + " answers on its own: it needs a title or description, for whoever asks it, and isn't the entry, where the turn's own agent is.")
		}
		if node.Run != nil {
			name := c.prefix + node.ID
			if !toolID.MatchString(node.ID) || c.tools[name] != nil || c.asked[name] != "" {
				return nil, invalid(node.ID + " answers on its own as the tool " + name + ": its id is lowercase letters, digits and _, as a function's name, and no tool of the turn's has that name.")
			}
			c.asked[name] = node.ID
		} else if len(node.Input) > 0 {
			return nil, invalid(node.ID + " takes an input but doesn't answer on its own.")
		}
		node.Exports = known(node.Exports)
		c.nodes[node.ID] = node
		kept = append(kept, node)
	}
	g.Nodes = kept
	if !c.isNode(g.Entry) {
		return nil, invalid("The entry " + g.Entry + " is not a node.")
	}
	if loop := c.cycle(g.Nodes); loop != nil {
		return nil, invalid("Cycle through exports: " + strings.Join(loop, " → ") + ".")
	}
	reached, depth := c.walk()
	for id, d := range depth {
		if d > MaxDepth {
			return nil, invalid(id + " is deeper than " + strconv.Itoa(MaxDepth) + " nodes under the entry.")
		}
	}
	for _, node := range g.Nodes {
		if _, ok := depth[node.ID]; !ok {
			return nil, invalid("No node under the entry exports " + node.ID + ".")
		}
	}
	for _, spec := range specs {
		if name, _ := spec["name"].(string); reached[name] == nil {
			return nil, invalid("No node under the entry exports the turn's tool " + name + ".")
		}
	}
	c.order, c.above = c.sees(c.entry)
	return c, nil
}

// cycle is a loop among nodes' exports, its first node again at its end, or nil: Kahn's sort leaves the nodes on one,
// and walking back from any of them comes round to a node it passed.
func (c *Compiled) cycle(nodes []Node) []string {
	incoming := map[string]int{}
	for _, node := range nodes {
		for _, link := range node.Exports {
			if c.isNode(link) {
				incoming[link]++
			}
		}
	}
	ready := []string{}
	for _, node := range nodes {
		if incoming[node.ID] == 0 {
			ready = append(ready, node.ID)
		}
	}
	for i := 0; i < len(ready); i++ {
		for _, link := range c.nodes[ready[i]].Exports {
			if !c.isNode(link) {
				continue
			}
			c.parents[link] = append(c.parents[link], ready[i])
			if incoming[link]--; incoming[link] == 0 {
				ready = append(ready, link)
			}
		}
	}
	if len(ready) == len(nodes) {
		c.sorted = ready
		return nil
	}
	from := map[string]string{}
	var start string
	for _, node := range nodes {
		if incoming[node.ID] == 0 {
			continue
		}
		if start == "" {
			start = node.ID
		}
		for _, link := range node.Exports {
			if incoming[link] > 0 && from[link] == "" {
				from[link] = node.ID
			}
		}
	}
	passed := map[string]bool{}
	node := start
	for !passed[node] {
		passed[node] = true
		node = from[node]
	}
	loop := []string{node} // node is on the loop: going back round from it comes to it again
	for back := from[node]; back != node; back = from[back] {
		loop = append(loop, back)
	}
	slices.Reverse(loop)
	for _, declared := range nodes { // from its node declared first
		if at := slices.Index(loop, declared.ID); at >= 0 {
			loop = slices.Concat(loop[at:], loop[:at])
			break
		}
	}
	return append(loop, loop[0])
}

// walk finds every node and tool the entry reaches, inside nodes that answer on their own too, breadth first in
// declared order, by the nodes above each, and the depth of each node.
func (c *Compiled) walk() (map[string][]string, map[string]int) {
	reached, depth := map[string][]string{}, map[string]int{c.entry: 0}
	order := []string{c.entry}
	for i := 0; i < len(order); i++ {
		parent, ok := c.nodes[order[i]]
		if !ok {
			continue
		}
		for _, link := range parent.Exports {
			seen := reached[link] != nil || link == c.entry
			reached[link] = append(reached[link], parent.ID)
			if seen {
				continue
			}
			order = append(order, link)
			if c.isNode(link) {
				depth[link] = depth[parent.ID] + 1
			}
		}
	}
	return reached, depth
}

// sees is what the agent at node at sees, breadth first in declared order, by the nodes above each: what at exports
// and what those nodes export in turn, but not what a node that answers on its own holds, which its own agent sees.
func (c *Compiled) sees(at string) ([]string, map[string][]string) {
	order, above := []string{at}, map[string][]string{}
	for i := 0; i < len(order); i++ {
		parent, ok := c.nodes[order[i]]
		if !ok || (order[i] != at && parent.Run != nil) {
			continue
		}
		for _, link := range parent.Exports {
			seen := above[link] != nil || link == at
			above[link] = append(above[link], parent.ID)
			if !seen {
				order = append(order, link)
			}
		}
	}
	return order, above
}

// describe is what the graph knows of a tool: its definition, and its title, or its name.
func describe(name string, spec map[string]any) *tool {
	title, _ := spec["title"].(string)
	if annotations, ok := spec["annotations"].(map[string]any); ok && title == "" {
		title, _ = annotations["title"].(string)
	}
	return &tool{spec: spec, title: cmp.Or(title, name)}
}

// repeated is the first item list holds twice, if any.
func repeated(list []string) (string, bool) {
	seen := map[string]bool{}
	for _, item := range list {
		if seen[item] {
			return item, true
		}
		seen[item] = true
	}
	return "", false
}

// isNode says id is one of the graph's nodes.
func (c *Compiled) isNode(id string) bool {
	_, ok := c.nodes[id]
	return ok
}

// Answers is the runtime of node, if it answers on its own and the agent at c's entry sees it, to ask it.
func (c *Compiled) Answers(node string) (Run, bool) {
	n, ok := c.nodes[node]
	if !ok || n.Run == nil || node == c.entry || c.above[node] == nil {
		return Run{}, false
	}
	return *n.Run, true
}

// At is the graph as the agent at node sees it, the agent that answers for it.
func (c *Compiled) At(node string) *Compiled {
	at := *c
	at.entry = node
	at.order, at.above = c.sees(node)
	return &at
}

// Reaches says the agent at c's entry sees tool, to call it: not inside a node that answers on its own.
func (c *Compiled) Reaches(tool string) bool {
	return c.tools[tool] != nil && c.above[tool] != nil
}

// Reads is the host's note on resource, if the agent at c's entry sees it.
func (c *Compiled) Reads(resource string) (string, bool) {
	note := c.readable[resource]
	return note, note != "" && c.above[resource] != nil
}

// Resources are the resources the agent at c's entry sees, in the graph's order.
func (c *Compiled) Resources() []string {
	return slices.DeleteFunc(slices.Clone(c.order), func(id string) bool { return c.readable[id] == "" })
}

// Context is the instructions for the agent at node: every node's above it, each after those above it, its own, then
// those of the nodes it sees, as they would be above their tools, but none's inside a node that answers on its own.
func (c *Compiled) Context(node string) []string {
	above := map[string]bool{}
	todo := []string{node}
	for i := 0; i < len(todo); i++ {
		for _, parent := range c.parents[todo[i]] {
			if !above[parent] {
				above[parent] = true
				todo = append(todo, parent)
			}
		}
	}
	words := []string{}
	for _, id := range c.sorted {
		if above[id] && id != node {
			words = append(words, c.nodes[id].Instructions...)
		}
	}
	words = append(words, c.nodes[node].Instructions...)
	_, view := c.sees(node)
	for _, id := range c.sorted {
		if view[id] != nil && c.nodes[id].Run == nil {
			words = append(words, c.nodes[id].Instructions...)
		}
	}
	return words
}

// Asked is the node whose tool name is, if it answers on its own and the agent at c's entry sees it.
func (c *Compiled) Asked(name string) (string, bool) {
	node, ok := c.asked[name]
	if _, answers := c.Answers(node); !ok || !answers {
		return "", false
	}
	return node, true
}

// Tool is node's tool, as an agent that sees it is offered it: named by its id, described in its words, with its
// input, or a question.
func (c *Compiled) Tool(node string) map[string]any {
	n := c.nodes[node]
	spec := map[string]any{"name": c.prefix + node, "description": cmp.Or(strings.Join(strings.Fields(n.Description), " "), n.Title), "inputSchema": QuestionInput}
	if len(n.Input) > 0 {
		spec["inputSchema"] = n.Input
	}
	if n.Title != "" {
		spec["title"] = n.Title
	}
	return spec
}

// Input is the schema of what a caller gives node, nil for a question.
func (c *Compiled) Input(node string) json.RawMessage { return c.nodes[node].Input }

// Entry is the node of the agent c is the view of.
func (c *Compiled) Entry() string { return c.entry }

// MostAsks is the turn's own limit on its asks, 0 when it sets none.
func (c *Compiled) MostAsks() int { return c.mostAsks }
