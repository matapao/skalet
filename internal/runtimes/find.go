package runtimes

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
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

// errand runs a runtime's program for its output, in the sandbox, in its folder, bounded by errandTime; its error says
// how it ended.
func errand(ctx context.Context, box Sandbox, d *Driver, program, folder string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, errandTime)
	defer cancel()
	cmd, err := box.Errand(ctx, d.ID, program, folder, args)
	if err != nil {
		return nil, err
	}
	groupOf(cmd)
	cmd.Cancel = func() error { killGroup(cmd); return nil }
	// What it started may hold its output open after it ends.
	cmd.WaitDelay = 2 * time.Second
	return cmd.Output()
}
