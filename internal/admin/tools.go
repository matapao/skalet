package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/schemas"
)

// tool is one of the server's tools: what it does, how it is marked for a runtime's permission prompts (MCP's
// annotations), and its handler, which gets its arguments checked against its part of schemas/admin.schema.json.
type tool struct {
	name, title, description string
	readOnly, destructive    bool
	idempotent               bool
	run                      func(s *Server, ctx context.Context, args json.RawMessage) (any, error)
}

// signInWords is what every tool near a runtime or an endpoint's key says: those happen in skalet.app, by the person.
const signInWords = "Signing a runtime in happens only in skalet.app, by the person, with the runtime's own login: no tool here signs one in."

var tools = []tool{
	{name: "skalet_info", title: "This Skalet", readOnly: true, idempotent: true,
		description: "This Skalet: its version, its name, its launcher's address on its computer's loopback, whether its door and the LAN are on, and its platform.",
		run:         (*Server).info},
	{name: "apps", title: "Apps", readOnly: true, idempotent: true,
		description: "The apps installed on this Skalet: each one's id, name, version, state, listeners and the runtimes it asks for.",
		run:         (*Server).apps},
	{name: "app_resources", title: "What apps publish", readOnly: true, idempotent: true,
		description: "What each app publishes for agents and clients: its tools, and whether the owner turned them on for agents (each then a tool here, <app>__<tool>), its skills (each file a resource to read, skalet://apps/<app>/skills/<skill>/<file>) and its Spaces payload formats (JSON Schemas at its fronts). One app with id, else every app.",
		run:         (*Server).appResources},
	{name: "app_logs", title: "An app's log", readOnly: true, idempotent: true,
		description: "The last lines of an app's log (200 unless lines says otherwise, at most 2000).",
		run:         (*Server).logs},
	{name: "install_app", title: "Install an app", destructive: true,
		description: "Install an app from a folder or a .tgz on this Skalet's computer, by its absolute path, or update it when the package is newer (force: any version). Its data is kept across an update.",
		run:         (*Server).install},
	{name: "update_app", title: "Update an app", destructive: true,
		description: "The same as install_app: update an installed app from a newer package, by its absolute path on this Skalet's computer.",
		run:         (*Server).install},
	{name: "remove_app", title: "Remove an app", destructive: true, idempotent: true,
		description: "Remove an app. Its data is put aside, unless purge removes it too.",
		run:         (*Server).remove},
	{name: "start_app", title: "Start an app", idempotent: true,
		description: "Start an app's service.", run: action("start")},
	{name: "stop_app", title: "Stop an app", idempotent: true,
		description: "Stop an app's service.", run: action("stop")},
	{name: "restart_app", title: "Restart an app",
		description: "Stop an app's service and start it again.", run: action("restart")},
	{name: "settings", title: "Settings", readOnly: true, idempotent: true,
		description: "This Skalet's settings: its name, whether guests on the network reach it (lan), its door, and suggestions.",
		run:         (*Server).settings},
	{name: "set_settings", title: "Change settings", idempotent: true,
		description: "Change this Skalet's name, whether guests on the network reach the door and the apps' lan listeners (lan), or suggestions.",
		run:         (*Server).setSettings},
	{name: "runtimes", title: "Runtimes", readOnly: true, idempotent: true,
		description: "Each runtime's state (Claude Code, Codex): found, its version, signed in, and any problem. " + signInWords,
		run:         (*Server).runtimes},
	{name: "inference_endpoints", title: "Inference endpoints", readOnly: true, idempotent: true,
		description: "The inference endpoints the owner added: each one's id, name, address, the formats it speaks (Anthropic Messages for Claude Code, OpenAI Responses for Codex), its models, and whether it has a key. Never the key itself.",
		run:         (*Server).endpoints},
	// The inference endpoint tools: what the launcher's inference API offers its owner, but an endpoint's key.
	{name: "check_endpoint", title: "Check an endpoint", idempotent: true,
		description: "Check an endpoint again: its models, and which formats it speaks.", run: (*Server).checkEndpoint},
	{name: "add_endpoint", title: "Add an endpoint",
		description: "Add an inference endpoint that takes no key, by its name and base address: an OpenAI- or Anthropic-format server such as Ollama (http://127.0.0.1:11434). It is checked as it is added. An endpoint that needs a key is added, or given its key, only in skalet.app, by the person: a key never passes through an agent.",
		run:         (*Server).addEndpoint},
	{name: "remove_endpoint", title: "Remove an endpoint", destructive: true, idempotent: true,
		description: "Remove an inference endpoint, and its key if it has one. Apps' choices of its models go with it.",
		run:         (*Server).removeEndpoint},
	{name: "inference_choices", title: "Inference choices", readOnly: true, idempotent: true,
		description: "Which models of the owner's endpoints each app's runtimes may use, and each one's default. Claude Code on a model that isn't Claude is marked supported: false (not supported by Anthropic), and still runs.",
		run:         (*Server).choices},
	{name: "set_inference_choice", title: "Set an inference choice", idempotent: true,
		description: "Set which models of the owner's endpoints one runtime of one app may use, and its default (null: the runtime's own). Claude Code takes Anthropic Messages endpoints, Codex OpenAI Responses ones. The app's other runtimes keep their choices.",
		run:         (*Server).setChoice},
}

