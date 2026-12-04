package toolgraph

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func spec(name, description string, fields ...string) map[string]any {
	properties := map[string]any{}
	for _, field := range fields {
		properties[field] = map[string]any{"type": "string", "description": "The " + field + " of the message."}
	}
	return map[string]any{"name": name, "description": description, "inputSchema": map[string]any{"type": "object", "properties": properties, "required": fields}}
}

var sample = []map[string]any{
	spec("gw___mail__send", "Send a message.", "to", "body"),
	spec("gw___mail__search", "Search the mailbox.", "query"),
	spec("desk__label_task", "Label a task."),
}

func desk() Graph {
	return Graph{Entry: "desk", Nodes: []Node{
		{ID: "desk", Title: "Front desk", Description: "What the  desk\nhandles.", Exports: []string{"mail", "desk__label_task"}},
		{ID: "mail", Title: "Mail", Exports: []string{"gw___mail__send", "gw___mail__search"}},
	}}
}

func compiled(t *testing.T, g Graph, specs []map[string]any) *Compiled {
	t.Helper()
	c, err := Compile(g, specs)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A graph is refused when a node isn't its own, when it names what isn't there, loops, leaves a node or tool out of
// the entry's reach, or nests too deep.
func TestAGraphIsCheckedAgainstItsTurnsTools(t *testing.T) {
	compiled(t, desk(), sample)
	deep := Graph{Entry: "n0"}
	for i := range MaxDepth + 1 {
		deep.Nodes = append(deep.Nodes, Node{ID: "n" + strconv.Itoa(i), Title: "Level", Exports: []string{"n" + strconv.Itoa(i+1)}})
	}
	deep.Nodes = append(deep.Nodes, Node{ID: "n" + strconv.Itoa(MaxDepth+1), Title: "Last", Exports: []string{"gw___mail__send"}})
	many := Graph{Entry: "n0"}
	for i := range MaxNodes + 1 {
		many.Nodes = append(many.Nodes, Node{ID: "n" + strconv.Itoa(i), Title: "Node"})
	}
	for _, refused := range []struct {
		change func(g *Graph)
		says   string
	}{
		{func(g *Graph) { g.Nodes[1].ID = "desk" }, "two nodes"},
		{func(g *Graph) { g.Nodes[1].ID, g.Nodes[0].Exports[0] = "gw___mail__send", "gw___mail__send" }, "a tool"},
		{func(g *Graph) { g.Nodes[1].Exports = append(g.Nodes[1].Exports, "gw___mail__send") }, "twice"},
		{func(g *Graph) { g.Entry = "nowhere" }, "not a node"},
		{func(g *Graph) { g.Nodes[1].Exports = append(g.Nodes[1].Exports, "desk") }, "desk → mail → desk"},
		{func(g *Graph) { g.Nodes[0].Exports = g.Nodes[0].Exports[1:] }, "exports mail"},
		{func(g *Graph) { g.Nodes[1].Exports = g.Nodes[1].Exports[1:] }, "gw___mail__send"},
		{func(g *Graph) { *g = deep }, "deeper than"},
		{func(g *Graph) { *g = many }, "at most"},
	} {
		g := desk()
		g.Nodes = append([]Node{}, g.Nodes...)
		for i := range g.Nodes {
			g.Nodes[i].Exports = append([]string{}, g.Nodes[i].Exports...)
		}
		refused.change(&g)
		if _, err := Compile(g, sample); err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(refused.says)) {
			t.Fatalf("%q not refused as it should be: %v", refused.says, err)
		}
	}
}

// The outline is the app's words alone: the entry first, each node's own nested under it, each tool once, cut at a
// whole line.
func TestTheOutlineIsTheAppsOwnWords(t *testing.T) {
	c := compiled(t, desk(), sample)
	want := "Front desk: What the desk handles.\n- Mail\n  - gw___mail__send\n  - gw___mail__search\n- desk__label_task"
	if got := c.Outline(); got != want {
		t.Fatalf("got %q", got)
	}
	g := desk()
	g.Nodes[1].Description = strings.Repeat("word ", OutlineChars/5)
	if got := compiled(t, g, sample).Outline(); got != "Front desk: What the desk handles." {
		t.Fatalf("the outline didn't cut a whole line: %q", got)
	}
	g = desk()
	g.Nodes[0].Title, g.Nodes[0].Description, g.Nodes[1].Title = "", "", ""
	if got := compiled(t, g, sample).Outline(); got != "- gw___mail__send\n- gw___mail__search\n- desk__label_task" {
		t.Fatalf("an untitled node was a line of its own: %q", got)
	}
}

