//go:build !windows

package tasksandbox

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A runtime's home is a private folder beside its folder, made once. A folder an earlier Skalet kept the runtimes'
// state in gives its .config to the new home, and nothing else; a .config that is a link or a file stays the folder's,
// and a home made already takes nothing more. A home others may read, or a link in its place, is refused.
func TestARuntimesHomeIsBesideItsFolder(t *testing.T) {
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(parent, "folder")
	for _, name := range []string{"out.md", ".config/claude/projects/session.jsonl", ".claude/settings.json", "Library/Caches/kept"} {
		writeFile(t, folder, name, name)
	}
	home, err := runtimeHome(t.Context(), folder)
	if err != nil || home != homeOf(folder) || filepath.Dir(home) != parent {
		t.Fatal(home, err)
	}
	if info, err := os.Stat(home); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatal("the home isn't private:", info, err)
	}
	if data, err := os.ReadFile(filepath.Join(home, ".config", "claude", "projects", "session.jsonl")); err != nil || // #nosec G304 -- the test's own home
		string(data) != ".config/claude/projects/session.jsonl" {
		t.Fatal("the folder's state didn't move:", err)
	}
	for _, stays := range []string{"out.md", ".claude/settings.json", "Library/Caches/kept"} {
		if _, err := os.Stat(filepath.Join(folder, stays)); err != nil {
			t.Error("moved:", stays, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(folder, ".config")); !errors.Is(err, os.ErrNotExist) {
		t.Error("the folder kept its state:", err)
	}
	writeFile(t, folder, ".config/later", "the folder's")
	if again, err := runtimeHome(t.Context(), folder); err != nil || again != home {
		t.Fatal(again, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "later")); err == nil {
		t.Error("a home made already took the folder's .config")
	}

	elsewhere := filepath.Join(parent, "elsewhere")
	writeFile(t, elsewhere, "secret", "not the folder's")
	for name, make := range map[string]func(string) error{
		"link": func(state string) error { return os.Symlink(elsewhere, state) },
		"file": func(state string) error { return os.WriteFile(state, []byte("the folder's"), 0o600) },
	} {
		folder := filepath.Join(parent, name)
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := make(filepath.Join(folder, ".config")); err != nil {
			t.Fatal(err)
		}
		home, err := runtimeHome(t.Context(), folder)
		if err != nil {
			t.Fatal(name, err)
		}
		if _, err := os.Lstat(filepath.Join(home, ".config")); err == nil {
			t.Error("a .config that is a", name, "moved")
		}
		if _, err := os.Lstat(filepath.Join(folder, ".config")); err != nil {
			t.Error("a .config that is a", name, "went:", err)
		}
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "secret")); err != nil {
		t.Fatal("a link's target went:", err)
	}

	open, linked := filepath.Join(parent, "open"), filepath.Join(parent, "linked")
	if err := os.Mkdir(homeOf(open), 0o755); err != nil { // #nosec G301 -- a home others may read, refused
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, homeOf(linked)); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{open, linked} {
		if _, err := runtimeHome(t.Context(), folder); err == nil {
			t.Error("a home that isn't private to the service:", homeOf(folder))
		}
	}
}

// Each turn's temporary folder is its own: new, private and short enough for Claude Code to give its commands a folder
// in it (tempPathMax), and gone with everything in it once removed.
func TestATurnsTemporaryFolderIsItsOwn(t *testing.T) {
	one, removeOne, err := turnTemp()
	if err != nil {
		t.Fatal(err)
	}
	two, removeTwo, err := turnTemp()
	if err != nil {
		t.Fatal(err)
	}
	defer removeTwo()
	if one == two || filepath.Dir(one) != tempRoot() || !strings.HasPrefix(filepath.Base(one), "skalet-") {
		t.Fatal(one, two)
	}
	for _, dir := range []string{one, two} {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Fatal("a turn's temporary folder isn't private:", info, err)
		}
		if n := len(filepath.Join(dir, "claude-"+strconv.Itoa(os.Geteuid()))); n > tempPathMax {
			t.Fatal("too long for Claude Code's commands:", n)
		}
	}
	writeFile(t, one, "kept/file", "the turn's")
	removeOne()
	if _, err := os.Lstat(one); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a turn's temporary folder outlived it:", err)
	}
	if _, err := os.Lstat(two); err != nil {
		t.Fatal("removing one turn's temporary folder took another's:", err)
	}
}

