package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// With the system's own rights, Skalet serves nothing, neither its launcher nor an app's Spaces, and makes nothing on
// disk first; it says why, and how to run it instead.
func TestSkaletWontServeWithTheSystemsOwnRights(t *testing.T) {
	was := privileged
	privileged = func() string { return "root (its effective user is 0)" }
	t.Cleanup(func() { privileged = was })
	data := filepath.Join(t.TempDir(), "data")
	manifest := filepath.Join(t.TempDir(), "skalet.json")
	for _, args := range [][]string{
		{"serve", "--data", data, "--port", "0", "--door-port", "0"},
		{"spaces", "--manifest", manifest},
	} {
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs); code != 1 {
			t.Fatalf("%v: exit %d, %s", args, code, errs.String())
		}
		said := errs.String()
		if !strings.Contains(said, "won't run as root (its effective user is 0): run Skalet as a standard user") {
			t.Fatalf("%v said %q", args, said)
		}
	}
	if _, err := os.Stat(data); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("it made its data folder: %v", err)
	}
}
