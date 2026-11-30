// Package server is one running Skalet: it claims the data folder, opens the launcher on loopback and, while the LAN
// is on, the door on the network, prints its start-up line, and shuts all of it down in order.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"skalet.app/skalet/internal/activity"
	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/door"
	"skalet.app/skalet/internal/inference"
	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/lock"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/runtimes"
	"skalet.app/skalet/internal/settings"
	"skalet.app/skalet/internal/spaces"
	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/internal/web"
)

// Default ports.
const (
	DefaultPort     = 4100
	DefaultDoorPort = 4101
)

// Options are the command's flags.
type Options struct {
	Data     string // --data; SKALET_DATA or ~/.skalet otherwise
	Port     int    // --port; the default, or the next free port when it is taken and PortSet is false
	PortSet  bool
	DoorPort int  // --door-port; 0 lets the system choose
	LAN      bool // --lan: the LAN on for this run, whatever the settings say
	Open     bool // --open: the launcher in a browser
	Out      io.Writer
	// Owner asks the owner's surfaces for the owner's token: set while Skalet runs as its own user, nil as the person.
	Owner *owner.Gate
}

// Started is the start-up line (schemas/start.schema.json).
type Started struct {
	Skalet   string  `json:"skalet"`
	Launcher string  `json:"launcher"`
	Door     *string `json:"door"`
	PID      int     `json:"pid"`
	Data     string  `json:"data"`
}

// Existing is the start-up line when another Skalet owns the data folder.
type Existing struct {
	Existing bool   `json:"existing"`
	Skalet   string `json:"skalet"`
	Launcher string `json:"launcher"`
	PID      int    `json:"pid"`
}

// Server is one running Skalet.
type Server struct {
	o        Options
	Data     paths.Data
	Account  paths.Account
	Boot     string
	Settings *settings.Store
	Launcher *launcher.Launcher
	Door     *door.Door
	Apps     *apps.Manager
	Spaces   *spaces.Kernel
	local    *spaces.Local
	Activity *activity.Store
	// Runtimes are the drivers of the agent runtimes on this device: Claude Code and Codex.
	Runtimes *runtimes.Runtimes
	// Inference is the inference endpoints the owner added, and which of their models each app's runtimes may use.
	Inference *inference.Store
	// owner are the owner's tools, which only Skalet's engine is given.
	owner *ownerTools
	// restart is the owner's request to start again from Skalet's program (Restart), which ends Run.
	restart chan struct{}

	launcherPort int
	launcher     *http.Server

	doorPort atomic.Int64 // the door's port while it is open, read by its requests without the lock

	// lanSwitch is held through a whole LAN switch, the door and everything that follows it, so two switches at once
	// apply one after the other and the last asked for is what holds.
	lanSwitch sync.Mutex
	mu        sync.Mutex
	door      *http.Server
	// doorSocket is the door's listener, closed with it: a Shutdown that ran before Serve's goroutine began leaves it
	// to that goroutine, which would free the port only later, so turning the LAN on again at once would find it held.
	doorSocket net.Listener
	onLAN      []func(ctx context.Context, on bool) error // what else follows the LAN switch: the apps' lan fronts
}