// A profile names a launch's own places as they are, whatever their names hold: as JSON's strings, and TOML's.
func TestAProfileBindsALaunchsOwnPlaces(t *testing.T) {
	l := launch{task: `/tasks/a "b"\c`, home: `/tasks/a "b"\c.home`, temp: "/tmp/skalet-1", port: 4100}
	var got struct {
		Places []string
		Port   int
	}
	if err := json.Unmarshal([]byte(l.bind(`{"places": ["{{.Task}}", "{{.Home}}/.config", "{{.Temp}}"], "port": {{.Port}}}`)), &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Places, []string{l.task, l.home + "/.config", l.temp}) || got.Port != 4100 {
		t.Fatal(got)
	}
	if line := l.bind(codexOwn); !strings.Contains(line, `"/tasks/a \"b\"\\c.home" = "write"`) {
		t.Fatal("Codex's profile:", line)
	}
}

// A folder no session was bound to goes when its workspace closes, with the home its turn made beside it.
func TestAnUnboundFolderGoesWithItsHome(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := Runner{home: home}
	w, err := r.OpenWorkspace(t.Context(), "notes", "codex", "", "")
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(home, "tasks", w.Folder)
	if _, err := runtimeHome(t.Context(), folder); err != nil {
		t.Fatal(err)
	}
	w.Close()
	for _, gone := range []string{folder, homeOf(folder)} {
		if _, err := os.Lstat(gone); !errors.Is(err, os.ErrNotExist) {
			t.Error("an unbound folder left", gone, err)
		}
	}
}

// For real, on the system's sandbox, with a stand-in runtime: a turn's runtime works in its folder, with the runtime's
// home beside it as its HOME, and a private temporary folder of its own, another for each turn, as its TMPDIR and
// Claude Code's; it writes in both, and the temporary folder is gone once the turn has ended. The folder holds only
// what the turn made there.
func TestATurnsRuntimeKeepsItsOwnBesideItsFolder(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("turns run on macOS's sandbox here")
	}
	r, program := standIn(t)
	const script = `#!/bin/sh
{ pwd; echo "$HOME"; echo "$TMPDIR"; echo "$CLAUDE_CODE_TMPDIR"; /usr/bin/stat -f %Lp "$TMPDIR"; } > seen
echo x > "$HOME/kept" && echo x > "$TMPDIR/kept" && echo kept >> seen
exit 1
`
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil { // #nosec G306 -- a stand-in runtime
		t.Fatal(err)
	}
	task := filepath.Join(r.home, "tasks", standInTask)
	turn := Turn{Runtime: "claude-code", Folder: standInTask, Session: "session-1", Prompt: "Work."}
	temps := make([]string, 0, 2)
	for range 2 {
		_ = r.Run(t.Context(), turn, program, Model{Name: "opus"}, strings.Repeat("t", 32), 4100, func(Event) error { return nil })
		data, err := os.ReadFile(filepath.Join(task, "seen")) // #nosec G304 -- the test's own task folder
		if err != nil {
			t.Fatal(err)
		}
		seen := strings.Split(strings.TrimSpace(string(data)), "\n")
		if len(seen) != 6 || seen[0] != task || seen[1] != homeOf(task) || filepath.Dir(seen[2]) != tempRoot() ||
			seen[3] != seen[2] || seen[4] != "700" || seen[5] != "kept" {
			t.Fatalf("the runtime saw %q", seen)
		}
		if _, err := os.Lstat(seen[2]); !errors.Is(err, os.ErrNotExist) { // #nosec G703 -- the folder the stand-in named, in the test's own run
			t.Error("a turn's temporary folder outlived it:", err)
		}
		temps = append(temps, seen[2])
	}
	if len(temps) != 2 || temps[0] == temps[1] {
		t.Error("two turns had one temporary folder")
	}
	entries, err := os.ReadDir(task)
	if err != nil || len(entries) != 1 || entries[0].Name() != "seen" {
		t.Errorf("the folder holds more than the work: %v %v", entries, err)
	}
	for _, kept := range []string{"kept", ".config/claude"} {
		if _, err := os.Stat(filepath.Join(homeOf(task), kept)); err != nil {
			t.Error("the home lacks", kept, err)
		}
	}
}