var (
	inputsOnce sync.Once
	inputs     map[string]json.RawMessage
	inputsErr  error
)

// listed is tools/list's answer: each tool with its part of the schema as its input.
func listed() ([]map[string]any, error) {
	inputsOnce.Do(func() {
		data, err := schemas.Source("admin")
		if err != nil {
			inputsErr = err
			return
		}
		var schema struct {
			Defs map[string]json.RawMessage `json:"$defs"`
		}
		inputsErr = json.Unmarshal(data, &schema)
		inputs = schema.Defs
	})
	if inputsErr != nil {
		return nil, inputsErr
	}
	list := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		input, ok := inputs[t.name]
		if !ok {
			return nil, errors.New("no input schema for " + t.name)
		}
		list = append(list, map[string]any{"name": t.name, "title": t.title, "description": t.description,
			"inputSchema": input, "annotations": map[string]any{"title": t.title, "readOnlyHint": t.readOnly,
				"destructiveHint": t.destructive, "idempotentHint": t.idempotent, "openWorldHint": false}})
	}
	return list, nil
}

// tool runs one call: its arguments checked against its schema, its answer as MCP's text content, and any failure as
// a tool error in Skalet's words.
func (s *Server) tool(ctx context.Context, name string, args json.RawMessage) map[string]any {
	var found *tool
	for i := range tools {
		if tools[i].name == name {
			found = &tools[i]
		}
	}
	if found == nil && strings.Contains(name, "__") {
		return s.callAppTool(ctx, name, args) // an app's own tool, held to its schema by the launcher
	}
	if found == nil {
		return failed("No tool " + name + ": tools/list says which there are.")
	}
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	call, _ := json.Marshal(map[string]json.RawMessage{name: args})
	if _, err := schemas.Parse("admin", call); err != nil {
		return failed("The arguments of " + name + " aren't right: " + err.Error())
	}
	result, err := found.run(s, ctx, args)
	if err != nil {
		if words, ok := errors.AsType[said](err); ok {
			return failed(words.text)
		}
		return failed(name + " didn't work.")
	}
	text, _ := json.MarshalIndent(result, "", "  ")
	return map[string]any{"content": []map[string]any{{"type": "text", "text": string(text)}}}
}

func failed(text string) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": true}
}

// argsOf reads a call's checked arguments.
func argsOf[T any](args json.RawMessage) (T, error) {
	var v T
	if err := json.Unmarshal(args, &v); err != nil {
		return v, said{"These arguments can't be read."}
	}
	return v, nil
}

type appArgs struct {
	ID string `json:"id"`
}

func (s *Server) info(ctx context.Context, _ json.RawMessage) (any, error) {
	address, err := s.launcher(ctx)
	if err != nil {
		return nil, err
	}
	var health launcher.Health
	if err := s.fetch(ctx, http.MethodGet, "/api/health", nil, &health); err != nil {
		return nil, err
	}
	var status launcher.Status
	if err := s.fetch(ctx, http.MethodGet, "/api/settings", nil, &status); err != nil {
		return nil, err
	}
	return map[string]any{"skalet": health.Skalet, "name": status.Name, "launcher": address, "lan": status.LAN,
		"door": status.Door, "platform": s.Platform, "busy": health.Busy}, nil
}

