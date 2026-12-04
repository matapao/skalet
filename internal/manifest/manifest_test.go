package manifest

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name) // #nosec G304 -- the test's own fixtures
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestTheManifestsTheAppsNeed(t *testing.T) {
	for _, name := range []string{"full.json", "shared-notes.json", "owner-only.json"} {
		m, err := Parse(read(t, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if m.OpenListener() == "" && name != "shared-notes.json" {
			t.Errorf("%s: no listener to open", name)
		}
	}
	m, err := Parse(read(t, "full.json"))
	if err != nil {
		t.Fatal(err)
	}
	if m.OpenListener() != "editor" || m.Spaces.Limits.Participants != 16 || m.Run.Static.Root != "web" || !m.Connections {
		t.Fatalf("%+v", m)
	}
}

func change(t *testing.T, from, to string) []byte {
	t.Helper()
	data := string(read(t, "full.json"))
	if !strings.Contains(data, from) {
		t.Fatalf("the fixture has no %q", from)
	}
	return []byte(strings.Replace(data, from, to, 1))
}

func TestRefusals(t *testing.T) {
	cases := map[string][]byte{
		"an unknown field":            change(t, `"open": "editor",`, `"open": "editor", "port": 80,`),
		"a reserved id":               change(t, `"id": "workshop"`, `"id": "launcher"`),
		"a newer Skalet":              change(t, `">=0.1.0"`, `">=9.0.0"`),
		"a runtime twice":             change(t, `["claude-code", "codex"]`, `["codex", "codex"]`),
		"open on a lan listener":      change(t, `"open": "editor"`, `"open": "player"`),
		"join on an owner listener":   change(t, `"join": { "player": "/join" }`, `"join": { "editor": "/join" }`),
		"a path out of the package":   change(t, `"root": "web"`, `"root": "../web"`),
		"an absolute path":            change(t, `"root": "web"`, `"root": "/web"`),
		"a service, which no app has": change(t, `"run": { "static": { "root": "web" } }`, `"run": { "service": [{ "go": "server.exe" }] }`),
		"a service beside the pages":  change(t, `"root": "web" }`, `"root": "web" }, "service": [{ "go": "server.exe" }]`),
		"a health path":               change(t, `"audience": "lan"`, `"audience": "lan", "health": "/health"`),
		"rules from the app":          change(t, `"binary": true,`, `"rules": ["tiles-v1"], "binary": true,`),
		"tools the app declares":      change(t, `"open": "editor",`, `"open": "editor", "tools": {},`),
		"a limit over Skalet's cap":   change(t, `"participants": 16`, `"participants": 100`),
		"a version that isn't semver": change(t, `"version": "0.2.0"`, `"version": "2"`),
		"http homepage":               change(t, `"https://example.com/workshop"`, `"http://example.com/workshop"`),
		"an audience that isn't one":  change(t, `"audience": "lan"`, `"audience": "world"`),
	}
	for name, data := range cases {
		if _, err := Parse(data); err == nil {
			t.Errorf("%s passed", name)
		}
	}
	static := strings.Replace(string(read(t, "shared-notes.json")), `"spaces"`, `"runtimes": ["codex"], "spaces"`, 1)
	if _, err := Parse([]byte(static)); err != nil {
		t.Fatal("browser app declaring a managed runtime:", err)
	}
}

func TestCheckHoldsTheManifestToItsPackage(t *testing.T) {
	m, err := Parse(read(t, "shared-notes.json"))
	if err != nil {
		t.Fatal(err)
	}
	good := fstest.MapFS{"web/index.html": {Data: []byte("<!doctype html>")}}
	if err := m.Check(good); err != nil {
		t.Fatal(err)
	}
	if err := m.Check(fstest.MapFS{"web/other.html": {}}); err == nil {
		t.Fatal("a static root without index.html passed")
	}
	if err := m.Check(fstest.MapFS{"web": {Mode: 0o644}}); err == nil {
		t.Fatal("a static root that is a file passed")
	}
	z, err := Parse(read(t, "full.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := z.Check(good); err == nil {
		t.Fatal("a missing icon passed")
	}
	if err := z.Check(fstest.MapFS{"icon.svg": {Data: make([]byte, 256*1024+1)}, "web/index.html": {}}); err == nil {
		t.Fatal("an icon over 256 KB passed")
	}
	if err := z.Check(fstest.MapFS{"icon.svg": {}, "web/index.html": {}}); err != nil {
		t.Fatal(err)
	}
}

func TestReservedToolNames(t *testing.T) {
	for _, name := range []string{"approve", "send", "commit", "hand_over"} {
		if !ReservedTool(name) {
			t.Errorf("%s is free", name)
		}
	}
	if ReservedTool("add_note") {
		t.Error("add_note is reserved")
	}
}

func TestVersions(t *testing.T) {
	ordered := []string{"0.1.0-beta.1", "0.1.0", "0.1.1", "0.2.0", "1.0.0-rc.1", "1.0.0", "10.0.0"}
	for i := 1; i < len(ordered); i++ {
		if Compare(ordered[i-1], ordered[i]) != -1 || Compare(ordered[i], ordered[i-1]) != 1 {
			t.Errorf("%s < %s", ordered[i-1], ordered[i])
		}
	}
	if !AtLeast("24.22.1", ">=24.11.0") || AtLeast("24.10.9", ">=24.11.0") {
		t.Error("AtLeast")
	}
}
