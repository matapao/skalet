package skills

import (
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// frontmatter is a skill's head, as a runtime reads it: its name and description.
var frontmatter = regexp.MustCompile(`(?s)\A---\nname: (skalet-[a-z]+)\ndescription: (.{40,})\n---\n`)

// link is a Markdown link to another file of the skills, not to an address.
var link = regexp.MustCompile(`\]\(([^)#:\s]+\.md)(?:#[^)]*)?\)`)

func TestEverySkillHasItsHeadAndIsListed(t *testing.T) {
	heads, err := fs.Glob(Files, "*/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, head := range heads {
		name := path.Dir(head)
		found = append(found, name)
		text, err := Files.ReadFile(head)
		if err != nil {
			t.Fatal(err)
		}
		m := frontmatter.FindSubmatch(text)
		if len(m) < 3 || string(m[1]) != "skalet-"+name {
			t.Errorf("%s: its frontmatter names it skalet-%s, with a description", head, name)
		}
	}
	slices.Sort(found)
	listed := slices.Sorted(slices.Values(Names))
	if !slices.Equal(found, listed) {
		t.Fatalf("skills on disk %v, listed %v", found, listed)
	}
}

func TestEveryFileOfEverySkillIsServedWithWhatItIsFor(t *testing.T) {
	served := map[string]string{}
	for _, guide := range Guides() {
		if guide.Description == "" {
			t.Errorf("%s says nothing of itself", guide.URI)
		}
		served[guide.URI] = guide.Text
	}
	err := fs.WalkDir(Files, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if _, ok := served["skalet://skills/"+file]; !ok {
			t.Errorf("%s isn't served", file)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(served) != len(described) {
		t.Errorf("%d files served, %d described", len(served), len(described))
	}
	spaces := served["skalet://skills/spaces/SKILL.md"]
	if !strings.Contains(spaces, `"basedOn"`) || !strings.Contains(served["skalet://skills/spaces/rules.md"], "rules.provide") {
		t.Error("the Spaces skill's files aren't as written")
	}
}

func TestEveryLinkBetweenTheSkillsFilesResolves(t *testing.T) {
	err := fs.WalkDir(Files, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		text, err := Files.ReadFile(file)
		if err != nil {
			return err
		}
		for _, m := range link.FindAllSubmatch(text, -1) {
			target := path.Join(path.Dir(file), string(m[1]))
			if _, err := fs.Stat(Files, target); err != nil {
				t.Errorf("%s links to %s, which isn't there", file, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