// Prepare checks the folders and claims the data folder. It returns nil and prints the start-up line itself when
// another Skalet owns the folder and answers as its owner.
func Prepare(ctx context.Context, o Options) (*Server, *lock.Claim, error) {
	dataDir, err := paths.DataDir(o.Data)
	if err != nil {
		return nil, nil, err
	}
	accountDir, err := paths.AccountDir()
	if err != nil {
		return nil, nil, err
	}
	if err := paths.Folder(dataDir); err != nil {
		return nil, nil, err
	}
	if err := paths.Private(accountDir); err != nil {
		return nil, nil, err
	}
	if err := paths.Apart(dataDir, accountDir); err != nil {
		return nil, nil, err
	}
	s := &Server{o: o, Data: paths.Data(dataDir), Account: paths.Account(accountDir), Boot: lock.NewBoot(),
		restart: make(chan struct{}, 1)}
	claim, err := lock.Take(s.Data.Claim(), lock.Owner{PID: os.Getpid(), Boot: s.Boot, Skalet: version.Version})
	if err != nil {
		return nil, nil, err
	}
	if !claim.Owned {
		return nil, nil, existing(ctx, o, claim.Current)
	}
	if s.Settings, err = settings.Open(s.Data.State("settings.json")); err != nil {
		claim.Release()
		return nil, nil, err
	}
	s.Activity = activity.Open(s.Data.State("activity.json"))
	if s.Inference, err = inference.Open(s.Data.State("inference.json"), s.Account, inference.NewChecker()); err != nil {
		claim.Release()
		return nil, nil, err
	}
	s.owner = &ownerTools{s: s, token: newTurn() + newTurn() + newTurn() + newTurn()}
	s.Runtimes = runtimes.New(runtimes.Options{Account: s.Account, Node: node,
		Note: func(kind, text string) { s.Activity.Note("runtimes", "Runtimes", kind, text) }})
	s.Launcher = launcher.New(launcher.Options{Boot: s.Boot, Port: func() int { return s.launcherPort },
		Settings: s.Settings, SetLAN: s.SetLAN, Door: s.DoorURL, Busy: s.busy, Owner: o.Owner, Restart: s.Restart})
	s.Door = door.New(door.Options{Port: s.DoorPort, Settings: s.Settings, Hosts: s.Hosts, Apps: s.doorApps})
	return s, claim, nil
}

// errExisting ends Run without an error once another Skalet's start-up line is printed.
var errExisting = errors.New("another Skalet owns this data folder")

// existing prints the start-up line of the Skalet that owns the folder, when it answers as that owner.
func existing(ctx context.Context, o Options, current *lock.Owner) error {
	address := web.Loopback(current.Port)
	health, err := probe(ctx, address)
	if err != nil || current.Port == 0 || health.Boot != current.Boot {
		return fmt.Errorf("this data folder is owned by process %d", current.PID)
	}
	line, _ := json.Marshal(Existing{true, health.Skalet, address, current.PID})
	_, _ = fmt.Fprintln(o.Out, string(line))
	if o.Open {
		openBrowser(ctx, address+"/")
	}
	return errExisting
}

func probe(ctx context.Context, address string) (*launcher.Health, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/api/health", http.NoBody)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	var health launcher.Health
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&health) != nil {
		return nil, errors.New("not a Skalet")
	}
	return &health, nil
}

