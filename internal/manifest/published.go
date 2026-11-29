package manifest

// What an app publishes for agents and clients to read, beside running: its own MCP server (mcp), its skills (skills)
// and the formats of its Spaces payloads (spaces.formats). Skalet checks them when the app is installed and serves
// them under the app's own name; it never passes the app's tools on, and Spaces never parses a payload, these formats
// included.

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"skalet.app/skalet/internal/jsonschema"
)

// The limits of what an app publishes.
const (
	// skillFiles bounds one skill's files: a SKILL.md and a few references, as Skalet's own skills have.
	skillFiles = 16
	// skillFileBytes bounds one file of a skill: an agent reads a file whole, and Skalet's longest is under 16 KB.
	skillFileBytes = 128 << 10
	// skillBytes bounds one skill altogether: what an agent can read in one sitting.
	skillBytes = 512 << 10
	// skillDescription bounds a skill's description, as the Agent Skills format does: one line an agent picks it by.
	skillDescription = 1024
	// formatBytes bounds one payload format's JSON Schema: a message's description, never a catalogue.
	formatBytes = 64 << 10
)

var (
	// skillName is a skill's name, its folder's: lower case, as the Agent Skills format names one.
	skillName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	// skillFile is a file of a skill: a Markdown file with a clean name, which goes in a resource's address as it is.
	skillFile = regexp.MustCompile(`^[A-Za-z0-9_@+-][A-Za-z0-9._@+-]{0,99}\.md$`)
)

// Skill is one skill an app publishes: its name (its folder's), what it is for (its SKILL.md's description), where it
// is in the package, and its files, SKILL.md first.
type Skill struct {
	Name        string
	Description string
	Folder      string
	Files       []string
}

// refinePublished makes the checks of mcp and skills that need nothing but the manifest.
func (m *Manifest) refinePublished(static bool) error {
	if p := m.MCP; p != nil {
		if _, ok := m.Listeners[p.Listener]; !ok {
			return fmt.Errorf("skalet.json: mcp.listener names %q, which is not one of its listeners", p.Listener)
		}
		if static {
			return errors.New("skalet.json: a static app has no service to serve an MCP server")
		}
		if path.Clean(p.Path) != p.Path || skaletsOwn(p.Path) {
			return fmt.Errorf("skalet.json: mcp.path %q is not a clean path of the app's own (Skalet answers "+
				"/.skalet/ and /.well-known/ itself)", p.Path)
		}
	}
	names := map[string]bool{}
	for _, folder := range m.Skills {
		name := path.Base(folder)
		if names[name] {
			return fmt.Errorf("skalet.json: skills names two folders called %s: a skill's name is its folder's", name)
		}
		names[name] = true
	}
	return nil
}

// skaletsOwn says whether a path is one a front answers itself, whatever the app.
func skaletsOwn(p string) bool {
	for _, own := range []string{"/.skalet", "/.well-known"} {
		if p == own || strings.HasPrefix(p, own+"/") {
			return true
		}
	}
	return false
}

// checkPublished holds the skills and the formats against the package.
func (m *Manifest) checkPublished(root fs.FS) error {
	for _, folder := range m.Skills {
		if err := checkSkill(root, folder); err != nil {
			return err
		}
	}
	for _, name := range m.FormatNames() {
		if err := checkFormat(root, name, m.Spaces.Formats[name]); err != nil {
			return err
		}
	}
	return nil
}

// checkSkill holds one skill's folder: Markdown files only, within their limits, and a SKILL.md whose frontmatter
// names the skill as its folder does and says what it is for.
func checkSkill(root fs.FS, folder string) error {
	name := path.Base(folder)
	if !skillName.MatchString(name) {
		return fmt.Errorf("skalet.json: skill %q: a skill's folder is its name, of a to z, 0 to 9 and -", folder)
	}
	entries, err := fs.ReadDir(root, folder)
	if err != nil {
		return fmt.Errorf("skalet.json: skills names %q, which is not a folder in the package", folder)
	}
	if len(entries) > skillFiles {
		return fmt.Errorf("skalet.json: skill %s holds %d files; a skill holds at most %d", name, len(entries), skillFiles)
	}
	var total int64
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !skillFile.MatchString(entry.Name()) {
			return fmt.Errorf("skalet.json: skill %s holds %q: a skill holds Markdown files with clean names, and no "+
				"folders", name, entry.Name())
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("skalet.json: skill %s's %s can't be read", name, entry.Name())
		}
		if info.Size() > skillFileBytes {
			return fmt.Errorf("skalet.json: skill %s's %s is over %d KB", name, entry.Name(), skillFileBytes>>10)
		}
		total += info.Size()
	}
	if total > skillBytes {
		return fmt.Errorf("skalet.json: skill %s is over %d KB altogether", name, skillBytes>>10)
	}
	text, err := fs.ReadFile(root, path.Join(folder, "SKILL.md"))
	if err != nil {
		return fmt.Errorf("skalet.json: skill %s has no SKILL.md", name)
	}
	front, ok := Frontmatter(string(text))
	if !ok || front["name"] == "" || front["description"] == "" {
		return fmt.Errorf("skalet.json: skill %s's SKILL.md doesn't start with frontmatter giving its name and "+
			"description", name)
	}
	if front["name"] != name {
		return fmt.Errorf("skalet.json: skill %s's SKILL.md names it %q: a skill's name is its folder's", name, front["name"])
	}
	if len(front["description"]) > skillDescription {
		return fmt.Errorf("skalet.json: skill %s's description is over %d characters", name, skillDescription)
	}
	return nil
}

