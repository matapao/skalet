package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withRuntime is a copy of an example whose manifest asks for Claude Code, which a suggestion says to sign in to.
func withRuntime(t *testing.T, name string) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), name)
	if err := os.CopyFS(target, os.DirFS(examples(t, name))); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(target, "skalet.json")
	data, err := os.ReadFile(manifest) // #nosec G304 G703 -- the test's copy
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	m["runtimes"] = []string{"claude-code"}
	data, _ = json.Marshal(m)
	if err := os.WriteFile(manifest, data, 0o600); err != nil { // #nosec G703 -- the test's copy
		t.Fatal(err)
	}
	return target
}

type suggested struct {
	Suggestions []struct {
		ID string
	}
}

func suggestions(t *testing.T, r *running, app string) []string {
	t.Helper()
	path := "/api/suggestions"
	if app != "" {
		path += "?app=" + app
	}
	_, body := send(t, "GET", r.url(path), "", nil)
	var got suggested
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(body, err)
	}
	ids := []string{}
	for _, s := range got.Suggestions {
		ids = append(ids, s.ID)
	}
	return ids
}

// Suggestions are on, Skalet's own and each app's; each turns off apart, and an app's choice goes with it.
func TestSuggestionsArePerApp(t *testing.T) {
	r := start(t)
	if got := suggestions(t, r, ""); len(got) != 1 || got[0] != "install" {
		t.Fatal("without apps, one click adds one:", got)
	}
	if status, _ := send(t, "POST", r.url("/api/settings"), `{"suggestions":{"skalet":false}}`, nil); status.StatusCode != 200 {
		t.Fatal(status.StatusCode)
	}
	if got := suggestions(t, r, ""); len(got) != 0 {
		t.Fatal("Skalet's own suggestions showed while they are off:", got)
	}
	installApp(t, r, withRuntime(t, "service-hello"))
	runtime := "runtime:service-hello:claude-code"
	if got := suggestions(t, r, "service-hello"); strings.Join(got, ",") != runtime {
		t.Fatal("the app's own, with Skalet's off:", got)
	}
	if status, _ := send(t, "POST", r.url("/api/settings"), `{"suggestions":{"app":"service-hello","on":false}}`,
		nil); status.StatusCode != 200 {
		t.Fatal(status.StatusCode)
	}
	if got := suggestions(t, r, "service-hello"); len(got) != 0 {
		t.Fatal("an app's suggestions showed while they are off:", got)
	}
	_, body := send(t, "GET", r.url("/api/settings"), "", nil)
	if !strings.Contains(body, `"suggestions":{"skalet":false,"off":["service-hello"]}`) {
		t.Fatal(body)
	}
	if status, _ := send(t, "DELETE", r.url("/api/apps/service-hello"), "", nil); status.StatusCode != 204 {
		t.Fatal(status.StatusCode)
	}
	if !r.server.Settings.Get().Suggestions.For("service-hello") {
		t.Fatal("a removed app's choice stayed: a fresh install of it starts on")
	}
}

// Skalet's activity is its sessions: an app's own, and Skalet's.
func TestSessions(t *testing.T) {
	r := start(t)
	installApp(t, r, examples(t, "static-hello"))
	var listed struct {
		Sessions []struct {
			ID      string
			Entries []struct{ Kind, Text string }
		}
	}
	_, body := send(t, "GET", r.url("/api/sessions"), "", nil)
	if err := json.Unmarshal([]byte(body), &listed); err != nil {
		t.Fatal(err)
	}
	kinds := map[string][]string{}
	for _, session := range listed.Sessions {
		for _, entry := range session.Entries {
			kinds[session.ID] = append(kinds[session.ID], entry.Kind)
		}
	}
	if strings.Join(kinds["app:static-hello"], ",") != "installed" || !strings.Contains(strings.Join(kinds["skalet"], ","), "skalet") {
		t.Fatal(kinds)
	}
}
