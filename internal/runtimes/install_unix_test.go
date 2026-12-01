//go:build !windows

package runtimes

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"skalet.app/skalet/internal/web"
)

// missing are the fakes with no Claude Code yet, whose installer is script, run by the system's sh: the maker's
// command's stand-in, which never reaches the network.
func missing(t *testing.T, script string) (*Runtimes, string) {
	t.Helper()
	h, bin := fakes(t)
	if err := os.Remove(filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	h.installer = func(*Driver) ([]string, error) { return []string{"/bin/sh", "-c", script}, nil }
	return h, bin
}

// gate is a pipe a fake installer waits on (cat "$GATE"), until the test opens it and closes it again.
func gate(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gate")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func open(t *testing.T, path string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY, 0) // #nosec G304 -- the test's own pipe
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}

// ended waits for the last install of d to end, as its own limit allows, and gives the status after it.
func ended(t *testing.T, h *Runtimes, d *Driver) Status {
	t.Helper()
	h.mu.Lock()
	i := h.installs[d.ID]
	h.mu.Unlock()
	if i == nil {
		t.Fatal("no install of", d.Name)
	}
	select {
	case <-i.finished:
	case <-time.After(20 * time.Second):
		t.Fatal("the install of", d.Name, "never ended")
	}
	return h.Status(context.Background(), d)
}

// refusal is the status and the message an API error answers with; 0 and "" for anything else, nil included.
func refusal(err error) (int, string) {
	if failure, ok := errors.AsType[*web.Error](err); ok && failure != nil {
		return failure.Status, failure.Message
	}
	return 0, ""
}

func TestAnInstallRunsTheMakersInstallerAndFindsWhatItPut(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-not-for-an-installer")
	t.Setenv("SKALET_DATA", "/not/for/an/installer")
	// The fake puts Claude Code where Anthropic's installer does, says what it was given, and draws progress as a
	// terminal would.
	h, bin := missing(t, `env > "$HOME/env.txt"; printf 'Installing\n 40%%\r100%%\n'; mkdir -p "$HOME/.local/bin"; cp "$HOME/claude.fake" "$HOME/.local/bin/claude"; echo "Claude Code installed."`)
	home := filepath.Dir(filepath.Dir(bin))
	write(t, filepath.Join(home, "claude.fake"), fakeClaude)
	kinds := noted(h)
	if status := h.Status(context.Background(), ClaudeCode); status.Program != nil || !status.Installable ||
		status.Maker != "Anthropic" || status.InstallRun != nil {
		t.Fatalf("before: %+v", status)
	}
	if err := h.Install(context.Background(), ClaudeCode); err != nil {
		t.Fatal(err)
	}
	status := ended(t, h, ClaudeCode)
	if status.InstallRun.State != done || status.InstallRun.Error != nil ||
		status.InstallRun.Said != "Installing\n100%\nClaude Code installed." {
		t.Fatalf("%+v %q", status.InstallRun, status.InstallRun.Said)
	}
	if status.Program == nil || *status.Program != filepath.Join(bin, "claude") || status.Version == nil {
		t.Fatalf("not found where its installer put it: %+v", status)
	}
	if kinds() != "installed" {
		t.Fatal(kinds())
	}
	env, err := os.ReadFile(filepath.Join(home, "env.txt")) // #nosec G304 -- the test's own home
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(env)), "\n") {
		name, _, _ := strings.Cut(line, "=")
		if strings.HasPrefix(name, "SKALET_") || name == "ANTHROPIC_API_KEY" || name == "CLAUDE_CONFIG_DIR" {
			t.Errorf("the installer got %s", name)
		}
	}
	if !strings.Contains(string(env), "HOME="+home+"\n") || !strings.Contains(string(env), "PATH="+unixPath+"\n") {
		t.Fatalf("%s", env)
	}
}

func TestOneInstallAtATime(t *testing.T) {
	pipe := gate(t)
	h, _ := missing(t, "")
	// The gate's name reaches the fake through its own script, not through the installer's environment; Codex's
	// installer ends at once, and Codex is already where the fakes are.
	h.installer = func(d *Driver) ([]string, error) {
		if d == Codex {
			return []string{"/bin/sh", "-c", "true"}, nil
		}
		return []string{"/bin/sh", "-c", `echo waiting; cat "` + pipe + `" > /dev/null; echo "curl: (6) Could not resolve host: claude.ai" >&2; exit 6`}, nil
	}
	if err := h.Install(context.Background(), ClaudeCode); err != nil {
		t.Fatal(err)
	}
	if status := h.Status(context.Background(), ClaudeCode); status.InstallRun == nil || status.InstallRun.State != running {
		t.Fatalf("%+v", status.InstallRun)
	}
	if status, message := refusal(h.Install(context.Background(), ClaudeCode)); status != http.StatusConflict ||
		message != "Claude Code is being installed already." {
		t.Fatal("a second install while one runs:", status, message)
	}
	if err := h.Install(context.Background(), Codex); err != nil {
		t.Fatal("another runtime's install waits for none:", err)
	}
	if status := ended(t, h, Codex); status.InstallRun.State != done || status.Program == nil {
		t.Fatalf("%+v", status.InstallRun)
	}
	open(t, pipe)
	status := ended(t, h, ClaudeCode)
	if status.InstallRun.State != failed || *status.InstallRun.Error != "curl: (6) Could not resolve host: claude.ai" {
		t.Fatalf("%+v", status.InstallRun)
	}
	if err := h.Install(context.Background(), ClaudeCode); err != nil {
		t.Fatal("tried again once the first ended:", err)
	}
	open(t, pipe)
	ended(t, h, ClaudeCode)
}

