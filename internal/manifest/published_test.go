package manifest

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// notes is a small service's manifest with extra fields after its listeners.
func notes(extra string) []byte {
	return []byte(`{"manifest":"app.v0","id":"notes","name":"Notes","version":"1.0.0","description":"Notes.",` +
		`"requires":{"skalet":">=0.1.0"},"run":{"service":[{"node":{"entry":"server.mjs","engine":">=24.11.0"}}]},` +
		`"listeners":{"main":{"audience":"owner"},"guests":{"audience":"lan"}}` + extra + `}`)
}

const skillText = "---\nname: notes\ndescription: \"How to write a note, and what a note's payload holds.\"\n---\n\n# Notes\n"

// published is a manifest with an MCP server, a skill and a format, and a package that holds them.
func published(t *testing.T) (*Manifest, fstest.MapFS) {
	t.Helper()
	m, err := Parse(notes(`,"mcp":{"listener":"main","path":"/mcp"},"skills":["skills/notes"],` +
		`"spaces":{"formats":{"note":"formats/note.json"}}`))
	if err != nil {
		t.Fatal(err)
	}
	return m, fstest.MapFS{
		"server.mjs":              {Data: []byte("// the service")},
		"skills/notes/SKILL.md":   {Data: []byte(skillText)},
		"skills/notes/payload.md": {Data: []byte("# A note's payload\n")},
		"formats/note.json":       {Data: []byte(`{"type":"object","properties":{"text":{"type":"string","maxLength":2000}}}`)},
	}
}

func TestAnAppPublishesItsMCPItsSkillsAndItsFormats(t *testing.T) {
	m, pkg := published(t)
	if err := m.Check(pkg); err != nil {
		t.Fatal(err)
	}
	if m.MCP.Listener != "main" || m.MCP.Path != "/mcp" || !slices.Equal(m.FormatNames(), []string{"note"}) {
		t.Fatalf("%+v %+v", m.MCP, m.Spaces)
	}
	skills := m.PublishedSkills(pkg)
	if len(skills) != 1 || skills[0].Name != "notes" || !slices.Equal(skills[0].Files, []string{"SKILL.md", "payload.md"}) ||
		skills[0].Description != "How to write a note, and what a note's payload holds." {
		t.Fatalf("%+v", skills)
	}
	if text, err := m.SkillFile(pkg, "notes", "payload.md"); err != nil || string(text) != "# A note's payload\n" {
		t.Fatalf("%q %v", text, err)
	}
	for _, at := range [][2]string{{"notes", "other.md"}, {"other", "SKILL.md"}, {"notes", "../server.mjs"}, {"notes", ""}} {
		if _, err := m.SkillFile(pkg, at[0], at[1]); err == nil {
			t.Fatalf("%v read", at)
		}
	}
	if format, err := m.Format(pkg, "note"); err != nil || !strings.Contains(string(format), `"text"`) {
		t.Fatalf("%q %v", format, err)
	}
	if _, err := m.Format(pkg, "other"); err == nil {
		t.Fatal("a format it hasn't")
	}
	texts := m.SkillTexts(pkg)
	if len(texts) != 2 || texts[0].URI != "skalet://apps/notes/skills/notes/SKILL.md" || texts[0].Description == "" ||
		texts[1].Description != "" {
		t.Fatalf("%+v", texts)
	}
}

