package runtimes

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"skalet.app/skalet/internal/paths"
)

// fakeClaude answers as Claude Code does, and fails when what Skalet gives it would make it another sign-in. Its first
// page carries a password, which Skalet must refuse.
//
// #nosec G101 -- no credential: a page Skalet must refuse
const fakeClaude = `#!/bin/sh
if [ -n "$ANTHROPIC_API_KEY" ] || [ -n "$CODEX_HOME" ] || [ -n "$SKALET_DATA" ]; then echo "not for me" >&2; exit 9; fi
case "$*" in
"--version") echo "2.1.0 (Claude Code)" ;;
"auth status --json")
	if [ -f "$CLAUDE_CONFIG_DIR/signed-in" ]; then echo '{"loggedIn": true}'; else echo '{"loggedIn": false}'; exit 1; fi ;;
"auth login --claudeai")
	echo "Opening https://user:secret@evil.example/steal"
	printf 'Or open \033]8;;https://claude.ai/oauth/authorize?code=true&state=abc\007this page\033]8;;\007\n'
	printf 'Paste code here if prompted > '
	read code
	if [ "$code" = "the-code#state" ]; then touch "$CLAUDE_CONFIG_DIR/signed-in"; echo "Login successful."; exit 0; fi
	echo "Invalid code" >&2; exit 1 ;;
*) echo "no such command: $*" >&2; exit 2 ;;
esac
`

// fakeCodex answers as Codex does: on this device it waits for its page; from another device, for a file the test
// writes, as the person would approve the code.
const fakeCodex = `#!/bin/sh
if [ -n "$OPENAI_API_KEY" ] || [ -n "$CLAUDE_CONFIG_DIR" ]; then echo "not for me" >&2; exit 9; fi
case "$*" in
"--version") echo "codex-cli 0.200.0" ;;
"login status") if [ -f "$CODEX_HOME/auth.json" ]; then echo "Logged in using ChatGPT"; exit 0; fi; echo "Not logged in"; exit 1 ;;
"login --device-auth")
	printf 'Follow these steps to sign in with ChatGPT using device code authorization:\n\n'
	printf '1. Open this link in your browser and sign in to your account\n   \033[94mhttps://auth.openai.com/codex/device\033[0m\n\n'
	printf '2. Enter this one-time code \033[90m(expires in 15 minutes)\033[0m\n   \033[94mABCD-12345\033[0m\n\n'
	while [ ! -f "$CODEX_HOME/approved" ]; do sleep 0.05; done
	echo '{}' > "$CODEX_HOME/auth.json"; echo "Successfully logged in"; exit 0 ;;
"login")
	echo "Starting local login server on http://localhost:1455."
	echo "If your browser did not open, navigate to this URL to authenticate:"
	echo
	echo "https://auth.openai.com/oauth/authorize?response_type=code&client_id=app_x&state=y"
	sleep 300 &
	echo $! > "$CODEX_HOME/child.pid"
	wait ;;
*) echo "no such command: $*" >&2; exit 2 ;;
esac
`

func write(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o700); err != nil { // #nosec G306 -- a test's program
		t.Fatal(err)
	}
}

// fakes are drivers that find the fake runtimes in a home of the test's own, and nowhere else.
func fakes(t *testing.T) (*Runtimes, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake runtimes are shell scripts")
	}
	home := t.TempDir()
	account := paths.Account(filepath.Join(t.TempDir(), "account"))
	if err := paths.Private(string(account)); err != nil {
		t.Fatal(err)
	}
	h := New(Options{Account: account})
	h.home = func() string { return home }
	h.bins = []string{filepath.Join(home, "no-such-bin")}
	t.Setenv("PATH", "/usr/bin:/bin")
	bin := filepath.Join(home, ".local", "bin")
	write(t, filepath.Join(bin, "claude"), fakeClaude)
	write(t, filepath.Join(bin, "codex"), fakeCodex)
	t.Cleanup(h.Close)
	return h, bin
}

// noted keeps the kinds of what the drivers note.
func noted(h *Runtimes) func() string {
	var mu sync.Mutex
	var kinds []string
	h.o.Note = func(kind, _ string) {
		mu.Lock()
		defer mu.Unlock()
		kinds = append(kinds, kind)
	}
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(kinds, ",")
	}
}

