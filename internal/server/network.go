//go:build !first

package server

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"skalet.app/skalet/internal/door"
	"skalet.app/skalet/internal/front"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// The network part: guests on this device's network reach the door, Skalet's own page for them, and the apps'
// listeners for guests (the "lan" audience), while the owner has the network on. Its settings are its own
// (parts.network in state/settings.json, schemas/network/), and nothing outside its files names it.

// DefaultDoorPort is the door's port, as --door-port has it.
const DefaultDoorPort = 4101

// networkPart is the part's name, for its own settings.
const networkPart = "network"

// networkSettings are the part's own (schemas/network/network.schema.json).
type networkSettings struct {
	LAN bool `json:"lan"`
}

// network is the part, for one Skalet.
type network struct {
	s    *Server
	port int  // --door-port: 0 lets the system choose
	on   bool // --lan: the network on for this run, whatever the settings say
	door *door.Door

	doorPort atomic.Int64 // the door's port while it is open, read by its requests without the lock
	// switching is held through a whole switch, the door and the apps' fronts for guests, so two switches at once apply
	// one after the other and the last asked for is what holds.
	switching sync.Mutex
	mu        sync.Mutex
	server    *http.Server
	// socket is the door's listener, closed with it, so turning the network on again at once finds its port free.
	socket net.Listener
}

// lanAddresses are this device's IPv4 addresses on private networks, from its interfaces that are up; replaceable in
// tests.
var lanAddresses = func() []string {
	addresses := []string{}
	interfaces, _ := net.Interfaces()
	for _, item := range interfaces {
		if item.Flags&net.FlagUp == 0 || item.Flags&net.FlagLoopback != 0 {
			continue
		}
		list, _ := item.Addrs()
		for _, address := range list {
			if ipNet, ok := address.(*net.IPNet); ok && ipNet.IP.To4() != nil {
				if ip := ipNet.IP.To4(); ip.IsPrivate() || ip.IsLinkLocalUnicast() {
					addresses = append(addresses, ip.String())
				}
			}
		}
	}
	return addresses
}

func newNetwork() *Part { return (&network{}).part() }