// Run starts Skalet and serves until ctx ends, or until the owner asks it to start again: then it ends with ErrRestart,
// once everything stopped. ready, when given, runs once everything listens.
func Run(ctx context.Context, o Options, ready func(*Server)) error {
	s, claim, err := Prepare(ctx, o)
	if errors.Is(err, errExisting) {
		return nil
	} else if err != nil {
		return err
	}
	defer claim.Release()
	defer s.shutdown(context.WithoutCancel(ctx))
	if err := s.listen(ctx, claim); err != nil {
		return err
	}
	if err := s.openApps(ctx); err != nil {
		return err
	}
	if o.LAN || s.Settings.Get().LAN {
		if err := s.SetLAN(ctx, true); err != nil {
			return err
		}
	}
	s.Activity.Note("skalet", "Skalet", "skalet", "Skalet "+version.Version+" started.")
	line, _ := json.Marshal(Started{version.Version, web.Loopback(s.launcherPort), optional(s.DoorURL()), os.Getpid(),
		string(s.Data)})
	_, _ = fmt.Fprintln(o.Out, string(line))
	if ready != nil {
		ready(s)
	}
	if o.Open {
		openBrowser(ctx, web.Loopback(s.launcherPort)+"/")
	}
	select {
	case <-ctx.Done():
		return nil
	case <-s.restart:
		return ErrRestart
	}
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// listen opens the launcher on loopback: the port asked for, or the next free one when the default is taken.
func (s *Server) listen(ctx context.Context, claim *lock.Claim) error {
	port := s.o.Port
	if !s.o.PortSet {
		port = DefaultPort
	}
	socket, got, err := web.Listen(ctx, "127.0.0.1", port)
	if err != nil && !s.o.PortSet && errors.Is(err, syscall.EADDRINUSE) {
		socket, got, err = web.Listen(ctx, "127.0.0.1", 0)
	}
	if err != nil {
		return fmt.Errorf("the launcher can't listen on 127.0.0.1:%d: %w", port, err)
	}
	s.launcherPort = got
	if err := claim.Record(lock.Owner{PID: os.Getpid(), Port: got, Boot: s.Boot, Skalet: version.Version}); err != nil {
		_ = socket.Close()
		return err
	}
	s.launcher = &http.Server{Handler: s.Launcher, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	go func() { _ = s.launcher.Serve(web.Limit(socket, 64)) }()
	return nil
}

// LauncherPort is the launcher's port.
func (s *Server) LauncherPort() int { return s.launcherPort }

// DoorPort is the door's port while the LAN is on, else 0.
func (s *Server) DoorPort() int { return int(s.doorPort.Load()) }

// DoorURL is the door's address for other devices while the LAN is on, else "".
func (s *Server) DoorURL() string {
	port := s.DoorPort()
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

// OnLAN adds what else turns on and off with the LAN: the apps' lan fronts.
func (s *Server) OnLAN(follow func(ctx context.Context, on bool) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onLAN = append(s.onLAN, follow)
}

// SetLAN opens or closes the door, and everything that follows the LAN switch, one switch at a time.
func (s *Server) SetLAN(ctx context.Context, on bool) error {
	s.lanSwitch.Lock()
	defer s.lanSwitch.Unlock()
	s.mu.Lock()
	followers := append([]func(context.Context, bool) error{}, s.onLAN...)
	var err error
	var closing *http.Server
	var closingSocket net.Listener
	changed := (on && s.door == nil) || (!on && s.door != nil)
	switch {
	case on && s.door == nil:
		err = s.openDoor(ctx)
	case !on && s.door != nil:
		closing, s.door = s.door, nil
		closingSocket, s.doorSocket = s.doorSocket, nil
	}
	s.mu.Unlock()
	if s.Activity != nil && changed && err == nil {
		text := "The network is off: only this device reaches Skalet."
		if on {
			text = "The network is on: guests open apps at " + s.DoorURL() + "."
		}
		s.Activity.Note("skalet", "Skalet", "network", text)
	}
	if closing != nil {
		// Its requests still in flight finish on the port they came by, so the port goes only once they have.
		closeServer(ctx, closing, closingSocket)
		s.doorPort.Store(0)
	}
	if err != nil {
		return err
	}
	for _, follow := range followers {
		if err := follow(ctx, on); err != nil {
			return err
		}
	}
	return nil
}

// openDoor listens on every interface; s.mu is held.
func (s *Server) openDoor(ctx context.Context) error {
	port := s.o.DoorPort // the flag's default is DefaultDoorPort; 0 lets the system choose
	socket, got, err := web.Listen(ctx, web.EveryInterface, port)
	if err != nil {
		return fmt.Errorf("the door can't listen on port %d: %w", port, err)
	}
	s.doorPort.Store(int64(got))
	s.door = &http.Server{Handler: s.Door, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 20 * time.Second,
		IdleTimeout: 5 * time.Second}
	s.doorSocket = web.Limit(socket, 256)
	go func(server *http.Server, socket net.Listener) { _ = server.Serve(socket) }(s.door, s.doorSocket)
	return nil
}

// Hosts are the names the door answers by: its LAN addresses, skalet.local, and loopback.
func (s *Server) Hosts() []string {
	return append([]string{"127.0.0.1", "localhost", "skalet.local"}, lanAddresses()...)
}

func (s *Server) shutdown(ctx context.Context) {
	if s.Runtimes != nil {
		s.Runtimes.Close()
	}
	if s.Spaces != nil {
		s.Spaces.Dispose()
	}
	if s.local != nil {
		s.local.Close()
	}
	if s.Apps != nil {
		s.Apps.Close(ctx)
	}
	s.mu.Lock()
	door, doorSocket := s.door, s.doorSocket
	s.door, s.doorSocket = nil, nil
	s.mu.Unlock()
	if door != nil {
		closeServer(ctx, door, doorSocket)
		s.doorPort.Store(0)
	}
	if s.launcher != nil {
		closeServer(ctx, s.launcher, nil)
	}
}

// closeServer stops server, letting requests in flight finish for a moment, and closes socket, its listener, so its
// port is free once it returns (doorSocket).
func closeServer(ctx context.Context, server *http.Server, socket net.Listener) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if server.Shutdown(ctx) != nil {
		_ = server.Close()
	}
	if socket != nil {
		_ = socket.Close() // closed already when Serve had begun; that second close does nothing
	}
}
