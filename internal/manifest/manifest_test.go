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
	if m.OpenListener() != "editor" || m.Spaces.Limits.Participants != 16 || len(m.Run.Service) != 2 {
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
		"a path out of the package":   change(t, `"dist/server.mjs"`, `"../server.mjs"`),
		"an absolute path":            change(t, `"dist/server.mjs"`, `"/usr/bin/node"`),
		"an unknown platform":         change(t, `"linux-arm64": "bin`, `"plan9-x64": "bin`),
		"both node and native":        change(t, `"args": ["--skalet"], "minMemoryMB": 2048`, `"args": [], "native": {"linux-x64": "bin/x"}`),
		"a limit over Skalet's cap":   change(t, `"participants": 16`, `"participants": 100`),
		"a version that isn't semver": change(t, `"version": "0.2.0"`, `"version": "2"`),
		"http homepage":               change(t, `"https://example.com/workshop"`, `"http://example.com/workshop"`),
		"an audience that isn't one":  change(t, `"audience": "lan"`, `"audience": "world"`),
		"a rules id without version":  change(t, `"tiles-v1"`, `"tiles"`),
	}
	for name, data := range cases {
		if _, err := Parse(data); err == nil {
			t.Errorf("%s passed", name)
		}
	}
	static := strings.Replace(string(read(t, "shared-notes.json")), `"spaces"`, `"runtimes": ["codex"], "spaces"`, 1)
	if _, err := Parse([]byte(static)); err == nil {
		t.Error("a static app with runtimes passed")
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
	z, err := Parse(read(t, "full.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := z.Check(fstest.MapFS{"icon.svg": {}, "dist/server.mjs": {}}); err == nil {
		t.Fatal("missing native programs passed")
	}
}

func TestChoosingAWayToRun(t *testing.T) {
	z, err := Parse(read(t, "full.json"))
	if err != nil {
		t.Fatal(err)
	}
	laptop, err := z.Choose(Device{Platform: "darwin-arm64", MemoryMB: 16384, Node: "24.22.1"})
	if err != nil || laptop.Way.Node == nil {
		t.Fatalf("%+v %v", laptop, err)
	}
	pi, err := z.Choose(Device{Platform: "linux-arm", MemoryMB: 512, Node: "24.22.1"})
	if err != nil || pi.Program != "bin/workshop-host-linux-armv7" {
		t.Fatalf("%+v %v", pi, err)
	}
	oldNode, err := z.Choose(Device{Platform: "darwin-arm64", MemoryMB: 16384, Node: "22.1.0"})
	if err != nil || oldNode.Program == "" {
		t.Fatalf("an old Node should fall back to the native host: %+v %v", oldNode, err)
	}
	if _, err := z.Choose(Device{Platform: "linux-riscv64", MemoryMB: 512}); err == nil {
		t.Fatal("a device with no way to run passed")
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
