package apps

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"skalet.app/skalet/internal/device"
	"skalet.app/skalet/internal/web"
)

// publishing writes a package that publishes an MCP server on listener, a skill and a payload format, each named after
// the app, for this platform.
func publishing(t *testing.T, id, listener string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the test apps are shell scripts")
	}
	dir := filepath.Join(t.TempDir(), id)
	files := map[string]string{
		"skalet.json": fmt.Sprintf(`{"manifest":"app.v0","id":%q,"name":%q,"version":"0.1.0","description":"A test app.",
"requires":{"skalet":">=0.1.0"},"run":{"service":[{"native":{%q:"run.sh"}}]},
"listeners":{"main":{"audience":"owner"},"guests":{"audience":"lan"}},
"mcp":{"listener":%q,"path":"/mcp"},"skills":["skills/%s-guide"],"spaces":{"formats":{"%s-move":"formats/move.json"}}}`,
			id, id, device.Platform(), listener, id, id),
		"run.sh":                              "#!/bin/sh\nsleep 1\n",
		"skills/" + id + "-guide/SKILL.md":    "---\nname: " + id + "-guide\ndescription: How to use " + id + ".\n---\n# " + id + "\n",
		"skills/" + id + "-guide/payloads.md": "# " + id + "'s payloads\n",
		"formats/move.json":                   `{"type":"object","title":"` + id + `"}`,
	}
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o700); err != nil { // #nosec G306 -- the test app's files, its program among them
			t.Fatal(err)
		}
	}
	return dir
}

// Two apps publish an MCP server, a skill and a format each, and each serves its own alone.
func TestEachAppPublishesItsOwnAndNeverAnothers(t *testing.T) {
	m, _ := manager(t)
	first, err := m.Install(context.Background(), publishing(t, "first", "main"), false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Install(context.Background(), publishing(t, "second", "guests"), false)
	if err != nil {
		t.Fatal(err)
	}

	r := first.Resources()
	if want := web.Loopback(first.Ports["main"]) + "/mcp"; r.MCP == nil || *r.MCP != want {
		t.Fatalf("mcp %v, want %s", r.MCP, want)
	}
	if len(r.Skills) != 1 || r.Skills[0].Name != "first-guide" || r.Skills[0].Description != "How to use first." ||
		len(r.Skills[0].Resources) != 2 || r.Skills[0].Resources[0] != "skalet://apps/first/skills/first-guide/SKILL.md" {
		t.Fatalf("skills %+v", r.Skills)
	}
	if len(r.Formats) != 1 || r.Formats[0].Path != "/.skalet/spaces/formats/first-move.json" || len(r.Formats[0].URLs) != 1 {
		t.Fatalf("formats %+v", r.Formats)
	}
	if second.Resources().MCP != nil {
		t.Fatal("an MCP server on a lan listener whose front is closed (the LAN is off) has no address yet")
	}

	if text, err := first.SkillFile("first-guide", "payloads.md"); err != nil || string(text) != "# first's payloads\n" {
		t.Fatalf("%q %v", text, err)
	}
	if _, err := first.SkillFile("second-guide", "payloads.md"); err == nil {
		t.Fatal("one app read another's skill")
	}
	if format, err := first.Format("first-move"); err != nil || string(format) != `{"type":"object","title":"first"}` {
		t.Fatalf("%q %v", format, err)
	}
	if _, err := first.Format("second-move"); err == nil {
		t.Fatal("one app served another's format")
	}
	if texts := second.SkillTexts(); len(texts) != 2 || texts[0].URI != "skalet://apps/second/skills/second-guide/SKILL.md" {
		t.Fatalf("%+v", texts)
	}

	if got := first.MCP("main", "127.0.0.1:"+strconv.Itoa(first.Ports["main"])); got != web.Loopback(first.Ports["main"])+"/mcp" {
		t.Fatalf("on its own front: %s", got)
	}
	if got := first.MCP("guests", "192.168.1.5:4200"); got != "" {
		t.Fatalf("on another listener's front: %s", got)
	}
	want := "http://192.168.1.5:" + strconv.Itoa(second.Ports["guests"]) + "/mcp"
	if got := second.MCP("guests", "192.168.1.5:"+strconv.Itoa(second.Ports["guests"])); got != want {
		t.Fatalf("on a lan front, by the host a guest named: %s, want %s", got, want)
	}
}