// checkFormat holds one payload format: a JSON file within its limit that Skalet's own validator compiles.
func checkFormat(root fs.FS, name, file string) error {
	info, err := fs.Stat(root, file)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("skalet.json: spaces.formats.%s %q is not a file in the package", name, file)
	}
	if info.Size() > formatBytes {
		return fmt.Errorf("skalet.json: spaces.formats.%s %q is over %d KB", name, file, formatBytes>>10)
	}
	data, err := fs.ReadFile(root, file)
	if err != nil {
		return fmt.Errorf("skalet.json: spaces.formats.%s %q can't be read", name, file)
	}
	raw, err := jsonschema.Decode(data)
	if err != nil {
		return fmt.Errorf("skalet.json: spaces.formats.%s %q isn't JSON", name, file)
	}
	if _, err := jsonschema.Compile(raw); err != nil {
		return fmt.Errorf("skalet.json: spaces.formats.%s %q isn't a JSON Schema Skalet reads: %w", name, file, err)
	}
	return nil
}

// Frontmatter is a SKILL.md's frontmatter: its key: value lines between its first two --- lines, a value's quotes
// taken off. It reads the name and the description agents list a skill by, and nothing else of YAML.
func Frontmatter(text string) (map[string]string, bool) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return nil, false
	}
	out := map[string]string{}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			return out, true
		}
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if n := len(value); n >= 2 && (value[0] == '"' && value[n-1] == '"' || value[0] == '\'' && value[n-1] == '\'') {
			value = value[1 : n-1]
		}
		out[strings.TrimSpace(key)] = value
	}
	return nil, false
}

// PublishedSkills are the skills the manifest names, read from the package Check held them against.
func (m *Manifest) PublishedSkills(root fs.FS) []Skill {
	list := []Skill{}
	for _, folder := range m.Skills {
		entries, err := fs.ReadDir(root, folder)
		if err != nil {
			continue
		}
		if info, err := fs.Stat(root, path.Join(folder, "SKILL.md")); err != nil || info.Size() > skillFileBytes {
			continue
		}
		text, err := fs.ReadFile(root, path.Join(folder, "SKILL.md"))
		if err != nil {
			continue
		}
		front, _ := Frontmatter(string(text))
		skill := Skill{Name: path.Base(folder), Description: front["description"], Folder: folder, Files: []string{"SKILL.md"}}
		// Within the limits Check holds an installed app to, for a folder no install checked (skalet spaces).
		for _, entry := range entries {
			info, err := entry.Info()
			if entry.Name() != "SKILL.md" && entry.Type().IsRegular() && skillFile.MatchString(entry.Name()) &&
				err == nil && info.Size() <= skillFileBytes && len(skill.Files) < skillFiles {
				skill.Files = append(skill.Files, entry.Name())
			}
		}
		list = append(list, skill)
	}
	return list
}

// SkillFile is one file of one of the app's skills, by the skill's name and the file's: only a file that skill has.
func (m *Manifest) SkillFile(root fs.FS, skill, file string) ([]byte, error) {
	for _, s := range m.PublishedSkills(root) {
		if s.Name == skill && slices.Contains(s.Files, file) {
			return fs.ReadFile(root, path.Join(s.Folder, file))
		}
	}
	return nil, fs.ErrNotExist
}

// Format is one of the app's payload formats by its name, a JSON Schema as the package holds it.
func (m *Manifest) Format(root fs.FS, name string) ([]byte, error) {
	if m.Spaces == nil {
		return nil, fs.ErrNotExist
	}
	file, ok := m.Spaces.Formats[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	info, err := fs.Stat(root, file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > formatBytes {
		return nil, fs.ErrNotExist
	}
	return fs.ReadFile(root, file)
}

// SkillText is one file of one of an app's skills, as an MCP server serves it: its address, the skill and the file,
// the skill's description beside its SKILL.md, and its text.
type SkillText struct {
	URI, Skill, File, Description, Text string
}

// skillsAt is where an app's skills' addresses start, before <app>/skills/<skill>/<file>.
const skillsAt = "skalet://apps/"

// appID is an app's id, as the manifest's schema allows it.
var appID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// SkillURI is the resource address of a file of an app's skill: skalet://apps/<app>/skills/<skill>/<file>.
func SkillURI(app, skill, file string) string {
	return skillsAt + app + "/skills/" + skill + "/" + file
}

// ParseSkillURI reads a skill file's address back into the app, the skill and the file, each a clean name, or says it
// isn't one.
func ParseSkillURI(uri string) (app, skill, file string, ok bool) {
	rest, found := strings.CutPrefix(uri, skillsAt)
	parts := strings.Split(rest, "/")
	if !found || len(parts) != 4 || parts[1] != "skills" || !appID.MatchString(parts[0]) ||
		!skillName.MatchString(parts[2]) || !skillFile.MatchString(parts[3]) {
		return "", "", "", false
	}
	return parts[0], parts[2], parts[3], true
}

// SkillTexts are every file of the app's skills, read from its package.
func (m *Manifest) SkillTexts(root fs.FS) []SkillText {
	list := []SkillText{}
	for _, skill := range m.PublishedSkills(root) {
		for _, file := range skill.Files {
			text, err := fs.ReadFile(root, path.Join(skill.Folder, file))
			if err != nil {
				continue
			}
			description := ""
			if file == "SKILL.md" {
				description = skill.Description
			}
			list = append(list, SkillText{URI: SkillURI(m.ID, skill.Name, file), Skill: skill.Name, File: file,
				Description: description, Text: string(text)})
		}
	}
	return list
}

// FormatNames are the app's payload formats' names, in order.
func (m *Manifest) FormatNames() []string {
	if m.Spaces == nil {
		return nil
	}
	names := make([]string, 0, len(m.Spaces.Formats))
	for name := range m.Spaces.Formats {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
