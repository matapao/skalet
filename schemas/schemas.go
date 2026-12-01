// Package schemas holds Skalet's contracts as JSON Schemas, written by hand: the source of what every external input
// may be. Go validates against them here.
//
// The schemas in this folder are every build's. A part of a build (a feature its variant carries) keeps its own in a
// folder of its own, which only that part's file embeds and adds (Add): its own schemas (*.schema.json), and fragments
// (*.part.json) that add its properties to a schema every build has, such as its fields in the settings or the
// start-up line. A build without the part has neither, and nothing here names a part.
package schemas

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"

	"skalet.app/skalet/internal/jsonschema"
)

//go:embed *.schema.json
var files embed.FS

var (
	once     sync.Once
	compiled map[string]*jsonschema.Schema
	sources  map[string][]byte
	loadErr  error
	// added are the parts' folders of schemas and fragments, as their files add them (Add), before any is read.
	added []fs.FS
)

// Add adds a part's folder: its schemas and its fragments of other schemas. A part's own file calls it, from init.
func Add(folder fs.FS) { added = append(added, folder) }

// fragment is a part's addition to a schema every build has: keys added to the object at a place in it (at, a JSON
// pointer such as /properties or /$defs/x/properties), none of which that object has already.
type fragment struct {
	name    string // the file, for errors
	extends string
	at      string
	add     map[string]any
}

func load() {
	compiled, sources = map[string]*jsonschema.Schema{}, map[string][]byte{}
	raws := map[string]any{}
	fragments := []fragment{}
	for _, folder := range append([]fs.FS{files}, added...) {
		if err := read(folder, raws, &fragments); err != nil {
			loadErr = err
			return
		}
	}
	for _, f := range fragments {
		if err := extend(raws, f); err != nil {
			loadErr = err
			return
		}
	}
	for name, raw := range raws {
		schema, err := jsonschema.Compile(raw)
		if err != nil {
			loadErr = fmt.Errorf("schema %s: %w", name, err)
			return
		}
		compiled[name] = schema
		if sources[name], err = json.Marshal(raw); err != nil {
			loadErr = fmt.Errorf("schema %s: %w", name, err)
			return
		}
	}
}

// read takes a folder's schemas into raws, and its fragments, for every schema read to be extended after.
func read(folder fs.FS, raws map[string]any, fragments *[]fragment) error {
	entries, err := fs.ReadDir(folder, ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		file := entry.Name()
		data, err := fs.ReadFile(folder, file)
		if err != nil {
			return err
		}
		raw, err := jsonschema.Decode(data)
		if err != nil {
			return fmt.Errorf("schema %s: %w", file, err)
		}
		switch {
		case strings.HasSuffix(file, ".schema.json"):
			name := strings.TrimSuffix(file, ".schema.json")
			if _, twice := raws[name]; twice {
				return fmt.Errorf("schema %s: two schemas have that name", name)
			}
			raws[name] = raw
		case strings.HasSuffix(file, ".part.json"):
			f, err := fragmentOf(file, raw)
			if err != nil {
				return err
			}
			*fragments = append(*fragments, f)
		}
	}
	return nil
}

func fragmentOf(file string, raw any) (fragment, error) {
	object, _ := raw.(map[string]any)
	extends, _ := object["extends"].(string)
	at, _ := object["at"].(string)
	add, _ := object["add"].(map[string]any)
	if extends == "" || at == "" || len(add) == 0 {
		return fragment{}, fmt.Errorf("schema fragment %s: it names the schema it extends, where, and what it adds", file)
	}
	return fragment{name: file, extends: extends, at: at, add: add}, nil
}

// extend adds a fragment's keys to the object at its place in its schema.
func extend(raws map[string]any, f fragment) error {
	target, err := pointer(raws[f.extends], f.at)
	if err != nil {
		return fmt.Errorf("schema fragment %s: %w", f.name, err)
	}
	for key, value := range f.add {
		if _, taken := target[key]; taken {
			return fmt.Errorf("schema fragment %s: %s%s has %q already", f.name, f.extends, f.at, key)
		}
		target[key] = value
	}
	return nil
}

// pointer is the object schema at a JSON pointer in a decoded schema ("" for the schema itself).
func pointer(raw any, at string) (map[string]any, error) {
	if raw == nil {
		return nil, errors.New("it extends a schema no build part has")
	}
	node := raw
	if at != "" {
		for step := range strings.SplitSeq(strings.TrimPrefix(at, "/"), "/") {
			switch value := node.(type) {
			case map[string]any:
				node = value[step]
			case []any:
				i := -1
				_, _ = fmt.Sscanf(step, "%d", &i)
				if i < 0 || i >= len(value) {
					return nil, fmt.Errorf("%s: no item %s", at, step)
				}
				node = value[i]
			default:
				return nil, fmt.Errorf("%s: nothing at %s", at, step)
			}
		}
	}
	object, ok := node.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: not an object schema", at)
	}
	return object, nil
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

// Source is a schema as this build has it, with its parts' fragments: for a server that shows a part of it, such as
// each tool's input.
func Source(name string) ([]byte, error) {
	once.Do(load)
	if loadErr != nil {
		return nil, loadErr
	}
	data, ok := sources[name]
	if !ok {
		return nil, fmt.Errorf("unknown schema %q", name)
	}
	return data, nil
}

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
