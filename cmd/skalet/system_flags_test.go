package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skalet.app/skalet/internal/system"
)

// keptIn points the stand-in system's setup log at a test's own folder.
func keptIn(t *testing.T) string {
	t.Helper()
	log := filepath.Join(t.TempDir(), "setup.log")
	layout := systemLayout
	systemLayout = func() system.Layout {
		l := layout()
		l.SetupLog = log
		return l
	}
	return log
}

// --owner and --owner-local reach the look at who the owner is, as the desktop app says them.
func TestSystemTakesTheOwnerItIsTold(t *testing.T) {
	h := standInSystem(t, false)
	var out, errs bytes.Buffer
	if code := run([]string{"system", "install", "--dry-run", "--owner", "ann"}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if h.asked != (system.Asked{Name: "ann"}) {
		t.Errorf("asked %+v", h.asked)
	}
	if code := run([]string{"system", "uninstall", "--dry-run", "--owner", "ann", "--owner-local", `C:\x`}, &out,
		&errs); code != 0 || h.asked != (system.Asked{Name: "ann", Local: `C:\x`}) {
		t.Errorf("uninstall: exit %d, asked %+v", code, h.asked)
	}
}

// --keep-log keeps what install says in the setup log too, whole: every step, and on failure a last line that says
// why; never a secret. Without an administrator's rights nothing is written.
func TestSystemKeepsItsLogForTheDesktopApp(t *testing.T) {
	standInSystem(t, true)
	log := keptIn(t)
	var out, errs bytes.Buffer
	if code := run([]string{"system", "install", "--keep-log"}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	kept, err := os.ReadFile(log) // #nosec G304 -- the test's own temporary file
	if err != nil || string(kept) != out.String() || !strings.Contains(string(kept), "Start it now") {
		t.Fatalf("kept %q (printed %q): %v", kept, out.String(), err)
	}
	out.Reset()
	errs.Reset()
	if code := run([]string{"system", "install", "--keep-log", "--node", "/home/me/node"}, &out, &errs); code != 1 {
		t.Fatalf("a Node in a home folder: exit %d", code)
	}
	kept, _ = os.ReadFile(log) // #nosec G304 -- the test's own temporary file
	lines := strings.Split(strings.TrimRight(string(kept), "\n"), "\n")
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "failed: --node /home/me/node is in a person's home") {
		t.Errorf("the log's last line: %q", last)
	}
	if strings.Contains(string(kept), "Stand-in-9!pw") {
		t.Error("a password in the log")
	}

	standInSystem(t, false)
	log = keptIn(t)
	if code := run([]string{"system", "install", "--keep-log"}, &out, &errs); code != 1 {
		t.Fatalf("without an administrator: exit %d", code)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Error("a log written without an administrator's rights")
	}
}

// --node gives the service a Node in its definition's arguments; it is checked first, and for install alone.
func TestSystemGivesTheServiceItsNode(t *testing.T) {
	standInSystem(t, false)
	var out, errs bytes.Buffer
	args := []string{"system", "install", "--dry-run", "--node", "/opt/Skalet/skalet-desktop", "--node-electron"}
	if code := run(args, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	for _, want := range []string{"ExecStart=/usr/local/lib/skalet/skalet serve --announce /run/skalet/launcher " +
		"--node /opt/Skalet/skalet-desktop --node-electron", "which Skalet's own user must reach"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	for _, bad := range [][]string{
		{"system", "install", "--dry-run", "--node", "/opt/missing"},
		{"system", "install", "--dry-run", "--node-electron"},
		{"system", "uninstall", "--node", "/opt/Skalet/skalet-desktop"},
		{"system", "status", "--node-electron"},
	} {
		errs.Reset()
		if code := run(bad, &out, &errs); code != 1 {
			t.Errorf("%q: exit %d", bad, code)
		}
	}
}

// serve's --node and --node-electron win over SKALET_NODE and SKALET_NODE_ELECTRON, which the engine and Node apps
// read; --node-electron alone is refused before Skalet starts.
func TestServeTakesTheNodeItIsGiven(t *testing.T) {
	t.Setenv("SKALET_NODE", "/usr/bin/node")
	t.Setenv("SKALET_NODE_ELECTRON", "1")
	if err := giveNode("", false); err != nil || os.Getenv("SKALET_NODE") != "/usr/bin/node" {
		t.Fatalf("no flag: %v %q", err, os.Getenv("SKALET_NODE"))
	}
	if err := giveNode("/opt/node", false); err != nil || os.Getenv("SKALET_NODE") != "/opt/node" ||
		os.Getenv("SKALET_NODE_ELECTRON") != "" {
		t.Fatalf("--node: %v %q %q", err, os.Getenv("SKALET_NODE"), os.Getenv("SKALET_NODE_ELECTRON"))
	}
	if err := giveNode("/opt/Skalet", true); err != nil || os.Getenv("SKALET_NODE_ELECTRON") != "1" {
		t.Fatalf("--node-electron: %v", err)
	}
	var out, errs bytes.Buffer
	if code := run([]string{"serve", "--node-electron"}, &out, &errs); code != 1 ||
		!strings.Contains(errs.String(), "give --node too") {
		t.Errorf("--node-electron alone: exit %d, %q", code, errs.String())
	}
}
