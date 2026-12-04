package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

// Without the task runner's verified sandbox, the launcher's runtimes say they can't run here and what is missing, and
// refuse a sign-in or a program shown, with the same; nothing installs them.
func TestRuntimesThroughTheLauncherWithoutTheSandbox(t *testing.T) {
	r := start(t)
	cant := func(name string) string { return name + " can't run here: " + taskIsolationRequired }
	status, body := send(t, "GET", r.url("/api/runtimes"), "", nil)
	var listed struct {
		Runtimes []struct {
			ID        string  `json:"id"`
			Name      string  `json:"name"`
			Problem   *string `json:"problem"`
			Program   *string `json:"program"`
			Sandboxed bool    `json:"sandboxed"`
		} `json:"runtimes"`
	}
	if status.StatusCode != 200 || json.Unmarshal([]byte(body), &listed) != nil || len(listed.Runtimes) != 2 {
		t.Fatal(status.StatusCode, body)
	}
	for _, runtime := range listed.Runtimes {
		if runtime.Problem == nil || *runtime.Problem != cant(runtime.Name) || runtime.Program != nil || runtime.Sandboxed {
			t.Fatal(body)
		}
	}
	if status, body := send(t, "GET", r.url("/api/runtimes/codex"), "", nil); status.StatusCode != 200 ||
		!strings.Contains(body, `"problem":"`+cant("Codex")) {
		t.Fatal(status.StatusCode, body)
	}
	if status, body := send(t, "PUT", r.url("/api/runtimes/claude-code/program"), `{"program":"/usr/local/bin/claude"}`,
		nil); status.StatusCode != http.StatusServiceUnavailable || !strings.Contains(body, cant("Claude Code")) {
		t.Fatal("a program shown without the sandbox:", status.StatusCode, body)
	}
	if status, body := send(t, "POST", r.url("/api/runtimes/codex/sign-in"), `{"elsewhere":true}`, nil); status.StatusCode !=
		http.StatusServiceUnavailable || !strings.Contains(body, cant("Codex")) {
		t.Fatal("a sign-in without the sandbox:", status.StatusCode, body)
	}
	// A body its schema refuses, and a runtime Skalet doesn't know, are refused as they were.
	if status, body := send(t, "PUT", r.url("/api/runtimes/claude-code/program"), `{"program":5}`, nil); status.StatusCode != 400 {
		t.Fatal("a body its schema refuses:", status.StatusCode, body)
	}
	if status, _ := send(t, "GET", r.url("/api/runtimes/gemini"), "", nil); status.StatusCode != 404 {
		t.Fatal("an unknown runtime:", status.StatusCode)
	}
	if status, _ := send(t, "POST", r.url("/api/runtimes/claude-code/sign-in"), `{"elsewhere":true}`, nil); status.StatusCode != 400 {
		t.Fatal("Claude Code signed in from another device:", status.StatusCode)
	}
	// No route installs a runtime.
	if status, _ := send(t, "POST", r.url("/api/runtimes/claude-code/install"), `{}`, nil); status.StatusCode < 400 {
		t.Fatal("an install was taken:", status.StatusCode)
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
