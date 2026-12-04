package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/toolgraph"
	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// ownerTools are what Skalet lets a turn's runtime do for the owner, as an MCP server (Streamable HTTP: JSON answers,
// events for a call that asks for progress, and a GET stream; turn_stream.go) that the turn's own gateway passes its
// runtime's requests to, in Skalet's process (turnGateway), with the turn's capability: list the apps, open one, read
// what happened lately, and what the parts of the build add. A request names its turn (?turn=), so an app it opens
// reaches the sidebar that asked.
type ownerTools struct {
	s     *Server
	mu    sync.Mutex
	opens map[string]*turnAccess
	calls map[string]*functionCall // turn functions' calls waiting for their answers (turn_functions.go)
}

// ownerMCPVersions are the MCP versions the owner tools speak, newest first, as the Spaces door's.
var ownerMCPVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

func (o *ownerTools) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	given, bearer := strings.CutPrefix(r.Header.Get("authorization"), "Bearer ")
	turn := r.URL.Query().Get("turn")
	access, allowed := o.authorized(turn, given)
	if !bearer || !allowed || access == nil {
		w.Header().Set("www-authenticate", "Bearer")
		web.ReplyError(w, web.Fail(http.StatusUnauthorized, "These are the owner's tools, for Skalet's engine only."))
		return
	}
	if r.Method == http.MethodGet {
		o.listen(w, r, access)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("allow", "GET, POST")
		web.ReplyError(w, web.Fail(http.StatusMethodNotAllowed, "POST JSON-RPC messages here, or GET an event stream."))
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return
	}
	m, err := jsonrpc.Parse(data)
	if err != nil {
		ownerReply(w, jsonrpc.Failure(nil, err))
		return
	}
	if !m.IsRequest() {
		if m.Method == "notifications/cancelled" {
			o.cancelled(access, m.Params)
		}
		w.WriteHeader(http.StatusAccepted)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if access.life != nil {
		stop := access.afterTurn(cancel)
		defer stop()
		if access.life.Err() != nil {
			cancel()
		}
	}
	done, room := o.underWay(access, m.ID, cancel)
	if !room {
		ownerReply(w, jsonrpc.Failure(m.ID, jsonrpc.Fail("rate", "This turn has as many requests under way as it may.")))
		return
	}
	defer done()
	o.answer(ctx, w, r, turn, access, m)
}

func ownerReply(w http.ResponseWriter, body []byte) {
	w.Header().Set("content-type", "application/json")
	w.Header().Set("cache-control", "no-store")
	// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- JSON with its own content type
	_, _ = w.Write(body) // #nosec G705 -- JSON with its own content type
}

func (o *ownerTools) call(ctx context.Context, turn string, access *turnAccess, m *jsonrpc.Message) (any, *jsonrpc.Error) {
	app := access.app
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(m.Params, &p)
		agreed := ownerMCPVersions[1]
		if slices.Contains(ownerMCPVersions, p.ProtocolVersion) {
			agreed = p.ProtocolVersion
		}
		result := map[string]any{"protocolVersion": agreed, "capabilities": map[string]any{"tools": map[string]any{"listChanged": true}},
			"serverInfo": map[string]any{"name": "skalet", "version": version.Version}}
		if access.graph != nil {
			result["instructions"] = access.graph.Outline() // the app's own words for its turn (turn_graph.go)
			if len(access.graph.Resources()) > 0 {
				result["capabilities"] = map[string]any{"tools": map[string]any{"listChanged": true}, "resources": map[string]any{}} // turn_resources.go
			}
		}
		return result, nil
	case "ping":
		return map[string]any{}, nil
	case "resources/list":
		return o.turnResources(ctx, access, false), nil
	case "resources/templates/list":
		return o.turnResources(ctx, access, true), nil
	case "resources/read":
		return o.readResource(ctx, access, m.Params)
	case "tools/list":
		return map[string]any{"tools": o.menu(access)}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(m.Params, &p) != nil {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, "tools/call takes {name, arguments}.")
		}
		if access.graph != nil {
			if node, ok := access.graph.Asked(p.Name); ok {
				return o.s.askNode(ctx, access, node, p.Arguments), nil
			}
			if !access.graph.Reaches(p.Name) {
				return toolError("This tool is unavailable for this turn."), nil
			}
		}
		if f := access.functions[p.Name]; f != nil {
			return o.callFunction(ctx, access, f, p.Arguments), nil
		}
		var source toolSource
		if app != "" || access.grants != nil {
			var allowed bool
			source, allowed = access.grants[p.Name]
			if !allowed {
				return toolError("This tool is unavailable for this turn."), nil
			}
		}
		if strings.HasPrefix(p.Name, connectorPrefix) && o.s.Connectors != nil {
			return o.connectorTurnCall(ctx, access, source, p.Name, p.Arguments), nil
		}
		if app != "" {
			return toolError("This tool is unavailable for this turn."), nil
		}
		return o.tool(ctx, turn, p.Name, p.Arguments), nil
	}
	return nil, jsonrpc.Invalid(jsonrpc.MethodNotFound, "No method "+m.Method+".")
}

