package runtimes

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/web"
)

// installTime is how long a maker's installer may run: it downloads one program, a few hundred megabytes at most, and
// sets it up in the home, which takes minutes on a slow line; one still going after this has stopped answering.
var installTime = 10 * time.Minute

// installShownLines is how many of its last lines the launcher shows of what an installer said: enough for its
// progress or its reason, never a whole log.
const installShownLines = 12

// running is an install's state while its installer runs; it ends done or failed, as a sign-in does.
const running = "running"

// unixPath is the PATH an installer runs with on macOS and Linux: the system's own folders, where the programs its
// script calls are (curl, tar, uname, shasum), and nothing of the person's.
const unixPath = "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

// windowsPassed are the variables of Skalet's own Windows profile an installer runs with: where the profile's folders
// are and who it is, which the makers' scripts use to place the program; nothing else of Skalet's environment.
var windowsPassed = []string{"SystemRoot", "SystemDrive", "windir", "ComSpec", "PATHEXT", "USERPROFILE", "HOMEDRIVE",
	"HOMEPATH", "APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "USERNAME", "USERDOMAIN", "COMPUTERNAME", "ProgramData",
	"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "CommonProgramFiles", "OS", "PROCESSOR_ARCHITECTURE",
	"NUMBER_OF_PROCESSORS"}

// installer is how a runtime's maker installs it, its own documented command, which Skalet runs as it is.
type installer struct {
	maker   string // whose installer it is, as the launcher names it
	unix    string // the maker's command on macOS and Linux
	shell   string // the shell that runs that command, as the maker's command pipes into it
	windows string // the maker's command in PowerShell
}

// InstallView is what the launcher shows of a runtime's last install from here: how it goes, and the end of what its
// installer said (the maker's own output: an installer is given no credential to say).
type InstallView struct {
	State string  `json:"state"` // running, done or failed
	Said  string  `json:"said"`  // its last lines, without a terminal's control sequences
	Error *string `json:"error"`
}

// install is a runtime's installer, running or ended.
type install struct {
	d        *Driver
	cmd      *exec.Cmd
	stop     context.CancelFunc
	finished chan struct{} // closed once it has ended and its state says how

	mu        sync.Mutex
	said      []byte // the end of what it said, both outputs as they came
	state     string
	failure   string
	endedHere string // why Skalet ended it, which is what it says then
}

// installable is whether a maker's installer runs on this system: the makers publish one for these.
func installable(goos string) bool {
	return goos == "darwin" || goos == "linux" || goos == "windows"
}

