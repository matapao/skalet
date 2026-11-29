// Package manifest reads skalet.json, an app's manifest (schemas/app.v0.schema.json): the schema first, every object
// strict, then the checks a schema can't make. Check then holds the manifest against the package it came in.
package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"

	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/schemas"
)

// File is the manifest's name at the top of a package.
const File = "skalet.json"

// Manifest is skalet.json, version app.v0.
type Manifest struct {
	Manifest    string              `json:"manifest"`
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Version     string              `json:"version"`
	Description string              `json:"description"`
	Icon        string              `json:"icon,omitempty"`
	Homepage    string              `json:"homepage,omitempty"`
	Requires    Requires            `json:"requires"`
	Run         Run                 `json:"run"`
	Listeners   map[string]Listener `json:"listeners"`
	Open        string              `json:"open,omitempty"`
	Runtimes    []string            `json:"runtimes,omitempty"`
	Spaces      *Spaces             `json:"spaces,omitempty"`
	MCP         *MCP                `json:"mcp,omitempty"`
	Skills      []string            `json:"skills,omitempty"`
	BasedOn     *BasedOn            `json:"basedOn,omitempty"`
}

// MCP is the app's own MCP server, on one of its listeners: agents connect to it there, never through Skalet.
type MCP struct {
	Listener string `json:"listener"`
	Path     string `json:"path"`
}

// Requires is the lowest Skalet the app runs on.
type Requires struct {
	Skalet string `json:"skalet"`
}

// Run says how the app runs: static files Skalet serves, or a service Skalet starts.
type Run struct {
	Static  *Static `json:"static,omitempty"`
	Service []Way   `json:"service,omitempty"`
}

// Static is a folder of files with an index.html at its top.
type Static struct {
	Root string `json:"root"`
}

// Way is one way to run a service: a Node entry, or a native program per platform.
type Way struct {
	Node        *Node             `json:"node,omitempty"`
	Native      map[string]string `json:"native,omitempty"`
	Args        []string          `json:"args,omitempty"`
	MinMemoryMB int               `json:"minMemoryMB,omitempty"`
}

// Node is a Node entry and the Node it needs.
type Node struct {
	Entry  string `json:"entry"`
	Engine string `json:"engine"`
}

// Listener is one of the app's listeners: its own port, so its own origin, for one audience.
type Listener struct {
	Audience string `json:"audience"`
	Health   string `json:"health,omitempty"`
}

// The audiences.
const (
	Owner = "owner"
	LAN   = "lan"
)

// Spaces is what the app does with Spaces.
type Spaces struct {
	Builtin []string          `json:"builtin,omitempty"`
	Rules   []string          `json:"rules,omitempty"`
	Binary  bool              `json:"binary,omitempty"`
	Open    []string          `json:"open,omitempty"`
	Join    map[string]string `json:"join,omitempty"`
	// Formats are JSON Schemas of the app's own payloads, by name, for agents and clients to read: Spaces never parses
	// a payload, these included.
	Formats map[string]string `json:"formats,omitempty"`
	Limits  Limits            `json:"limits"`
}

// Limits are the app's own ceilings for its spaces, each within Skalet's caps (zero: Skalet's default).
type Limits struct {
	Participants      int `json:"participants,omitempty"`
	Observers         int `json:"observers,omitempty"`
	JSONBytes         int `json:"jsonBytes,omitempty"`
	BinaryBytes       int `json:"binaryBytes,omitempty"`
	MessagesPerSecond int `json:"messagesPerSecond,omitempty"`
	OpenSpaces        int `json:"openSpaces,omitempty"`
	GraceSeconds      int `json:"graceSeconds,omitempty"`
	AgentIntervalMs   int `json:"agentIntervalMs,omitempty"`
}

// BasedOn names the app this one is a variant of.
type BasedOn struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

// Reserved ids are Skalet's own names.
var reserved = []string{"skalet", "launcher", "door", "accounts", "api"}