// toolResult is a tool's result: its value as text and as structured content, or what went wrong.
func toolResult(value map[string]any, isError bool) map[string]any {
	text, _ := json.Marshal(value)
	return map[string]any{"content": []map[string]string{{"type": "text", "text": string(text)}}, "structuredContent": value,
		"isError": isError}
}

// toolError is a tool's failure, in words its agent reads.
func toolError(message string) map[string]any {
	return toolResult(map[string]any{"error": message}, true)
}

func (o *ownerTools) tool(ctx context.Context, turn, name string, arguments json.RawMessage) map[string]any {
	var p struct {
		App string `json:"app"`
	}
	_ = json.Unmarshal(arguments, &p)
	s := o.s
	switch name {
	case "show_view":
		if _, err := schemas.Parse("temporary-view", arguments); err != nil {
			return toolError(err.Error())
		}
		if !o.publish(turn, viewEvent{"view", arguments}) {
			return toolError("This turn has no available view window.")
		}
		return toolResult(map[string]any{"shown": true}, false)
	case "apps":
		list := []map[string]any{}
		for _, a := range s.Apps.List() {
			view := a.View()
			list = append(list, map[string]any{"id": view.ID, "name": view.Name, "description": view.Description,
				"problem": view.Problem, "open": view.Open})
		}
		return toolResult(map[string]any{"apps": list}, false)
	case "open_app":
		a, reply := s.appNamed(strings.ToLower(strings.TrimSpace(p.App)))
		if a == nil {
			return toolError(reply)
		}
		answer := s.answer(ctx, "open "+a.ID())
		if answer.Open != nil {
			o.publish(turn, viewEvent{"open", map[string]string{"url": *answer.Open}})
			return toolResult(map[string]any{"opened": a.Manifest.Name, "url": *answer.Open}, false)
		}
		return toolResult(map[string]any{"said": answer.Reply}, false)
	case "recent_activity":
		type happened struct {
			Session string    `json:"session"`
			Kind    string    `json:"kind"`
			Text    string    `json:"text"`
			At      time.Time `json:"at"`
		}
		entries := []happened{}
		for _, session := range s.Activity.Sessions() {
			for _, entry := range session.Entries {
				entries = append(entries, happened{session.Title, entry.Kind, entry.Text, entry.At})
			}
		}
		slices.SortFunc(entries, func(a, b happened) int { return b.At.Compare(a.At) })
		return toolResult(map[string]any{"activity": entries[:min(len(entries), 30)]}, false)
	}
	for _, part := range s.parts {
		for _, t := range part.tools {
			if t.spec["name"] == name {
				return t.call(ctx, turn, arguments)
			}
		}
	}
	return toolError("No tool " + name + ".")
}