// What a page arranges that the turn doesn't give, a tool turned off since or a name Skalet can't take, is left out.
func TestWhatTheTurnDoesntGiveIsLeftOut(t *testing.T) {
	g := desk()
	g.Nodes[1].Exports = append(g.Nodes[1].Exports, "gw___mail__forward", "a name/Skalet can't take")
	c := compiled(t, g, sample)
	if strings.Contains(c.Outline(), "forward") || len(c.nodes["mail"].Exports) != 2 {
		t.Fatal("what the turn doesn't give was kept", c.Outline())
	}
}

// An agent gets every tool it sees and may call now, however many, in the graph's order: how it finds among them is
// its runtime's.
func TestAnAgentGetsEveryToolItSees(t *testing.T) {
	c := compiled(t, desk(), sample)
	names := func(menu []map[string]any) string {
		list := []string{}
		for _, spec := range menu {
			name, _ := spec["name"].(string)
			list = append(list, name)
		}
		return strings.Join(list, " ")
	}
	if got := names(c.Menu(sample)); got != "desk__label_task gw___mail__send gw___mail__search" {
		t.Fatal(got)
	}
	if got := names(c.Menu(sample[1:])); got != "desk__label_task gw___mail__search" {
		t.Fatal("a tool the agent may not call now was listed", got)
	}
	g, specs := Graph{Entry: "all", Nodes: []Node{{ID: "all", Title: "All"}}}, []map[string]any{}
	for i := range 300 {
		name := "app__tool_" + strconv.Itoa(i)
		specs = append(specs, spec(name, strings.Repeat("A long description of what it does. ", 40), "field"))
		g.Nodes[0].Exports = append(g.Nodes[0].Exports, name)
	}
	if menu := compiled(t, g, specs).Menu(specs); len(menu) != 300 {
		t.Fatal("an agent didn't get every tool it sees", len(menu))
	}
}

