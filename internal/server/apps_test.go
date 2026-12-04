package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skalet.app/skalet/internal/install"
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
	if response.StatusCode != 201 || view.Open == nil {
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
	// Its listener for another audience stays shut while no part of the build serves that audience.
	for _, listener := range view.Listeners {
		if listener.Audience != "owner" && listener.URL != nil {
			t.Fatal("a listener for another audience is open while nothing serves it:", listener.Name)
		}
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

// An update keeps the app's origin and its data, the same version again needs force, and removing it moves its data
// aside.
func TestAnAppsUpdateAndRemoval(t *testing.T) {
	r := start(t)
	_, view := installApp(t, r, examples(t, "static-hello"))
	if view.Open == nil {
		t.Fatalf("%+v", view)
	}
	owner := *view.Open
	kept := filepath.Join(r.data, "app-data", "static-hello", "kept")
	if err := os.WriteFile(kept, []byte("1"), 0o600); err != nil {
		t.Fatal("the app has no data folder:", err)
	}
	if response, _ := installApp(t, r, examples(t, "static-hello")); response.StatusCode != 409 {
		t.Fatal("the same version installed again without force:", response.StatusCode)
	}
	if response, view := installApp(t, r, copyApp(t, "static-hello", "0.2.0")); response.StatusCode != 201 || view.Version != "0.2.0" ||
		view.Open == nil || *view.Open != owner {
		t.Fatalf("%d %+v", response.StatusCode, view)
	}
	if status, body := send(t, "GET", owner+"/", "", nil); status.StatusCode != 200 || !strings.Contains(body, "Hello from a static app") {
		t.Fatal(status.StatusCode, body)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Fatal("the update lost the app's data:", err)
	}
	if status, _ := send(t, "DELETE", r.url("/api/apps/static-hello"), "", nil); status.StatusCode != 204 {
		t.Fatal(status.StatusCode)
	}
	removed, _ := os.ReadDir(filepath.Join(r.data, "removed-app-data"))
	if len(removed) != 1 || !strings.HasPrefix(removed[0].Name(), "static-hello.") {
		t.Fatal("the removed app's data wasn't kept aside:", removed)
	}
}

// An app with no server of its own publishes its skills and its payload formats: the launcher lists and serves the
// skills, and its front serves the formats, which its page reads.
func TestAnAppsSkillsAndFormatsAreServed(t *testing.T) {
	r := start(t)
	response, view := installApp(t, r, examples(t, "skills-hello"))
	if response.StatusCode != 201 || view.Open == nil {
		t.Fatalf("%d %+v", response.StatusCode, view)
	}
	if status, body := send(t, "GET", r.url("/api/apps/skills-hello/resources"), "", nil); status.StatusCode != 200 ||
		!strings.Contains(body, "skalet://apps/skills-hello/skills/notes/payloads.md") || !strings.Contains(body, `"name":"note"`) {
		t.Fatal(status.StatusCode, body)
	}
	if status, body := send(t, "GET", r.url("/api/apps/skills-hello/skills/notes/SKILL.md"), "", nil); status.StatusCode != 200 ||
		!strings.Contains(body, "name: notes") {
		t.Fatal(status.StatusCode, body)
	}
	if status, body := send(t, "GET", *view.Open+"/.skalet/spaces/formats/note.json", "", nil); status.StatusCode != 200 ||
		!strings.Contains(body, `"type"`) {
		t.Fatal(status.StatusCode, body)
	}
	if status, body := send(t, "GET", *view.Open+"/app.js", "", nil); status.StatusCode != 200 ||
		!strings.Contains(body, "/.skalet/spaces/formats/note.json") {
		t.Fatal(status.StatusCode, body)
	}
}

// The launcher installs a package from its bytes, as Add an app and skalet install send them: a folder packed as
// install.Pack packs it, the same version again only with force, and bytes that are no package refused.
func TestAnUploadedPackageInstalls(t *testing.T) {
	r := start(t)
	data, err := install.Pack(examples(t, "static-hello"))
	if err != nil {
		t.Fatal(err)
	}
	gzip := map[string]string{"content-type": "application/gzip"}
	response, body := send(t, "POST", r.url("/api/apps"), string(data), gzip)
	var view appView
	if err := json.Unmarshal([]byte(body), &view); err != nil || response.StatusCode != 201 || view.ID != "static-hello" ||
		view.Open == nil {
		t.Fatalf("%d %s", response.StatusCode, body)
	}
	if response, _ := send(t, "POST", r.url("/api/apps"), string(data), gzip); response.StatusCode != 409 {
		t.Fatal("the same version uploaded again without force:", response.StatusCode)
	}
	if response, body := send(t, "POST", r.url("/api/apps?force=true"), string(data), gzip); response.StatusCode != 201 {
		t.Fatalf("with force: %d %s", response.StatusCode, body)
	}
	if response, _ := send(t, "POST", r.url("/api/apps"), "not a .tgz", gzip); response.StatusCode != 422 {
		t.Fatal("bytes that are no package installed:", response.StatusCode)
	}
}