// part is the network's points, around n.
func (n *network) part() *Part {
	on := func(ctx context.Context) Answer { return n.ask(ctx, true) }
	off := func(ctx context.Context) Answer { return n.ask(ctx, false) }
	return &Part{
		Flags: func(flags *flag.FlagSet) {
			flags.IntVar(&n.port, "door-port", DefaultDoorPort, "the door's port on the network, while the LAN is on")
			flags.BoolVar(&n.on, "lan", false, "let guests on the network reach the door and the apps' lan listeners")
		},
		open: n.open, close: n.close, status: n.status, changed: n.changed, suggest: n.suggest,
		started: func(line map[string]any) { line["door"] = optional(n.doorURL()) },
		asks: map[string]func(context.Context) Answer{"let guests in": on, "guests on": on, "network on": on,
			"open the network": on, "keep guests out": off, "guests off": off, "network off": off, "close the network": off},
		help:  "I can also let guests on this network in or keep them out: try “let guests in”.",
		tools: []ownerTool{{spec: setNetwork, call: n.tool}},
	}
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// open makes the door, takes the setting a version 1 settings file held, and turns the network on when --lan or the
// setting says so.
func (n *network) open(ctx context.Context, s *Server) error {
	n.s = s
	n.door = door.New(door.Options{Port: n.DoorPort, Settings: s.Settings, Hosts: hosts, Apps: n.doorApps})
	n.door.Handle("POST /api/door/join", n.joinByCode)
	if s.Settings.Part(networkPart) == nil {
		if kept, ok, err := s.Settings.Take("lan"); err != nil {
			return err
		} else if ok {
			var lan bool
			_ = json.Unmarshal(kept, &lan)
			if err := s.Settings.SetPart(networkPart, networkSettings{LAN: lan}); err != nil {
				return err
			}
		}
	}
	if n.on || n.setting() {
		return n.set(ctx, true)
	}
	return nil
}

// setting is the owner's switch, as the part keeps it.
func (n *network) setting() bool {
	var kept networkSettings
	if data := n.s.Settings.Part(networkPart); data != nil {
		if _, err := schemas.Parse(networkPart, data); err == nil {
			_ = json.Unmarshal(data, &kept)
		}
	}
	return kept.LAN
}

// keep saves the owner's switch, then applies it.
func (n *network) keep(ctx context.Context, on bool) error {
	if err := n.s.Settings.SetPart(networkPart, networkSettings{LAN: on}); err != nil {
		return err
	}
	return n.set(ctx, on)
}

func (n *network) status(status map[string]any) {
	status["lan"] = n.setting()
	status["door"] = optional(n.doorURL())
}

func (n *network) changed(ctx context.Context, update map[string]json.RawMessage) error {
	value, ok := update["lan"]
	if !ok {
		return nil
	}
	var on bool
	if err := json.Unmarshal(value, &on); err != nil {
		return web.Fail(http.StatusBadRequest, "lan is true or false.")
	}
	return n.keep(ctx, on)
}

// guests is the audience of the apps' listeners for guests: on every interface, answering by this device's names on
// its network, letting in devices on private networks only, with no owner's token.
func (n *network) guests() front.Audience {
	return front.Audience{Bind: web.EveryInterface, Hosts: hosts, Reach: firstLAN,
		Admit: func(r *http.Request) error {
			if !web.Private(r.RemoteAddr) {
				return web.Fail(http.StatusForbidden, "Skalet answers devices on its own network only.")
			}
			return nil
		}}
}

// set opens or closes the door and the apps' fronts for guests, one switch at a time.
func (n *network) set(ctx context.Context, on bool) error {
	n.switching.Lock()
	defer n.switching.Unlock()
	n.mu.Lock()
	var err error
	var closing *http.Server
	var closingSocket net.Listener
	changed := (on && n.server == nil) || (!on && n.server != nil)
	switch {
	case on && n.server == nil:
		err = n.openDoor(ctx)
	case !on && n.server != nil:
		closing, n.server = n.server, nil
		closingSocket, n.socket = n.socket, nil
	}
	n.mu.Unlock()
	if changed && err == nil {
		text := "The network is off: only this device reaches Skalet."
		if on {
			text = "The network is on: guests open apps at " + n.doorURL() + "."
		}
		n.s.Activity.Note("skalet", "Skalet", "network", text)
	}
	if closing != nil {
		// Its requests still in flight finish on the port they came by, so the port goes only once they have.
		closeServer(ctx, closing, closingSocket)
		n.doorPort.Store(0)
	}
	if err != nil {
		return err
	}
	if n.s.Apps == nil {
		return nil
	}
	if !on {
		n.s.Apps.Withdraw(ctx, manifest.LAN)
		return nil
	}
	return n.s.Apps.Serve(ctx, manifest.LAN, n.guests())
}

// openDoor listens on every interface; n.mu is held.
func (n *network) openDoor(ctx context.Context) error {
	socket, got, err := web.Listen(ctx, web.EveryInterface, n.port)
	if err != nil {
		return fmt.Errorf("the door can't listen on port %d: %w", n.port, err)
	}
	n.doorPort.Store(int64(got))
	n.server = &http.Server{Handler: n.door, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 20 * time.Second,
		IdleTimeout: 5 * time.Second}
	n.socket = web.Limit(socket, 256)
	go func(server *http.Server, socket net.Listener) { _ = server.Serve(socket) }(n.server, n.socket)
	return nil
}

func (n *network) close(ctx context.Context) {
	n.mu.Lock()
	server, socket := n.server, n.socket
	n.server, n.socket = nil, nil
	n.mu.Unlock()
	if server != nil {
		closeServer(ctx, server, socket)
		n.doorPort.Store(0)
	}
}

// DoorPort is the door's port while the network is on, else 0.
func (n *network) DoorPort() int { return int(n.doorPort.Load()) }

// doorURL is the door's address for other devices while the network is on, else "".
func (n *network) doorURL() string {
	port := n.DoorPort()
	if port == 0 {
		return ""
	}
	host := "127.0.0.1"
	if lan := lanAddresses(); len(lan) > 0 {
		host = lan[0]
	}
	if port == 80 {
		return "http://" + host
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port))
}

