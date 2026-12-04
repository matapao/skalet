package server

import (
	"encoding/json"
	"strings"
	"testing"
)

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
	installApp(t, r, askingFor(t, "static-hello", "claude-code"))
	runtime := "runtime:static-hello:claude-code"
	if got := suggestions(t, r, "static-hello"); strings.Join(got, ",") != runtime {
		t.Fatal("the app's own, with Skalet's off:", got)
	}
	// where the runtime can't run, a sign-in wouldn't help: the suggestion says why instead
	if got := (&Server{Apps: r.server.Apps, Settings: r.server.Settings, Runtimes: r.server.Runtimes}).suggestions("static-hello"); len(got) != 1 ||
		got[0].Text != "Static hello works with Claude Code, which can't run here: "+taskIsolationRequired {
		t.Fatal("a runtime that can't run here was offered a sign-in, or not said why", got)
	}
	if status, _ := send(t, "POST", r.url("/api/settings"), `{"suggestions":{"app":"static-hello","on":false}}`,
		nil); status.StatusCode != 200 {
		t.Fatal(status.StatusCode)
	}
	if got := suggestions(t, r, "static-hello"); len(got) != 0 {
		t.Fatal("an app's suggestions showed while they are off:", got)
	}
	_, body := send(t, "GET", r.url("/api/settings"), "", nil)
	if !strings.Contains(body, `"suggestions":{"skalet":false,"off":["static-hello"]}`) {
		t.Fatal(body)
	}
	if status, _ := send(t, "DELETE", r.url("/api/apps/static-hello"), "", nil); status.StatusCode != 204 {
		t.Fatal(status.StatusCode)
	}
	if !r.server.Settings.Get().Suggestions.For("static-hello") {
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
