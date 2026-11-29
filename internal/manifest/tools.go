package manifest

// An app's tools: functions it declares, each with its name, what it does, the JSON Schema of its input and MCP's
// annotations, which Skalet calls on the app's service (POST <path>/<name>) and offers agents over MCP itself. The app
// writes no MCP: a server is only packaging, which Skalet chooses for each consumer. What changes something only the
// person does, in the app's window; the names of those acts are never tools (reservedTools).

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"

	"skalet.app/skalet/internal/jsonschema"
)

// The limits of an app's tools.
const (
	// maxTools bounds an app's tools, as its schema does: an agent picks among a few dozen at most, and every tool is
	// in every list an agent is given.
	maxTools = 32
	// toolInputBytes bounds one tool's input schema: a call's arguments described, never a catalogue.
	toolInputBytes = 64 << 10
)

// reservedTools are names no app's tool takes: approving, sending, committing and handing over are the core's or the
// person's, never an agent's call to an app.
var reservedTools = []string{"approve", "send", "commit", "hand_over"}

// Tools are an app's tools, on one of its listeners' services, under a path of the app's own.
type Tools struct {
	Listener string `json:"listener"`
	Path     string `json:"path"`
	List     []Tool `json:"list"`
}

// Tool is one function an app declares for agents.
type Tool struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Input       string           `json:"input"` // the JSON Schema of its input, a file in the package
	Annotations *ToolAnnotations `json:"annotations,omitempty"`
}

// ToolAnnotations are MCP's hints for a runtime's own permission prompts: whether a tool only reads, whether what it
// changes can't be undone, and whether calling it twice is the same as once.
type ToolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint,omitempty"`
	DestructiveHint bool `json:"destructiveHint,omitempty"`
	IdempotentHint  bool `json:"idempotentHint,omitempty"`
}

// refineTools makes the checks of tools that need nothing but the manifest.
func (m *Manifest) refineTools(static bool) error {
	t := m.Tools
	if t == nil {
		return nil
	}
	if _, ok := m.Listeners[t.Listener]; !ok {
		return fmt.Errorf("skalet.json: tools.listener names %q, which is not one of its listeners", t.Listener)
	}
	if static {
		return errors.New("skalet.json: a static app has no service to answer its tools")
	}
	if path.Clean(t.Path) != t.Path || t.Path == "/" || skaletsOwn(t.Path) {
		return fmt.Errorf("skalet.json: tools.path %q is not a clean path of the app's own (Skalet answers "+
			"/.skalet/ and /.well-known/ itself)", t.Path)
	}
	if len(t.List) > maxTools {
		return fmt.Errorf("skalet.json: tools.list holds %d tools; an app declares at most %d", len(t.List), maxTools)
	}
	names := map[string]bool{}
	for _, tool := range t.List {
		if slices.Contains(reservedTools, tool.Name) {
			return fmt.Errorf("skalet.json: a tool may not be called %s: approving, sending, committing and handing "+
				"over are the core's or the person's", tool.Name)
		}
		if names[tool.Name] {
			return fmt.Errorf("skalet.json: tools.list names %s twice", tool.Name)
		}
		names[tool.Name] = true
	}
	return nil
}

// checkTools holds each tool's input schema against the package: a JSON file within its limit that Skalet's own
// validator compiles, describing an object, as MCP's tools' inputs are.
func (m *Manifest) checkTools(root fs.FS) error {
	if m.Tools == nil {
		return nil
	}
	for _, tool := range m.Tools.List {
		if _, _, err := toolInput(root, tool); err != nil {
			return err
		}
	}
	return nil
}

// toolInput reads and compiles one tool's input schema: the schema, and its JSON as the package holds it.
func toolInput(root fs.FS, tool Tool) (*jsonschema.Schema, []byte, error) {
	where := fmt.Sprintf("skalet.json: tool %s's input %q", tool.Name, tool.Input)
	info, err := fs.Stat(root, tool.Input)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, errors.New(where + " is not a file in the package")
	}
	if info.Size() > toolInputBytes {
		return nil, nil, fmt.Errorf("%s is over %d KB", where, toolInputBytes>>10)
	}
	data, err := fs.ReadFile(root, tool.Input)
	if err != nil {
		return nil, nil, errors.New(where + " can't be read")
	}
	raw, err := jsonschema.Decode(data)
	if err != nil {
		return nil, nil, errors.New(where + " isn't JSON")
	}
	if object, ok := raw.(map[string]any); !ok || object["type"] != "object" {
		return nil, nil, errors.New(where + ` doesn't describe an object ("type": "object"), as a tool's input is`)
	}
	schema, err := jsonschema.Compile(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%s isn't a JSON Schema Skalet reads: %w", where, err)
	}
	return schema, data, nil
}

// Tool is one of the app's tools by its name, with its input schema read from the package; false when it has none by
// that name.
func (m *Manifest) Tool(root fs.FS, name string) (Tool, *jsonschema.Schema, []byte, bool) {
	if m.Tools == nil {
		return Tool{}, nil, nil, false
	}
	for _, tool := range m.Tools.List {
		if tool.Name == name {
			schema, data, err := toolInput(root, tool)
			if err != nil {
				return Tool{}, nil, nil, false
			}
			return tool, schema, data, true
		}
	}
	return Tool{}, nil, nil, false
}
