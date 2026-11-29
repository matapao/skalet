---
name: notes
description: How to add notes to this app through its own MCP server, and what a note's payload holds in a space.
---

# Notes

This app keeps notes. An agent adds one with the `add_note` tool of the app's own MCP server, whose address
`/.well-known/skalet` gives on the app's front (`mcp`).

In a shared space, a note travels as the `note` payload format: `/.skalet/spaces/formats/note.json` on the app's front
is its JSON Schema. Read `payloads.md` for an example.