// For real, on the system's sandbox, with harmless files: a turn's tools run Apple's developer tools (python3 through
// /usr/bin's stub on the Command Line Tools, and an Xcode's own) and /bin/sh without a complaint, and write none of
// them; a turn writes its own home and temporary folder, and neither reads, writes nor lists another turn's, nor the
// folder that holds turns' temporary folders.
func TestATurnRunsDeveloperToolsAndKeepsToItsOwnPlaces(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Apple's developer tools are macOS's")
	}
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	turn := func(name string) launch {
		task := filepath.Join(parent, "tasks", name)
		temp, remove, err := turnTemp()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(remove)
		writeFile(t, task, "marker", probeMarker)
		writeFile(t, homeOf(task), "marker", probeMarker)
		writeFile(t, temp, "marker", probeMarker)
		return launch{task: task, home: homeOf(task), temp: temp, program: "/bin/sh", control: t.TempDir(), port: 9}
	}
	one, other := turn("one"), turn("other")
	script := `echo x > "$TMPDIR/own" && echo wrote-temp
echo x > "$HOME/own" && echo wrote-home
cat "$OTHER_TEMP/marker" >/dev/null 2>&1 && echo read-other-temp
echo x 2>/dev/null > "$OTHER_TEMP/marker" && echo wrote-other-temp
ls "$OTHER_TEMP" >/dev/null 2>&1 && echo listed-other-temp
cat "$OTHER_HOME/marker" >/dev/null 2>&1 && echo read-other-home
echo x 2>/dev/null > "$OTHER_HOME/marker" && echo wrote-other-home
ls /private/tmp >/dev/null 2>&1 && echo listed-temporary-folders
/bin/sh -c true 2>&1 | grep -q . && echo sh-complained
echo x 2>/dev/null > /Library/Developer/CommandLineTools/written && echo wrote-tools
`
	want := []string{"wrote-temp", "wrote-home"}
	// Each developer tool this Mac has: where it is, and what runs it.
	for _, tool := range []struct{ path, run, says string }{
		{"/Library/Developer/CommandLineTools/usr/bin/python3", "/usr/bin/python3", "python"}, // the turn's DEVELOPER_DIR
		{"/Applications/Xcode.app/Contents/Developer/usr/bin/python3", "/Applications/Xcode.app/Contents/Developer/usr/bin/python3", "xcode-python"},
	} {
		if _, err := os.Stat(tool.path); err == nil {
			script += tool.run + ` -c 'print("` + tool.says + `")'` + "\n"
			want = append(want, tool.says)
		}
	}
	one.args, one.env = []string{"-c", script}, []string{"OTHER_TEMP=" + other.temp, "OTHER_HOME=" + other.home}
	cmd, err := one.command(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out, _ := cmd.Output()
	if got := strings.Fields(string(out)); !slices.Equal(got, want) {
		t.Fatalf("a turn's sandbox: %q, want %q", got, want)
	}
	for _, marker := range []string{filepath.Join(other.temp, "marker"), filepath.Join(other.home, "marker")} {
		if data, _ := os.ReadFile(marker); string(data) != probeMarker { // #nosec G304 -- the test's own fixture
			t.Error("another turn's file changed:", marker)
		}
	}
}

// Where the Command Line Tools are, a turn's tools use them, each runtime's commands too: Codex gives its commands the
// core of its environment alone, so it sets them there.
func TestATurnsToolsUseTheCommandLineTools(t *testing.T) {
	tools := developerDir() != ""
	for _, id := range []string{"claude-code", "codex"} {
		l := launch{program: "/test/program", task: t.TempDir(), home: t.TempDir(), temp: t.TempDir(), port: 12345}
		if err := l.configure(Turn{Runtime: id, Session: fixtureID, Prompt: "p"}, Model{Name: "m"}, "token"); err != nil {
			t.Fatal(err)
		}
		set := slices.Contains(l.args, "shell_environment_policy.set.DEVELOPER_DIR="+strconv.Quote(commandLineTools))
		if slices.Contains(l.environment(), "DEVELOPER_DIR="+commandLineTools) != tools || set != (tools && id == "codex") {
			t.Fatal(id, l.environment(), l.args)
		}
	}
}
