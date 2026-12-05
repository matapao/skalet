package tasksandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/device"
)

// Runner exists only in a service whose native boundary passed its local checks.
type Runner struct {
	home string
	mu   sync.Mutex
	open map[string]*holder // the folders its workspaces hold now, by folder (holding)
}

// Open is called after serve checks the service token, group membership and OS home.
func Open(ctx context.Context, home string) (*Runner, Report) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return nil, Report{Backend: Backend(), Problem: "Native task execution requires a supported desktop operating system."}
	}
	account, err := user.Current()
	if err != nil || home == "" || !filepath.IsAbs(home) || filepath.Clean(account.HomeDir) != home ||
		account.Uid == "0" || !serviceName(account.Username) {
		return nil, Report{Backend: Backend(), Problem: "A verified, non-administrator Skalet service account is required."}
	}
	report := Verify(ctx, home)
	if !report.Passed {
		return nil, report
	}
	// Current BaseContainer can grant access to files outside a policy through the
	// ALL APPLICATION PACKAGES SID. A single successful fixture cannot rule out those
	// grants elsewhere on the host. Do not admit a real task on these semantics.
	if runtime.GOOS == "windows" {
		report.Passed = false
		report.Problem = "This MXC policy cannot exclude implicit Windows package grants outside the task."
		return nil, report
	}
	return &Runner{home: home}, report
}

func serviceName(s string) bool {
	if runtime.GOOS == "windows" {
		host, err := os.Hostname()
		return err == nil && strings.EqualFold(s, host+`\skalet`)
	}
	return runtime.GOOS == "darwin" && s == "_skalet"
}

var taskID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
var sessionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

func (r *Runner) folder(id string) (string, error) {
	if !taskID.MatchString(id) {
		return "", errors.New("invalid task folder")
	}
	expected := filepath.Join(r.home, "tasks", id)
	actual, err := filepath.EvalSymlinks(expected)
	if err != nil || actual != expected {
		return "", errors.New("task folder unavailable")
	}
	st, err := os.Stat(actual) // #nosec G703 -- direct UUID child of the verified service home, without links.
	if err != nil || !st.IsDir() {
		return "", errors.New("task folder unavailable")
	}
	return actual, nil
}

// Program accepts standalone native installations only. A user home, task, shim or
// entire package tree is never mounted to make an executable work. Codex's installer keeps its program in a package of
// its own under its home folder (.codex/packages/standalone/releases/<version>), its link in .local/bin.
func (r *Runner) Program(candidate string) (string, error) {
	invalid := errors.New("a standalone runtime executable in the Skalet service or system installation is required")
	if !filepath.IsAbs(candidate) {
		return "", invalid
	}
	real, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", invalid
	}
	roots := []string{filepath.Join(r.home, ".local"), filepath.Join(r.home, codexReleases), "/usr/local", "/opt/homebrew"}
	if runtime.GOOS == "windows" {
		roots = []string{filepath.Join(r.home, "AppData", "Local", "Programs"), filepath.Join(r.home, ".local"), os.Getenv("ProgramFiles")}
	}
	underInstall := slices.ContainsFunc(roots, func(root string) bool {
		rel, err := filepath.Rel(root, real)
		return filepath.IsAbs(root) && err == nil && filepath.IsLocal(rel)
	})
	if underInstall {
		return device.VendorProgram(candidate)
	}
	return "", invalid
}

// codexReleases is where Codex's installer keeps each release of its package, under the service's home.
var codexReleases = filepath.Join(".codex", "packages", "standalone", "releases")

// packageOf is what a runtime's sandbox reads and runs of program (PACKAGE): the release of the package Codex's
// installer keeps, which the program runs its own tools from, or else the program alone.
func packageOf(program string) string {
	for dir := filepath.Dir(program); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if strings.HasSuffix(filepath.Dir(dir), string(filepath.Separator)+codexReleases) {
			return dir
		}
	}
	return program
}