func TestAnInstallThatPutsNothingFails(t *testing.T) {
	h, _ := missing(t, `echo "Done, somewhere."`)
	kinds := noted(h)
	if err := h.Install(context.Background(), ClaudeCode); err != nil {
		t.Fatal(err)
	}
	status := ended(t, h, ClaudeCode)
	if status.InstallRun.State != failed || status.Program != nil ||
		*status.InstallRun.Error != "Its installer finished, but Skalet doesn't find Claude Code where it put it." {
		t.Fatalf("%+v", status.InstallRun)
	}
	if kinds() != "install-failed" {
		t.Fatal(kinds())
	}
}

func TestAnInstallThatRunsTooLongEndsWithAllItStarted(t *testing.T) {
	saved := installTime
	installTime = 300 * time.Millisecond
	t.Cleanup(func() { installTime = saved })
	h, bin := missing(t, `sleep 60 & echo $! > "$HOME/child.pid"; wait`)
	if err := h.Install(context.Background(), ClaudeCode); err != nil {
		t.Fatal(err)
	}
	status := ended(t, h, ClaudeCode)
	if status.InstallRun.State != failed || *status.InstallRun.Error != "Anthropic's installer ran longer than 300ms." {
		t.Fatalf("%+v", status.InstallRun)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(bin)), "child.pid")) // #nosec G304 -- the test's own home
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	// Its group was sent SIGKILL before the install ended; a loaded computer may take a moment to end the child.
	deadline := time.Now().Add(5 * time.Second)
	for pid > 0 && stillRuns(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if pid <= 0 || stillRuns(pid) {
		t.Fatal("what the installer started still runs:", pid)
	}
}

// stillRuns is whether pid runs, a zombie not counted: a process killed but not yet reaped (by its parent, or by the
// system once its parent is gone too) still answers signal 0 for a moment, as Linux's CI showed.
func stillRuns(pid int) bool {
	if !alive(pid) {
		return false
	}
	if data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		// pid (comm) state …: a command's name may hold spaces and parentheses, so the state follows the last ')'.
		text := string(data)
		if i := strings.LastIndexByte(text, ')'); i >= 0 && i+2 < len(text) {
			return text[i+2] != 'Z'
		}
	}
	out, err := exec.CommandContext(context.Background(), "/bin/ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output() // #nosec G204 -- the system's ps by its path, with a process id
	return err == nil && !strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

func TestAnInstallKeepsTheEndOfWhatItSays(t *testing.T) {
	h, _ := missing(t, `i=0; while [ $i -lt 3000 ]; do echo "line $i of what an installer says"; i=$((i+1)); done; exit 1`)
	if err := h.Install(context.Background(), ClaudeCode); err != nil {
		t.Fatal(err)
	}
	status := ended(t, h, ClaudeCode)
	h.mu.Lock()
	i := h.installs[ClaudeCode.ID]
	h.mu.Unlock()
	if i == nil {
		t.Fatal("no install kept")
	}
	i.mu.Lock()
	kept := len(i.said)
	i.mu.Unlock()
	lines := strings.Split(status.InstallRun.Said, "\n")
	if kept > saidChars || len(lines) != installShownLines || lines[len(lines)-1] != "line 2999 of what an installer says" ||
		*status.InstallRun.Error != "line 2999 of what an installer says" {
		t.Fatalf("%d %q %v", kept, status.InstallRun.Said, *status.InstallRun.Error)
	}
}

func TestSkaletStoppingEndsAnInstall(t *testing.T) {
	pipe := gate(t)
	h, _ := missing(t, "")
	h.installer = func(*Driver) ([]string, error) {
		return []string{"/bin/sh", "-c", `cat "` + pipe + `" > /dev/null`}, nil
	}
	if err := h.Install(context.Background(), ClaudeCode); err != nil {
		t.Fatal(err)
	}
	h.Close()
	status := ended(t, h, ClaudeCode)
	if status.InstallRun.State != failed || *status.InstallRun.Error != "Skalet stopped." {
		t.Fatalf("%+v", status.InstallRun)
	}
}

func TestAnInstallWithNoShellToRunIn(t *testing.T) {
	h, _ := missing(t, "")
	h.installer = func(*Driver) ([]string, error) { return []string{"/no/such/shell", "-c", "true"}, nil }
	if status, message := refusal(h.Install(context.Background(), ClaudeCode)); status != http.StatusConflict ||
		message != "This system has no /no/such/shell, which Anthropic's installer runs in." {
		t.Fatal(status, message)
	}
	h.installer = func(d *Driver) ([]string, error) { return installCommand(d, "plan9", "") }
	if status, message := refusal(h.Install(context.Background(), Codex)); status != http.StatusConflict ||
		message != "OpenAI publishes no installer of Codex for this system." {
		t.Fatal(status, message)
	}
}
