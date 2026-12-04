---
name: skalet-web-apps
description: Use when building a web app for Skalet: its manifest, its listeners and pages, and what a page reaches through Skalet.
---

# Build a web app for Skalet

An app is a folder of browser files with an `index.html`, and a manifest, `skalet.json` (see `manifest.md`). Skalet serves the files on each listener's own origin; the app has no server of its own. `examples/static-hello` is the smallest, `examples/skills-hello` publishes a skill and a payload format, and `examples/shared-notes` is shared with Spaces.

A page on one of the app's owner listeners imports `/.skalet/host/browser.js` to load and save revisioned state, call and inspect approved connector tools, use the owner's folder and HTTPS grants, decide held calls, and run an isolated session with the runtimes its manifest names (the `skalet-core` skill). Every listener serves the Spaces clients `/.skalet/spaces.js` and `/.skalet/net.js` (the `skalet-spaces` skill).
