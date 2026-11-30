// Package apps keeps the installed apps and runs them: installing, updating and removing them, their stable ports,
// their processes with their environment, health checks, restarts with backoff and logs, and the fronts that serve
// each listener on an origin of its own.
package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"strconv"

	"skalet.app/skalet/internal/files"
	"skalet.app/skalet/schemas"
)

// Record is one installed app in state/apps.json.
type Record struct {
	Version  string `json:"version"`
	Previous string `json:"previous,omitempty"`
	Always   bool   `json:"always,omitempty"`
	// Tools: the owner's agents may use the app's tools through skalet mcp. Off until the owner turns it on.
	Tools     bool   `json:"tools,omitempty"`
	Installed string `json:"installed"`
}

type appsFile struct {
	Version int               `json:"version"`
	Apps    map[string]Record `json:"apps"`
}

type portsFile struct {
	Version int                       `json:"version"`
	Ports   map[string]map[string]int `json:"ports"`
}

// readState reads one of Skalet's records, validated against its schema, or leaves value as it is where there is none.
func readState(path, schema string, value any) error {
	data, err := os.ReadFile(path) // #nosec G304 -- a fixed name in the data folder's state/
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := schemas.Parse(schema, data); err != nil {
		return fmt.Errorf("%s is damaged: %w", path, err)
	}
	return json.Unmarshal(data, value)
}

// App ports come from this range, and an app keeps its own for good.
const (
	firstPort = 4110
	lastPort  = 4999
)

// assignPorts gives each listener without a port the lowest free one: in no app's record, and not taken on this
// device now.
func assignPorts(ctx context.Context, ports *portsFile, id string, listeners []string) (map[string]int, error) {
	used := map[int]bool{}
	for _, byListener := range ports.Ports {
		for _, port := range byListener {
			used[port] = true
		}
	}
	mine := maps.Clone(ports.Ports[id]) // a copy: the installed version's stay as they are until the install commits
	if mine == nil {
		mine = map[string]int{}
	}
	next := firstPort
	for _, name := range listeners {
		if mine[name] != 0 {
			continue
		}
		for ; next <= lastPort && (used[next] || taken(ctx, next)); next++ {
		}
		if next > lastPort {
			return nil, errors.New("no free port is left for an app's listener")
		}
		mine[name], used[next] = next, true
	}
	ports.Ports[id] = mine
	return mine, nil
}

// taken reports whether something on this device already listens on the port.
func taken(ctx context.Context, port int) bool {
	socket, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return true
	}
	_ = socket.Close()
	return false
}

func (m *Manager) saveApps() error  { return files.WriteJSON(m.o.Data.State("apps.json"), m.records) }
func (m *Manager) savePorts() error { return files.WriteJSON(m.o.Data.State("ports.json"), m.ports) }
