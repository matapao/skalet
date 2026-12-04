package server

// An agent in an app's turn may call a node of its graph that answers on its own, as one of the app's tools
// (toolgraph's Tool): the node's own agent answers, on the node's runtime, model and effort, told the instructions that
// flow down to the node, in a new session, working in the asking turn's folder read-only (tasksandbox's reading turns),
// with what the node holds: the tools and functions the turn gives that it sees, and the nodes under it to call in
// turn. Its prompt is the caller's question, or its arguments as JSON when the node declares its input; its last text
// is the answer. Its runs, and the calls it makes of the app's functions, show on the turn's stream.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"skalet.app/skalet/internal/jsonschema"
	"skalet.app/skalet/internal/tasksandbox"
	"skalet.app/skalet/internal/toolgraph"
	"skalet.app/skalet/internal/web"
)

const (
	// maxAsks bounds the runs one turn starts by asking: each is a runtime of its own, with its own model calls.
	maxAsks = 16
	// asksAtOnce bounds those under way together. They run outside the engine's four turn slots, as the asking turn
	// holds one while it waits, and two at once let an agent compare answers without filling the computer.
	asksAtOnce = 2
)

// askTree counts what one turn's agents have asked, all of them together, and what is under way.
type askTree struct {
	mu               sync.Mutex
	most             int // the turn's own limit, at most maxAsks
	started, running int
}

func (t *askTree) start() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.started >= min(cmp.Or(t.most, maxAsks), maxAsks) || t.running >= asksAtOnce {
		return false
	}
	t.started++
	t.running++
	return true
}

func (t *askTree) end() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.running--
}

// checkRuns holds each node of g that answers on its own to what the app may have: its runtime, model and effort, and
// the instructions that flow down to it, to what a runtime takes.
func (o *ownerTools) checkRuns(app string, g toolgraph.Graph, c *toolgraph.Compiled) error {
	for _, node := range g.Nodes {
		run := node.Run
		if run == nil {
			continue
		}
		if !o.s.sessionRuntimeAllowed(app, run.Runtime) || (run.Model != "" && !slices.Contains([]string{"fast", "balanced", "strong"}, run.Model)) ||
			(run.Effort != "" && !slices.Contains(efforts(run.Runtime), run.Effort)) {
			return web.Fail(http.StatusBadRequest, node.ID+" answers on a runtime, model or effort this app can't have.")
		}
		if err := tasksandbox.CheckInput("?", c.Context(node.ID)); err != nil {
			return web.Fail(http.StatusBadRequest, "The instructions that reach "+node.ID+" are past what a runtime takes: "+err.Error()+".")
		}
	}
	return nil
}

// askNode puts what the agent gives a node's tool to the node's own agent, and gives its answer back.
func (s *Server) askNode(ctx context.Context, access *turnAccess, node string, args json.RawMessage) map[string]any {
	prompt, arguments, problem := nodeInput(access.graph.Input(node), args)
	if problem != "" {
		return toolError("The input of " + node + " isn't right: " + problem)
	}
	runtime, ok := access.graph.Answers(node)
	if !ok {
		return toolError("No node " + node + " that answers on its own is where you are.")
	}
	folder := s.owner.folderOf(access)
	if folder == "" {
		return toolError("This turn has no folder to be read.")
	}
	if !access.asked.start() {
		return toolError("This turn has asked as many as it may, or two answers are already under way.")
	}
	defer access.asked.end()
	run := newTurn()
	capability := s.owner.answering(ctx, run, access, node, folder)
	defer s.owner.release(run)
	answer := func(state string, fields map[string]any) {
		fields["id"], fields["node"], fields["state"] = run, node, state
		if access.run != "" {
			fields["from"] = access.run
		}
		select {
		case access.events <- viewEvent{name: "run", value: fields}:
		case <-ctx.Done():
		}
	}
	forward, _ := json.Marshal(engineTurn{Runtime: runtime.Runtime, Prompt: prompt, Instructions: access.graph.Context(node), Model: runtime.Model,
		Effort: runtime.Effort, Turn: run})
	refused := func(err error) map[string]any {
		return toolError(node + " could not be asked: " + err.Error())
	}
	headers, err := s.turnHeaders(ctx, access.app, runtime.Runtime, capability)
	if err != nil {
		return refused(err)
	}
	response, err := s.engineRequest(ctx, http.MethodPost, "/turns", forward, headers)
	if err != nil {
		return refused(err)
	}
	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()
		return refused(web.Fail(response.StatusCode, "Skalet's engine refused the run."))
	}
	defer func() { _ = response.Body.Close() }()
	answer("started", map[string]any{"arguments": arguments})
	done := struct {
		OK    bool   `json:"ok"`
		Text  string `json:"text"`
		Error string `json:"error"`
	}{Error: node + " ended without an answer."}
	events := make(chan sse, 16)
	go readEvents(ctx, io.LimitReader(response.Body, 32<<20), events)
	for event := range events {
		switch event.name {
		case "text":
			var text struct{ Text string }
			_ = json.Unmarshal(event.data, &text)
			answer("text", map[string]any{"text": text.Text})
		case "done":
			_ = json.Unmarshal(event.data, &done)
		}
	}
	ended := map[string]any{"ok": done.OK, "text": done.Text}
	if !done.OK {
		ended["error"] = done.Error
	}
	answer("done", ended)
	if !done.OK {
		return toolError(node + " could not answer: " + done.Error)
	}
	return map[string]any{"content": []map[string]string{{"type": "text", "text": done.Text}}}
}