// A node that answers on its own holds what its own agent works with: the agent that sees it calls it as one of the
// app's tools, named by its id and described in the node's words, with the node's input or a question, and sees
// nothing inside it; the node's agent sees what it holds, and is told the instructions of every node above it.
func TestANodeThatAnswersHoldsWhatItsAgentSees(t *testing.T) {
	g := desk()
	g.ToolPrefix = "desk__"
	g.Nodes[0].Instructions = []string{"Be brief."}
	g.Nodes[1].Instructions = []string{"Mail it short."}
	g.Nodes[0].Exports = append(g.Nodes[0].Exports, "sales")
	g.Nodes = append(g.Nodes,
		Node{ID: "sales", Title: "Sales", Description: "Answers for sales.", Instructions: []string{"Answer for sales."}, Exports: []string{"ledger"}, Run: &Run{Runtime: "codex"}},
		Node{ID: "ledger", Instructions: []string{"Read the ledger first."}, Exports: []string{"desk__read_ledger", "region"}},
		Node{ID: "region", Title: "Region", Description: "Answers for a region.", Run: &Run{Runtime: "claude-code", Model: "fast"}})
	specs := append(append([]map[string]any{}, sample...), spec("desk__read_ledger", "Read the ledger."))
	c := compiled(t, g, specs)
	if run, ok := c.Answers("sales"); !ok || run.Runtime != "codex" {
		t.Fatal("the node's runtime is lost")
	}
	if _, ok := c.Answers("region"); ok {
		t.Fatal("the entry's agent may ask a node inside another that answers")
	}
	if c.Reaches("desk__read_ledger") || !c.Reaches("gw___mail__send") {
		t.Fatal("the entry's agent may call what a node that answers holds, or not its own")
	}
	if got := c.Outline(); !strings.HasSuffix(got, "- desk__sales: Sales: Answers for sales.") || strings.Contains(got, "ledger") {
		t.Fatal("the outline shows inside a node that answers", got)
	}
	names := []string{}
	for _, spec := range c.Menu(specs) {
		names = append(names, spec["name"].(string)) //nolint:forcetypeassert // every spec the menu gives has a name
	}
	if strings.Join(names, " ") != "desk__label_task desk__sales gw___mail__send gw___mail__search" {
		t.Fatal(names)
	}
	if tool := fmt.Sprint(c.Tool("sales")); !strings.Contains(tool, "description:Answers for sales.") || !strings.Contains(tool, "title:Sales") ||
		!strings.Contains(tool, "required:[question]") {
		t.Fatal("the node's tool isn't in its words, with a question", tool)
	}
	if node, ok := c.Asked("desk__sales"); !ok || node != "sales" {
		t.Fatal("the node's tool doesn't name it")
	}
	if _, ok := c.Asked("desk__region"); ok {
		t.Fatal("the entry's agent may call a node inside another that answers")
	}
	if got := c.Context("region"); strings.Join(got, " | ") != "Be brief. | Answer for sales. | Read the ledger first." {
		t.Fatal("the instructions didn't flow down", got)
	}
	if got := c.Context("desk"); strings.Join(got, " | ") != "Be brief. | Mail it short." {
		t.Fatal("the entry's agent wasn't told the words of the nodes it sees, or was told those inside a node that answers", got)
	}
	if got := c.Context("sales"); strings.Join(got, " | ") != "Be brief. | Answer for sales. | Read the ledger first." {
		t.Fatal("a node's agent wasn't told the words of the nodes it sees", got)
	}
	at := c.At("sales")
	if !at.Reaches("desk__read_ledger") || at.Reaches("gw___mail__send") {
		t.Fatal("the node's agent doesn't see what the node holds, or sees more")
	}
	if menu := c.At("region").Menu(specs); len(menu) != 0 {
		t.Fatal("an agent whose node holds nothing has something to discover", menu)
	}
	if run, ok := at.Answers("region"); !ok || run.Model != "fast" {
		t.Fatal("the node's agent may not ask the node under it")
	}
	if got := at.Outline(); got != "Sales: Answers for sales.\n- desk__read_ledger\n- desk__region: Region: Answers for a region." {
		t.Fatalf("got %q", got)
	}
	for _, refused := range []struct {
		change func(g *Graph)
		says   string
	}{
		{func(g *Graph) { g.Nodes[2].Title, g.Nodes[2].Description = "", "" }, "needs a title"},
		{func(g *Graph) { g.Nodes[0].Run = &Run{Runtime: "codex"} }, "isn't the entry"},
		{func(g *Graph) { g.Nodes[3].Exports, g.Nodes[3].Instructions = nil, nil }, "holds nothing"},
		{func(g *Graph) { g.Nodes[0].Exports = g.Nodes[0].Exports[:2] }, "exports sales"},
		{func(g *Graph) { g.Nodes[2].ID, g.Nodes[0].Exports[2] = "Sales", "Sales" }, "lowercase"},
		{func(g *Graph) { g.Nodes[2].ID, g.Nodes[0].Exports[2] = "label_task", "label_task" }, "no tool of the turn's"},
		{func(g *Graph) { g.Nodes[3].Input = json.RawMessage(`{"type":"object"}`) }, "doesn't answer on its own"},
	} {
		g := desk()
		g.ToolPrefix = "desk__"
		g.Nodes[0].Exports = append(g.Nodes[0].Exports, "sales")
		g.Nodes = append(g.Nodes,
			Node{ID: "sales", Title: "Sales", Exports: []string{"ledger"}, Run: &Run{Runtime: "codex"}},
			Node{ID: "ledger", Instructions: []string{"Read the ledger first."}, Exports: []string{"desk__read_ledger"}})
		refused.change(&g)
		if _, err := Compile(g, specs); err == nil || !strings.Contains(err.Error(), refused.says) {
			t.Fatalf("%q not refused: %v", refused.says, err)
		}
	}
}

// A graph exports resources the host knows as it exports tools: the agent that sees one may read it, in the graph's
// order, and is told it in the outline; one inside a node that answers on its own is its own agent's.
func TestAGraphExportsResources(t *testing.T) {
	g := desk()
	g.ToolPrefix = "desk__"
	g.Readable = map[string]string{"skalet://connections/books": "r1", "skalet://connections/books/records://today": "r1"}
	g.Nodes[1].Exports = append(g.Nodes[1].Exports, "skalet://connections/books/records://today", "skalet://connections/other")
	g.Nodes[0].Exports = append(g.Nodes[0].Exports, "sales")
	g.Nodes = append(g.Nodes, Node{ID: "sales", Title: "Sales", Exports: []string{"skalet://connections/books"}, Run: &Run{Runtime: "codex"}})
	c := compiled(t, g, sample)
	if got := c.Resources(); strings.Join(got, " ") != "skalet://connections/books/records://today" {
		t.Fatal("the agent doesn't see the resource it may read, or sees one it may not", got)
	}
	if note, ok := c.Reads("skalet://connections/books/records://today"); !ok || note != "r1" {
		t.Fatal("the agent may not read what it sees")
	}
	if _, ok := c.Reads("skalet://connections/books"); ok {
		t.Fatal("the agent may read what a node that answers holds")
	}
	if _, ok := c.At("sales").Reads("skalet://connections/books"); !ok {
		t.Fatal("the node's own agent may not read what its node holds")
	}
	if !strings.Contains(c.Outline(), "  - skalet://connections/books/records://today") || strings.Contains(c.Outline(), "connections/other") {
		t.Fatal("the outline doesn't tell the resource, or tells what the host doesn't know", c.Outline())
	}
}
