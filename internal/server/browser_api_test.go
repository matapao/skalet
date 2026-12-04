package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skalet.app/skalet/internal/owner"
)

// The launcher gives an app's owner listener a ticket for its frame, asked with the owner's token, with the nonce its
// listener proves itself for: a ticket the frame's listener opens with. A guests' listener gets none.
func TestAnAppsFrameGetsItsTicket(t *testing.T) {
	r := start(t)
	if status, view := installApp(t, r, examples(t, "static-hello")); status.StatusCode != 201 || view.Open == nil {
		t.Fatalf("install: %d", status.StatusCode)
	}
	ask := r.url("/api/apps/static-hello/browser/")
	if status, _ := send(t, "POST", ask+"main", "", map[string]string{owner.Header: ""}); status.StatusCode != 401 {
		t.Fatal("a frame's ticket without the owner's token:", status.StatusCode)
	}
	if status, _ := send(t, "POST", ask+"guests", "", nil); status.StatusCode != 403 {
		t.Fatal("a guests' listener got a frame's ticket:", status.StatusCode)
	}
	status, body := send(t, "POST", ask+"main", "", nil)
	var handoff struct{ Ticket, Nonce, Proof string }
	if status.StatusCode != 200 || json.Unmarshal([]byte(body), &handoff) != nil || handoff.Ticket == "" {
		t.Fatalf("%d %s", status.StatusCode, body)
	}
	a, err := r.server.Apps.Get("static-hello")
	if err != nil {
		t.Fatal(err)
	}
	scope := a.FrameScope("main")
	if handoff.Proof == "" || handoff.Proof != r.server.Browsers.ListenerProof(scope, handoff.Nonce) {
		t.Fatalf("the listener's proof: %+v", handoff)
	}
	if _, _, err := r.server.Browsers.OpenFrame(handoff.Ticket, scope); err != nil {
		t.Fatal("the frame's ticket opens nothing:", err)
	}
}

func TestStaticAppHost(t *testing.T) {
	r := start(t)
	src := examples(t, "static-hello")
	var urls [2]string
	for i, id := range []string{"desk-test", "game-test"} {
		pkg := t.TempDir()
		if err := os.CopyFS(pkg, os.DirFS(src)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pkg, "skalet.json"), []byte(`{"manifest":"app.v0","id":"`+id+`","name":"Browser test","description":"Static fixture","version":"0.1.0","requires":{"skalet":">=0.1.0"},"run":{"static":{"root":"web"}},"listeners":{"main":{"audience":"owner"},"frames":{"audience":"owner"}},"open":"main","runtimes":["codex"]}`), 0600); err != nil {
			t.Fatal(err)
		}
		status, view := installApp(t, r, pkg)
		if status.StatusCode != 201 || view.Open == nil {
			t.Fatalf("install %s: %v", id, status)
		}
		urls[i] = *view.Open + "/.skalet/host"
		for _, l := range view.Listeners {
			if l.Name == "frames" {
				status, _ := send(t, "GET", *l.URL+"/.skalet/host/state", "", nil)
				if status.StatusCode != 404 {
					t.Fatal("state exposed on frames origin", status)
				}
			}
		}
	}
	a, b := urls[0], urls[1]
	module, _ := send(t, "GET", a+"/browser.js", "", nil)
	if module.StatusCode != 200 || !strings.Contains(module.Header.Get("Content-Type"), "javascript") {
		t.Fatal("static app cannot load the host's browser module", module)
	}
	status, body := send(t, "GET", a+"/state", "", nil)
	if body != "null" || status.StatusCode != 200 {
		t.Fatal(status, body)
	}
	tag := status.Header.Get("ETag")
	write := func(origin, tag string) int {
		status, _ := send(t, "PUT", a+"/state", `{"title":"Design"}`, map[string]string{"Origin": origin, "If-Match": tag})
		return status.StatusCode
	}
	if got := write("https://unrelated.example", tag); got != 403 {
		t.Fatal("cross-origin save", got)
	}
	if got := write("", tag); got != 204 {
		t.Fatal("save", got)
	}
	if got := write("", tag); got != 412 {
		t.Fatal("stale save", got)
	}
	if _, got := send(t, "GET", a+"/state", "", nil); got != `{"title":"Design"}` {
		t.Fatal(got)
	}
	if _, got := send(t, "GET", b+"/state", "", map[string]string{"X-Skalet-App": "desk-test"}); got != "null" {
		t.Fatal("cross-app read", got)
	}
	if _, got := send(t, "GET", a+"/listeners", "", nil); !strings.Contains(got, `"frames":"http://127.0.0.1:`) || !strings.Contains(got, `"main":"http://127.0.0.1:`) {
		t.Fatal("the page cannot learn its other listeners", got)
	}
	if status, _ := send(t, "POST", a+"/session/answer", `{"id":"AAAAAAAAAAAAAAAAAAAAAAAAAA","result":1}`, nil); status.StatusCode != 404 {
		t.Fatal("the page cannot answer its turns' functions", status)
	}
	if status, _ := send(t, "POST", r.url("/.skalet/app-session/answer"), `{"id":"AAAAAAAAAAAAAAAAAAAAAAAAAA","result":1}`, map[string]string{"X-Skalet-App": "desk-test"}); status.StatusCode != 404 {
		t.Fatal("the launcher answers for an app's turns", status)
	}
	for _, route := range []string{"/connectors", "/session", "/resources"} {
		status, got := send(t, "GET", a+route, "", nil)
		if status.StatusCode != 200 {
			t.Fatal(route, status, got)
		}
	}
}