// Limits of a turn's input, held by the service to an app's request and by Run to what it starts.
const (
	// MaxPromptBytes is one turn's request: a long task with pasted material, well within either runtime's context.
	// It reaches the runtime on its standard input, never its command line.
	MaxPromptBytes = 64 << 10
	// MaxInstructionBytes is one of an app's own instructions, its people's standing guidance (a company's, a
	// unit's): a long policy text.
	MaxInstructionBytes = 32 << 10
	// MaxInstructions is how many an app gives one turn: a few layers of guidance, not a library.
	MaxInstructions = 8
	// MaxInstructionsBytes is all of them together: the runtime's system prompt carries them on every request.
	MaxInstructionsBytes = 64 << 10
)

// ToolWait is how long a runtime waits for a call of one of Skalet's tools (profiles: Codex's tool_timeout_sec,
// Claude Code's MCP_TOOL_TIMEOUT): long enough for an app's page to ask the person before it answers, with a minute
// to spare for Skalet's own answer when none comes.
const ToolWait = 11 * time.Minute

// TurnTime bounds a whole turn, here and in Windows' container: a runtime that hangs ends, and its turn slot comes back.
// A long job is several turns, each resuming the last.
const TurnTime = 10 * time.Minute

// CheckInput is why a turn's prompt or an app's instructions can't run, or nil.
func CheckInput(prompt string, instructions []string) error {
	if prompt == "" || len(prompt) > MaxPromptBytes {
		return fmt.Errorf("a turn's request is from 1 byte to %d KiB", MaxPromptBytes>>10)
	}
	if len(instructions) > MaxInstructions {
		return fmt.Errorf("a turn takes at most %d instructions", MaxInstructions)
	}
	total := 0
	for _, text := range instructions {
		if strings.TrimSpace(text) == "" || len(text) > MaxInstructionBytes || strings.ContainsRune(text, 0) {
			return fmt.Errorf("each instruction is text of 1 byte to %d KiB", MaxInstructionBytes>>10)
		}
		total += len(text)
	}
	if total > MaxInstructionsBytes {
		return fmt.Errorf("a turn's instructions are at most %d KiB together", MaxInstructionsBytes>>10)
	}
	return nil
}

// Turn is submitted only by Skalet's engine while it holds this workspace's lock. Instructions are an app's
// own (Skalet's own turns have none), given through each runtime's own setting for them.
type Turn struct {
	Runtime      string   `json:"runtime"`
	Folder       string   `json:"folder"`
	Session      string   `json:"session"`
	Resume       bool     `json:"resume"`
	Prompt       string   `json:"prompt"`
	Effort       string   `json:"effort"`
	Instructions []string `json:"instructions,omitempty"`
	// Reads is the task folder of the turn this one answers: its working folder, read-only (reading.go).
	Reads string `json:"reads,omitempty"`
	// Files are files of the task an app's page gives the turn, told on a session's first turn (turn_files.go).
	Files []File `json:"files,omitempty"`
}

type Event struct {
	Type    string `json:"type"`
	Session string `json:"session,omitempty"`
	Text    string `json:"text,omitempty"`
}

