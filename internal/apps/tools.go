package apps

// An app's tools, as Skalet calls them: each a function the app declares (manifest.Tools), called on its service at
// POST <path>/<name> with input its schema holds, checked here before the call. Who calls is Skalet's to say, in
// x-skalet-origin, with the run's proxy token; no front passes a request to that path on (front.Front), and none
// passes a client's x-skalet-origin. The owner's agents reach an app's tools through skalet mcp only once the owner
// turned them on for that app (Record.Tools).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/jsonschema"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/web"
)

// The limits of a call to an app's tool.
const (
	// ToolInputMax bounds a call's input, as the launcher reads it: a tool's arguments are a few KB, so a megabyte is
	// no agent's.
	ToolInputMax = 1 << 20
	// toolAnswerMax bounds what a tool answers, read to this: more than any agent's context holds at once.
	toolAnswerMax = 4 << 20
	// toolTime bounds one call, its service started first if it wasn't running: an app's own work, never a person's.
	toolTime = 60 * time.Second
	// toolReasonChars bounds the reason a tool gives for refusing, passed on as written on one line.
	toolReasonChars = 300
	// toolVersionsKept bounds the installed versions whose compiled tool schemas are kept: more apps than a Skalet runs,
	// each with its one installed version, so updates and removals never grow it past this.
	toolVersionsKept = 256
)

// toolVersion is one installed version of an app: its manifest, one per install, and its folder, whose files an
// install never changes once it is in place.
type toolVersion struct {
	manifest *manifest.Manifest
	dir      string
}

// compiledTool is one of an installed version's tools: as declared, its input schema compiled, and its JSON as read.
type compiledTool struct {
	tool   manifest.Tool
	schema *jsonschema.Schema
	input  []byte
}

// toolSchemas keeps each installed version's tool schemas once read and compiled, so a call doesn't read and compile
// its schema again.
var toolSchemas = struct {
	sync.Mutex
	versions map[toolVersion]map[string]compiledTool
}{versions: map[toolVersion]map[string]compiledTool{}}

// tool is the installed version's tool by its name, its schema compiled once; false when it has none by that name.
func (a *App) tool(name string) (manifest.Tool, *jsonschema.Schema, []byte, bool) {
	version := toolVersion{manifest: a.Manifest, dir: a.Dir}
	toolSchemas.Lock()
	kept, ok := toolSchemas.versions[version][name]
	toolSchemas.Unlock()
	if ok {
		return kept.tool, kept.schema, kept.input, true
	}
	tool, schema, input, ok := a.Manifest.Tool(os.DirFS(a.Dir), name)
	if !ok {
		return manifest.Tool{}, nil, nil, false // a name the app doesn't declare is kept nowhere
	}
	toolSchemas.Lock()
	defer toolSchemas.Unlock()
	tools := toolSchemas.versions[version]
	if tools == nil {
		for other := range toolSchemas.versions {
			if other.dir == a.Dir {
				delete(toolSchemas.versions, other) // an earlier install in the same folder
			}
		}
		if len(toolSchemas.versions) >= toolVersionsKept {
			clear(toolSchemas.versions)
		}
		tools = map[string]compiledTool{}
		toolSchemas.versions[version] = tools
	}
	tools[name] = compiledTool{tool: tool, schema: schema, input: input}
	return tool, schema, input, true
}

// OwnerAgent is the origin of a call from the owner's agents, through skalet mcp.
const OwnerAgent = "owner-agent"

// ToolView is one of an app's tools as an agent is offered it: its name, what it does, its input's JSON Schema and
// MCP's annotations.
type ToolView struct {
	Name        string                    `json:"name"`
	Description string                    `json:"description"`
	Input       json.RawMessage           `json:"input"`
	Annotations *manifest.ToolAnnotations `json:"annotations,omitempty"`
}

// ToolsView is GET /api/apps/{id}/tools: whether the owner's agents may use the app's tools, and the tools.
type ToolsView struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	On    bool       `json:"on"`
	Tools []ToolView `json:"tools"`
}

// ToolsPath is where the app's service answers its tools, which no front passes a request to: "" for none
// (front.Target).
func (a *App) ToolsPath() string {
	if a.Manifest.Tools == nil {
		return ""
	}
	return a.Manifest.Tools.Path
}

// ToolViews are the app's tools, each with its input schema as read from its own installed folder.
func (a *App) ToolViews() []ToolView {
	list := []ToolView{}
	if a.Manifest.Tools == nil {
		return list
	}
	for _, declared := range a.Manifest.Tools.List {
		if tool, _, input, ok := a.tool(declared.Name); ok {
			list = append(list, ToolView{Name: tool.Name, Description: tool.Description, Input: input,
				Annotations: tool.Annotations})
		}
	}
	return list
}

// view is the app as the launcher shows it, with how many tools it declares and the owner's switch for them, which
// the manager keeps (GET /api/apps).
func (m *Manager) view(a *App) View {
	view := a.View()
	if a.Manifest.Tools != nil {
		view.Tools = len(a.Manifest.Tools.List)
	}
	view.ToolsOn = m.ToolsOn(a.Manifest.ID)
	status := m.StatusOf(a.Manifest.ID)
	view.Busy, view.Needs = status.Busy, status.Needs
	return view
}

