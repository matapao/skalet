package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