// installCommand is a driver's installer on goos: the maker's command, run by the system's own shell, or PowerShell from
// System32 on Windows; never anything a request says.
func installCommand(d *Driver, goos, systemRoot string) ([]string, error) {
	switch {
	case goos == "windows":
		powershell := strings.TrimRight(systemRoot, `\`) + `\System32\WindowsPowerShell\v1.0\powershell.exe`
		return []string{powershell, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
			d.installer.windows}, nil
	case installable(goos):
		return []string{d.installer.shell, "-c", d.installer.unix}, nil
	}
	return nil, errors.New(d.installer.maker + " publishes no installer of " + d.Name + " for this system")
}

// systemCommand is installCommand on this system.
func systemCommand(d *Driver) ([]string, error) {
	return installCommand(d, runtime.GOOS, firstOf(os.Getenv("SystemRoot"), `C:\Windows`))
}

// installEnv is an installer's environment: on macOS and Linux the home and the user Skalet runs as, the system's PATH,
// the language and the temporary folder; on Windows the profile's own variables (windowsPassed) and the system's
// PATH. Never a runtime's sign-in variables, nor Skalet's own.
func installEnv(goos, home, name string, getenv func(string) string) []string {
	if goos == "windows" {
		env := []string{}
		for _, variable := range windowsPassed {
			if value := getenv(variable); value != "" {
				env = append(env, variable+"="+value)
			}
		}
		root := firstOf(getenv("SystemRoot"), `C:\Windows`)
		return append(env, "PATH="+strings.Join([]string{root + `\System32`, root, root + `\System32\Wbem`,
			root + `\System32\WindowsPowerShell\v1.0`}, ";"))
	}
	env := []string{"HOME=" + home, "PATH=" + unixPath, "USER=" + name, "LOGNAME=" + name,
		"LANG=" + firstOf(getenv("LANG"), "en_US.UTF-8")}
	if temp := getenv("TMPDIR"); temp != "" {
		env = append(env, "TMPDIR="+temp)
	}
	return env
}

// whoAmI is the name of the user Skalet runs as, whom an installer installs for.
func whoAmI() string {
	if me, err := user.Current(); err == nil && me.Username != "" {
		return me.Username
	}
	return os.Getenv("USER")
}

// Install runs a runtime's maker's own installer, as whoever Skalet runs as, into that user's home, where Skalet looks
// for the program first. It outlives the request that started it, and one runs at a time for each runtime.
func (h *Runtimes) Install(ctx context.Context, d *Driver) error {
	if h.o.Sandbox != nil {
		return web.Fail(http.StatusConflict, d.installer.maker+"'s installer for "+d.Name+" runs outside any sandbox, so Skalet, as its own user, doesn't start it.")
	}
	command, err := h.installer(d)
	if err != nil {
		return web.Fail(http.StatusConflict, err.Error()+".")
	}
	if _, err := os.Stat(command[0]); err != nil {
		return web.Fail(http.StatusConflict, "This system has no "+command[0]+", which "+d.installer.maker+
			"'s installer runs in.")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if i := h.installs[d.ID]; i != nil && i.ended() == "" {
		return web.Fail(http.StatusConflict, d.Name+" is being installed already.")
	}
	run, stop := context.WithTimeout(context.WithoutCancel(ctx), installTime)
	home := h.home()
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- the maker's own command, fixed in its driver
	cmd := exec.CommandContext(run, command[0], command[1:]...) // #nosec G204 -- the maker's own command, fixed in its driver
	cmd.Env = installEnv(runtime.GOOS, home, whoAmI(), os.Getenv)
	cmd.Dir = home
	i := &install{d: d, cmd: cmd, stop: stop, state: running, finished: make(chan struct{})}
	cmd.Stdout, cmd.Stderr = i, i // one writer: exec writes to it from one goroutine at a time
	groupOf(cmd)
	cmd.Cancel = func() error { killGroup(cmd); return nil }
	// What it started may hold its output open after it ends.
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		stop()
		return web.Fail(http.StatusConflict, d.installer.maker+"'s installer could not start: "+err.Error()+".")
	}
	h.installs[d.ID] = i
	go func() {
		err := cmd.Wait()
		if errors.Is(run.Err(), context.DeadlineExceeded) {
			i.end(d.installer.maker + "'s installer ran longer than " + span(installTime) + ".")
		}
		stop()
		h.installEnded(i, err)
	}()
	return nil
}

// installEnded records how an install went: done once Skalet finds the program where the installer put it.
func (h *Runtimes) installEnded(i *install, err error) {
	h.forget(i.d)
	failure := ""
	switch {
	case err != nil:
		i.mu.Lock()
		failure = firstOf(i.endedHere, lastLine(i.said), "The installer ended: "+err.Error()+".")
		i.mu.Unlock()
	default:
		if program, _ := h.find(i.d); program == "" {
			failure = "Its installer finished, but Skalet doesn't find " + i.d.Name + " where it put it."
		}
	}
	i.mu.Lock()
	i.state, i.failure = done, failure
	if failure != "" {
		i.state = failed
	}
	i.mu.Unlock()
	if failure == "" {
		h.note("installed", "Installed "+i.d.Name+" with "+i.d.installer.maker+"'s own installer.")
	} else {
		h.note("install-failed", "Installing "+i.d.Name+" didn't finish.")
	}
	close(i.finished) // after the note, so whoever waits for the end finds it noted
}

func (h *Runtimes) installView(d *Driver) *InstallView {
	h.mu.Lock()
	i := h.installs[d.ID]
	h.mu.Unlock()
	if i == nil {
		return nil
	}
	return i.view()
}

// Write keeps the end of what the installer says, at most saidChars.
func (i *install) Write(p []byte) (int, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.said = append(i.said, p...)
	if extra := len(i.said) - saidChars; extra > 0 {
		i.said = i.said[extra:]
	}
	return len(p), nil
}

// ended is the install's state once it has ended, or "" while it runs.
func (i *install) ended() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.state == running {
		return ""
	}
	return i.state
}

// end ends the installer and all it started, which then says why.
func (i *install) end(why string) {
	i.mu.Lock()
	if i.endedHere == "" {
		i.endedHere = why
	}
	i.mu.Unlock()
	i.stop()
}

func (i *install) view() *InstallView {
	i.mu.Lock()
	defer i.mu.Unlock()
	v := &InstallView{State: i.state, Said: shownLines(i.said, installShownLines)}
	if i.failure != "" {
		failure := i.failure
		v.Error = &failure
	}
	return v
}

// shownLines are the last n lines said, as a terminal would show them: control sequences out, a line that a carriage
// return wrote over as it was last written, and no blank lines.
func shownLines(said []byte, n int) string {
	lines := []string{}
	for line := range strings.SplitSeq(stripVT(strings.ToValidUTF8(string(said), "")), "\n") {
		if at := strings.LastIndex(strings.TrimRight(line, "\r"), "\r"); at >= 0 {
			line = line[at+1:]
		}
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
