package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSessionsAndSuggestions(t *testing.T) {
	r := start(t)
	if _, body := send(t, "GET", r.url("/api/suggestions"), "", nil); body != "{\"suggestions\":[]}\n" {
		t.Fatal("suggestions showed while they are off:", body)
	}
	if status, _ := send(t, "POST", r.url("/api/settings"), `{"suggestions":true}`, nil); status.StatusCode != 200 {
		t.Fatal(status.StatusCode)
	}
	// Without apps: one click opens the launcher's dialog that adds one.
	if _, body := send(t, "GET", r.url("/api/suggestions"), "", nil); !strings.Contains(body,
		`{"id":"install","text":"Skalet has no apps yet.","action":{"label":"Add an app","open":"add"}}`) {
		t.Fatal("no first-app suggestion:", body)
	}
	installApp(t, r, examples(t, "static-hello"))
	var suggested struct {
		Suggestions []struct {
			ID     string
			Action *struct{ Path string }
		}
	}
	_, body := send(t, "GET", r.url("/api/suggestions"), "", nil)
	if err := json.Unmarshal([]byte(body), &suggested); err != nil || len(suggested.Suggestions) != 1 ||
		suggested.Suggestions[0].ID != "lan" || suggested.Suggestions[0].Action == nil {
		t.Fatal("the LAN suggestion for an app with a guests' listener:", body)
	}
	// Taking it turns the LAN on, and the suggestion goes.
	if status, _ := send(t, "POST", r.url(suggested.Suggestions[0].Action.Path), `{"lan":true}`, nil); status.StatusCode != 200 {
		t.Fatal(status.StatusCode)
	}
	if _, body := send(t, "GET", r.url("/api/suggestions"), "", nil); strings.Contains(body, `"lan"`) {
		t.Fatal("the LAN suggestion stayed with the LAN on:", body)
	}
	var listed struct {
		Sessions []struct {
			ID      string
			Entries []struct{ Kind, Text string }
		}
	}
	_, body = send(t, "GET", r.url("/api/sessions"), "", nil)
	if err := json.Unmarshal([]byte(body), &listed); err != nil {
		t.Fatal(err)
	}
	kinds := map[string][]string{}
	for _, session := range listed.Sessions {
		for _, entry := range session.Entries {
			kinds[session.ID] = append(kinds[session.ID], entry.Kind)
		}
	}
	if strings.Join(kinds["app:static-hello"], ",") != "installed" || !strings.Contains(strings.Join(kinds["skalet"], ","), "skalet,network") {
		t.Fatal(kinds)
	}
}
