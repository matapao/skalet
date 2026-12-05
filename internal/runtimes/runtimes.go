package runtimes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/files"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/web"
)

// statusTime is how long a status checked stays good: opening the launcher twice runs the runtimes' programs once.
const statusTime = 3 * time.Second

// Options are what the runtimes' drivers need of Skalet.
type Options struct {
	Account paths.Account
	// Note records what happened, for the launcher's sessions: kind is signed-in or sign-in-failed.
	Note func(kind, text string)
	// Sandbox is the task runner's (internal/tasksandbox), once it verified its isolation: every program of a runtime
	// Skalet starts (its version, its sign-in's status, its sign-in) runs in it, in the runtime's own folder. Without
	// one, Skalet starts none: each runtime's status says it can't run here, and why (NoSandbox), and no sign-in starts.
	Sandbox Sandbox
	// NoSandbox is why there is no Sandbox, as the task runner's check of its isolation said.
	NoSandbox string
}

// Sandbox starts a runtime's programs confined to the runtime's own folder.
type Sandbox interface {
	// Program is the program a runtime's place names, as the sandbox would run it, or why it won't.
	Program(candidate string) (string, error)
	// Errand is a runtime's program with args, confined to its folder, not yet started.
	Errand(ctx context.Context, runtime, program, folder string, args []string) (*exec.Cmd, error)
}

// Runtimes are the drivers at work: the statuses checked and the sign-ins under way.
type Runtimes struct {
	o    Options
	bins []string // systemBins, but in tests
	home func() string

	mu       sync.Mutex
	checking map[string]*sync.Mutex // one check at a time for each runtime
	checked  map[string]checked
	signIns  map[string]*signIn // the last sign-in of each runtime, under way or ended
}

type checked struct {
	at     time.Time
	status Status
}

// New makes the drivers ready to work.
func New(o Options) *Runtimes {
	h := &Runtimes{o: o, bins: systemBins, checking: map[string]*sync.Mutex{}, checked: map[string]checked{},
		signIns: map[string]*signIn{}}
	h.home = func() string {
		home, _ := os.UserHomeDir()
		return home
	}
	for _, d := range Drivers {
		h.checking[d.ID] = &sync.Mutex{}
	}
	return h
}

// Status is what the launcher shows of one runtime. It never carries a credential: only where the program is, whether
// the owner is signed in, and the page and code of a sign-in under way.
type Status struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Program   *string     `json:"program"`
	Chosen    bool        `json:"chosen"` // the owner showed Skalet where it is
	Version   *string     `json:"version"`
	SignedIn  *bool       `json:"signedIn"` // null: not known
	Problem   *string     `json:"problem"`
	Install   string      `json:"install"`
	Sandboxed bool        `json:"sandboxed"` // its programs run here, in the sandbox; without it, none, and Problem says why
	Elsewhere bool        `json:"elsewhere"` // it can sign in from another device
	SignIn    *SignInView `json:"signIn"`
}

// List is every runtime's status, each checked at most every statusTime.
func (h *Runtimes) List(ctx context.Context) []Status {
	list := make([]Status, len(Drivers))
	var wait sync.WaitGroup
	for i, d := range Drivers {
		wait.Go(func() { list[i] = h.Status(ctx, d) })
	}
	wait.Wait()
	return list
}

// Status is one runtime's status, checked at most every statusTime, with its sign-in as it is now.
func (h *Runtimes) Status(ctx context.Context, d *Driver) Status {
	lock := h.checking[d.ID]
	lock.Lock()
	h.mu.Lock()
	last, ok := h.checked[d.ID]
	h.mu.Unlock()
	if !ok || time.Since(last.at) > statusTime {
		// Others may wait for this check: a request that goes away doesn't end it, its errands' own time does.
		last = checked{at: time.Now(), status: h.check(context.WithoutCancel(ctx), d)}
		h.mu.Lock()
		h.checked[d.ID] = last
		h.mu.Unlock()
	}
	lock.Unlock()
	status := last.status
	status.SignIn = h.signInView(d)
	return status
}

// Known is whether the owner is signed in to a runtime, as last checked, without checking: nil when not known.
func (h *Runtimes) Known(id string) *bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.checked[id].status.SignedIn
}

func (h *Runtimes) forget(d *Driver) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.checked, d.ID)
}