func (s *Server) apps(ctx context.Context, _ json.RawMessage) (any, error) {
	var listed struct {
		Apps []apps.View `json:"apps"`
	}
	if err := s.fetch(ctx, http.MethodGet, "/api/apps", nil, &listed); err != nil {
		return nil, err
	}
	return listed, nil
}

func (s *Server) logs(ctx context.Context, raw json.RawMessage) (any, error) {
	a, err := argsOf[struct {
		ID    string `json:"id"`
		Lines int    `json:"lines"`
	}](raw)
	if err != nil {
		return nil, err
	}
	var text string
	if err := s.fetch(ctx, http.MethodGet, "/api/apps/"+a.ID+"/log", nil, &text); err != nil {
		return nil, err
	}
	want := a.Lines
	if want == 0 {
		want = logLines
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) > want {
		lines = lines[len(lines)-want:]
	}
	return map[string]any{"id": a.ID, "lines": len(lines), "log": strings.Join(lines, "\n")}, nil
}

func (s *Server) install(ctx context.Context, raw json.RawMessage) (any, error) {
	a, err := argsOf[struct {
		Source string `json:"source"`
		Force  bool   `json:"force"`
	}](raw)
	if err != nil {
		return nil, err
	}
	var view apps.View
	if err := s.fetch(ctx, http.MethodPost, "/api/apps", map[string]any{"source": a.Source, "force": a.Force}, &view); err != nil {
		return nil, err
	}
	return map[string]any{"installed": view}, nil
}

func (s *Server) remove(ctx context.Context, raw json.RawMessage) (any, error) {
	a, err := argsOf[struct {
		ID    string `json:"id"`
		Purge bool   `json:"purge"`
	}](raw)
	if err != nil {
		return nil, err
	}
	path := "/api/apps/" + a.ID
	if a.Purge {
		path += "?" + url.Values{"purge": {"true"}}.Encode()
	}
	if err := s.fetch(ctx, http.MethodDelete, path, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"removed": a.ID, "purged": a.Purge}, nil
}

// action is start_app, stop_app or restart_app.
func action(verb string) func(s *Server, ctx context.Context, raw json.RawMessage) (any, error) {
	return func(s *Server, ctx context.Context, raw json.RawMessage) (any, error) {
		a, err := argsOf[appArgs](raw)
		if err != nil {
			return nil, err
		}
		var view apps.View
		if err := s.fetch(ctx, http.MethodPost, "/api/apps/"+a.ID+"/"+verb, nil, &view); err != nil {
			return nil, err
		}
		return view, nil
	}
}

func (s *Server) settings(ctx context.Context, _ json.RawMessage) (any, error) {
	var status launcher.Status
	if err := s.fetch(ctx, http.MethodGet, "/api/settings", nil, &status); err != nil {
		return nil, err
	}
	return status, nil
}

func (s *Server) setSettings(ctx context.Context, raw json.RawMessage) (any, error) {
	var status launcher.Status
	if err := s.fetch(ctx, http.MethodPost, "/api/settings", raw, &status); err != nil {
		return nil, err
	}
	return status, nil
}

// runtimeState is what runtimes says of a runtime: never a sign-in under way, whose page and code are the person's.
type runtimeState struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Program  *string `json:"program"`
	Version  *string `json:"version"`
	SignedIn *bool   `json:"signedIn"`
	Problem  *string `json:"problem"`
	Install  string  `json:"install"`
}

func (s *Server) runtimes(ctx context.Context, _ json.RawMessage) (any, error) {
	var listed struct {
		Runtimes []runtimeState `json:"runtimes"`
	}
	if err := s.fetch(ctx, http.MethodGet, "/api/runtimes", nil, &listed); err != nil {
		return nil, err
	}
	return map[string]any{"runtimes": listed.Runtimes, "signIn": signInWords}, nil
}
