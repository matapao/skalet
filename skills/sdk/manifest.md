# skalet.json, field by field

`skalet.json` is an app's manifest, version `app.v0`, checked against `schemas/app.v0.schema.json` when the app is
installed: a manifest that doesn't pass is refused, with what is wrong. Unknown fields are refused too.

## Required

| Field             | What it is                                                                                                                                                                 |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `manifest`        | Always `"app.v0"`.                                                                                                                                                         |
| `id`              | The app's id: lower case `a`–`z`, `0`–`9` and `-`, starting with a letter or digit, at most 63 characters. It never changes: it names the app's data folder and its ports. |
| `name`            | What people see, 1–60 characters.                                                                                                                                          |
| `version`         | `major.minor.patch`, with an optional pre-release (`1.2.0-beta.1`). An install only moves to a newer one, unless forced.                                                   |
| `description`     | One or two sentences, 1–300 characters.                                                                                                                                    |
| `requires.skalet` | The oldest Skalet it runs on: `">=0.1.0"`.                                                                                                                                 |
| `run`             | How it runs: `{ "static": { "root": "web" } }`, files Skalet serves from a folder with an `index.html`, or `{ "service": [ways…] }`, a service Skalet starts.              |
| `listeners`       | 1–8 listeners by name (`a`–`z`, `0`–`9`, `-`, starting with a letter): each `{ "audience": "owner"                                                                         | "lan", "health"? }`. |

## A service's ways

`run.service` lists 1–4 ways to run the same service; Skalet takes **the first that fits the device**:

```json
"service": [
  { "native": { "linux-arm64": "bin/notes-linux-arm64", "darwin-arm64": "bin/notes-darwin-arm64" }, "minMemoryMB": 256 },
  { "node": { "entry": "server.mjs", "engine": ">=24.11.0" }, "args": ["--quiet"] }
]
```

- `node`: an entry file in the package and the Node it needs (`">=24.11.0"`).
- `native`: a program in the package per platform: `linux-arm64`, `linux-arm`, `linux-x64`, `darwin-arm64`,
  `darwin-x64`, `win32-x64`, `win32-arm64`.
- `args`: up to 16 arguments. `minMemoryMB`: the memory the device must have for this way.

## Listeners and audiences

Each listener gets a front of Skalet's own, on a port of its own (4110–4999) kept for good: a port is an origin, with
its storage. `owner` listeners are on loopback, for the person whose Skalet it is, in skalet.app. `lan` listeners are
for guests on the network, and open only while the owner has the LAN on (off by default). `health` is a path Skalet
asks to know the service is up, such as `/health`. `open` names the owner listener skalet.app opens the app at;
without it, the first owner listener by name.

## Optional

| Field      | What it is                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `icon`     | An `.svg` or `.png` in the package.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `homepage` | An `https://` address.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `open`     | The listener skalet.app opens.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `runtimes` | `["claude-code", "codex"]`: the runtimes the app's service runs agents on. Skalet hands it each one's folder and program, and the inference the owner allowed it (the SDK skill).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `spaces`   | Spaces for the app (the `skalet-spaces` skill): `builtin` (`["shared-state-v1"]`), `rules` (ids such as `tiles-v1`, served by the app over the local socket), `binary`, `open` (which audiences may open a space), `join` (the page on each listener a space's link opens, `/` by default), `formats` (below), and `limits` (participants 1–64, observers 0–16, jsonBytes, binaryBytes, messagesPerSecond, openSpaces, graceSeconds, agentIntervalMs).                                                                                                                                                                                                                            |
| `tools`    | `{ "listener", "path", "list" }`: the app's tools, functions its service answers at `POST <path>/<name>` (a service's, not a static app's; a clean path that isn't `/`, `/.skalet/…` or `/.well-known/…`). Up to 32, each `{ "name", "description", "input", "annotations"? }`: a name of a to z, 0 to 9 and `_` (63 at most; never `approve`, `send`, `commit`, `hand_over`), a description of 1024 characters at most, an input that is a JSON Schema of an object in the package (64 KB, Skalet's validator's keywords), and MCP's `readOnlyHint`, `destructiveHint`, `idempotentHint`. Skalet calls them, and offers them to the owner's agents once the owner turns them on. |
| `skills`   | Up to 8 folders in the package, each a skill named as its folder (a to z, 0 to 9, `-`): a `SKILL.md` whose frontmatter gives `name` (the folder's) and `description` (at most 1024 characters), and Markdown files beside it, no subfolders, at most 16 files, 128 KB a file and 512 KB a skill. Served as `skalet://apps/<app>/skills/<skill>/<file>`, to the owner's agents (`skalet mcp`) and to agents in the app's spaces.                                                                                                                                                                                                                                                   |
| `formats`  | In `spaces`: `{ "<name>": "<path>.json" }`, up to 16 JSON Schemas of the app's own payloads (a name of a to z, 0 to 9, `-`; 64 KB each, in the keywords Skalet's validator reads). Served at `/.skalet/spaces/formats/<name>.json` on each of the app's fronts, same-origin, for its pages and agents to read. Spaces never parses a payload, these included.                                                                                                                                                                                                                                                                                                                     |
| `basedOn`  | `{ "id", "version" }` of the app this one was made from: a shared version beside the original.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |

## Packages

A package is the folder, or a `.tgz` of it, with `skalet.json` at its top: regular files and folders only, with clean
relative names: no links, no absolute paths or `..`, no names a system can't hold (Windows device names, a trailing
space or dot), no two names that differ only in case, within limits of length and depth. An install that fails leaves
nothing. Once Skalet has taken a manifest, a later Skalet never refuses it: a change that would is a new
manifest version, not a change to `app.v0`.
