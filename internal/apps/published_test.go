package apps

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// publishing writes a package that publishes a skill and a payload format, each named after the app.
func publishing(t *testing.T, id string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	files := map[string]string{
		"skalet.json": fmt.Sprintf(`{"manifest":"app.v0","id":%q,"name":%q,"version":"0.1.0","description":"A test app.",
"requires":{"skalet":">=0.1.0"},"run":{"static":{"root":"web"}},
"listeners":{"main":{"audience":"owner"},"guests":{"audience":"lan"}},
"skills":["skills/%s-guide"],"spaces":{"formats":{"%s-move":"formats/move.json"}}}`, id, id, id, id),
		"web/index.html":                      id,
		"skills/" + id + "-guide/SKILL.md":    "---\nname: " + id + "-guide\ndescription: How to use " + id + ".\n---\n# " + id + "\n",
		"skills/" + id + "-guide/payloads.md": "# " + id + "'s payloads\n",
		"formats/move.json":                   `{"type":"object","title":"` + id + `"}`,
	}
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Two apps publish a skill and a format each, and each serves its own alone.
func TestEachAppPublishesItsOwnAndNeverAnothers(t *testing.T) {
	m, _ := manager(t)
	first, err := m.Install(context.Background(), publishing(t, "first"), false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Install(context.Background(), publishing(t, "second"), false)
	if err != nil {
		t.Fatal(err)
	}

	r := first.Resources()
	if len(r.Skills) != 1 || r.Skills[0].Name != "first-guide" || r.Skills[0].Description != "How to use first." ||
		len(r.Skills[0].Resources) != 2 || r.Skills[0].Resources[0] != "skalet://apps/first/skills/first-guide/SKILL.md" {
		t.Fatalf("skills %+v", r.Skills)
	}
	if len(r.Formats) != 1 || r.Formats[0].Path != "/.skalet/spaces/formats/first-move.json" || len(r.Formats[0].URLs) != 1 {
		t.Fatalf("formats %+v", r.Formats)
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
	if texts := second.Manifest.SkillTexts(os.DirFS(second.Dir)); len(texts) != 2 || texts[0].URI != "skalet://apps/second/skills/second-guide/SKILL.md" {
		t.Fatalf("%+v", texts)
	}
}
