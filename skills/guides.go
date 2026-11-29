package skills

import (
	"io/fs"
	"path"
	"strings"

	"skalet.app/skalet/internal/spaces"
)

// Names are the skills, in the order an agent should read them.
var Names = []string{"sdk", "core", "ui", "spaces"}

// described says what each skill's file is for, as an MCP server lists it.
var described = map[string]string{
	"sdk/SKILL.md":    "How to build an app for Skalet with its SDK: the manifest, skaletApp(), runtimes, inference, and running on its own.",
	"sdk/manifest.md": "skalet.json, field by field: what each field is, and what Skalet refuses.",
	"core/SKILL.md":   "How an app's agents get tools through Skalet's core: the graph of nodes, adapters, the approval inbox, grants.",
	"core/runtime.md": "Running Claude Code and Codex for the core: sandboxes, sign-in, a run's purpose and its inference.",
	"ui/SKILL.md":     "The protocols an app's agents drive its UI with: A2UI over MCP, MCP Apps, and the choice for each connector.",
	"spaces/SKILL.md": "How to make a Skalet app shared: the levels, the manifest, the page's SDK, real time, agents.",
	"spaces/rules.md": "Rules in an app's own service, over Skalet's local socket: what Skalet sends them and what they send.",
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
