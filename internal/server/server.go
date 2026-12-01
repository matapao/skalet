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
	"syscall"
	"time"

	"skalet.app/skalet/internal/activity"
	"skalet.app/skalet/internal/apps"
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

// DefaultPort is the launcher's port, or the next free one.
const DefaultPort = 4100

// Options are the command's flags.
type Options struct {
	Data    string // --data; SKALET_DATA or ~/.skalet otherwise
	Port    int    // --port; the default, or the next free port when it is taken and PortSet is false
	PortSet bool
	Open    bool // --open: the launcher in a browser
	Out     io.Writer
	// Owner asks the owner's surfaces for the owner's token: set while Skalet runs as its own user, nil as the person.
	Owner *owner.Gate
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
	o        Options
	Data     paths.Data
	Account  paths.Account
	Boot     string
	Settings *settings.Store
	Launcher *launcher.Launcher
	Apps     *apps.Manager
	Spaces   *spaces.Kernel
	local    *spaces.Local
	Activity *activity.Store
	// Runtimes are the drivers of the agent runtimes on this device: Claude Code and Codex.
	Runtimes *runtimes.Runtimes
	// parts are the parts this Skalet runs.
	parts []*Part
	// owner are the owner's tools, which only Skalet's engine is given.
	owner *ownerTools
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
	s := &Server{o: o, Data: paths.Data(dataDir), Account: paths.Account(accountDir), Boot: lock.NewBoot(),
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
	s.Activity = activity.Open(s.Data.State("activity.json"))
	s.owner = &ownerTools{s: s, token: newTurn() + newTurn() + newTurn() + newTurn()}
	s.Runtimes = runtimes.New(runtimes.Options{Account: s.Account, Node: node,
		Note: func(kind, text string) { s.Activity.Note("runtimes", "Runtimes", kind, text) }})
	s.Launcher = launcher.New(launcher.Options{Boot: s.Boot, Port: func() int { return s.launcherPort },
		Settings: s.Settings, Status: s.partsStatus, Changed: s.partsChanged, Busy: s.busy, Owner: o.Owner,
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
	if err := s.openParts(ctx); err != nil {
		return err
	}
	s.Activity.Note("skalet", "Skalet", "skalet", "Skalet "+version.Version+" started.")
	_, _ = fmt.Fprintln(o.Out, string(s.startLine()))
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
