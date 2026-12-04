---
name: notes
description: What a note's payload holds in this app's spaces, and where its JSON Schema is.
---

# Notes

This app keeps notes. An agent connected to Skalet (`skalet mcp`) reads this skill as
`skalet://apps/skills-hello/skills/notes/SKILL.md`, with its other files beside it.

In a shared space, a note travels as the `note` payload format: `/.skalet/spaces/formats/note.json` on the app's front
is its JSON Schema. Read `payloads.md` for an example.