// nodeInput is the prompt for a node's agent of what its caller gave, held to the node's input (a question when it
// declares none), and what the caller gave as an object; or what is wrong with it.
func nodeInput(input, args json.RawMessage) (prompt string, arguments json.RawMessage, problem string) {
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	if len(input) == 0 {
		var p struct {
			Question string `json:"question"`
		}
		if strict(args, &p) != nil || strings.TrimSpace(p.Question) == "" || utf8.RuneCountInString(p.Question) > toolgraph.QuestionChars {
			return "", nil, "it takes {question}, in words, at most 4,000 characters."
		}
		arguments, _ = json.Marshal(p)
		return p.Question, arguments, ""
	}
	schema, ok := objectSchema(input)
	if !ok || schema == nil {
		return "", nil, "its input can't be read."
	}
	value, err := jsonschema.Decode(args)
	if err == nil {
		err = schema.Validate(value)
	}
	if err != nil {
		return "", nil, err.Error()
	}
	var compact bytes.Buffer
	if json.Compact(&compact, args) != nil || utf8.RuneCount(compact.Bytes()) > toolgraph.QuestionChars {
		return "", nil, "it is longer than a node is given, 4,000 characters as JSON."
	}
	return compact.String(), compact.Bytes(), ""
}

// folderOf is the task folder access's turn works in, once its workspace is open.
func (o *ownerTools) folderOf(access *turnAccess) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return access.folder
}

// working records the task folder turn works in, for the turns it asks to read.
func (o *ownerTools) working(access *turnAccess, folder string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	access.folder = folder
}

// readsOf is the asking turn's folder, when access's turn answers one.
func (o *ownerTools) readsOf(access *turnAccess) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return access.reads
}

// answering opens run, the turn of the agent that answers for node under parent's: it sees what the node holds, with
// parent's grants and functions, reads folder, parent's, asks within parent's turn's limits, and its runs and its
// calls of the app's functions go to parent's page. The answer is its capability.
func (o *ownerTools) answering(ctx context.Context, run string, parent *turnAccess, node, folder string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	life, stop := context.WithCancel(ctx)
	a := &turnAccess{app: parent.app, grants: parent.grants, functions: parent.functions, graph: parent.graph.At(node), asked: parent.asked,
		folder: folder, reads: folder, run: run, events: parent.events, life: life, stop: stop, token: newTurn() + newTurn() + newTurn() + newTurn()}
	if o.opens == nil {
		o.opens = map[string]*turnAccess{}
	}
	o.opens[run] = a
	return a.token
}

func strict(data json.RawMessage, into any) error {
	if len(data) == 0 {
		data = json.RawMessage("{}")
	}
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.DisallowUnknownFields()
	return d.Decode(into)
}
