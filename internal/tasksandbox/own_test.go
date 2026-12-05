//go:build !windows

package tasksandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// A session on its runtime's own sign-in runs in the runtime's own sandbox, set to the task, not in Skalet's: the
// runtime keeps its state in its own folder, reaches its maker itself and gets no endpoint's address, key or model. A
// session on an endpoint's model runs in Skalet's sandbox with the runtime's own off, and no own folder.
func TestASessionOnItsOwnSignInRunsInTheRuntimesOwnSandbox(t *testing.T) {
	own := t.TempDir()
	const token = "temporary-local-token-for-this-turn"
	sandboxed := func(runtime string, l launch) bool {
		if runtime == "codex" {
			return strings.Contains(strings.Join(l.args, "\n"), `default_permissions = "task"`) &&
				!strings.Contains(strings.Join(l.args, "\n"), "sandbox_mode")
		}
		// Its file tools run outside its sandbox: its own rules keep them in the task and the runtime's home, where
		// Skalet's sandbox doesn't; its shell writes those and the turn's temporary folder, and not the home's state.
		var settings struct {
			Sandbox struct {
				Enabled    bool
				Filesystem struct{ AllowWrite, DenyWrite []string }
			}
			Permissions struct {
				BlockReadsOutsideWorkingDirectories, BlockWritesOutsideWorkingDirectories bool
				AdditionalDirectories                                                     []string
			}
		}
		at := slices.Index(l.args, "--settings")
		return at > 0 && json.Unmarshal([]byte(l.args[at+1]), &settings) == nil && settings.Sandbox.Enabled &&
			settings.Permissions.BlockReadsOutsideWorkingDirectories && settings.Permissions.BlockWritesOutsideWorkingDirectories &&
			slices.Equal(settings.Permissions.AdditionalDirectories, []string{l.home}) &&
			slices.Equal(settings.Sandbox.Filesystem.AllowWrite, []string{l.task, l.home, l.temp}) &&
			slices.Equal(settings.Sandbox.Filesystem.DenyWrite, []string{filepath.Join(l.home, ".config")})
	}
	for _, c := range []struct{ runtime, variable string }{{"claude-code", "CLAUDE_CONFIG_DIR"}, {"codex", "CODEX_HOME"}} {
		task := t.TempDir()
		l := launch{program: "/test/program", task: task, home: homeOf(task), temp: t.TempDir(), port: 12345}
		if err := l.configure(Turn{Runtime: c.runtime, Session: fixtureID}, Model{Own: own}, token); err != nil {
			t.Fatal(err)
		}
		args, env := strings.Join(l.args, "\n"), strings.Join(l.environment(), "\n")
		if !slices.Contains(l.environment(), c.variable+"="+own) || strings.Contains(env, "ANTHROPIC_") ||
			strings.Contains(args, "model_provider") || slices.Contains(l.args, "--model") || !sandboxed(c.runtime, l) {
			t.Errorf("%s on its own sign-in: %q %q", c.runtime, l.args, l.environment())
		}
		cmd, err := l.command(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if cmd.Path != l.program || !slices.Equal(cmd.Args[1:], l.args) || cmd.Dir != l.task {
			t.Errorf("%s on its own sign-in starts %q in %s", c.runtime, cmd.Args, cmd.Dir)
		}
		endpoint := launch{program: "/test/program", task: l.task, home: l.home, temp: l.temp, port: 12345}
		if err := endpoint.configure(Turn{Runtime: c.runtime, Session: fixtureID}, Model{Name: "model"}, token); err != nil {
			t.Fatal(err)
		}
		args, env = strings.Join(endpoint.args, "\n"), strings.Join(endpoint.environment(), "\n")
		if strings.Contains(env, own) || !slices.Contains(endpoint.args, "--model") || sandboxed(c.runtime, endpoint) ||
			(c.runtime == "codex" && (!strings.Contains(args, "model_provider") || !strings.Contains(args, `sandbox_mode = "danger-full-access"`))) ||
			(c.runtime == "claude-code" && !strings.Contains(env, "ANTHROPIC_BASE_URL=http://127.0.0.1:12345")) {
			t.Errorf("%s on an endpoint's model: %q %q", c.runtime, endpoint.args, endpoint.environment())
		}
		mac := endpoint.macArgs()
		if !slices.Contains(mac, seatbelt+taskRules) || slices.ContainsFunc(mac, func(a string) bool { return strings.HasPrefix(a, "RUNTIME=") }) {
			t.Errorf("%s on an endpoint's model, its profile: %q", c.runtime, mac)
		}
	}
	relative := launch{program: "/test/program", task: t.TempDir(), home: "/home", temp: "/temp", port: 12345, own: "runtimes/codex"}
	if _, err := relative.command(t.Context()); err == nil {
		t.Error("a session launched with a relative own folder")
	}
}

// A runtime's own folder is a private folder, by its real name; anything else runs nothing.
func TestARuntimesOwnFolderIsPrivate(t *testing.T) {
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	own, open, file := filepath.Join(parent, "own"), filepath.Join(parent, "open"), filepath.Join(parent, "file")
	if err := os.Mkdir(own, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(open, 0o755); err != nil { // #nosec G301 -- a folder others may read, refused
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(own, filepath.Join(parent, "link")); err != nil {
		t.Fatal(err)
	}
	for _, good := range []string{own, filepath.Join(parent, "link")} {
		if got, err := ownFolder(good); err != nil || got != own {
			t.Errorf("%s: %q %v", good, got, err)
		}
	}
	for _, bad := range []string{"own", open, file, filepath.Join(parent, "missing")} {
		if _, err := ownFolder(bad); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
	r, program := standIn(t)
	turn := Turn{Runtime: "codex", Folder: standInTask, Session: "session-1", Prompt: "Work."}
	token := strings.Repeat("t", 32)
	for model, want := range map[Model]string{{Own: open}: "a runtime's own folder is a private folder, named in full", {}: "invalid native turn"} {
		if err := r.Run(t.Context(), turn, program, model, token, 4100, func(Event) error { return nil }); err == nil || err.Error() != want {
			t.Errorf("%+v: %v", model, err)
		}
	}
	if _, err := os.Stat(homeOf(filepath.Join(r.home, "tasks", standInTask))); err == nil {
		t.Error("a turn refused its model and still prepared its runtime's home")
	}
}

// An errand is a runtime's own program in its own folder, through the system's sandbox, with only its folder's
// settings: nothing of the service's environment, a runtime Skalet doesn't know, a program outside a standalone
// installation or a folder others may read.
func TestAnErrandRunsTheRuntimeInItsOwnFolder(t *testing.T) {
	t.Setenv("CREDENTIAL_IN_SERVICE", "service-secret-fixture")
	r, program := standIn(t)
	own, open := filepath.Join(r.home, "runtimes", "claude-code"), filepath.Join(r.home, "runtimes", "open")
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(open, 0o755); err != nil { // #nosec G301 -- a folder others may read, refused
		t.Fatal(err)
	}
	if _, err := r.Errand(t.Context(), "other", program, own, nil); err == nil {
		t.Error("an errand of a runtime Skalet doesn't know")
	}
	if _, err := r.Errand(t.Context(), "claude-code", "/bin/sh", own, nil); err == nil {
		t.Error("an errand of a program outside a standalone installation")
	}
	if _, err := r.Errand(t.Context(), "claude-code", program, open, nil); err == nil {
		t.Error("an errand in a folder others may read")
	}
	var none *Runner
	if _, err := none.Errand(t.Context(), "codex", program, own, nil); err == nil {
		t.Error("an errand without a runner")
	}
	cmd, err := r.Errand(t.Context(), "claude-code", program, own, []string{"auth", "status", "--json"})
	if runtime.GOOS != "darwin" {
		if err == nil {
			t.Error("an errand without the system's sandbox")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/usr/bin/sandbox-exec", "-D", "PROGRAM=" + program, "-D", "PACKAGE=" + program, "-D", "RUNTIME=" + own,
		"-p", seatbelt + ownRules + callbackRules, "--", program, "auth", "status", "--json"}
	if !slices.Equal(cmd.Args, want) || cmd.Dir != own || !slices.Contains(cmd.Env, "CLAUDE_CONFIG_DIR="+own) ||
		!slices.Contains(cmd.Env, "HOME="+own) || strings.Contains(strings.Join(cmd.Env, "\n"), "service-secret-fixture") {
		t.Errorf("%q in %s with %q", cmd.Args, cmd.Dir, cmd.Env)
	}
}

// For real, on the system's own sandbox, with harmless files: a runtime's errand keeps what it writes in the runtime's
// folder, and neither reads, writes nor lists what is beside it.
func TestAnErrandHoldsToItsFolderWithRealFixtures(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the errands' profile is macOS Seatbelt's")
	}
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	own, outside := filepath.Join(parent, "runtime"), filepath.Join(parent, "outside")
	if err := os.Mkdir(own, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte(probeMarker), 0o600); err != nil {
		t.Fatal(err)
	}
	// Each line says what was done; the shell is the system's, and reaches only what the profile lets it.
	const script = `echo kept > "$HOME/kept" && echo wrote-own
cat "$OUTSIDE" && echo read-outside; echo x > "$OUTSIDE-written" && echo wrote-outside; ls "${OUTSIDE%/*}" && echo listed-outside; true`
	cmd, err := errand(t.Context(), "CODEX_HOME", "/bin/bash", own, []string{"-c", script})
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(cmd.Env, "OUTSIDE="+outside)
	out, err := cmd.Output()
	if got := string(out); err != nil || got != "wrote-own\n" {
		t.Errorf("an errand reached beside its folder: %q %v", got, err)
	}
	if _, err := os.Stat(outside + "-written"); err == nil {
		t.Error("a file was written beside the folder")
	}
}
