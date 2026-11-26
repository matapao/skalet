package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// fakeClaude answers as Claude Code does when asked its version and its sign-in.
const fakeClaude = `#!/bin/sh
case "$*" in
"--version") echo "2.1.0 (Claude Code)" ;;
"auth status --json") echo '{"loggedIn": false}'; exit 1 ;;
esac
`

// askingFor is service-hello, as another app whose manifest asks for harnesses.
func askingFor(t *testing.T, id string, harnesses ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	source := examples(t, "service-hello")
	server, err := os.ReadFile(filepath.Join(source, "server.mjs")) // #nosec G304 -- the repository's example
	if err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{}
	data, err := os.ReadFile(filepath.Join(source, "skalet.json")) // #nosec G304 -- the repository's example
	if err != nil || json.Unmarshal(data, &manifest) != nil {
		t.Fatal(err)
	}
	manifest["id"], manifest["harnesses"] = id, harnesses
	data, _ = json.Marshal(manifest)
	// #nosec G703 -- the test's own folder
	if os.WriteFile(filepath.Join(dir, "server.mjs"), server, 0o600) != nil || os.WriteFile(filepath.Join(dir, "skalet.json"), data, 0o600) != nil {
		t.Fatal("could not write the app")
	}
	return dir
}

func TestHarnessesThroughTheLauncher(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake harness is a shell script")
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "/the/owners/own")
	r := start(t)
	fake := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(fake, []byte(fakeClaude), 0o700); err != nil { // #nosec G306 -- a test's program
		t.Fatal(err)
	}
	program, _ := json.Marshal(map[string]string{"program": fake})
	status, body := send(t, "PUT", r.url("/api/harnesses/claude-code/program"), string(program), nil)
	if status.StatusCode != 200 || !strings.Contains(body, `"chosen":true`) || !strings.Contains(body, `"version":"2.1.0 (Claude Code)"`) ||
		!strings.Contains(body, `"signedIn":false`) {
		t.Fatal(status.StatusCode, body)
	}
	if status, body := send(t, "PUT", r.url("/api/harnesses/claude-code/program"), `{"program":5}`, nil); status.StatusCode != 400 {
		t.Fatal("a body its schema refuses:", status.StatusCode, body)
	}
	if status, _ := send(t, "GET", r.url("/api/harnesses/gemini"), "", nil); status.StatusCode != 404 {
		t.Fatal("an unknown harness:", status.StatusCode)
	}
	if status, body := send(t, "GET", r.url("/api/harnesses"), "", nil); status.StatusCode != 200 ||
		!strings.Contains(body, `"id":"claude-code"`) || !strings.Contains(body, `"id":"codex"`) {
		t.Fatal(status.StatusCode, body)
	}
	if status, _ := send(t, "POST", r.url("/api/harnesses/claude-code/sign-in"), `{"elsewhere":true}`, nil); status.StatusCode != 400 {
		t.Fatal("Claude Code signed in from another device:", status.StatusCode)
	}
	// The app that asks for Claude Code gets its folder, Skalet's, and its program; never Codex's.
	response, view := installApp(t, r, askingFor(t, "asks-for-claude", "claude-code"))
	if response.StatusCode != 201 || view.Open == nil {
		t.Fatalf("%d %+v", response.StatusCode, view)
	}
	status, body = send(t, "GET", *view.Open+"/env", "", nil)
	var given struct {
		Skalet map[string]string
		Others []string
	}
	if status.StatusCode != 200 || json.Unmarshal([]byte(body), &given) != nil {
		t.Fatal(status.StatusCode, body)
	}
	if given.Skalet["SKALET_CLAUDE_PATH"] != fake || !slices.Contains(given.Others, "CLAUDE_CONFIG_DIR") ||
		slices.Contains(given.Others, "CODEX_HOME") || given.Skalet["SKALET_CODEX_PATH"] != "" {
		t.Fatalf("%+v", given)
	}
}
