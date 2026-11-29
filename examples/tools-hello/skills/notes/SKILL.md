---
name: notes
description: How to add and read this app's notes with its tools, and what a note's payload holds in a space.
---

# Notes

This app keeps notes. Once the owner turns its tools on in skalet.app, an agent connected to Skalet (`skalet mcp`) has
them as `tools-hello__add_note` and `tools-hello__list_notes`: the first adds a note, the second only reads.

In a shared space, a note travels as the `note` payload format: `/.skalet/spaces/formats/note.json` on the app's front
is its JSON Schema. Read `payloads.md` for an example.
