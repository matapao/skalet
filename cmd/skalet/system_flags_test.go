package main

import (
	"bytes"
	"testing"

	"skalet.app/skalet/internal/system"
)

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

// Skalet keeps no log of its setup: install takes no --keep-log, and says its steps only as it takes them.
func TestSystemKeepsNoLog(t *testing.T) {
	standInSystem(t, true)
	var out, errs bytes.Buffer
	if code := run([]string{"system", "install", "--keep-log"}, &out, &errs); code == 0 {
		t.Fatal("install took --keep-log")
	}
}
