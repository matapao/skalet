package apps

import (
	"net"
	"os"

	"skalet.app/skalet/internal/manifest"
)

// FormatsPath is where every front of an app serves its payload formats: <FormatsPath><name>.json.
const FormatsPath = "/.skalet/spaces/formats/"

// Resources is what an app publishes for agents and clients (GET /api/apps/{id}/resources): its own MCP server's
// address while that listener's front is open, its skills, and its payload formats at its fronts. An app's are read
// from its own installed folder only, so no app sees another's.
type Resources struct {
	ID      string       `json:"id"`
	MCP     *string      `json:"mcp"`
	Skills  []SkillView  `json:"skills"`
	Formats []FormatView `json:"formats"`
}

// SkillView is one of an app's skills: its name, what it is for, its files, and each file's resource address.
type SkillView struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Files       []string `json:"files"`
	Resources   []string `json:"resources"`
}

// FormatView is one of an app's payload formats: its path on every front of the app, and its addresses on the fronts
// open now.
type FormatView struct {
	Name string   `json:"name"`
	Path string   `json:"path"`
	URLs []string `json:"urls"`
}

// Resources is what the app publishes, as the launcher's owner sees it.
func (a *App) Resources() Resources {
	m := a.Manifest
	r := Resources{ID: m.ID, Skills: []SkillView{}, Formats: []FormatView{}}
	open := a.openListeners()
	if p := m.MCP; p != nil && open[p.Listener] {
		url := a.ListenerURL(p.Listener, "") + p.Path
		r.MCP = &url
	}
	for _, skill := range m.PublishedSkills(os.DirFS(a.Dir)) {
		view := SkillView{Name: skill.Name, Description: skill.Description, Files: skill.Files, Resources: []string{}}
		for _, file := range skill.Files {
			view.Resources = append(view.Resources, manifest.SkillURI(m.ID, skill.Name, file))
		}
		r.Skills = append(r.Skills, view)
	}
	for _, name := range m.FormatNames() {
		format := FormatView{Name: name, Path: FormatsPath + name + ".json", URLs: []string{}}
		for _, listener := range m.ListenerNames() {
			if open[listener] {
				format.URLs = append(format.URLs, a.ListenerURL(listener, "")+format.Path)
			}
		}
		r.Formats = append(r.Formats, format)
	}
	return r
}

// openListeners are the listeners whose fronts are open now.
func (a *App) openListeners() map[string]bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	open := map[string]bool{}
	for name := range a.fronts {
		open[name] = true
	}
	return open
}

// SkillTexts are every file of the app's skills, as an MCP server serves them.
func (a *App) SkillTexts() []manifest.SkillText {
	return a.Manifest.SkillTexts(os.DirFS(a.Dir))
}

// SkillFile is one file of one of the app's skills: only a file that skill has.
func (a *App) SkillFile(skill, file string) ([]byte, error) {
	return a.Manifest.SkillFile(os.DirFS(a.Dir), skill, file)
}

// Format is one of the app's payload formats, a JSON Schema (front.Target).
func (a *App) Format(name string) ([]byte, error) {
	return a.Manifest.Format(os.DirFS(a.Dir), name)
}

// MCP is the address of the app's own MCP server on a listener, by the host a request reached it at: "" on any other
// listener (front.Target).
func (a *App) MCP(listener, requestHost string) string {
	p := a.Manifest.MCP
	if p == nil || p.Listener != listener {
		return ""
	}
	reach := ""
	if a.Manifest.Listeners[listener].Audience == manifest.LAN {
		reach = requestHost
		if h, _, err := net.SplitHostPort(requestHost); err == nil {
			reach = h
		}
	}
	return a.ListenerURL(listener, reach) + p.Path
}
