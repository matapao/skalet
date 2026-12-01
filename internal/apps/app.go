package apps

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"skalet.app/skalet/internal/front"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/web"
)

// The states of an app's service. A static app is always running: Skalet serves its files.
const (
	Stopped  = "stopped"
	Starting = "starting"
	Running  = "running"
	Stopping = "stopping"
	Crashed  = "crashed" // stopped after crashing too often, until the owner starts it again
)

// Timing of a run.
var (
	startTimeout = 60 * time.Second
	stopGrace    = 10 * time.Second
	crashWindow  = 10 * time.Minute
	crashLimit   = 5
	backoff      = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second,
		32 * time.Second, 60 * time.Second}
)

// App is one installed app.
type App struct {
	m        *Manager
	Manifest *manifest.Manifest
	Dir      string         // the installed version's folder
	Ports    map[string]int // each listener's front port
	log      *logFile

	mu       sync.Mutex
	state    string
	problem  string // why it isn't running, when it should be
	proc     *process
	backends map[string]int
	token    string
	ready    chan struct{} // closed once the run starting now is healthy, or failed
	readyErr error
	starting context.CancelFunc // ends the start under way, nil when none is: Stop calls it, and waits for ready
	crashes  []time.Time
	restart  *time.Timer
	fronts   map[string]*front.Front
	frontErr string // why a front couldn't open: its port is taken
}

// ID is the app's id.
func (a *App) ID() string { return a.Manifest.ID }

// Static is the folder a static app's files are in, or "" for a service (front.Target).
func (a *App) Static() string {
	if a.Manifest.Run.Static == nil {
		return ""
	}
	return filepath.Join(a.Dir, filepath.FromSlash(a.Manifest.Run.Static.Root))
}

