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

// --owner and --owner-local reach the look at who the owner is, as an installer supplies them.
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