// Parse reads a manifest and makes every check that needs nothing but the manifest.
func Parse(data []byte) (*Manifest, error) {
	if _, err := schemas.Parse("app.v0", data); err != nil {
		return nil, fmt.Errorf("skalet.json: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("skalet.json: %w", err)
	}
	return &m, m.refine()
}

func (m *Manifest) refine() error {
	if slices.Contains(reserved, m.ID) {
		return fmt.Errorf("skalet.json: id %q is one of Skalet's own names", m.ID)
	}
	if !AtLeast(version.Version, m.Requires.Skalet) {
		return fmt.Errorf("%s needs Skalet %s; this is Skalet %s", m.ID, m.Requires.Skalet, version.Version)
	}
	if len(m.Runtimes) == 2 && m.Runtimes[0] == m.Runtimes[1] {
		return errors.New("skalet.json: runtimes names one runtime twice")
	}
	static := m.Run.Static != nil
	for name, listener := range m.Listeners {
		if static && listener.Health != "" {
			return fmt.Errorf("skalet.json: listener %s of a static app has a health path", name)
		}
	}
	if static && len(m.Runtimes) > 0 {
		return errors.New("skalet.json: a static app has no process to hand runtimes to")
	}
	if m.Open != "" {
		if listener, ok := m.Listeners[m.Open]; !ok || listener.Audience != Owner {
			return fmt.Errorf("skalet.json: open names %q, which is not an owner listener", m.Open)
		}
	}
	if err := m.refinePublished(static); err != nil {
		return err
	}
	if s := m.Spaces; s != nil {
		if static && len(s.Rules) > 0 {
			return errors.New("skalet.json: a static app has no service to provide rules")
		}
		for name := range s.Join {
			if listener, ok := m.Listeners[name]; !ok || listener.Audience != LAN {
				return fmt.Errorf("skalet.json: spaces.join names %q, which is not a lan listener", name)
			}
		}
		if len(s.Open) == 2 && s.Open[0] == s.Open[1] {
			return errors.New("skalet.json: spaces.open names one audience twice")
		}
	}
	return nil
}

// OpenListener is the owner listener the launcher opens: open, else the first owner listener by name, else "".
func (m *Manifest) OpenListener() string {
	if m.Open != "" {
		return m.Open
	}
	for _, name := range m.ListenerNames() {
		if m.Listeners[name].Audience == Owner {
			return name
		}
	}
	return ""
}

// ListenerNames are the listeners' names in order.
func (m *Manifest) ListenerNames() []string {
	names := make([]string, 0, len(m.Listeners))
	for name := range m.Listeners {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Check holds the manifest against its package: every path it names is inside it and of the right kind. The package
// was unpacked with no links (internal/install), so a path is what it names.
func (m *Manifest) Check(root fs.FS) error {
	file := func(name, what string) error {
		info, err := fs.Stat(root, name)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("skalet.json: %s %q is not a file in the package", what, name)
		}
		return nil
	}
	if m.Icon != "" {
		if err := file(m.Icon, "icon"); err != nil {
			return err
		}
		if info, err := fs.Stat(root, m.Icon); err != nil || info.Size() > 256*1024 {
			return fmt.Errorf("skalet.json: icon %q is over 256 KB", m.Icon)
		}
	}
	if m.Run.Static != nil {
		info, err := fs.Stat(root, m.Run.Static.Root)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("skalet.json: run.static.root %q is not a folder in the package", m.Run.Static.Root)
		}
		if err := file(path.Join(m.Run.Static.Root, "index.html"), "run.static.root's index.html"); err != nil {
			return err
		}
		return m.checkPublished(root)
	}
	for _, way := range m.Run.Service {
		if way.Node != nil {
			if err := file(way.Node.Entry, "node.entry"); err != nil {
				return err
			}
		}
		for platform, program := range way.Native {
			if err := file(program, "native."+platform); err != nil {
				return err
			}
		}
	}
	return m.checkPublished(root)
}
