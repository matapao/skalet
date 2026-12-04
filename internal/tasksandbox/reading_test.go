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

// readingFixture is an asker's task folder with a file and its runtime's state, a sibling task, and the reading turn's
// own scratch home, all beside each other as task folders are.
func readingFixture(t *testing.T) (asker, home string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	asker, home = filepath.Join(root, "asker"), filepath.Join(root, "home")
	for _, dir := range []string{filepath.Join(asker, ".config", "claude"), home, filepath.Join(root, "sibling")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{filepath.Join(asker, "offer.md"), filepath.Join(asker, ".config", "claude", "session.jsonl"), filepath.Join(root, "sibling", "marker")} {
		if err := os.WriteFile(file, []byte(probeMarker), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return asker, home
}

// For real, on the system's sandbox: a reading turn works in the asker's folder and reads its files by the names the
// asker used, but not its runtime's state, writes nothing there, writes its own home, and sees no other task.
func TestAReadingTurnReadsTheAskersFolderAndWritesItsOwn(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("reading turns run on macOS's sandbox")
	}
	asker, home := readingFixture(t)
	script := `cat offer.md >/dev/null && echo read-ok
cat .config/claude/session.jsonl >/dev/null 2>&1 && echo read-state
echo x 2>/dev/null > written && echo wrote-asker
echo x > "$HOME/own" && echo wrote-home
cat ../sibling/marker >/dev/null 2>&1 && echo read-sibling
`
	l := launch{program: "/bin/sh", task: home, reads: asker, control: t.TempDir(), port: 9, args: []string{"-c", script}}
	cmd, err := l.command(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out, _ := cmd.Output()
	if got := strings.Fields(string(out)); !slices.Equal(got, []string{"read-ok", "wrote-home"}) {
		t.Fatal("a reading turn's sandbox", got)
	}
	if _, err := os.Stat(filepath.Join(asker, "written")); err == nil {
		t.Fatal("a reading turn wrote in the asker's folder")
	}
}

// A reading session's runtime is set to read the asker's folder, all but the runtimes' state there, and to write
// nothing: on an endpoint's model, Skalet's sandbox reads it and Claude Code's rules hide the state; on its own sign-in,
// the runtime's own sandbox does both, Claude Code's shell reading the folder but not writing its working folder there.
// Claude Code has no tool that writes files.
func TestAReadingSessionsRuntimeIsSetToRead(t *testing.T) {
	asker, home := readingFixture(t)
	state := filepath.Join(asker, ".config")
	token := strings.Repeat("t", 32)
	type settings struct {
		Sandbox struct {
			Filesystem struct{ AllowRead, DenyRead, DenyWrite []string } `json:"filesystem"`
		} `json:"sandbox"`
		Permissions struct{ Deny []string } `json:"permissions"`
	}
	claude := func(m Model) (launch, settings) {
		l := launch{program: "/test/program", task: home, reads: asker, port: 12345}
		if err := l.configure(Turn{Runtime: "claude-code", Session: fixtureID, Prompt: "Which offer is it?"}, m, token); err != nil {
			t.Fatal(err)
		}
		var got settings
		if at := slices.Index(l.args, "--settings"); at < 0 || json.Unmarshal([]byte(l.args[at+1]), &got) != nil {
			t.Fatal("Claude Code has no settings", l.args)
		}
		if !slices.Contains(got.Permissions.Deny, "Read(/"+state+"/**)") {
			t.Error("Claude Code's tools may read the asker's runtime state", got.Permissions.Deny)
		}
		if tools := l.args[slices.Index(l.args, "--tools")+1]; strings.Contains(tools, "Write") || strings.Contains(tools, "Edit") {
			t.Error("a reading session has tools that write", tools)
		}
		return l, got
	}
	l, _ := claude(Model{Name: "model"})
	if _, _, err := l.reading(); runtime.GOOS == "windows" {
		if err == nil {
			t.Error("a reading turn ran on Windows, where only macOS's sandbox reads another's folder")
		}
	} else if args := strings.Join(l.macArgs(), "\n"); !strings.Contains(args, "READ="+asker) || !strings.Contains(args, "HIDE="+state) || !strings.Contains(args, readingRules) {
		t.Error("Skalet's sandbox doesn't read the asker's folder as it should")
	}
	_, own := claude(Model{Own: t.TempDir()})
	if files := own.Sandbox.Filesystem; !slices.Contains(files.AllowRead, asker) || !slices.Contains(files.DenyRead, state) || !slices.Contains(files.DenyWrite, asker) {
		t.Error("Claude Code's own sandbox doesn't read the asker's folder as it should", own.Sandbox)
	}
	codex := launch{program: "/test/program", task: home, reads: asker, port: 12345}
	if err := codex.configure(Turn{Runtime: "codex", Session: fixtureID, Prompt: "x"}, Model{Own: t.TempDir()}, token); err != nil {
		t.Fatal(err)
	}
	var last string
	for i, arg := range codex.args {
		if strings.HasPrefix(arg, "permissions.task.filesystem") && codex.args[i-1] == "--config" {
			last = arg
		}
	}
	if !strings.Contains(last, `"." = "read"`) || strings.Contains(last, `"write"`) {
		t.Error("Codex's own sandbox lets a reading session write:", last)
	}
	plain := launch{program: "/test/program", task: home, port: 12345}
	if err := plain.configure(Turn{Runtime: "claude-code", Session: fixtureID, Prompt: "x"}, Model{Name: "model"}, token); err != nil ||
		strings.Contains(strings.Join(plain.macArgs(), "\n"), "READ=") || !slices.Contains(plain.args, claudeSettings) {
		t.Fatal("a session of its own reads another's folder", err)
	}
}

// A scratch folder is a new private task folder, gone once its turn has ended.
func TestAScratchFolderIsGoneAfterItsTurn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("task folders need Windows filesystem isolation")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{home: home}
	id, remove, err := r.Scratch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	folder, err := r.folder(id)
	if err != nil {
		t.Fatal(err)
	}
	if other, removeOther, _ := r.Scratch(t.Context()); other == id {
		t.Fatal("two scratch folders are one")
	} else {
		removeOther()
	}
	remove()
	if _, err := os.Stat(folder); err == nil {
		t.Fatal("a scratch folder outlived its turn")
	}
}