// hosts are the names the door and the guests' fronts answer by: this device's addresses on its network,
// skalet.local, and loopback.
func hosts() []string {
	return append([]string{"127.0.0.1", "localhost", "skalet.local"}, lanAddresses()...)
}

// firstLAN is this device's first address on its network, or "" when it has none.
func firstLAN() string {
	if lan := lanAddresses(); len(lan) > 0 {
		return lan[0]
	}
	return ""
}

// guestApps are the apps with a listener for guests: by name, or only the one named.
func (n *network) guestApps(only string) []string {
	names := []string{}
	if n.s == nil || n.s.Apps == nil {
		return names
	}
	for _, a := range n.s.Apps.List() {
		if only != "" && a.ID() != only {
			continue
		}
		for _, listener := range a.Manifest.Listeners {
			if listener.Audience == manifest.LAN {
				names = append(names, a.Manifest.Name)
				break
			}
		}
	}
	return names
}

// doorApps are the apps guests may open: each app's first listener for guests, on the host the guest reached the door
// by.
func (n *network) doorApps(host string) []door.App {
	list := []door.App{}
	if n.s == nil || n.s.Apps == nil {
		return list
	}
	for _, a := range n.s.Apps.List() {
		for _, name := range a.Manifest.ListenerNames() {
			if a.Manifest.Listeners[name].Audience == manifest.LAN {
				list = append(list, door.App{ID: a.Manifest.ID, Name: a.Manifest.Name, URL: a.ListenerURL(name, host)})
				break
			}
		}
	}
	return list
}

// suggest is the part's suggestion while the network is off: let in the guests some apps are for.
func (n *network) suggest(app string) []Suggestion {
	guests := n.guestApps(app)
	if len(guests) == 0 || n.setting() {
		return nil
	}
	return []Suggestion{{ID: "lan", Text: "Guests on this network could open " + strings.Join(guests, ", ") + ".",
		Action: &Action{Label: "Let them in", Method: "POST", Path: "/api/settings", Body: map[string]bool{"lan": true}}}}
}

// ask turns the network on or off for guests from the sidebar, as the settings' switch does: kept, then done.
func (n *network) ask(ctx context.Context, on bool) Answer {
	if err := n.keep(ctx, on); err != nil {
		return Answer{Reply: "The network: " + err.Error()}
	}
	if !on {
		return Answer{Reply: "Guests are kept out: only this device reaches Skalet."}
	}
	return Answer{Reply: "Guests on this network can now open the apps meant for them, at " + n.doorURL() + "."}
}

// setNetwork is the owner's tool that turns the network on or off for guests.
var setNetwork = map[string]any{"name": "set_network",
	"description": "Let devices on this network open the apps meant for guests (on), or keep them out.",
	"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"on": map[string]any{"type": "boolean"}},
		"required": []string{"on"}, "additionalProperties": false}}

func (n *network) tool(ctx context.Context, _ string, arguments json.RawMessage) map[string]any {
	var p struct {
		On *bool `json:"on"`
	}
	if json.Unmarshal(arguments, &p) != nil || p.On == nil {
		return toolResult(map[string]any{"error": "set_network takes {on}."}, true)
	}
	return toolResult(map[string]any{"said": n.ask(ctx, *p.On).Reply, "guests": *p.On}, false)
}
