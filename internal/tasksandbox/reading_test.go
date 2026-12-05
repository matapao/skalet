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

// readingFixture is an asker's task folder with a file, its runtime's home beside it with the runtime's state, a
// sibling task, and the reading turn's own scratch folder, with its home and its temporary folder, all beside each other
// as task folders are.
func readingFixture(t *testing.T) (asker string, scratch launch) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	asker = filepath.Join(root, "asker")
	scratch = launch{task: filepath.Join(root, "scratch"), temp: filepath.Join(root, "skalet-temp"), reads: asker, port: 12345}
	scratch.home = homeOf(scratch.task)
	for _, dir := range []string{asker, filepath.Join(homeOf(asker), ".config", "claude"), scratch.task, scratch.home, scratch.temp,
		filepath.Join(root, "sibling")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{filepath.Join(asker, "offer.md"), filepath.Join(homeOf(asker), ".config", "claude", "session.jsonl"),
		filepath.Join(root, "sibling", "marker")} {
		if err := os.WriteFile(file, []byte(probeMarker), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return asker, scratch
}

// For real, on the system's sandbox: a reading turn works in the asker's folder and reads its files by the names the
// asker used, but not the runtime's home beside it, writes nothing there, writes its own home and temporary folder, and
// sees no other task.
func TestAReadingTurnReadsTheAskersFolderAndWritesItsOwn(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("reading turns run on macOS's sandbox")
	}
	asker, l := readingFixture(t)
	script := `cat offer.md >/dev/null && echo read-ok
cat ../asker.home/.config/claude/session.jsonl >/dev/null 2>&1 && echo read-state
ls ../asker.home >/dev/null 2>&1 && echo listed-state
echo x 2>/dev/null > written && echo wrote-asker
echo x > "$HOME/own" && echo wrote-home
echo x > "$TMPDIR/own" && echo wrote-temp
cat ../sibling/marker >/dev/null 2>&1 && echo read-sibling
`
	l.program, l.control, l.args = "/bin/sh", t.TempDir(), []string{"-c", script}
	cmd, err := l.command(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out, _ := cmd.Output()
	if got := strings.Fields(string(out)); !slices.Equal(got, []string{"read-ok", "wrote-home", "wrote-temp"}) {
		t.Fatal("a reading turn's sandbox", got)
	}
	if _, err := os.Stat(filepath.Join(asker, "written")); err == nil {
		t.Fatal("a reading turn wrote in the asker's folder")
	}
}

// A reading session's runtime is set to read the asker's folder and to write nothing there; the runtime's home beside
// it is named nowhere in what it is given. On an endpoint's model, Skalet's sandbox reads it; on its own sign-in, the
// runtime's own sandbox does, Claude Code's shell reading the folder but not writing its working folder there, and each
// writes only its own home and temporary folder. Claude Code has no tool that writes files.
func TestAReadingSessionsRuntimeIsSetToRead(t *testing.T) {
	asker, scratch := readingFixture(t)
	scratch.program = "/test/program"
	token := strings.Repeat("t", 32)
	type settings struct {
		Sandbox struct {
			Filesystem struct{ AllowRead, AllowWrite, DenyWrite []string } `json:"filesystem"`
		} `json:"sandbox"`
	}
	unnamed := func(l launch) {
		t.Helper()
		given := strings.Join(slices.Concat(l.macArgs(), l.environment(), l.args), "\n")
		if strings.Contains(given, homeOf(asker)) {
			t.Error("a reading session is given the asker's home", given)
		}
	}
	claude := func(m Model) (launch, settings) {
		l := scratch
		if err := l.configure(Turn{Runtime: "claude-code", Session: fixtureID, Prompt: "Which offer is it?"}, m, token); err != nil {
			t.Fatal(err)
		}
		var got settings
		if at := slices.Index(l.args, "--settings"); at < 0 || json.Unmarshal([]byte(l.args[at+1]), &got) != nil {
			t.Fatal("Claude Code has no settings", l.args)
		}
		if tools := l.args[slices.Index(l.args, "--tools")+1]; strings.Contains(tools, "Write") || strings.Contains(tools, "Edit") {
			t.Error("a reading session has tools that write", tools)
		}
		unnamed(l)
		return l, got
	}
	l, _ := claude(Model{Name: "model"})
	if _, _, err := l.reading(); runtime.GOOS == "windows" {
		if err == nil {
			t.Error("a reading turn ran on Windows, where only macOS's sandbox reads another's folder")
		}
	} else if args := strings.Join(l.macArgs(), "\n"); !strings.Contains(args, "READ="+asker) || !strings.Contains(args, readingRules) ||
		!strings.Contains(args, "HOME="+scratch.home) {
		t.Error("Skalet's sandbox doesn't read the asker's folder as it should")
	}
	_, own := claude(Model{Own: t.TempDir()})
	if files := own.Sandbox.Filesystem; !slices.Contains(files.AllowRead, asker) || !slices.Contains(files.DenyWrite, asker) ||
		!slices.Equal(files.AllowWrite, []string{scratch.task, scratch.home, scratch.temp}) {
		t.Error("Claude Code's own sandbox doesn't read the asker's folder as it should", own.Sandbox)
	}
	codex := scratch
	if err := codex.configure(Turn{Runtime: "codex", Session: fixtureID, Prompt: "x"}, Model{Own: t.TempDir()}, token); err != nil {
		t.Fatal(err)
	}
	unnamed(codex)
	var last string
	for i, arg := range codex.args {
		if strings.HasPrefix(arg, "permissions.task.filesystem") && codex.args[i-1] == "--config" {
			last = arg
		}
	}
	home, _ := json.Marshal(scratch.home) // as a TOML string names it
	if !strings.Contains(last, `"." = "read"`) || strings.Contains(last, `"." = "write"`) || !strings.Contains(last, string(home)+` = "write"`) {
		t.Error("Codex's own sandbox lets a reading session write:", last)
	}
	plain := launch{program: "/test/program", task: scratch.task, home: scratch.home, temp: scratch.temp, port: 12345}
	if err := plain.configure(Turn{Runtime: "claude-code", Session: fixtureID, Prompt: "x"}, Model{Name: "model"}, token); err != nil ||
		strings.Contains(strings.Join(plain.macArgs(), "\n"), "READ=") || !slices.Contains(plain.args, claudeSettings) {
		t.Fatal("a session of its own reads another's folder", err)
	}
}

// A scratch folder is a new private task folder, gone once its turn has ended, with the runtime's home beside it.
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
	if _, err := runtimeHome(t.Context(), folder); err != nil {
		t.Fatal(err)
	}
	if other, removeOther, _ := r.Scratch(t.Context()); other == id {
		t.Fatal("two scratch folders are one")
	} else {
		removeOther()
	}
	remove()
	for _, gone := range []string{folder, homeOf(folder)} {
		if _, err := os.Stat(gone); err == nil {
			t.Fatal("a scratch folder outlived its turn:", gone)
		}
	}
}
