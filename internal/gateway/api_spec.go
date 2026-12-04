package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"skalet.app/skalet/internal/jsonschema"
	"skalet.app/skalet/schemas"
)

// MaxDescription bounds an api connector's description, as the owner gives it: it becomes the connector's catalog,
// which Add holds to the same 256 KiB.
const MaxDescription = 256 << 10

var placeholder = regexp.MustCompile(`\{([^{}]*)\}`)

// apiSpec is an api connector's description (schemas/connector-api.schema.json).
type apiSpec struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	API         apiTarget  `json:"api"`
	Inputs      []apiInput `json:"inputs"`
	Auth        *apiAuth   `json:"auth"`
}
type apiTarget struct {
	BaseURL   string   `json:"baseUrl"`
	Docs      string   `json:"docs"`
	PerMinute int      `json:"perMinute"`
	Omit      []string `json:"omit"`
	// Headers go on every call to the API, filled from the owner's inputs: credentials, some of them.
	Headers    map[string]string `json:"headers"`
	Operations []apiOperation    `json:"operations"`
}
type apiOperation struct {
	Name        string     `json:"name"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Method      string     `json:"method"`
	Path        string     `json:"path"`
	Write       bool       `json:"write"`
	Params      []apiParam `json:"params"`
}
type apiInput struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Hint    string `json:"hint"`
	Secret  bool   `json:"secret"`
	Example string `json:"example"`
	Pattern string `json:"pattern"`
}

// parseSpec reads an api connector's description: held to its schema, then to what a schema can't say.
func parseSpec(raw json.RawMessage) (*apiSpec, error) {
	if len(raw) == 0 || len(raw) > MaxDescription {
		return nil, fmt.Errorf("an API description is at most %d KiB of JSON", MaxDescription>>10)
	}
	if _, err := schemas.Parse("connector-api", raw); err != nil {
		return nil, fmt.Errorf("the API description: %w", err)
	}
	var spec apiSpec
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&spec); err != nil {
		return nil, errors.New("the API description could not be read")
	}
	if err := spec.check(); err != nil {
		return nil, fmt.Errorf("the API description: %w", err)
	}
	return &spec, nil
}

func (s *apiSpec) input(name string) *apiInput {
	for i := range s.Inputs {
		if s.Inputs[i].Name == name {
			return &s.Inputs[i]
		}
	}
	return nil
}

func (s *apiSpec) operation(name string) *apiOperation {
	for i := range s.API.Operations {
		if s.API.Operations[i].Name == name {
			return &s.API.Operations[i]
		}
	}
	return nil
}

func (s *apiSpec) check() error {
	for _, address := range []string{s.API.BaseURL, s.API.Docs} {
		if address != "" && fixed(address) == nil {
			return errors.New("its addresses are HTTPS, or HTTP to this computer, without a query")
		}
	}
	names := map[string]bool{}
	for _, in := range s.Inputs {
		if names[in.Name] {
			return fmt.Errorf("two inputs are named %s", in.Name)
		}
		names[in.Name] = true
		if _, err := regexp.Compile(whole(in.Pattern)); err != nil {
			return fmt.Errorf("input %s: its pattern is not one Skalet reads", in.Name)
		}
	}
	if err := s.checkHeaders(); err != nil {
		return err
	}
	ops := map[string]bool{}
	for i := range s.API.Operations {
		op := &s.API.Operations[i]
		if ops[op.Name] {
			return fmt.Errorf("two operations are named %s", op.Name)
		}
		ops[op.Name] = true
		if err := s.checkOperation(op); err != nil {
			return fmt.Errorf("operation %s: %w", op.Name, err)
		}
	}
	if s.Auth == nil {
		return nil
	}
	return s.Auth.check(s)
}

// whole is an input's pattern as an HTML input holds a value to it: the whole value, and any value without one.
func whole(pattern string) string {
	if pattern == "" {
		return "(?s).*"
	}
	return "^(?:" + pattern + ")$"
}

// expand fills a template's {name} with the owner's values; an input without one is the owner's to fill in first.
func (s *apiSpec) expand(template string, values map[string]string) (string, error) {
	var missing string
	out := placeholder.ReplaceAllStringFunc(template, func(m string) string {
		name := m[1 : len(m)-1]
		v, ok := values[name]
		if !ok || v == "" {
			missing = name
		}
		return v
	})
	if missing != "" {
		return "", s.missing(missing)
	}
	return out, nil
}

// missing is the error of an input the owner hasn't filled in.
func (s *apiSpec) missing(name string) error {
	label := name
	if in := s.input(name); in != nil {
		label = in.Label
	}
	return fmt.Errorf("fill in %s for this connection in Skalet's Settings first", label)
}

// schema is an operation's tool input: each parameter a property, as the description gives it.
func (op *apiOperation) schema() map[string]any {
	properties := map[string]any{}
	required := []any{}
	for _, p := range op.Params {
		property := map[string]any{"type": p.Type}
		if p.Description != "" {
			property["description"] = p.Description
		}
		if len(p.Enum) > 0 {
			property["enum"] = p.Enum
		}
		if p.Default != nil {
			property["default"] = p.Default
		}
		properties[p.Name] = property
		if p.Required && p.Default == nil {
			required = append(required, p.Name)
		}
	}
	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// annotations are what an operation tells an agent of itself: a GET that writes nothing only reads, a DELETE destroys.
func (op *apiOperation) annotations() map[string]any {
	readOnly := op.Method == http.MethodGet && !op.Write
	a := map[string]any{"readOnlyHint": readOnly, "openWorldHint": true}
	if !readOnly {
		a["destructiveHint"] = op.Method == http.MethodDelete
	}
	if op.Title != "" {
		a["title"] = op.Title
	}
	return a
}

// catalog is the description's operations as MCP tools. Its fingerprint is of the whole description, canonical: any
// change to it is another catalog.
func (s *apiSpec) catalog(raw json.RawMessage) (Catalog, error) {
	value, err := jsonschema.Decode(raw)
	if err != nil {
		return Catalog{}, err
	}
	var canonical bytes.Buffer
	enc := json.NewEncoder(&canonical)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return Catalog{}, err
	}
	sum := sha256.Sum256(bytes.TrimSuffix(canonical.Bytes(), []byte{'\n'}))
	c := Catalog{Instructions: s.Description, Fingerprint: hex.EncodeToString(sum[:])}
	if s.API.Docs != "" {
		c.Instructions = strings.TrimSpace(c.Instructions + "\n\nThe API's documentation: " + s.API.Docs)
	}
	for i := range s.API.Operations {
		op := &s.API.Operations[i]
		input, err := json.Marshal(op.schema())
		if err != nil {
			return Catalog{}, err
		}
		annotations, err := json.Marshal(op.annotations())
		if err != nil {
			return Catalog{}, err
		}
		c.Tools = append(c.Tools, Tool{Name: op.Name, Title: op.Title, Description: op.Description, Input: input, Annotations: annotations})
	}
	if !c.valid() {
		return Catalog{}, ErrUnavailable
	}
	return c, nil
}
