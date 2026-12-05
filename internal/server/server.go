// Package server is one running Skalet: it claims the data folder, opens the launcher on loopback, the apps and the
// parts its build carries (Part), prints its start-up line, and shuts all of it down in order.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"sync"
	"syscall"
	"time"

	"skalet.app/skalet/internal/activity"
	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/held"
	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/lock"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/runtimes"
	"skalet.app/skalet/internal/settings"
	"skalet.app/skalet/internal/spaces"
	"skalet.app/skalet/internal/tasksandbox"
	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/internal/web"
)

// DefaultPort is the launcher's port, or the next free one.
const DefaultPort = 4100

// turnsAtOnce bounds the turns running together, each a runtime's process tree on this computer, and its memory: as
// many as a person follows at once (turns that answer another's ask run in the asking turn's slot).
const turnsAtOnce = 4

// Options are the command's flags.
type Options struct {
	Data    string // --data; SKALET_DATA or ~/.skalet otherwise
	Port    int    // --port; the default, or the next free port when it is taken and PortSet is false
	PortSet bool
	Open    func(context.Context, string) error // --open authorizes the browser using the invoking OS account.
	Out     io.Writer
	// Owner asks the owner's surfaces for the owner's token, whose hash skalet system install left: Skalet doesn't start
	// without it.
	Owner *owner.Gate
	// TaskHome is the home of Skalet's own user, as serve verified it against the OS: the task runner checks its
	// isolation there (internal/tasksandbox).
	TaskHome string
	// executeTask stands in for the native task runner, as tests give it one: it must supply a separate filesystem and
	// process tree before forwarding a native operation. With neither, turns are refused (taskIsolationRequired).
	executeTask func(*Server, context.Context, string, string, []byte, http.Header) (*http.Response, error)
	// Parts are the parts this Skalet runs, with their flags read: this build's (Parts) when none are given.
	Parts []*Part
}

