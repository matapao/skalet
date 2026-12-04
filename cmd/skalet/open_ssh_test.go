//go:build unix

package main

import (
	"bytes"
	"context"
	"html"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Exercise the actual CLI process boundary with private stand-ins for OpenSSH and the browser opener.
func TestSSHBrowserOpensOnlyAfterTheRemoteListenersMatch(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		// #nosec G306 -- executable test command in the private temporary directory
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("ssh", `printf '%s\n' "$@" >> "$SKALET_TEST_ARGS"
case "$*" in
  *'browser-link ports') printf '%s\n' "$SKALET_TEST_PORTS" ;;
  *'browser-link open')
    printf '%s\n' "$SKALET_TEST_READY"
    if [ "$SKALET_TEST_MATCH" = yes ]; then
      while [ ! -s "$SKALET_TEST_OPENED" ]; do /bin/sleep 0.05; done
    fi ;;
  *) exit 1 ;;
esac
`)
	// macOS's opener reads the address; elsewhere the opener gets a page that sends the browser on.
	write("osascript", `read -r line; line=${line#open location \"}; printf '%s\n' "${line%\"}" > "$SKALET_TEST_OPENED"`)
	write("xdg-open", `printf '%s\n' "$1" > "$SKALET_TEST_OPENED"`)
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	argsFile := filepath.Join(dir, "ssh-args")
	opened := filepath.Join(dir, "opened")
	t.Setenv("PATH", dir)
	t.Setenv("SKALET_TEST_ARGS", argsFile)
	t.Setenv("SKALET_TEST_OPENED", opened)
	t.Setenv("SKALET_TEST_PORTS", `{"launcher":"http://127.0.0.1:4100","ports":[4100,4111]}`)
	t.Setenv("SKALET_TEST_READY", `{"launcher":"http://127.0.0.1:4100","ports":[4100,4222],"ticket":"one-use"}`)
	t.Setenv("SKALET_TEST_MATCH", "no")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var status bytes.Buffer
	if err := sshBrowser(ctx, "person@box:2222", &status); err == nil {
		t.Fatal("changed listeners accepted")
	}
	if _, err := os.Stat(opened); !os.IsNotExist(err) {
		t.Fatal("opened a browser on a changed tunnel", err)
	}
	t.Setenv("SKALET_TEST_READY", `{"launcher":"http://127.0.0.1:4100","ports":[4100,4111],"ticket":"one-use"}`)
	t.Setenv("SKALET_TEST_MATCH", "yes")
	if err := sshBrowser(ctx, "person@box:2222", &status); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(opened) // #nosec G304 -- local test opener's output
	if err != nil {
		t.Fatal(err)
	}
	// The window keeps its grant in its tab alone, as this computer's port is free whenever the connection is down.
	got, want := strings.TrimSpace(string(raw)), "http://127.0.0.1:4100/#tab=1&ticket=one-use"
	if runtime.GOOS != "darwin" {
		page, err := os.ReadFile(got) // #nosec G304 G703 -- the page the opening wrote for the test opener
		if err != nil {
			t.Fatal(err)
		}
		got, want = string(page), `url=`+html.EscapeString(want)+`"`
	}
	if !strings.Contains(got, want) {
		t.Fatal("browser handoff", got)
	}
	args, err := os.ReadFile(argsFile) // #nosec G304 -- local test SSH command's arguments
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(args))
	for _, word := range []string{"ExitOnForwardFailure=yes", "2222", "person@box", "127.0.0.1:4100:127.0.0.1:4100", "127.0.0.1:4111:127.0.0.1:4111"} {
		if !slices.Contains(lines, word) {
			t.Fatalf("missing SSH argument %s", word)
		}
	}
	if strings.Contains(string(args)+status.String(), "one-use") {
		t.Fatal("ticket exposed in SSH arguments or status")
	}
}
