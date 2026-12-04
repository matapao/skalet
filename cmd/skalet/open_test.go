package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenRemoteUsesOnlySSHHostsAndLoopbackForwards(t *testing.T) {
	for _, target := range []string{"box", "user@host:443", "user@[::1]:22"} {
		if _, _, err := sshDestination(target); err != nil {
			t.Fatal(target, err)
		}
	}
	for _, target := range []string{"-Fconfig", "two hosts", "user@host;false", "box:65536", "host:0"} {
		if _, _, err := sshDestination(target); err == nil {
			t.Fatal(target)
		}
	}
	for _, address := range []string{"https://127.0.0.1:4000", "http://example:4000", "http://someone@127.0.0.1:4100", "http://127.0.0.1:8080/app"} {
		if _, err := loopbackPort(address); err == nil {
			t.Fatal(address)
		}
	}
	if p, e := loopbackPort("http://127.0.0.1:4100"); e != nil || p != 4100 {
		t.Fatal(p, e)
	}
}

// The launcher opens with its ticket in the fragment, which no request carries; a window opened over SSH is told to keep
// its grant in its tab alone.
func TestTheOpenedLauncherSaysWhereItsGrantIsKept(t *testing.T) {
	link := browserLink{Launcher: "http://127.0.0.1:4100", Ticket: "ONE-USE"}
	for tab, want := range map[bool]string{false: "http://127.0.0.1:4100/#ticket=ONE-USE", true: "http://127.0.0.1:4100/#tab=1&ticket=ONE-USE"} {
		link.tab = tab
		if got, err := link.address(); err != nil || got != want {
			t.Fatal(tab, got, err)
		}
	}
	if _, err := (browserLink{Launcher: "http://example.com:4100"}).address(); err == nil {
		t.Fatal("opened an address off this computer")
	}
}

func TestLocalBrowserShortcutsOpenTheInstalledProgram(t *testing.T) {
	for _, platform := range []string{"linux", "darwin"} {
		homeDir := t.TempDir()
		program := filepath.Join(homeDir, "Skalet's programs", "skalet")
		var out bytes.Buffer
		if err := writeBrowserShortcut(platform, program, homeDir, func(string) string { return "" }, &out); err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSpace(out.String())
		if platform == "darwin" {
			name = filepath.Join(name, "Contents", "MacOS", "open-skalet")
		}
		data, err := os.ReadFile(name) // #nosec G304 -- shortcut under t.TempDir
		if err != nil || !strings.Contains(string(data), " open") {
			t.Fatal(string(data), err)
		}
	}
}