// Tools is what GET /api/apps/{id}/tools answers for the app.
func (m *Manager) Tools(a *App) ToolsView {
	return ToolsView{ID: a.Manifest.ID, Name: a.Manifest.Name, On: m.ToolsOn(a.Manifest.ID), Tools: a.ToolViews()}
}

// ToolsOn says whether the owner turned the app's tools on for their agents.
func (m *Manager) ToolsOn(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.records.Apps[id].Tools
}

// SetTools turns the app's tools on or off for the owner's agents, as the owner chose, and keeps it.
func (m *Manager) SetTools(id string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	record, ok := m.records.Apps[id]
	if !ok || m.apps[id] == nil {
		return web.Fail(http.StatusNotFound, "No app "+id+".")
	}
	if on && m.apps[id].Manifest.Tools == nil {
		return web.Fail(http.StatusConflict, m.apps[id].Manifest.Name+" declares no tools.")
	}
	record.Tools = on
	m.records.Apps[id] = record
	return m.saveApps()
}

// CallTool calls one of the app's tools on its service, as origin: its input checked against the tool's schema
// first, its service started if it wasn't running, and its answer, JSON, passed back as it came.
func (a *App) CallTool(ctx context.Context, name string, input []byte, origin string) (json.RawMessage, error) {
	tool, schema, _, ok := a.tool(name)
	if !ok {
		return nil, web.Fail(http.StatusNotFound, a.Manifest.Name+" has no tool "+name+".")
	}
	value, err := jsonschema.Decode(input)
	if err != nil {
		return nil, web.Fail(http.StatusBadRequest, "The input of "+name+" isn't JSON.")
	}
	if err := schema.Validate(value); err != nil {
		return nil, web.Fail(http.StatusBadRequest, "The input of "+name+" isn't right: "+err.Error())
	}
	ctx, cancel := context.WithTimeout(ctx, toolTime)
	defer cancel()
	tools := a.Manifest.Tools
	address, token, err := a.Backend(ctx, tools.Listener)
	if err != nil {
		return nil, err
	}
	return postTool(ctx, toolCall{address: address, token: token, listener: tools.Listener, path: tools.Path,
		app: a.Manifest.Name, tool: tool.Name, origin: origin}, input)
}

// toolCall is where one call goes, and as whom.
type toolCall struct {
	address, token, listener, path string
	app, tool, origin              string
}

// noRedirect keeps a tool's call where it was sent: a service's redirect isn't followed.
var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// postTool posts the input to the tool on the app's service, with the run's proxy token and who calls, and reads its
// answer: JSON within its limit, or the reason it refused, in Skalet's words with the tool's own beside them.
func postTool(ctx context.Context, c toolCall, input []byte) (json.RawMessage, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+c.address+c.path+"/"+c.tool,
		bytes.NewReader(input))
	if err != nil {
		return nil, web.Fail(http.StatusBadGateway, c.app+"'s tool "+c.tool+" can't be called.")
	}
	request.Header.Set("content-type", "application/json")
	request.Header.Set("x-skalet-proxy", c.token)
	request.Header.Set("x-skalet-audience", "owner") // an owner surface: the SDK knows the call by its token so
	request.Header.Set("x-skalet-listener", c.listener)
	request.Header.Set("x-skalet-origin", c.origin)
	response, err := noRedirect.Do(request) // #nosec G704 -- the app's own service, on loopback, at its declared path
	if err != nil {
		return nil, web.Fail(http.StatusBadGateway, c.app+"'s tool "+c.tool+" didn't answer.")
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, toolAnswerMax+1))
	if err != nil {
		return nil, web.Fail(http.StatusBadGateway, c.app+"'s tool "+c.tool+" didn't answer whole.")
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, web.Fail(http.StatusBadGateway, refusal(c, response.StatusCode, body))
	}
	if len(body) > toolAnswerMax {
		return nil, web.Fail(http.StatusBadGateway, fmt.Sprintf("%s's tool %s answered more than %d MB.", c.app,
			c.tool, toolAnswerMax>>20))
	}
	if !json.Valid(body) {
		return nil, web.Fail(http.StatusBadGateway, c.app+"'s tool "+c.tool+" didn't answer JSON.")
	}
	return body, nil
}

// refusal is what a tool that refused says, in Skalet's words: its status, and its own reason ({"error": "…"}) on one
// line within its limit, where it gave one.
func refusal(c toolCall, status int, body []byte) string {
	said := fmt.Sprintf("%s's tool %s refused it (%d).", c.app, c.tool, status)
	var reason struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &reason) == nil && reason.Error != "" {
		line := strings.Join(strings.Fields(reason.Error), " ")
		if runes := []rune(line); len(runes) > toolReasonChars {
			line = string(runes[:toolReasonChars])
		}
		said += " It says: " + line
	}
	return said
}
