//go:build !windows

package tasksandbox

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A turn's prompt and an app's instructions, within their limits.
func TestATurnsInputIsBounded(t *testing.T) {
	ok := []string{"Our company writes in Norwegian.", "This unit answers within a day."}
	if err := CheckInput("Write the report.", ok); err != nil {
		t.Fatal(err)
	}
	if err := CheckInput(strings.Repeat("p", MaxPromptBytes), nil); err != nil {
		t.Fatal("a prompt at its limit:", err)
	}
	long := strings.Repeat("i", MaxInstructionBytes)
	for name, c := range map[string]struct {
		prompt       string
		instructions []string
	}{
		"no prompt":                 {"", nil},
		"a prompt over its limit":   {strings.Repeat("p", MaxPromptBytes+1), nil},
		"too many instructions":     {"p", slices.Repeat([]string{"i"}, MaxInstructions+1)},
		"an empty instruction":      {"p", []string{" \n "}},
		"an instruction too long":   {"p", []string{long + "i"}},
		"a NUL in an instruction":   {"p", []string{"a\x00b"}},
		"instructions too long all": {"p", []string{long, long, "i"}},
	} {
		if err := CheckInput(c.prompt, c.instructions); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := CheckInput("p", []string{long, long}); err != nil {
		t.Error("instructions at their limit together:", err)
	}
}

// Each runtime gets an app's instructions, and only when there are some, never on its command line: Claude Code from
// a file, Codex on standard input ahead of the prompt.
func TestInstructionsGoThroughEachRuntimesOwnSetting(t *testing.T) {
	task := t.TempDir()
	instructions := []string{"First.", `Second, "quoted".`}
	claude := launch{task: task, home: homeOf(task), port: 4100}
	if err := claude.configure(Turn{Runtime: "claude-code", Session: "s", Instructions: instructions}, Model{Name: "opus"}, "token"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(homeOf(task), ".config", "claude", claudeInstructions)
	at := slices.Index(claude.args, "--append-system-prompt-file")
	if at < 0 || at+1 >= len(claude.args) || claude.args[at+1] != file || slices.Contains(claude.args, "--append-system-prompt") {
		t.Fatalf("Claude Code's arguments: %q", claude.args)
	}
	// On its own sign-in, outside Skalet's sandbox, it reads them from the turn's control folder, which no agent
	// reaches, so no process left in the task can swap them for a link out of it.
	control := t.TempDir()
	own := launch{task: task, control: control, port: 4100}
	if err := own.configure(Turn{Runtime: "claude-code", Session: "s", Instructions: instructions}, Model{Own: t.TempDir()}, "token"); err != nil {
		t.Fatal(err)
	}
	if err := own.writeInstructions(nil, instructions); err != nil {
		t.Fatal(err)
	}
	at = slices.Index(own.args, "--append-system-prompt-file")
	if at < 0 || at+1 >= len(own.args) || own.args[at+1] != filepath.Join(control, claudeInstructions) {
		t.Fatalf("Claude Code's arguments on its own sign-in: %q", own.args)
	}
	if data, err := os.ReadFile(filepath.Join(control, claudeInstructions)); err != nil || string(data) != "First.\n\nSecond, \"quoted\"." { // #nosec G304 -- the test's control folder
		t.Fatalf("%q %v", data, err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Error("instructions for the runtime's own sign-in were written in the task:", err)
	}
	codex := launch{task: task, port: 4100}
	if err := codex.configure(Turn{Runtime: "codex", Session: "s", Instructions: instructions}, Model{Name: "gpt"}, "token"); err != nil {
		t.Fatal(err)
	}
	for _, arg := range codex.args {
		if strings.Contains(arg, "First.") || strings.Contains(arg, "quoted") || strings.Contains(arg, "developer_instructions") {
			t.Fatalf("Codex's instructions are on its command line: %q", codex.args)
		}
	}
	if got := input(Turn{Runtime: "codex", Prompt: "Do it.", Instructions: instructions}, task); got != "First.\n\nSecond, \"quoted\".\n\nDo it." {
		t.Fatalf("Codex's input: %q", got)
	}
	if got := input(Turn{Runtime: "claude-code", Prompt: "Do it.", Instructions: instructions}, task); got != "Do it." {
		t.Fatalf("Claude Code's input carries its instructions: %q", got)
	}
	for _, runtime := range []string{"claude-code", "codex"} {
		none := launch{task: task, port: 4100}
		if err := none.configure(Turn{Runtime: runtime, Session: "s"}, Model{Name: "m"}, "token"); err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(none.args, " ")
		if strings.Contains(joined, "append-system-prompt") || strings.Contains(joined, "developer_instructions") {
			t.Errorf("%s without instructions: %q", runtime, none.args)
		}
	}
}

// Run writes Claude Code's instructions into its own folder in the runtime's home for the turn, and takes them away for
// a turn without; input over its limits starts nothing.
func TestRunWritesClaudeCodesInstructionsInItsHome(t *testing.T) {
	r, program := standIn(t)
	home := r.home
	turn := Turn{Runtime: "claude-code", Folder: standInTask, Session: "session-1", Prompt: "Work.", Instructions: []string{"One.", "Two."}}
	token := strings.Repeat("t", 32)
	run := func(turn Turn) error {
		return r.Run(t.Context(), turn, program, Model{Name: "opus"}, token, 4100, func(Event) error { return nil })
	}
	_ = run(turn) // the stand-in can't complete the turn; what it was given is what's checked
	file := filepath.Join(homeOf(filepath.Join(home, "tasks", standInTask)), ".config", "claude", claudeInstructions)
	data, err := os.ReadFile(file) // #nosec G304 -- the test's own runtime home
	if err != nil || string(data) != "One.\n\nTwo." {
		t.Fatalf("%q %v", data, err)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the instructions' file: %v %v", info, err)
	}
	turn.Instructions = nil
	_ = run(turn)
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Error("a turn without instructions kept the last turn's:", err)
	}
	turn.Instructions = slices.Repeat([]string{"x"}, MaxInstructions+1)
	if err := run(turn); err == nil || err.Error() != "invalid native turn" {
		t.Errorf("too many instructions: %v", err)
	}
}

// standIn is a service home with the task standInTask and a stand-in runtime in its own installation that fails.
func standIn(t *testing.T) (*Runner, string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(home, ".local", "bin", "claude")
	for _, dir := range []string{filepath.Join(home, "tasks", standInTask), filepath.Dir(program), filepath.Join(home, ".skalet-task-records")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(program, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil { // #nosec G306 -- a stand-in runtime that fails
		t.Fatal(err)
	}
	return &Runner{home: home}, program
}

const standInTask = "0b6f4a52-3c5d-4e6f-8a7b-9c0d1e2f3a4b"

// A workspace another turn holds is busy, by its own error, whether reached by its session or by its name.
func TestAWorkspaceInUseIsBusy(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := Runner{home: home}
	first, err := r.OpenWorkspace(t.Context(), "notes", "claude-code", "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err := first.Bind("session-9"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.OpenWorkspace(t.Context(), "notes", "claude-code", "", "session-9"); !errors.Is(err, ErrWorkspaceBusy) {
		t.Fatal("the same session's workspace, held:", err)
	}
	named, err := r.OpenWorkspace(t.Context(), "notes", "codex", "draft", "")
	if err != nil {
		t.Fatal(err)
	}
	defer named.Close()
	if _, err := r.OpenWorkspace(t.Context(), "notes", "codex", "draft", ""); !errors.Is(err, ErrWorkspaceBusy) {
		t.Fatal("the same named folder, held:", err)
	}
}
