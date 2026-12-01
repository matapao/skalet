//go:build first

package server

// Variant is this build's name, which skalet version prints: the first that people use, with Claude Code, Codex and
// the suggestions, and no part beyond Skalet's own.
const Variant = "first"

// Parts are the parts this build carries: none.
func Parts() []*Part { return nil }
