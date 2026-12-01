package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// examples is the repository's examples folder.
func examples(t *testing.T, name string) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "examples", name))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

type appView struct {
	ID        string
	Version   string
	State     string
	Open      *string
	Listeners []struct {
		Name     string
		Audience string
		URL      *string
	}
}

func installApp(t *testing.T, r *running, source string) (reply, appView) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"source": source})
	response, text := send(t, "POST", r.url("/api/apps"), string(body), nil)
	var view appView
	_ = json.Unmarshal([]byte(text), &view)
	if response.StatusCode == 201 && view.ID == "" {
		t.Fatal(text)
	}
	return response, view
}

func TestAStaticAppOnItsOwnOrigin(t *testing.T) {
	r := start(t)
	response, view := installApp(t, r, examples(t, "static-hello"))
	if response.StatusCode != 201 || view.Open == nil || view.State != "running" {
		t.Fatalf("%d %+v", response.StatusCode, view)
	}
	owner := *view.Open
	if status, body := send(t, "GET", owner+"/", "", nil); status.StatusCode != 200 || !strings.Contains(body, "Hello from a static app") {
		t.Fatal(status.StatusCode, body)
	}
	if status, body := send(t, "GET", owner+"/.skalet/app.json", "", nil); status.StatusCode != 200 || !strings.Contains(body, `"id":"static-hello"`) {
		t.Fatal(status.StatusCode, body)
	}
	if status, _ := send(t, "GET", owner+"/", "", map[string]string{"Host": "evil.example"}); status.StatusCode != 403 {
		t.Fatal("another host name reached an app:", status.StatusCode)
	}
	for _, listener := range view.Listeners {
		if listener.Audience == "lan" && listener.URL != nil {
			t.Fatal("a lan listener is open while the LAN is off")
		}
	}
	if status, _ := send(t, "POST", r.url("/api/settings"), `{"lan":true}`, nil); status.StatusCode != 200 {
		t.Fatal(status.StatusCode)
	}
	var listed struct{ Apps []appView }
	_, text := send(t, "GET", r.url("/api/apps"), "", nil)
	if err := json.Unmarshal([]byte(text), &listed); err != nil || len(listed.Apps) != 1 {
		t.Fatal(text, err)
	}
	guests := ""
	for _, listener := range listed.Apps[0].Listeners {
		if listener.Audience == "lan" && listener.URL != nil {
			guests = *listener.URL
		}
	}
	if guests == "" {
		t.Fatal("the lan listener didn't open with the LAN")
	}
	port := guests[strings.LastIndex(guests, ":")+1:]
	if status, _ := send(t, "GET", "http://127.0.0.1:"+port+"/", "", nil); status.StatusCode != 200 {
		t.Fatal("the guests' front didn't answer on loopback:", status.StatusCode)
	}
	door := "http://127.0.0.1:" + strconv.Itoa(r.server.DoorPort())
	if _, body := send(t, "GET", door+"/api/door", "", nil); !strings.Contains(body, `"id":"static-hello"`) {
		t.Fatal("the door doesn't list the app:", body)
	}
}

// copyApp copies an example into a temporary folder at another version.
func copyApp(t *testing.T, name, version string) string {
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
	data = []byte(strings.Replace(string(data), `"version": "0.1.0"`, `"version": "`+version+`"`, 1))
	if err := os.WriteFile(manifest, data, 0o600); err != nil { // #nosec G703 -- the test's copy
		t.Fatal(err)
	}
	return target
}

func TestAServiceStartsWhenOpenedWithItsOwnEnvironmentOnly(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no Node here")
	}
	t.Setenv("ANTHROPIC_API_KEY", "a key the owner's shell has")
	t.Setenv("CODEX_HOME", "/somewhere/else")
	r := start(t)
	response, view := installApp(t, r, examples(t, "service-hello"))
	if response.StatusCode != 201 || view.Open == nil {
		t.Fatalf("%d %+v", response.StatusCode, view)
	}
	owner := *view.Open
	status, body := send(t, "GET", owner+"/env", "", nil)
	if status.StatusCode != 200 {
		t.Fatal(status.StatusCode, body)
	}
	var given struct {
		Skalet map[string]string
		Others []string
	}
	if err := json.Unmarshal([]byte(body), &given); err != nil {
		t.Fatal(body, err)
	}
	// The local socket too, though its manifest asks for no Spaces: every app says how it is there (app.status).
	for _, name := range []string{"SKALET_APP_ID", "SKALET_APP_DATA", "SKALET_APP_PRIVATE", "SKALET_LISTEN_MAIN",
		"SKALET_LISTEN_GUESTS", "SKALET_URL_MAIN", "SKALET_EXIT_WITH_STDIN", "SKALET_PLATFORM", "SKALET_VERSION",
		"SKALET_SPACES", "SKALET_SPACES_TOKEN"} {
		if given.Skalet[name] == "" {
			t.Errorf("the service didn't get %s", name)
		}
	}
	if given.Skalet["SKALET_URL_MAIN"] != owner {
		t.Errorf("SKALET_URL_MAIN is %s, the front is %s", given.Skalet["SKALET_URL_MAIN"], owner)
	}
	// What it says of itself shows with it: nothing yet, neither working nor waiting.
	if _, listed := send(t, "GET", r.url("/api/apps"), "", nil); !strings.Contains(listed, `"busy":0,"needs":0`) {
		t.Error("the apps' view lacks their status:", listed)
	}
	for _, name := range given.Others {
		if name == "ANTHROPIC_API_KEY" || name == "CODEX_HOME" || name == "CLAUDE_CONFIG_DIR" {
			t.Errorf("%s reached an app that asked for no runtime", name)
		}
	}
	backend := given.Skalet["SKALET_LISTEN_MAIN"]
	if status, _ := send(t, "GET", "http://"+backend+"/", "", nil); status.StatusCode != 403 {
		t.Fatal("the service answered a request that bypassed Skalet:", status.StatusCode)
	}
	other := map[string]string{"Origin": "http://127.0.0.1:4999"}
	if status, _ := send(t, "POST", owner+"/count", "", other); status.StatusCode != 403 {
		t.Fatal("another origin's write reached the app:", status.StatusCode)
	}
	if status, body := send(t, "POST", owner+"/count", "", nil); status.StatusCode != 200 || !strings.Contains(body, "Counted 1") {
		t.Fatal(status.StatusCode, body)
	}

	// An update keeps the data; the same version again needs force.
	if response, _ := installApp(t, r, examples(t, "service-hello")); response.StatusCode != 409 {
		t.Fatal("the same version installed again without force:", response.StatusCode)
	}
	if response, view := installApp(t, r, copyApp(t, "service-hello", "0.2.0")); response.StatusCode != 201 || view.Version != "0.2.0" {
		t.Fatalf("%d %+v", response.StatusCode, view)
	}
	if status, body := send(t, "GET", owner+"/", "", nil); status.StatusCode != 200 || !strings.Contains(body, "Counted 1") {
		t.Fatal("the update lost the app's data:", status.StatusCode, body)
	}

	// Removing it moves its data aside.
	if status, _ := send(t, "DELETE", r.url("/api/apps/service-hello"), "", nil); status.StatusCode != 204 {
		t.Fatal(status.StatusCode)
	}
	removed, _ := os.ReadDir(filepath.Join(r.data, "removed-app-data"))
	if len(removed) != 1 || !strings.HasPrefix(removed[0].Name(), "service-hello.") {
		t.Fatal("the removed app's data wasn't kept aside:", removed)
	}
}
