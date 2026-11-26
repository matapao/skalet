package server

import (
	"strings"

	"skalet.app/skalet/internal/spaces"
	"skalet.app/skalet/skills"
)

// described says what each of the Spaces skill's files is for, as the MCP door lists it.
var described = map[string]string{
	"SKILL.md": "How to make a Skalet app shared: the levels, the manifest, the page's SDK, real time, agents.",
	"rules.md": "Rules in an app's own service, over Skalet's local socket: what Skalet sends them and what they send.",
}

// guides are the Spaces skill's files, as the MCP door serves them: skalet://skills/spaces/<file>.
func guides() []spaces.Guide {
	entries, err := skills.Files.ReadDir("spaces")
	if err != nil {
		return nil
	}
	list := []spaces.Guide{}
	for _, entry := range entries {
		text, err := skills.Files.ReadFile("spaces/" + entry.Name())
		if err != nil {
			continue
		}
		list = append(list, spaces.Guide{URI: "skalet://skills/spaces/" + entry.Name(),
			Name: strings.TrimSuffix(entry.Name(), ".md"), Description: described[entry.Name()], Text: string(text)})
	}
	return list
}
