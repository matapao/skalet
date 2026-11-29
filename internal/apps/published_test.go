package apps

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"skalet.app/skalet/internal/device"
	"skalet.app/skalet/internal/web"
)

// publishing writes a package that publishes two tools on listener, a skill and a payload format, each named after the
// app, for this platform.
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
"tools":{"listener":%q,"path":"/.tools","list":[
 {"name":"move","description":"Make a move.","input":"tools/move.json"},
 {"name":"board","description":"The board.","input":"tools/board.json","annotations":{"readOnlyHint":true}}]},
"skills":["skills/%s-guide"],"spaces":{"formats":{"%s-move":"formats/move.json"}}}`,
			id, id, device.Platform(), listener, id, id),
		"tools/move.json":                     `{"type":"object","properties":{"to":{"type":"integer","minimum":0,"maximum":8}},"required":["to"]}`,
		"tools/board.json":                    `{"type":"object","additionalProperties":false}`,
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

// Two apps publish two tools, a skill and a format each, and each serves its own alone.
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
	if len(r.Tools) != 2 || r.Tools[0].Name != "move" || r.Tools[1].Annotations == nil || !r.Tools[1].Annotations.ReadOnlyHint {
		t.Fatalf("tools %+v", r.Tools)
	}
	if len(r.Skills) != 1 || r.Skills[0].Name != "first-guide" || r.Skills[0].Description != "How to use first." ||
		len(r.Skills[0].Resources) != 2 || r.Skills[0].Resources[0] != "skalet://apps/first/skills/first-guide/SKILL.md" {
		t.Fatalf("skills %+v", r.Skills)
	}
	if len(r.Formats) != 1 || r.Formats[0].Path != "/.skalet/spaces/formats/first-move.json" || len(r.Formats[0].URLs) != 1 {
		t.Fatalf("formats %+v", r.Formats)
	}
	if first.ToolsPath() != "/.tools" || second.ToolsPath() != "/.tools" {
		t.Fatalf("tools paths %q %q", first.ToolsPath(), second.ToolsPath())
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

	views := first.ToolViews()
	if len(views) != 2 || !strings.Contains(string(views[0].Input), `"maximum":8`) {
		t.Fatalf("%+v", views)
	}
}

// The owner's agents get an app's tools only once the owner turned them on, which is kept across an update, and only
// for an app that declares some.
func TestAnAppsToolsAreOffForAgentsUntilTheOwnerTurnsThemOn(t *testing.T) {
	m, _ := manager(t)
	ctx := context.Background()
	a, err := m.Install(ctx, publishing(t, "first", "main"), false)
	if err != nil {
		t.Fatal(err)
	}
	if m.ToolsOn("first") || m.Tools(a).On {
		t.Fatal("on before the owner chose")
	}
	if err := m.SetTools("first", true); err != nil || !m.ToolsOn("first") || !m.Tools(a).On {
		t.Fatalf("%v", err)
	}
	updated, err := m.Install(ctx, publishing(t, "first", "main"), true)
	if err != nil || !m.ToolsOn("first") || len(m.Tools(updated).Tools) != 2 {
		t.Fatalf("after an update: %v %v", err, m.ToolsOn("first"))
	}
	if err := m.SetTools("first", false); err != nil || m.ToolsOn("first") {
		t.Fatalf("off again: %v", err)
	}
	if err := m.SetTools("nobody", true); err == nil {
		t.Fatal("an app that isn't there")
	}
	plain, err := m.Install(ctx, scriptApp(t, "plain", "sleep 1\n"), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetTools("plain", true); err == nil || len(m.Tools(plain).Tools) != 0 || plain.ToolsPath() != "" {
		t.Fatalf("an app with no tools: %v", err)
	}
}

// A call's input is held against the tool's schema before anything reaches the app's service, and a tool the app
// hasn't is no call at all.
func TestAToolsInputIsHeldBeforeTheAppsServiceIsReached(t *testing.T) {
	m, _ := manager(t)
	a, err := m.Install(context.Background(), publishing(t, "first", "main"), false)
	if err != nil {
		t.Fatal(err)
	}
	for input, want := range map[string]int{`{"to":9}`: http.StatusBadRequest, `{}`: http.StatusBadRequest,
		`{"to":"a"}`: http.StatusBadRequest, `{`: http.StatusBadRequest} {
		if _, err := a.CallTool(context.Background(), "move", []byte(input), OwnerAgent); status(err) != want {
			t.Errorf("%s: %v", input, err)
		}
	}
	if _, err := a.CallTool(context.Background(), "jump", []byte(`{}`), OwnerAgent); status(err) != http.StatusNotFound {
		t.Fatalf("a tool it hasn't: %v", err)
	}
}

// status is an error's HTTP status, as the launcher would answer it.
func status(err error) int {
	if e, ok := errors.AsType[*web.Error](err); ok {
		return e.Status
	}
	return 0
}