// Started is the start-up line (schemas/start.schema.json), with what the parts add to it.
type Started struct {
	Skalet   string `json:"skalet"`
	Launcher string `json:"launcher"`
	PID      int    `json:"pid"`
	Data     string `json:"data"`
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
	turnSlots   chan struct{}
	workspaceMu sync.Mutex
	o           Options
	Data        paths.Data
	Account     paths.Account
	Boot        string
	Browsers    *owner.Browsers
	Connectors  *gateway.Store
	Door        *appdoor.Gate
	// Held are the connector calls kept for the person (held_calls.go); nil when they could not be read, and then no
	// call is held, so none is sent.
	Held     *held.Store
	Settings *settings.Store
	Launcher *launcher.Launcher
	Apps     *apps.Manager
	Spaces   *spaces.Kernel
	Activity *activity.Store
	// Runtimes are the drivers of the agent runtimes on this device: Claude Code and Codex.
	Runtimes *runtimes.Runtimes
	// Measured by this service under its verified OS identity. Never read a previous run's report.
	taskCheck  *tasksandbox.Report
	taskRunner *tasksandbox.Runner
	// parts are the parts this Skalet runs.
	parts []*Part
	// owner are the owner's tools, which only Skalet's engine is given.
	owner     *ownerTools
	models    modelRoutes
	resources resourceSet
	// questions are connections' questions waiting for the caller's answer (connectors_ask.go).
	questions questionBook
	// heldSends are the approved held calls on their way (held_calls.go), which shutdown waits for.
	heldSends heldSends
	// restart is the owner's request to start again from Skalet's program (Restart), which ends Run.
	restart chan struct{}

	launcherPort int
	launcher     *http.Server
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
	s := &Server{turnSlots: make(chan struct{}, turnsAtOnce), o: o, Data: paths.Data(dataDir), Account: paths.Account(accountDir), Boot: lock.NewBoot(),
		restart: make(chan struct{}, 1), parts: o.Parts}
	if s.parts == nil {
		s.parts = Parts()
	}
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
	if s.Door, err = appdoor.Open(s.Data.State("door.json")); err != nil {
		claim.Release()
		return nil, nil, err
	}
	if s.Connectors, err = gateway.Open(s.Account, gateway.TransportRequest); err != nil {
		claim.Release()
		return nil, nil, err
	}
	s.Activity = activity.Open(s.Data.State("activity.json"))
	if s.Held, err = held.Open(s.Data.State("held")); err != nil {
		s.Held = nil
		s.Activity.Note("skalet", "Skalet", "held", "Calls held for you are unavailable: "+err.Error()+".")
	}
	s.owner = &ownerTools{s: s}
	if o.executeTask == nil {
		var report tasksandbox.Report
		s.taskRunner, report = tasksandbox.Open(ctx, o.TaskHome)
		s.taskCheck = &report
	}
	var sandbox runtimes.Sandbox // the task runner's, where its isolation is verified
	if s.taskRunner != nil {
		sandbox = s.taskRunner
	}
	s.Runtimes = runtimes.New(runtimes.Options{Account: s.Account, Sandbox: sandbox, NoSandbox: s.isolationProblem(),
		Note: func(kind, text string) { s.Activity.Note("runtimes", "Runtimes", kind, text) }})
	if s.Browsers, err = owner.BrowserStore(s.Data.State("browsers.json"), o.Owner); err != nil {
		claim.Release()
		return nil, nil, err
	}
	s.Launcher = launcher.New(launcher.Options{Boot: s.Boot, Port: func() int { return s.launcherPort },
		Settings: s.Settings, Status: s.partsStatus, Changed: s.partsChanged, Owner: o.Owner, Browsers: s.Browsers,
		Restart: s.Restart})
	for _, p := range s.parts {
		if p.prepare != nil {
			if err := p.prepare(s); err != nil {
				claim.Release()
				return nil, nil, err
			}
		}
	}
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
	if o.Open != nil {
		if err := o.Open(ctx, address); err != nil {
			return err
		}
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
	if err := s.openParts(ctx); err != nil {
		return err
	}
	s.Activity.Note("skalet", "Skalet", "skalet", "Skalet "+version.Version+" started.")
	_, _ = fmt.Fprintln(o.Out, string(s.startLine()))
	if ready != nil {
		ready(s)
	}
	if o.Open != nil {
		// A browser that could not be opened ends nothing: Skalet serves on, and says so where the owner looks.
		if err := o.Open(ctx, web.Loopback(s.launcherPort)); err != nil {
			s.Activity.Note("skalet", "Skalet", "skalet", "The browser could not be opened: "+err.Error()+".")
		}
	}
	select {
	case <-ctx.Done():
		return nil
	case <-s.restart:
		return ErrRestart
	}
}

// startLine is the start-up line: Skalet's own fields, and the parts'.
func (s *Server) startLine() []byte {
	own, _ := json.Marshal(Started{version.Version, web.Loopback(s.launcherPort), os.Getpid(), string(s.Data)})
	line := map[string]any{}
	_ = json.Unmarshal(own, &line)
	s.each(func(p *Part) {
		if p.started != nil {
			added := map[string]any{}
			p.started(added)
			maps.Copy(line, added)
		}
	})
	data, _ := json.Marshal(line)
	return data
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

func (s *Server) shutdown(ctx context.Context) {
	if s.Connectors != nil {
		s.Connectors.Close()
	}
	s.heldSends.stop() // what the gateway cut is recorded, and no approval sends from now on
	if s.Door != nil {
		s.Door.Close()
	}
	if s.Runtimes != nil {
		s.Runtimes.Close()
	}
	if s.Spaces != nil {
		s.Spaces.Dispose()
	}
	if s.Apps != nil {
		s.Apps.Close(ctx)
	}
	s.closeParts(ctx)
	if s.launcher != nil {
		closeServer(ctx, s.launcher, nil)
	}
}

// closeServer stops server, letting requests in flight finish for a moment, and closes socket, its listener, so its
// port is free once it returns: a Shutdown that ran before Serve's goroutine began leaves the listener to that
// goroutine, which would free the port only later.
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
