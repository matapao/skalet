// Package tasksandbox checks the native session boundary with harmless files and processes.
package tasksandbox

import (
	"context"
	_ "embed"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// A runtime's Seatbelt profile on macOS is made of parts, each a file in profiles/: seatbelt.sb, what any of its programs
// needs to start; task.sb, a session's task folder, the runtime's home beside it, its turn's temporary folder and
// gateway, and Apple's developer tools; own.sb, the runtime's own folder and its maker's servers, and callback.sb, a
// sign-in's page calling it back on this computer, for its errands (runner.go).
var (
	//go:embed profiles/seatbelt.sb
	seatbelt string
	//go:embed profiles/task.sb
	taskRules string
	//go:embed profiles/own.sb
	ownRules string
	//go:embed profiles/callback.sb
	callbackRules string
)

// Backend is the one native launch path for the current desktop.
func Backend() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS Seatbelt"
	case "windows":
		return "Windows MXC ProcessContainer"
	default:
		return "unavailable on this operating system"
	}
}

type launch struct {
	task, program, control string
	home                   string // the runtime's home, beside the task folder (home.go)
	temp                   string // the turn's own temporary folder (home.go)
	reads                  string // the folder a turn answering another reads, as its working folder (reading.go)
	own                    string // the runtime's own folder, when it runs on its own sign-in, in its own sandbox
	args                   []string
	env                    []string // fixed harness settings and temporary credentials for this turn's listener
	port                   int      // This turn's authenticated gateway.
}

// environment is a turn's: the runtime's home as its HOME, never the task folder, whose files are the work's, and the
// turn's temporary folder as its own.
func (l launch) environment() []string {
	env := []string{"HOME=" + l.home, "TMPDIR=" + l.temp, "TMP=" + l.temp, "TEMP=" + l.temp}
	if runtime.GOOS == "windows" {
		env = append(env, "USERPROFILE="+l.home, "LOCALAPPDATA="+l.home, "SystemRoot="+os.Getenv("SystemRoot"))
	} else {
		env = append(env, "PATH=/usr/bin:/bin")
	}
	if dir := developerDir(); dir != "" {
		env = append(env, "DEVELOPER_DIR="+dir)
	}
	return append(env, l.env...)
}

// commandLineTools are Apple's developer tools apart from Xcode. Where they are installed, a turn's tools use them
// (DEVELOPER_DIR), whichever the system selected: /usr/bin's stubs (python3, git, clang) run them in the sandbox, while
// through an Xcode they ask xcodebuild, which needs far more of the system than a turn is given (task.sb).
const commandLineTools = "/Library/Developer/CommandLineTools"

// developerDir is the developer tools a turn's tools use, or none where the system's choice stands.
func developerDir() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	if info, err := os.Stat(commandLineTools); err == nil && info.IsDir() {
		return commandLineTools
	}
	return ""
}

func (l launch) macArgs() []string {
	profile, reading, _ := l.reading()
	args := append([]string{"-D", "TASK=" + l.task, "-D", "HOME=" + l.home, "-D", "TEMP=" + l.temp, "-D", "PROGRAM=" + l.program,
		"-D", "PACKAGE=" + packageOf(l.program), "-D", "GATEWAY=localhost:" + strconv.Itoa(l.port)}, reading...)
	args = append(args, "-p", profile, "--", l.program)
	return append(args, l.args...)
}

func (l launch) command(ctx context.Context) (*exec.Cmd, error) {
	if !filepath.IsAbs(l.task) || !filepath.IsAbs(l.home) || !filepath.IsAbs(l.temp) || !filepath.IsAbs(l.program) || l.port < 1 ||
		l.port > 65535 || (l.reads != "" && !filepath.IsAbs(l.reads)) || (l.own != "" && !filepath.IsAbs(l.own)) {
		return nil, errors.New("invalid native task launch")
	}
	var program string
	var args []string
	switch {
	case l.own != "":
		// On its own sign-in, the runtime holds its sign-in and reaches its maker's servers: in Skalet's sandbox its tools
		// would reach both, and its own sandbox, which keeps them apart (harness.go), can't start inside another
		// (macOS refuses a second Seatbelt). Its own sandbox alone holds the session.
		program, args = l.program, l.args
	case runtime.GOOS == "darwin":
		program, args = "/usr/bin/sandbox-exec", l.macArgs()
	case runtime.GOOS == "windows":
		if _, _, err := l.reading(); err != nil {
			return nil, err
		}
		var err error
		program, args, err = l.windowsCommand()
		if err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("native task checks support macOS and Windows")
	}
	cmd := exec.CommandContext(ctx, program, args...) // #nosec G204 G702 -- only the selected native sandbox is started, with separate arguments.
	cmd.Dir = l.task
	if l.reads != "" {
		cmd.Dir = l.reads
	}
	cmd.Env = l.environment()
	if runtime.GOOS == "windows" && l.own == "" {
		// Do not let the trusted MXC launcher search for DLLs in a task-owned directory.
		// The contained program has its own explicit cwd and environment in mxc.json.
		cmd.Dir = l.control
		cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "ProgramFiles=" + os.Getenv("ProgramFiles"),
			"TEMP=" + l.control, "TMP=" + l.control, "LOCALAPPDATA=" + os.Getenv("LOCALAPPDATA"), "USERPROFILE=" + os.Getenv("USERPROFILE")}
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd, nil
}

// Windows paths come only from the system installation and this process's trusted service environment.
func mxcProgram() (string, error) {
	var candidates []string
	programFiles := os.Getenv("ProgramFiles")
	if !filepath.IsAbs(programFiles) {
		return "", errors.New("the Windows Program Files directory is unavailable")
	}
	for _, folder := range []string{"Microsoft MXC", "Microsoft/MXC", "MXC"} {
		candidates = append(candidates, filepath.Join(programFiles, folder, "wxc-exec.exe"))
	}
	if found, err := exec.LookPath("wxc-exec.exe"); err == nil {
		candidates = append(candidates, found)
	}
	for _, candidate := range candidates {
		real, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(programFiles, real)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		if st, err := os.Stat(real); err == nil && st.Mode().IsRegular() { // #nosec G703 -- canonical child of system Program Files.
			return real, nil
		}
	}
	return "", errors.New("no existing Windows MXC launcher found in Program Files")
}

func taskPort(value string) (int, error) {
	p, err := strconv.Atoi(value)
	if err != nil || p < 1 || p > 65535 {
		return 0, errors.New("invalid verification port")
	}
	return p, nil
}

func refusal(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrNotExist)
}

func singleLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 300 {
		return s[:300]
	}
	return s
}