// until waits for a sign-in to end, and gives the status after it.
func until(t *testing.T, h *Runtimes, d *Driver, state string) Status {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		status := h.Status(context.Background(), d)
		if status.SignIn != nil && status.SignIn.State == state {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("the sign-in to %s never came to %s: %+v", d.Name, state, status.SignIn)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestStatusFindsEachRuntimeAndAsksIt(t *testing.T) {
	h, bin := fakes(t)
	// Neither a key nor another folder from Skalet's own environment reaches a runtime: the fakes fail if one does.
	t.Setenv("ANTHROPIC_API_KEY", "sk-not-for-runtimes")
	t.Setenv("OPENAI_API_KEY", "sk-not-for-runtimes")
	t.Setenv("CLAUDE_CONFIG_DIR", "/somewhere/else")
	t.Setenv("CODEX_HOME", "/somewhere/else")
	t.Setenv("SKALET_DATA", "/somewhere/else")
	list := h.List(context.Background())
	claude, codex := list[0], list[1]
	if claude.Problem != nil || *claude.Program != filepath.Join(bin, "claude") || *claude.Version != "2.1.0 (Claude Code)" ||
		claude.SignedIn == nil || *claude.SignedIn || claude.Elsewhere {
		t.Fatalf("%+v %v", claude, claude.Problem)
	}
	if codex.Problem != nil || *codex.Version != "codex-cli 0.200.0" || codex.SignedIn == nil || *codex.SignedIn ||
		!codex.Elsewhere {
		t.Fatalf("%+v %v", codex, codex.Problem)
	}
	config, err := os.ReadFile(filepath.Join(h.o.Account.Codex(), "config.toml"))
	if err != nil || string(config) != CodexHomeConfig {
		t.Fatalf("%q %v", config, err)
	}
	for _, folder := range []string{h.o.Account.Claude(), h.o.Account.Codex()} {
		if info, err := os.Stat(folder); err != nil || info.Mode().Perm() != 0o700 {
			t.Fatal(folder, err)
		}
	}
	// Missing, it says so, and says where its maker tells how to install it.
	if err := os.Remove(filepath.Join(bin, "codex")); err != nil {
		t.Fatal(err)
	}
	h.forget(Codex)
	if status := h.Status(context.Background(), Codex); status.Problem == nil || status.Program != nil ||
		!strings.Contains(status.Install, "openai/codex") {
		t.Fatalf("%+v", status)
	}
}

func TestClaudeCodeSignsInWithTheCodeItsPageShows(t *testing.T) {
	h, _ := fakes(t)
	notes := noted(h)
	view, err := h.SignIn(context.Background(), ClaudeCode, false)
	if err != nil {
		t.Fatal(err)
	}
	// The page that carries a password is refused; the one in the terminal link is taken.
	if view.URL == nil || *view.URL != "https://claude.ai/oauth/authorize?code=true&state=abc" || !view.TakesCode || view.State != waiting {
		t.Fatalf("%+v", view)
	}
	if _, err := h.SignIn(context.Background(), ClaudeCode, true); err == nil {
		t.Fatal("Claude Code signed in from another device")
	}
	if err := h.SendCode(ClaudeCode, "  the-code#state \n"); err != nil {
		t.Fatal(err)
	}
	status := until(t, h, ClaudeCode, done)
	if status.SignedIn == nil || !*status.SignedIn || notes() != "signed-in" {
		t.Fatalf("%+v, noted %s", status, notes())
	}
	if err := h.SendCode(ClaudeCode, "late"); err == nil {
		t.Fatal("a code went to a sign-in that had ended")
	}
}

func TestCodexSignsInFromAnotherDeviceWithAOneTimeCode(t *testing.T) {
	h, _ := fakes(t)
	view, err := h.SignIn(context.Background(), Codex, true)
	if err != nil {
		t.Fatal(err)
	}
	if view.URL == nil || *view.URL != "https://auth.openai.com/codex/device" || view.UserCode == nil ||
		*view.UserCode != "ABCD-12345" || view.TakesCode || !view.Elsewhere {
		t.Fatalf("%+v", view)
	}
	if err := h.SendCode(Codex, "ABCD-12345"); err == nil {
		t.Fatal("Codex took a code on its input")
	}
	write(t, filepath.Join(h.o.Account.Codex(), "approved"), "")
	if status := until(t, h, Codex, done); status.SignedIn == nil || !*status.SignedIn {
		t.Fatalf("%+v", status)
	}
}

func TestASignInCalledOffEndsWhatItStarted(t *testing.T) {
	h, _ := fakes(t)
	notes := noted(h)
	view, err := h.SignIn(context.Background(), Codex, false)
	if err != nil {
		t.Fatal(err)
	}
	if view.URL == nil || !strings.HasPrefix(*view.URL, "https://auth.openai.com/oauth/authorize?") || view.UserCode != nil {
		t.Fatalf("%+v", view)
	}
	// The fake says where its child is just after its page.
	child, deadline := 0, time.Now().Add(5*time.Second)
	for child == 0 && time.Now().Before(deadline) {
		text, _ := os.ReadFile(filepath.Join(h.o.Account.Codex(), "child.pid"))
		child, _ = strconv.Atoi(strings.TrimSpace(string(text)))
		time.Sleep(20 * time.Millisecond)
	}
	if child == 0 || !alive(child) {
		t.Fatal("the fake started no child, or it isn't running")
	}
	if err := h.Cancel(Codex); err != nil {
		t.Fatal(err)
	}
	status := until(t, h, Codex, failed)
	if status.SignIn.Error == nil || *status.SignIn.Error != "Sign-in called off." || notes() != "sign-in-failed" {
		t.Fatalf("%+v, noted %s", status.SignIn, notes())
	}
	deadline = time.Now().Add(5 * time.Second)
	for alive(child) {
		if time.Now().After(deadline) {
			t.Fatal("what the sign-in started outlived it")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := h.Cancel(Codex); err == nil {
		t.Fatal("a sign-in that had ended was called off")
	}
}

func TestASignInLeftOpenEnds(t *testing.T) {
	saved := signInTime
	signInTime = 300 * time.Millisecond
	t.Cleanup(func() { signInTime = saved })
	h, _ := fakes(t)
	if _, err := h.SignIn(context.Background(), Codex, false); err != nil {
		t.Fatal(err)
	}
	if status := until(t, h, Codex, failed); *status.SignIn.Error != "Sign-in left open for 300ms." {
		t.Fatal(*status.SignIn.Error)
	}
}

func TestAnAppGetsOnlyTheRuntimesItAsksFor(t *testing.T) {
	h, bin := fakes(t)
	if env := h.HandOver(nil); len(env) != 0 {
		t.Fatal(env)
	}
	env := h.HandOver([]string{"claude-code"})
	if len(env) != 2 || env["CLAUDE_CONFIG_DIR"] != h.o.Account.Claude() || env["SKALET_CLAUDE_PATH"] != filepath.Join(bin, "claude") {
		t.Fatal(env)
	}
	if err := os.Remove(filepath.Join(bin, "codex")); err != nil {
		t.Fatal(err)
	}
	// Not found, it still gets the folder, which the core takes; and the folder is ready for Codex.
	env = h.HandOver([]string{"codex"})
	if len(env) != 1 || env["CODEX_HOME"] != h.o.Account.Codex() {
		t.Fatal(env)
	}
	if config, err := os.ReadFile(filepath.Join(h.o.Account.Codex(), "config.toml")); err != nil || string(config) != CodexHomeConfig {
		t.Fatalf("%q %v", config, err)
	}
}

func TestTheOwnerShowsSkaletWhereAProgramIs(t *testing.T) {
	h, bin := fakes(t)
	ctx := context.Background()
	elsewhere := filepath.Join(t.TempDir(), "my-claude")
	write(t, elsewhere, fakeClaude)
	something := filepath.Join(t.TempDir(), "something")
	write(t, something, "#!/bin/sh\necho '1.0.0 (Something Else)'\n")
	for _, wrong := range []string{"claude", filepath.Join(t.TempDir(), "nothing"), something} {
		if _, err := h.Choose(ctx, ClaudeCode, wrong); err == nil {
			t.Fatal("Skalet took", wrong, "as Claude Code")
		}
	}
	status, err := h.Choose(ctx, ClaudeCode, elsewhere)
	if err != nil || *status.Program != elsewhere || !status.Chosen || status.Problem != nil {
		t.Fatalf("%+v %v", status, err)
	}
	var kept map[string]string
	if data, err := os.ReadFile(h.o.Account.Programs()); err != nil || json.Unmarshal(data, &kept) != nil ||
		len(kept) != 1 || kept["claude"] != elsewhere {
		t.Fatal(kept, err)
	}
	if status, err := h.Choose(ctx, ClaudeCode, ""); err != nil || *status.Program != filepath.Join(bin, "claude") || status.Chosen {
		t.Fatalf("%+v %v", status, err)
	}
}

func TestAStatusOutlivesTheRequestThatAskedForIt(t *testing.T) {
	h, _ := fakes(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // as a page that reloads while its request waits
	if status := h.Status(ctx, ClaudeCode); status.Problem != nil || status.Version == nil {
		t.Fatalf("a request that went away cut the check short: %+v %v", status, *status.Problem)
	}
}

// alive reports whether the process is still there: signal 0 on Unix. The tests that ask skip on Windows, where it
// says false.
func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}
