package runtimes

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// errandTime bounds Skalet's errands with a runtime (its version, its status): the core's askMs.
const errandTime = 20 * time.Second

// systemBins are where installers put a program on macOS and Linux, after the home's .local/bin: the core's unixPlaces.
var systemBins = []string{"/opt/homebrew/bin", "/usr/local/bin", "/home/linuxbrew/.linuxbrew/bin"}

// places are where a driver's program is looked for before PATH, in the core's order: an app started from the desktop
// doesn't get the shell's PATH, so the installers' folders come first.
func (h *Runtimes) places(d *Driver) []string {
	home := h.home()
	if runtime.GOOS == "windows" {
		appData := firstOf(os.Getenv("APPDATA"), filepath.Join(home, "AppData", "Roaming"))
		localAppData := firstOf(os.Getenv("LOCALAPPDATA"), filepath.Join(home, "AppData", "Local"))
		npm := filepath.Join(appData, "npm", d.Program+".cmd")
		if d == Codex {
			return []string{filepath.Join(localAppData, "Programs", "OpenAI", "Codex", "bin", "codex.exe"), npm}
		}
		return []string{filepath.Join(home, ".local", "bin", d.Program+".exe"), npm}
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
		exts = []string{".exe", ".cmd", ""}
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

// find is a driver's program: where the owner showed Skalet, else where its installers put it, else on PATH, as
// The core's findProgram; or "" when it isn't on this device.
func (h *Runtimes) find(d *Driver) (program string, chosen bool) {
	if at := h.chosen(d); at != "" && isFile(at) {
		return at, true
	}
	for _, place := range append(h.places(d), onPath(d.Program)...) {
		if isFile(place) {
			return place, false
		}
	}
	return "", false
}

// isFile is whether a regular file is there, following links, as Node's statSync(file).isFile().
func isFile(file string) bool {
	info, err := os.Stat(file)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular()
}

func firstOf(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// shimTarget is where a Windows .cmd shim of npm's points: "%dp0%\..." or "%~dp0\...", as the core's realProgram.
var shimTarget = regexp.MustCompile(`(?i)"%~?dp0%?\\([^"]+)"`)

// realProgram is the program behind a link, or behind npm's .cmd shim on Windows: its last target that isn't node.
func realProgram(file string) string {
	if runtime.GOOS == "windows" && (strings.HasSuffix(strings.ToLower(file), ".cmd") || strings.HasSuffix(strings.ToLower(file), ".bat")) {
		text, err := os.ReadFile(file) // #nosec G304 -- the shim found where npm puts it
		if err != nil {
			return file
		}
		target := ""
		for _, m := range shimTarget.FindAllStringSubmatch(string(text), -1) {
			if base := strings.ToLower(filepath.Base(m[1])); base != "node" && base != "node.exe" {
				target = m[1]
			}
		}
		if target == "" {
			return file
		}
		return filepath.Join(filepath.Dir(file), target)
	}
	if real, err := filepath.EvalSymlinks(file); err == nil {
		return real
	}
	return file
}

// command is how a runtime's program runs: itself, or, when it is npm's wrapper (a .js file that needs Node), on the
// Node that apps run on. The context ends it.
func (h *Runtimes) command(ctx context.Context, program string, args, env []string) (*exec.Cmd, error) {
	real := realProgram(program)
	switch strings.ToLower(filepath.Ext(real)) {
	case ".js", ".mjs", ".cjs":
		node, nodeEnv, ok := "", []string(nil), false
		if h.o.Node != nil {
			node, nodeEnv, ok = h.o.Node(ctx)
		}
		if !ok {
			return nil, errors.New(filepath.Base(program) + " here is npm's, which runs on Node, and this device has none")
		}
		// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- the runtime's own program, on the apps' Node
		cmd := exec.CommandContext(ctx, node, append([]string{real}, args...)...) // #nosec G204 -- the runtime's own program, on the apps' Node
		cmd.Env = slices.Concat(env, nodeEnv)
		return cmd, nil
	}
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- the runtime's own program, where its installers put it or the owner showed it
	cmd := exec.CommandContext(ctx, real, args...) // #nosec G204 -- the runtime's own program, where its installers put it or the owner showed it
	cmd.Env = env
	return cmd, nil
}

// errand runs a runtime's program for its output, bounded by errandTime; its error says how it ended.
func (h *Runtimes) errand(ctx context.Context, d *Driver, program, folder string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, errandTime)
	defer cancel()
	cmd, err := h.command(ctx, program, args, errandEnv(d, folder))
	if err != nil {
		return nil, err
	}
	groupOf(cmd)
	cmd.Cancel = func() error { killGroup(cmd); return nil }
	// What it started may hold its output open after it ends.
	cmd.WaitDelay = 2 * time.Second
	return cmd.Output()
}

// errandEnv is a runtime's environment for Skalet's errands with it (its version, its status, its sign-in), as
// The core's agentEnv: Skalet's own, without the marks of an agent it runs inside, the core's run values or Skalet's own
// variables, and without another folder or a credential that would make it some other sign-in than the one in its
// folder; then that folder.
func errandEnv(d *Driver, folder string) []string {
	drop := map[string]bool{"ELECTRON_RUN_AS_NODE": true, "CLAUDECODE": true, "CLAUDE_CODE_ENTRYPOINT": true}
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
		if drop[name] || strings.HasPrefix(name, "CORE_VALUE_") || strings.HasPrefix(name, "SKALET_") {
			continue
		}
		env = append(env, pair)
	}
	return append(env, d.folderVar+"="+folder)
}
