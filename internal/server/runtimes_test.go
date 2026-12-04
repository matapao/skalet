package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The Go test executable doubles as the standalone vendor fixture.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "claude" {
		switch strings.Join(os.Args[1:], " ") {
		case "--version":
			fmt.Println("2.1.0 (Claude Code)")
		case "auth status --json":
			fmt.Println(`{"loggedIn":false}`)
			os.Exit(1)
		default:
			os.Exit(2)
		}
		return
	}
	os.Exit(m.Run())
}

// askingFor is static-hello, as another app whose manifest asks for runtimes.
func askingFor(t *testing.T, id string, runtimes ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	source := examples(t, "static-hello")
	if err := os.CopyFS(dir, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{}
	data, err := os.ReadFile(filepath.Join(source, "skalet.json")) // #nosec G304 -- the repository's example
	if err != nil || json.Unmarshal(data, &manifest) != nil {
		t.Fatal(err)
	}
	manifest["id"], manifest["runtimes"] = id, runtimes
	data, _ = json.Marshal(manifest)
	if os.WriteFile(filepath.Join(dir, "skalet.json"), data, 0o600) != nil { // #nosec G703 -- the test's own folder
		t.Fatal("could not write the app")
	}
	return dir
}

func TestRuntimesThroughTheLauncher(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake runtime is a shell script")
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "/the/owners/own")
	r := start(t)
	fake := filepath.Join(t.TempDir(), "claude")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(exe) // #nosec G304 -- reads the test executable or its temporary fixture.
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake, bin, 0o700); err != nil { // #nosec G703 G306 -- a test's program
		t.Fatal(err)
	}
	program, _ := json.Marshal(map[string]string{"program": fake})
	status, body := send(t, "PUT", r.url("/api/runtimes/claude-code/program"), string(program), nil)
	if status.StatusCode != 200 || !strings.Contains(body, `"chosen":true`) || !strings.Contains(body, `"version":"2.1.0 (Claude Code)"`) ||
		!strings.Contains(body, `"signedIn":false`) {
		t.Fatal(status.StatusCode, body)
	}
	if status, body := send(t, "PUT", r.url("/api/runtimes/claude-code/program"), `{"program":5}`, nil); status.StatusCode != 400 {
		t.Fatal("a body its schema refuses:", status.StatusCode, body)
	}
	if status, _ := send(t, "GET", r.url("/api/runtimes/gemini"), "", nil); status.StatusCode != 404 {
		t.Fatal("an unknown runtime:", status.StatusCode)
	}
	// An install's body is held to its schema; a body it refuses runs no installer (a valid one would run the maker's
	// own, which no test does).
	if status, body := send(t, "POST", r.url("/api/runtimes/claude-code/install"), `{"from":"https://evil.example/x.sh"}`, nil); status.StatusCode != 400 {
		t.Fatal("an install's body its schema refuses:", status.StatusCode, body)
	}
	if status, _ := send(t, "POST", r.url("/api/runtimes/gemini/install"), `{}`, nil); status.StatusCode != 404 {
		t.Fatal("installing an unknown runtime:", status.StatusCode)
	}
	if status, body := send(t, "GET", r.url("/api/runtimes/codex"), "", nil); status.StatusCode != 200 ||
		!strings.Contains(body, `"maker":"OpenAI"`) || !strings.Contains(body, `"installRun":null`) {
		t.Fatal(status.StatusCode, body)
	}
	if status, body := send(t, "GET", r.url("/api/runtimes"), "", nil); status.StatusCode != 200 ||
		!strings.Contains(body, `"id":"claude-code"`) || !strings.Contains(body, `"id":"codex"`) {
		t.Fatal(status.StatusCode, body)
	}
	if status, _ := send(t, "POST", r.url("/api/runtimes/claude-code/sign-in"), `{"elsewhere":true}`, nil); status.StatusCode != 400 {
		t.Fatal("Claude Code signed in from another device:", status.StatusCode)
	}
	// The page of the app that asks for Claude Code sees that runtime alone; never Codex.
	response, view := installApp(t, r, askingFor(t, "asks-for-claude", "claude-code"))
	if response.StatusCode != 201 || view.Open == nil {
		t.Fatalf("%d %+v", response.StatusCode, view)
	}
	if status, body := send(t, "GET", *view.Open+"/.skalet/host/session", "", nil); status.StatusCode != 200 ||
		!strings.Contains(body, `"runtimes":["claude-code"]`) || strings.Contains(body, "codex") {
		t.Fatal(status.StatusCode, body)
	}
}