// list is the owner's tools: Skalet's own, then the parts'.
func (o *ownerTools) list() []map[string]any {
	list := slices.Clone(ownerToolList)
	if schema, err := schemas.Source("temporary-view"); err == nil {
		list = append(list, map[string]any{"name": "show_view", "description": "Show a temporary view in this window. Supply one pane or a multiview of up to four panes. Each pane contains self-contained HTML, inline CSS and its data. Inline JavaScript runs in an offline worker. Use render(html) to update the pane and self.onmessage to handle {type, action, value, checked} from HTML controls with data-action. Use tool results as input before displaying the view. The person can keep or close it.", "inputSchema": json.RawMessage(schema)})
	}
	for _, part := range o.s.parts {
		for _, t := range part.tools {
			list = append(list, t.spec)
		}
	}
	return list
}

type viewEvent struct {
	name  string
	value any
}

type turnAccess struct {
	native     atomic.Bool
	app, token string
	grants     map[string]toolSource
	functions  map[string]*turnFunction // what the app's turn offers and answers itself (turn_functions.go)
	graph      *toolgraph.Compiled      // how the app's turn arranges what its agent may call (turn_graph.go)
	asked      *askTree                 // what its turn's agents have asked (turn_asks.go)
	ask        string                   // the ask this is, when its agent answers for a node
	folder     string                   // its task folder, once open, for the turns it asks to read
	reads      string                   // the asking turn's folder, when this turn answers one
	events     chan viewEvent
	views      int
	calls      map[string]context.CancelFunc // its requests under way, by id, to cancel (turn_stream.go)
	streams    int                           // its GET streams open
	life       context.Context
	stop       context.CancelFunc
}

// afterTurn attaches cancellation to the original session in addition to the incoming tool request.
func (a *turnAccess) afterTurn(cancel context.CancelFunc) func() bool {
	return context.AfterFunc(a.life, cancel)
}

func (o *ownerTools) authorized(turn, given string) (*turnAccess, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	a := o.opens[turn]
	return a, a != nil && owner.Equal(given, a.token)
}

// Each turn gets a separate capability, valid only while its client is connected.
func (o *ownerTools) watch(ctx context.Context, turn, app string, grants map[string]toolSource) (<-chan viewEvent, string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.opens == nil {
		o.opens = map[string]*turnAccess{}
	}
	life, stop := context.WithCancel(ctx)
	if app != "" && grants == nil {
		grants = map[string]toolSource{}
	}
	a := &turnAccess{app: app, grants: grants, life: life, stop: stop, token: newTurn() + newTurn() + newTurn() + newTurn(), events: make(chan viewEvent, 8)}
	o.opens[turn] = a
	return a.events, a.token
}

func (o *ownerTools) release(turn string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if a := o.opens[turn]; a != nil {
		a.stop()
	}
	delete(o.opens, turn)
}

func (o *ownerTools) publish(turn string, event viewEvent) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if a := o.opens[turn]; a != nil {
		// Bound the window memory a single task can allocate, even as its events are drained.
		const maxViewsPerTurn = 8
		if event.name == "view" && a.views >= maxViewsPerTurn {
			return false
		}
		select {
		case a.events <- event:
			if event.name == "view" {
				a.views++
			}
			return true
		default:
		}
	}
	return false
}

var noArguments = map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}

// anApp is the argument of the tool that opens an app.
var anApp = map[string]any{"type": "object", "properties": map[string]any{"app": map[string]any{"type": "string",
	"description": "The app's name or id."}}, "required": []string{"app"}, "additionalProperties": false}

var ownerToolList = []map[string]any{
	{"name": "apps", "description": "The apps installed on this Skalet: each one's id, name, description, any problem and the address that opens it.",
		"inputSchema": noArguments},
	{"name": "open_app", "description": "Open an app for the owner, by its name or id.", "inputSchema": anApp},
	{"name": "recent_activity", "description": "What happened lately on this Skalet, newest first: installs, updates, removals, sign-ins, and what else its parts do.",
		"inputSchema": noArguments},
}
