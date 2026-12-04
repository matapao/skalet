package runtimes

import (
	"context"
	"errors"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"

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
	d := Find(runtime)
	if d == nil {
		return nil, errors.New("no runtime " + runtime)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ran = append(s.ran, strings.Join(append([]string{runtime, folder}, args...), " "))
	cmd := exec.CommandContext(ctx, program, args...) // #nosec G204 -- the test's fixture runtime
	cmd.Env = []string{d.folderVar + "=" + folder}
	return cmd, nil
}

func (s *sandbox) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.ran)
}

// Where Skalet runs as its own user, every program of a runtime it starts runs in the task runner's sandbox, in the
// runtime's own folder: its version, its sign-in's status and its sign-in. No installer is offered or started, and a
// program the sandbox won't run is the runtime's problem.
func TestInItsOwnUsersSandboxEveryRuntimeProgramRunsConfined(t *testing.T) {
	h, bin := fakes(t)
	box := &sandbox{}
	h.o.Sandbox = box
	list := h.List(context.Background())
	for _, status := range list {
		if status.Problem != nil || status.Version == nil || status.SignedIn == nil || status.Installable {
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
	var refused *web.Error
	if err := h.Install(context.Background(), ClaudeCode); !errors.As(err, &refused) || refused.Status != http.StatusConflict ||
		!strings.Contains(refused.Message, "outside any sandbox") {
		t.Fatal("an installer started as Skalet's own user:", err)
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