func TestWhatAnAppPublishesIsRefusedWhenItIsntSound(t *testing.T) {
	static := `{"manifest":"app.v0","id":"notes","name":"Notes","version":"1.0.0","description":"Notes.",` +
		`"requires":{"skalet":">=0.1.0"},"run":{"static":{"root":"web"}},"listeners":{"main":{"audience":"owner"}},` +
		`"mcp":{"listener":"main","path":"/mcp"}}`
	for name, data := range map[string][]byte{
		"an MCP server on no listener":     notes(`,"mcp":{"listener":"other","path":"/mcp"}`),
		"an MCP path not clean":            notes(`,"mcp":{"listener":"main","path":"/a/../mcp"}`),
		"an MCP path with a slash at end":  notes(`,"mcp":{"listener":"main","path":"/mcp/"}`),
		"an MCP path with two slashes":     notes(`,"mcp":{"listener":"main","path":"//mcp"}`),
		"an MCP path of Skalet's":          notes(`,"mcp":{"listener":"main","path":"/.skalet/mcp"}`),
		"an MCP path of the well-known":    notes(`,"mcp":{"listener":"main","path":"/.well-known/mcp"}`),
		"an MCP path that isn't one":       notes(`,"mcp":{"listener":"main","path":"mcp"}`),
		"an MCP server with no path":       notes(`,"mcp":{"listener":"main"}`),
		"a static app's MCP server":        []byte(static),
		"two skills of one name":           notes(`,"skills":["a/notes","b/notes"]`),
		"no skill in a list of skills":     notes(`,"skills":[]`),
		"a skill out of the package":       notes(`,"skills":["../notes"]`),
		"nine skills":                      notes(`,"skills":["a","b","c","d","e","f","g","h","i"]`),
		"a format name in capitals":        notes(`,"spaces":{"formats":{"Note":"formats/note.json"}}`),
		"a format that isn't .json":        notes(`,"spaces":{"formats":{"note":"formats/note.yaml"}}`),
		"a format out of the package":      notes(`,"spaces":{"formats":{"note":"../note.json"}}`),
		"an empty list of formats":         notes(`,"spaces":{"formats":{}}`),
		"an MCP field the schema hasn't":   notes(`,"mcp":{"listener":"main","path":"/mcp","port":80}`),
		"a skill that isn't a path string": notes(`,"skills":[7]`),
	} {
		if _, err := Parse(data); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

func TestASkillAndAFormatAreHeldAgainstThePackage(t *testing.T) {
	long := strings.Repeat("x", skillDescription+1)
	cases := map[string]func(pkg fstest.MapFS){
		"no skill folder": func(pkg fstest.MapFS) { delete(pkg, "skills/notes/SKILL.md"); delete(pkg, "skills/notes/payload.md") },
		"no SKILL.md":     func(pkg fstest.MapFS) { delete(pkg, "skills/notes/SKILL.md") },
		"no frontmatter":  func(pkg fstest.MapFS) { pkg["skills/notes/SKILL.md"] = &fstest.MapFile{Data: []byte("# Notes\n")} },
		"frontmatter unclosed": func(pkg fstest.MapFS) {
			pkg["skills/notes/SKILL.md"] = &fstest.MapFile{Data: []byte("---\nname: notes\n")}
		},
		"another skill's name": func(pkg fstest.MapFS) {
			pkg["skills/notes/SKILL.md"] = &fstest.MapFile{Data: []byte("---\nname: other\ndescription: x\n---\n")}
		},
		"no description": func(pkg fstest.MapFS) {
			pkg["skills/notes/SKILL.md"] = &fstest.MapFile{Data: []byte("---\nname: notes\n---\n")}
		},
		"a description too long": func(pkg fstest.MapFS) {
			pkg["skills/notes/SKILL.md"] = &fstest.MapFile{Data: []byte("---\nname: notes\ndescription: " + long + "\n---\n")}
		},
		"a file that isn't Markdown": func(pkg fstest.MapFS) { pkg["skills/notes/run.sh"] = &fstest.MapFile{Data: []byte("x")} },
		"a folder in a skill":        func(pkg fstest.MapFS) { pkg["skills/notes/more/x.md"] = &fstest.MapFile{Data: []byte("x")} },
		"a file too large": func(pkg fstest.MapFS) {
			pkg["skills/notes/big.md"] = &fstest.MapFile{Data: make([]byte, skillFileBytes+1)}
		},
		"a skill too large altogether": func(pkg fstest.MapFS) {
			for _, name := range []string{"a", "b", "c", "d", "e"} {
				pkg["skills/notes/"+name+".md"] = &fstest.MapFile{Data: make([]byte, skillFileBytes)}
			}
		},
		"too many files": func(pkg fstest.MapFS) {
			for i := range skillFiles {
				pkg["skills/notes/f"+string(rune('a'+i))+".md"] = &fstest.MapFile{Data: []byte("x")}
			}
		},
		"no format file":           func(pkg fstest.MapFS) { delete(pkg, "formats/note.json") },
		"a format that isn't JSON": func(pkg fstest.MapFS) { pkg["formats/note.json"] = &fstest.MapFile{Data: []byte("{not json")} },
		"a format Skalet can't read": func(pkg fstest.MapFS) {
			pkg["formats/note.json"] = &fstest.MapFile{Data: []byte(`{"allOf":[{"type":"object"}]}`)}
		},
		"a format too large": func(pkg fstest.MapFS) {
			pkg["formats/note.json"] = &fstest.MapFile{Data: []byte(`{"description":"` + strings.Repeat("x", formatBytes) + `"}`)}
		},
	}
	for name, spoil := range cases {
		m, pkg := published(t)
		spoil(pkg)
		if err := m.Check(pkg); err == nil {
			t.Errorf("%s: passed", name)
		}
	}
	capital, err := Parse(notes(`,"skills":["skills/Notes"]`))
	if err != nil {
		t.Fatal(err)
	}
	if err := capital.Check(fstest.MapFS{"server.mjs": {}, "skills/Notes/SKILL.md": {Data: []byte(skillText)}}); err == nil {
		t.Error("a skill's folder in capitals passed")
	}
}

func TestASkillsAddressReadsBack(t *testing.T) {
	uri := SkillURI("notes", "notes", "SKILL.md")
	if app, skill, file, ok := ParseSkillURI(uri); !ok || app != "notes" || skill != "notes" || file != "SKILL.md" {
		t.Fatalf("%s: %s %s %s %v", uri, app, skill, file, ok)
	}
	for _, bad := range []string{"skalet://skills/sdk/SKILL.md", "skalet://apps/notes/skills/notes", "skalet://apps/Notes/skills/notes/SKILL.md",
		"skalet://apps/notes/skill/notes/SKILL.md", "skalet://apps/notes/skills/notes/../x.md", "skalet://apps/notes/skills/notes/x.txt",
		"skalet://apps/notes/skills/notes/SKILL.md/x", "https://apps/notes/skills/notes/SKILL.md"} {
		if _, _, _, ok := ParseSkillURI(bad); ok {
			t.Errorf("%s read", bad)
		}
	}
}

func TestFrontmatterReadsTheKeysAndNothingElse(t *testing.T) {
	front, ok := Frontmatter("---\r\nname: 'notes'\r\ndescription: Notes: how.\r\n  more: indented\r\n# a comment\r\n---\r\nbody")
	if !ok || front["name"] != "notes" || front["description"] != "Notes: how." || front["more"] != "" {
		t.Fatalf("%v %v", front, ok)
	}
	for _, bad := range []string{"", "name: notes", "---\nname: notes", "--\nname: x\n--\n"} {
		if _, ok := Frontmatter(bad); ok {
			t.Errorf("%q read", bad)
		}
	}
}

func FuzzFrontmatter(f *testing.F) {
	f.Add(skillText)
	f.Add("---\n---\n")
	f.Add("---\nname: \"\n---")
	f.Fuzz(func(t *testing.T, text string) {
		front, ok := Frontmatter(text)
		if ok && front == nil {
			t.Fatal("read, but no keys")
		}
	})
}

func FuzzParseSkillURI(f *testing.F) {
	f.Add(SkillURI("notes", "notes", "SKILL.md"))
	f.Add("skalet://apps/a/skills/b/../c.md")
	f.Fuzz(func(t *testing.T, uri string) {
		app, skill, file, ok := ParseSkillURI(uri)
		if ok && SkillURI(app, skill, file) != uri {
			t.Fatalf("%q read as %q %q %q", uri, app, skill, file)
		}
	})
}
