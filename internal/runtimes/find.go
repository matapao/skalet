package runtimes

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"skalet.app/skalet/internal/device"
)

// errandTime bounds Skalet's errands with a runtime (its version, its status): each answers in seconds, so one that
// takes this long is stuck, and the owner's view of the runtimes doesn't wait on it.
const errandTime = 20 * time.Second

// systemBins are where installers put a program on macOS and Linux, after the home's .local/bin.
var systemBins = []string{"/opt/homebrew/bin", "/usr/local/bin", "/home/linuxbrew/.linuxbrew/bin"}

// places are where a driver's program is looked for before PATH: a service the system starts doesn't get the shell's
// PATH, so the installers' folders come first.
func (h *Runtimes) places(d *Driver) []string {
	home := h.home()
	if runtime.GOOS == "windows" {
		localAppData := firstOf(os.Getenv("LOCALAPPDATA"), filepath.Join(home, "AppData", "Local"))
		if d == Codex {
			return []string{filepath.Join(localAppData, "Programs", "OpenAI", "Codex", "bin", "codex.exe")}
		}
		return []string{filepath.Join(home, ".local", "bin", d.Program+".exe")}
	}
	list := []string{filepath.Join(home, ".local", "bin", d.Program)}
	for _, bin := range h.bins {
		list = append(list, filepath.Join(bin, d.Program))
	}
	return list
}

// onPath are a program's places in the folders PATH names in full: one relative to where Skalet happens to be holds
// none of the person's.
func onPath(program string) []string {
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{".exe"}
	}
	list := []string{}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.IsAbs(dir) {
			for _, ext := range exts {
				list = append(list, filepath.Join(dir, program+ext))
			}
		}
	}
	return list
}

// find is a driver's program: where the owner showed Skalet, else where its installers put it, else on PATH; or "" when
// it isn't on this device.
func (h *Runtimes) find(d *Driver) (program string, chosen bool) {
	if at := h.chosen(d); at != "" {
		if _, err := device.VendorProgram(at); err == nil {
			return at, true
		}
	}
	for _, place := range append(h.places(d), onPath(d.Program)...) {
		if _, err := device.VendorProgram(place); err == nil {
			return place, false
		}
	}
	return "", false
}

// isFile is whether a regular file is there, following links, including links.
func isFile(file string) bool {
	info, err := os.Stat(file)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular()
}

// Program locates a runtime without executing even its version command. The native runner
// separately checks the real executable and its installation directory before starting it.
func (h *Runtimes) Program(id string) string {
	for _, d := range Drivers {
		if d.ID == id {
			at, _ := h.find(d)
			return at
		}
	}
	return ""
}

func firstOf(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// command is a runtime's program with args, in its folder: in the sandbox where there is one, else an independently
// installed vendor program, with the environment errandEnv gives it.
func (h *Runtimes) command(ctx context.Context, d *Driver, program, folder string, args []string) (*exec.Cmd, error) {
	if h.o.Sandbox != nil {
		return h.o.Sandbox.Errand(ctx, d.ID, program, folder, args)
	}
	real, err := device.VendorProgram(program)
	if err != nil {
		return nil, err
	}
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- the runtime's own program, where its installers put it or the owner showed it
	cmd := exec.CommandContext(ctx, real, args...) // #nosec G204 -- the runtime's own program, where its installers put it or the owner showed it
	cmd.Env = errandEnv(d, folder)
	return cmd, nil
}

// errand runs a runtime's program for its output, bounded by errandTime; its error says how it ended.
func (h *Runtimes) errand(ctx context.Context, d *Driver, program, folder string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, errandTime)
	defer cancel()
	cmd, err := h.command(ctx, d, program, folder, args)
	if err != nil {
		return nil, err
	}
	groupOf(cmd)
	cmd.Cancel = func() error { killGroup(cmd); return nil }
	// What it started may hold its output open after it ends.
	cmd.WaitDelay = 2 * time.Second
	return cmd.Output()
}

// errandEnv is a runtime's environment for Skalet's errands with it (its version, its status, its sign-in): Skalet's
// own, without the marks of an agent it runs inside or Skalet's own variables, and without another folder or a
// credential that would make it some other sign-in than the one in its folder; then that folder.
func errandEnv(d *Driver, folder string) []string {
	drop := map[string]bool{"CLAUDECODE": true, "CLAUDE_CODE_ENTRYPOINT": true}
	for _, other := range Drivers {
		drop[other.folderVar] = true
	}
	for _, name := range d.ownSignIn {
		drop[name] = true
	}
	env := []string{}
	for _, pair := range os.Environ() {
		name, _, _ := strings.Cut(pair, "=")
		if runtime.GOOS == "windows" {
			name = strings.ToUpper(name)
		}
		if drop[name] || strings.HasPrefix(name, "SKALET_") {
			continue
		}
		env = append(env, pair)
	}
	return append(env, d.folderVar+"="+folder)
}
