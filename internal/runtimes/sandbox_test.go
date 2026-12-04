package runtimes

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/web"
)

// sandbox runs a runtime's program with its folder alone, and keeps what it was asked to run.
type sandbox struct {
	refuse string // a program it won't run
	mu     sync.Mutex
	ran    []string
}

func (s *sandbox) Program(candidate string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if candidate == s.refuse {
		return "", errors.New("a standalone runtime executable is required")
	}
	return candidate, nil
}

func (s *sandbox) Errand(ctx context.Context, runtime, program, folder string, args []string) (*exec.Cmd, error) {
	variable := map[string]string{"claude-code": "CLAUDE_CONFIG_DIR", "codex": "CODEX_HOME"}[runtime]
	if variable == "" {
		return nil, errors.New("no runtime " + runtime)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ran = append(s.ran, strings.Join(append([]string{runtime, folder}, args...), " "))
	cmd := exec.CommandContext(ctx, program, args...) // #nosec G204 -- the test's fixture runtime
	cmd.Env = []string{variable + "=" + folder}
	return cmd, nil
}

func (s *sandbox) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.ran)
}

// Every program of a runtime Skalet starts runs in the task runner's sandbox, in the runtime's own folder: its version,
// its sign-in's status and its sign-in. A program the sandbox won't run is the runtime's problem.
func TestEveryRuntimeProgramRunsInTheSandbox(t *testing.T) {
	h, bin := fakes(t)
	box := &sandbox{}
	h.o.Sandbox = box
	list := h.List(context.Background())
	for _, status := range list {
		if status.Problem != nil || status.Version == nil || status.SignedIn == nil || !status.Sandboxed {
			t.Fatalf("%+v %v", status, status.Problem)
		}
	}
	claude, codex := h.o.Account.Claude(), h.o.Account.Codex()
	for _, want := range []string{"claude-code " + claude + " --version", "claude-code " + claude + " auth status --json",
		"codex " + codex + " --version", "codex " + codex + " login status"} {
		if !slices.Contains(box.asked(), want) {
			t.Errorf("the sandbox wasn't asked to run %q: %q", want, box.asked())
		}
	}
	if _, err := h.SignIn(context.Background(), Codex, true); err != nil {
		t.Fatal(err)
	}
	write(t, codex+"/approved", "")
	if status := until(t, h, Codex, done); status.SignedIn == nil || !*status.SignedIn ||
		!slices.Contains(box.asked(), "codex "+codex+" login --device-auth") {
		t.Fatalf("%+v %q", status, box.asked())
	}
	box.mu.Lock()
	box.refuse = bin + "/claude"
	box.mu.Unlock()
	h.forget(ClaudeCode)
	if status := h.Status(context.Background(), ClaudeCode); status.Problem == nil ||
		*status.Problem != "a standalone runtime executable is required." || status.Version != nil {
		t.Fatalf("%+v", status)
	}
	if folder, err := h.Folder(ClaudeCode.ID); err != nil || folder != claude {
		t.Fatal(folder, err)
	}
	if _, err := h.Folder("other"); err == nil {
		t.Fatal("a folder for a runtime Skalet doesn't know")
	}
}

// Without the sandbox, Skalet runs no program of a runtime: each runtime's status says it can't run here, with what the
// task runner said is missing, and a sign-in or a program shown is refused, with the same. Nothing is looked for, and
// no runtime's folder is made.
func TestWithoutTheSandboxNoRuntimeProgramRuns(t *testing.T) {
	_, bin := fakes(t)
	account := paths.Account(filepath.Join(t.TempDir(), "account"))
	if err := paths.Private(string(account)); err != nil {
		t.Fatal(err)
	}
	h := New(Options{Account: account, NoSandbox: "macOS Seatbelt could not verify task isolation. A sibling was read."})
	t.Cleanup(h.Close)
	for _, status := range h.List(context.Background()) {
		want := status.Name + " can't run here: macOS Seatbelt could not verify task isolation. A sibling was read."
		if status.Problem == nil || *status.Problem != want || status.Sandboxed || status.Program != nil ||
			status.Version != nil || status.SignedIn != nil {
			t.Fatalf("%+v %v", status, status.Problem)
		}
	}
	refused := func(err error, d *Driver) {
		t.Helper()
		failure, ok := errors.AsType[*web.Error](err)
		if !ok || failure.Status != http.StatusServiceUnavailable || !strings.HasPrefix(failure.Message, d.Name+" can't run here: ") {
			t.Fatal("not refused for want of the sandbox:", err)
		}
	}
	for _, d := range Drivers {
		_, err := h.SignIn(context.Background(), d, false)
		refused(err, d)
	}
	_, err := h.Choose(context.Background(), ClaudeCode, filepath.Join(bin, "claude"))
	refused(err, ClaudeCode)
	if h.signInView(Codex) != nil {
		t.Fatal("a sign-in started")
	}
	for _, folder := range []string{account.Claude(), account.Codex(), account.Programs()} {
		if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
			t.Fatal("made for a runtime that can't run here:", folder, err)
		}
	}
}