// check finds a runtime's program, asks its version, and asks it whether the owner is signed in, each in the sandbox;
// without one, it says why the runtime can't run here, and runs nothing.
func (h *Runtimes) check(ctx context.Context, d *Driver) Status {
	status := Status{ID: d.ID, Name: d.Name, Install: d.Install, Elsewhere: d.elsewhere != nil}
	problem := func(text string) Status {
		status.Problem = &text
		return status
	}
	box, err := h.sandbox(d)
	if err != nil {
		return problem(err.Error())
	}
	status.Sandboxed = true
	folder, err := h.prepare(d)
	if err != nil {
		return problem(err.Error())
	}
	program, chosen := h.find(d)
	if program == "" {
		return problem(d.Name + " isn't on this device.")
	}
	status.Program, status.Chosen = &program, chosen
	if _, err := box.Program(program); err != nil {
		return problem(err.Error() + ".")
	}
	version, err := versionOf(ctx, box, d, program, folder)
	if err != nil {
		return problem(err.Error() + ".")
	}
	status.Version = &version
	out, err := errand(ctx, box, d, program, folder, d.status...)
	status.SignedIn = d.signedIn(out, err)
	return status
}

// sandbox is the sandbox a runtime's programs run in, or why there is none, which refuses them: Skalet starts no
// program of a runtime outside it.
func (h *Runtimes) sandbox(d *Driver) (Sandbox, error) {
	if h.o.Sandbox == nil {
		return nil, web.Fail(http.StatusServiceUnavailable, d.Name+" can't run here: "+
			strings.TrimSuffix(h.o.NoSandbox, ".")+".")
	}
	return h.o.Sandbox, nil
}

// versionOf is the first line of what a program says when asked its version, if it says it is the driver's runtime.
func versionOf(ctx context.Context, box Sandbox, d *Driver, program, folder string) (string, error) {
	out, err := errand(ctx, box, d, program, folder, "--version")
	if err != nil || !d.version.Match(out) {
		return "", fmt.Errorf("%s isn't %s: it didn't say so when asked its version", program, d.Name)
	}
	first, _, _ := bytes.Cut(bytes.TrimSpace(out), []byte("\n"))
	return string(bytes.TrimSpace(first)), nil
}

// Folder is a runtime's own folder in the account folder, ready as it needs it: where it keeps its own sign-in.
func (h *Runtimes) Folder(id string) (string, error) {
	d := Find(id)
	if d == nil {
		return "", fmt.Errorf("unknown runtime %q", id)
	}
	return h.prepare(d)
}

// Folders are the runtimes' own folders in the account folder, by id, as they are (Folder makes one ready): where the
// sessions on their own sign-in keep what they wrote, which a removed folder's sessions take with them.
func (h *Runtimes) Folders() map[string]string {
	folders := map[string]string{}
	for _, d := range Drivers {
		folders[d.ID] = d.folder(h.o.Account)
	}
	return folders
}

// prepare makes a runtime's folder in the account folder, private to this user, as the runtime needs it.
func (h *Runtimes) prepare(d *Driver) (string, error) {
	folder := d.folder(h.o.Account)
	if err := paths.Private(folder); err != nil {
		return "", err
	}
	return folder, d.ready(folder)
}

// chosen is where the owner showed Skalet a driver's program, kept by its full path.
func (h *Runtimes) chosen(d *Driver) string {
	data, err := os.ReadFile(h.o.Account.Programs())
	if err != nil {
		return ""
	}
	var programs map[string]any
	if json.Unmarshal(data, &programs) != nil {
		return ""
	}
	if at, ok := programs[d.Program].(string); ok && filepath.IsAbs(at) {
		return at
	}
	return ""
}

// Choose keeps where the owner showed Skalet a runtime's program, once it says it is that runtime; "" forgets it.
func (h *Runtimes) Choose(ctx context.Context, d *Driver, program string) (Status, error) {
	if program != "" {
		box, err := h.sandbox(d)
		if err != nil {
			return Status{}, err
		}
		if !filepath.IsAbs(program) || !isFile(program) {
			return Status{}, web.Fail(http.StatusBadRequest, "That isn't a program: show Skalet "+d.Name+" itself, by its full path.")
		}
		folder, err := h.prepare(d)
		if err != nil {
			return Status{}, err
		}
		if _, err := versionOf(ctx, box, d, program, folder); err != nil {
			return Status{}, web.Fail(http.StatusBadRequest, err.Error()+".")
		}
	}
	if err := h.saveChoice(d, program); err != nil {
		return Status{}, err
	}
	return h.Status(ctx, d), nil
}

func (h *Runtimes) saveChoice(d *Driver, program string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	programs := map[string]string{}
	if data, err := os.ReadFile(h.o.Account.Programs()); err == nil {
		_ = json.Unmarshal(data, &programs)
	}
	if program == "" {
		delete(programs, d.Program)
	} else {
		programs[d.Program] = program
	}
	if err := files.WriteJSON(h.o.Account.Programs(), programs); err != nil {
		return err
	}
	delete(h.checked, d.ID)
	return nil
}

func (h *Runtimes) note(kind, text string) {
	if h.o.Note != nil {
		h.o.Note(kind, text)
	}
}
