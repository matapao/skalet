// Package skills holds what Skalet gives agents to read when they build on it: each skill's files, which the MCP door
// and Skalet's own MCP server (skalet mcp) serve as resources, and which a runtime can take as a skill of its own
// (skills/<name>/SKILL.md): web-apps (a web app, its manifest and its pages), core (an app's agents and their tools), ui
// (the protocols agents drive an app's UI with) and spaces (sharing an app).
package skills

import "embed"

// Files are the skills, as <name>/<file>.md.
//
//go:embed web-apps/*.md core/*.md ui/*.md spaces/*.md
var Files embed.FS
