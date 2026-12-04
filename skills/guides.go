package skills

import (
	"io/fs"
	"path"
	"strings"

	"skalet.app/skalet/internal/spaces"
)

// Names are the skills, in the order an agent should read them.
var Names = []string{"web-apps", "core", "ui", "spaces"}

// described says what each skill's file is for, as an MCP server lists it.
var described = map[string]string{
	"web-apps/SKILL.md":    "How to build a web app for Skalet: the manifest, listeners, pages and what a page reaches through Skalet.",
	"web-apps/manifest.md": "skalet.json, field by field: what each field is, and what Skalet refuses.",
	"core/SKILL.md":        "How an app's pages and agents reach connections through Skalet: their tools, resources and prompts, and approvals.",
	"core/runtime.md":      "An app's turns on Claude Code and Codex: sessions, functions the page answers, held calls and the tool graph.",
	"ui/SKILL.md":          "Browser pages, Spaces clients, and temporary views.",
	"spaces/SKILL.md":      "How to share a web app: the levels, the manifest, the page's Spaces client, real time, agents.",
}

// Guides are every skill's files, as an MCP server serves them: skalet://skills/<name>/<file>.
func Guides() []spaces.Guide {
	list := []spaces.Guide{}
	for _, name := range Names {
		entries, err := fs.ReadDir(Files, name)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			file := path.Join(name, entry.Name())
			text, err := Files.ReadFile(file)
			if err != nil {
				continue
			}
			list = append(list, spaces.Guide{URI: "skalet://skills/" + file,
				Name: name + "/" + strings.TrimSuffix(entry.Name(), ".md"), Description: described[file], Text: string(text)})
		}
	}
	return list
}