// State is the app's state now, and why it isn't running when it should be.
func (a *App) State() (string, string) {
	if a.Manifest.Run.Static != nil {
		return Running, ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state, a.problem
}

// Backend starts the service if it isn't running, and says where the listener's backend is (front.Target).
func (a *App) Backend(ctx context.Context, listener string) (string, string, error) {
	if err := a.Ensure(ctx); err != nil {
		return "", "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	port, ok := a.backends[listener]
	if !ok || a.state != Running {
		return "", "", web.Fail(http.StatusServiceUnavailable, a.Manifest.Name+" isn't running.")
	}
	return "127.0.0.1:" + strconv.Itoa(port), a.token, nil
}

// Ensure starts the service if it isn't running, and waits until it is healthy. It doesn't start an app that stopped
// after crashing: only the owner does that (Start).
func (a *App) Ensure(ctx context.Context) error {
	if a.Manifest.Run.Static != nil {
		return nil
	}
	a.mu.Lock()
	switch a.state {
	case Running:
		a.mu.Unlock()
		return nil
	case Crashed:
		a.mu.Unlock()
		return web.Fail(http.StatusServiceUnavailable, a.Manifest.Name+" stopped after crashing. Its owner can start it again in the launcher.")
	case Stopping:
		a.mu.Unlock()
		return web.Fail(http.StatusServiceUnavailable, a.Manifest.Name+" is stopping.")
	case Stopped:
		a.launch(context.WithoutCancel(ctx)) // the run outlives the request that started it
	}
	ready := a.ready
	a.mu.Unlock()
	select {
	case <-ready:
	case <-ctx.Done():
		return web.Fail(http.StatusServiceUnavailable, a.Manifest.Name+" is still starting.")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.readyErr != nil {
		return web.Fail(http.StatusServiceUnavailable, a.readyErr.Error())
	}
	return nil
}

// Start is the owner's start: it also starts an app that stopped after crashing.
func (a *App) Start(ctx context.Context) error {
	a.mu.Lock()
	if a.state == Crashed {
		a.state, a.crashes, a.problem = Stopped, nil, ""
	}
	a.mu.Unlock()
	return a.Ensure(ctx)
}

// launch starts a run; a.mu is held. Its start ends early when Stop cancels it.
func (a *App) launch(ctx context.Context) {
	if a.restart != nil {
		a.restart.Stop()
		a.restart = nil
	}
	ready := make(chan struct{})
	start, cancel := context.WithCancel(ctx)
	a.ready, a.readyErr, a.state, a.problem, a.starting = ready, nil, Starting, "", cancel
	go a.run(ctx, start, cancel, ready)
}

func (a *App) run(ctx, start context.Context, cancel context.CancelFunc, ready chan struct{}) {
	proc, err := a.spawn(start)
	cancel()
	a.mu.Lock()
	if err != nil {
		a.failed(ctx, err, ready)
		a.mu.Unlock()
		return
	}
	if a.state != Starting { // stopped as it became healthy: it ends here, before Stop goes on
		a.mu.Unlock()
		proc.stop(stopGrace)
		a.mu.Lock()
		a.failed(ctx, a.stoppedStarting(), ready)
		a.mu.Unlock()
		return
	}
	a.starting, a.state = nil, Running
	close(ready)
	a.mu.Unlock()
	<-proc.done
	a.exited(ctx, proc)
}

// failed ends a start that came to nothing: a crash, unless Stop ended it. a.mu is held, and its caller releases it.
func (a *App) failed(ctx context.Context, err error, ready chan struct{}) {
	a.starting, a.readyErr = nil, err
	a.proc, a.backends = nil, nil
	if a.state == Starting {
		a.crashedLocked(ctx, err.Error())
	}
	close(ready)
}

func (a *App) stoppedStarting() error {
	return fmt.Errorf("%s was stopped as it started", a.Manifest.Name)
}

// spawn starts the service's process and waits until every listener answers.
func (a *App) spawn(ctx context.Context) (*process, error) {
	choice, err := a.Manifest.Choose(a.m.device(ctx))
	if err != nil {
		return nil, err
	}
	program, args := filepath.Join(a.Dir, filepath.FromSlash(choice.Program)), choice.Way.Args
	extra := map[string]string{}
	if choice.Way.Node != nil {
		node, _ := a.m.findNode(ctx)
		program = node.Program
		args = append([]string{filepath.Join(a.Dir, filepath.FromSlash(choice.Way.Node.Entry))}, args...)
		for _, pair := range node.Env() {
			name, value, _ := cutPair(pair)
			extra[name] = value
		}
	} else if err := os.Chmod(program, 0o700); err != nil { // #nosec G302 G703 -- the app's own program, a path its manifest names in its package
		return nil, err
	}
	backends := map[string]int{}
	for _, name := range a.Manifest.ListenerNames() {
		port, err := freePort(ctx)
		if err != nil {
			return nil, err
		}
		backends[name] = port
	}
	token := randomToken()
	if a.m.o.Env != nil {
		maps.Copy(extra, a.m.o.Env(a))
	}
	if ctx.Err() != nil {
		return nil, a.stoppedStarting()
	}
	a.log.note("starting %s %s", a.Manifest.ID, a.Manifest.Version)
	proc, err := spawn(ctx, program, args, a.Dir, a.environment(ctx, backends, token, extra), a.log)
	if err != nil {
		return nil, fmt.Errorf("%s could not start: %w", a.Manifest.Name, err)
	}
	a.mu.Lock()
	a.proc, a.backends, a.token = proc, backends, token
	a.mu.Unlock()
	if err := a.healthy(ctx, proc, backends); err != nil {
		proc.stop(stopGrace)
		return nil, err
	}
	a.log.note("running, process %d", proc.cmd.Process.Pid)
	a.m.note(a.Manifest.ID, a.Manifest.Name, "started", "Started.")
	return proc, nil
}

// healthy waits until every listener answers: its health path with a 2xx, or a connection.
func (a *App) healthy(ctx context.Context, proc *process, backends map[string]int) error {
	deadline := time.Now().Add(startTimeout)
	client := &http.Client{Timeout: time.Second}
	for name, port := range backends {
		address := "127.0.0.1:" + strconv.Itoa(port)
		for {
			if proc.exited() {
				return fmt.Errorf("%s ended before it was ready: %w", a.Manifest.Name, proc.err)
			}
			if a.answers(ctx, client, address, a.Manifest.Listeners[name].Health) {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("%s's listener %s didn't answer within %s", a.Manifest.Name, name, startTimeout)
			}
			select {
			case <-ctx.Done():
				return a.stoppedStarting()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return nil
}

func (a *App) answers(ctx context.Context, client *http.Client, address, health string) bool {
	if health == "" {
		conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", address)
		if err == nil {
			_ = conn.Close()
		}
		return err == nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+health, http.NoBody)
	if err != nil {
		return false
	}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	_ = response.Body.Close()
	return response.StatusCode >= 200 && response.StatusCode < 300
}

// exited follows a process that ended: stopped by the owner, or a crash, restarted after a while.
func (a *App) exited(ctx context.Context, proc *process) {
	ended := false
	defer func() {
		if ended { // what the app said of itself ends with it; after a.mu, as the manager's lock is taken alone
			a.m.SetStatus(a.Manifest.ID, Status{})
		}
	}()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.proc != proc {
		return
	}
	ended = true
	a.proc, a.backends = nil, nil
	if a.state == Stopping {
		a.state = Stopped // Stop notes it
		return
	}
	a.log.note("ended: %v", proc.err)
	a.crashedLocked(ctx, fmt.Sprintf("%s ended unexpectedly", a.Manifest.Name))
}

// crashedLocked counts a crash, and restarts the service after its backoff, or stops it after too many.
func (a *App) crashedLocked(ctx context.Context, why string) {
	now := time.Now()
	recent := a.crashes[:0]
	for _, at := range a.crashes {
		if now.Sub(at) < crashWindow {
			recent = append(recent, at)
		}
	}
	recent = append(recent, now)
	a.crashes = recent
	if len(a.crashes) >= crashLimit {
		a.state, a.problem = Crashed, fmt.Sprintf("%s; stopped after %d crashes in %s", why, len(a.crashes), crashWindow)
		a.log.note("%s", a.problem)
		a.m.note(a.Manifest.ID, a.Manifest.Name, "crashed", a.problem+".")
		return
	}
	delay := backoff[min(len(a.crashes)-1, len(backoff)-1)]
	a.state, a.problem = Stopped, fmt.Sprintf("%s; restarting in %s", why, delay)
	a.m.note(a.Manifest.ID, a.Manifest.Name, "crashed", a.problem+".")
	a.restart = time.AfterFunc(delay, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.state == Stopped && a.restart != nil {
			a.restart = nil
			a.launch(ctx)
		}
	})
}

// Stop ends the service: its stdin closes, its process group gets SIGTERM, then SIGKILL after the grace. A start under
// way ends first, and what it started with it: once Stop returns, nothing of the app runs.
func (a *App) Stop(context.Context) error {
	a.mu.Lock()
	if a.restart != nil {
		a.restart.Stop()
		a.restart = nil
	}
	if cancel := a.starting; cancel != nil {
		if a.state == Starting {
			a.state = Stopping
		}
		ready := a.ready
		a.mu.Unlock()
		cancel()
		<-ready
		a.mu.Lock()
	}
	proc := a.proc
	if proc == nil {
		if a.state != Crashed {
			a.state, a.problem = Stopped, ""
		}
		a.mu.Unlock()
		return nil
	}
	a.state = Stopping
	a.mu.Unlock()
	proc.stop(stopGrace)
	a.mu.Lock()
	if a.proc == proc { // the run never got as far as following its process
		a.proc, a.backends = nil, nil
	}
	if a.state == Stopping {
		a.state = Stopped
	}
	a.mu.Unlock()
	a.log.note("stopped")
	a.m.note(a.Manifest.ID, a.Manifest.Name, "stopped", "Stopped.")
	return nil
}

func freePort(ctx context.Context) (int, error) {
	socket, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = socket.Close() }()
	address, ok := socket.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("no free port")
	}
	return address.Port, nil
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func cutPair(pair string) (string, string, bool) {
	for i := range pair {
		if pair[i] == '=' {
			return pair[:i], pair[i+1:], true
		}
	}
	return pair, "", false
}
