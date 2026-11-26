// Package skills holds what Skalet gives agents to read when they build on it: each skill's files, which the MCP door
// serves as resources, and which a harness can take as a skill of its own (skills/<name>/SKILL.md).
package skills

import "embed"

// Files are the skills, as <name>/<file>.md.
//
//go:embed spaces/*.md
var Files embed.FS
