// Package schemas holds Skalet's contracts as JSON Schemas, written by hand: the source of what every external input
// may be. Go validates against them here.
package schemas

import (
	"embed"
	"fmt"
	"strings"
	"sync"

	"skalet.app/skalet/internal/jsonschema"
)

//go:embed *.schema.json
var files embed.FS

var (
	once     sync.Once
	compiled map[string]*jsonschema.Schema
	loadErr  error
)

func load() {
	entries, err := files.ReadDir(".")
	if err != nil {
		loadErr = err
		return
	}
	compiled = map[string]*jsonschema.Schema{}
	for _, entry := range entries {
		data, err := files.ReadFile(entry.Name())
		if err != nil {
			loadErr = err
			return
		}
		raw, err := jsonschema.Decode(data)
		if err != nil {
			loadErr = fmt.Errorf("schema %s: %w", entry.Name(), err)
			return
		}
		schema, err := jsonschema.Compile(raw)
		if err != nil {
			loadErr = fmt.Errorf("schema %s: %w", entry.Name(), err)
			return
		}
		compiled[strings.TrimSuffix(entry.Name(), ".schema.json")] = schema
	}
}

// Names lists the schemas by name, as Check takes them.
func Names() ([]string, error) {
	once.Do(load)
	if loadErr != nil {
		return nil, loadErr
	}
	list := make([]string, 0, len(compiled))
	for name := range compiled {
		list = append(list, name)
	}
	return list, nil
}

// Source is a schema's own JSON, as written: for a server that shows a part of it, such as each tool's input.
func Source(name string) ([]byte, error) { return files.ReadFile(name + ".schema.json") }

// Check validates a value decoded by jsonschema.Decode against the named schema, such as "app.v0".
func Check(name string, value any) error {
	once.Do(load)
	if loadErr != nil {
		return loadErr
	}
	schema := compiled[name]
	if schema == nil {
		return fmt.Errorf("unknown schema %q", name)
	}
	return schema.Validate(value)
}

// Parse decodes JSON and validates it against the named schema, returning the decoded value.
func Parse(name string, data []byte) (any, error) {
	value, err := jsonschema.Decode(data)
	if err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if err := Check(name, value); err != nil {
		return nil, err
	}
	return value, nil
}