// Run starts the vendor executable only through the same native policy as Verify.
// The only capability inside is for the ephemeral listener, which expires with the turn.
func (r *Runner) Run(ctx context.Context, t Turn, candidate string, m Model, token string, port int, emit func(Event) error) error {
	if r == nil || (t.Runtime != "codex" && t.Runtime != "claude-code") || !sessionID.MatchString(t.Session) ||
		CheckInput(t.Prompt, t.Instructions) != nil || (m.Name == "" && m.Own == "") || len(token) < 32 || port < 1 || port > 65535 {
		return errors.New("invalid native turn")
	}
	task, err := r.folder(t.Folder)
	if err != nil {
		return err
	}
	if m.Own != "" {
		if m.Own, err = ownFolder(m.Own); err != nil {
			return err
		}
	}
	reads := ""
	if t.Reads != "" {
		if reads, err = r.folder(t.Reads); err != nil || reads == task || t.Resume {
			return errors.New("a turn reads another task's folder, in a session of its own")
		}
	}
	program, err := r.Program(candidate)
	if err != nil {
		return err
	}
	// A cancelled turn may end before its runtime's process has exited: keep a lock of the service's own for the native
	// process's whole lifetime, across service instances.
	record, err := lockWorkspace(filepath.Join(r.home, ".skalet-task-records", t.Folder+".launch.lock"))
	if err != nil {
		return errors.New("the task could not take its native execution lock")
	}
	defer func() { _ = record.Close() }()
	workspace, err := os.OpenRoot(task)
	if err != nil {
		return err
	}
	defer func() { _ = workspace.Close() }()
	if err := CheckFiles(workspace, t.Files); err != nil {
		return err
	}
	home, err := runtimeHome(ctx, task)
	if err != nil {
		return err
	}
	kept, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer func() { _ = kept.Close() }()
	state := "codex"
	if t.Runtime == "claude-code" {
		state = "claude"
	}
	// A previous turn can create links inside the runtime's home. The trusted service may
	// create cache directories only through a traversal-resistant handle to that home.
	if err := kept.MkdirAll(filepath.Join(".config", state), 0700); err != nil {
		return err
	}
	temp, removeTemp, err := turnTemp()
	if err != nil {
		return err
	}
	defer removeTemp()
	control, err := os.MkdirTemp(filepath.Join(r.home, ".skalet-task-records"), "launch-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(control) }()
	ctx, cancel := context.WithTimeout(ctx, TurnTime)
	defer cancel()
	l := launch{program: program, task: task, home: home, temp: temp, control: control, port: port, reads: reads, own: m.Own}
	if t.Runtime == "claude-code" {
		if err := l.writeInstructions(kept, t.Instructions); err != nil {
			return err
		}
	}
	if err := l.configure(t, m, token); err != nil {
		return err
	}
	cmd, err := l.command(ctx)
	if err != nil {
		return err
	}
	cmd.Stdin = strings.NewReader(input(t, task))
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	finish := processTree(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	defer finish()
	if err := readTurn(out, t, emit); err != nil {
		cancel()
		_ = cmd.Wait()
		return err
	}
	if err := cmd.Wait(); err != nil {
		return errors.New("the isolated runtime could not complete this turn")
	}
	return ctx.Err()
}

// ownFolder is a runtime's own folder, where Skalet keeps it in its account folder: a folder private to this user, by
// its real name, which Seatbelt matches.
func ownFolder(folder string) (string, error) {
	invalid := errors.New("a runtime's own folder is a private folder, named in full")
	real, err := filepath.EvalSymlinks(folder)
	if err != nil || !filepath.IsAbs(folder) {
		return "", invalid
	}
	st, err := os.Stat(real) // #nosec G703 -- a folder of Skalet's own account folder, as the service named it.
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		return "", invalid
	}
	return real, nil
}

// Errand starts nothing yet: it is a runtime's own program outside a turn (asked its version or its sign-in, or signing
// in), confined to the runtime's own folder by seatbelt.sb, own.sb and callback.sb: it reaches its maker's servers over
// HTTPS, and a sign-in's page may call it back on this computer. Its folder is its home, its state and its temporary
// folder.
func (r *Runner) Errand(ctx context.Context, id, candidate, folder string, args []string) (*exec.Cmd, error) {
	variable := map[string]string{"claude-code": "CLAUDE_CONFIG_DIR", "codex": "CODEX_HOME"}[id]
	if r == nil || variable == "" {
		return nil, errors.New("invalid runtime errand")
	}
	program, err := r.Program(candidate)
	if err != nil {
		return nil, err
	}
	own, err := ownFolder(folder)
	if err != nil {
		return nil, err
	}
	return errand(ctx, variable, program, own, args)
}

// errand is a runtime's program, named by its variable for its folder, confined to that folder, on macOS.
func errand(ctx context.Context, variable, program, folder string, args []string) (*exec.Cmd, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New("a runtime's errands run in its sandbox on macOS only")
	}
	// #nosec G204 G702 -- only the system's sandbox is started, with separate arguments.
	cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append([]string{"-D", "PROGRAM=" + program, "-D", "PACKAGE=" + packageOf(program), "-D", "RUNTIME=" + folder,
		"-p", seatbelt + ownRules + callbackRules, "--", program}, args...)...)
	cmd.Dir = folder
	cmd.Env = []string{"HOME=" + folder, "TMPDIR=" + folder, "PATH=/usr/bin:/bin", variable + "=" + folder,
		"CLAUDE_CODE_TMPDIR=" + folder, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1"}
	return cmd, nil
}
