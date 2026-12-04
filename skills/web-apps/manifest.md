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
| `run`             | Its pages: `{ "static": { "root": "web" } }`, a folder in the package with an `index.html` at its top, whose files Skalet serves.                                          |
| `listeners`       | 1–8 listeners by name (`a`–`z`, `0`–`9`, `-`, starting with a letter): each `{ "audience": "owner" }` or `{ "audience": "lan" }`.                                          |

## Listeners and audiences

Each listener gets a front of Skalet's own, on a port of its own (4110–4999) kept for good: a port is an origin, with
its storage. `owner` listeners are on loopback, for the person whose Skalet it is, in the web launcher. `lan` listeners are
for guests on the network, and open only while the owner has the LAN on (off by default). `open` names the owner
listener the web launcher opens; without it, the first owner listener by name.

## Optional

| Field      | What it is                                                                                                                                                                                                                                                                                                                                                                                                                      |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `icon`     | An `.svg` or `.png` in the package.                                                                                                                                                                                                                                                                                                                                                                                             |
| `homepage` | An `https://` address.                                                                                                                                                                                                                                                                                                                                                                                                          |
| `open`     | The listener the web launcher opens.                                                                                                                                                                                                                                                                                                                                                                                            |
| `connections` | `true` to add connections of its own from its page (below). Installing the app grants it.                                                                                                                                                                                                                                                                                                                                    |
| `runtimes` | `["claude-code", "codex"]`: the managed runtimes available to the app. Skalet places each folder the app names and starts the requested runtime in it.                                                                                                                                                                                                                                                                          |
| `spaces`   | Spaces for the app (the `skalet-spaces` skill): `builtin` (`["shared-state-v1"]`), `binary`, `open` (which audiences may open a space), `join` (the page on each listener a space's link opens, `/` by default), `formats` (below), and `limits` (participants 1–64, observers 0–16, jsonBytes, binaryBytes, messagesPerSecond, openSpaces, graceSeconds, agentIntervalMs).                                                     |
| `skills`   | Up to 8 folders in the package, each a skill named as its folder (a to z, 0 to 9, `-`): a `SKILL.md` whose frontmatter gives `name` (the folder's) and `description` (at most 1024 characters), and Markdown files beside it, no subfolders, at most 16 files, 128 KB a file and 512 KB a skill. Served as `skalet://apps/<app>/skills/<skill>/<file>`, to the owner's agents (`skalet mcp`) and to agents in the app's spaces. |
| `formats`  | In `spaces`: `{ "<name>": "<path>.json" }`, up to 16 JSON Schemas of the app's own payloads (a name of a to z, 0 to 9, `-`; 64 KB each, in the keywords Skalet's validator reads). Served at `/.skalet/spaces/formats/<name>.json` on each of the app's fronts, same-origin, for its pages and agents to read. Spaces never parses a payload, these included.                                                                   |
| `basedOn`  | `{ "id", "version" }` of the app this one was made from: a shared version beside the original.                                                                                                                                                                                                                                                                                                                                  |

## Packages

A package is the folder, or a `.tgz` of it, with `skalet.json` at its top: regular files and folders only, with clean
relative names: no links, no absolute paths or `..`, no names a system can't hold (Windows device names, a trailing
space or dot), no two names that differ only in case, within limits of length and depth. An install that fails leaves
nothing. `skalet install` packs a folder as a `.tgz` with the same checks and sends it, as Add an app sends one. Once
Skalet has taken a manifest, a later Skalet never refuses it: a change that would is a new manifest version, not a
change to `app.v0`.

## Owner-granted resources

The owner grants an app named HTTPS routes and folder shares, and its page uses them from its owner listeners: `resources.list()`, `resources.folder(name, op, path, body)` and `resources.fetch(name, {url, method, signature, contentType, body})` from `/.skalet/host/browser.js`. Each resolves to the folder's or upstream's own response, errors included, and rejects only when Skalet refused or could not deliver the request.

- The owner runs `skalet grant-https APP NAME METHOD URL` to grant one exact GET or POST URL, including its query. Construct and sign the request before calling `fetch`. The gateway checks the full URL and method, sends the original body and optional Signature authorization, and preserves the upstream status, bytes, Content-Type, Date and Retry-After. It never follows redirects.
- The owner runs `skalet share-folder APP NAME DIR` in their own terminal. Add `--write` before APP to enable file replacement and directory creation. The command opens the directory as the owner and serves it until it exits. Call `folder` with `list`, `read`, `write` or `mkdir`. List `.` for the root. A listing is an array of `{"name":"file","directory":false}`. Reads return file bytes. Writes take raw bytes. Store the share name and relative path in app records. Task processes cannot use a share name as an OS working directory.
- The owner can revoke a grant with `skalet revoke-resource APP NAME`. Grants expire on app replacement, removal or host restart. A folder broker that loses its terminal becomes unavailable. Each file or HTTPS body is limited to 8 MiB. Apps that declare the Door also require its approval for each direction and are subject to its packet size limit.

## Connections of its own

An app whose manifest says `"connections": true` adds instances of connectors from its page, as many of one as it
wants, and shows them as it likes: `connections` from `/.skalet/host/browser.js` lists its own (`list()`), adds one
(`add({id, kind, url})`, or `{id, kind: "api", api}`), turns it on or off, signs it out or removes it
(`change(id, revision, action)`), fills an API's inputs (`inputs`), sets its own client at an MCP server's provider
(`client`), sets its rules for tools (`rules(id, revision, {rules: {tool: "on" | "ask" | "off"}, default})`, a
`default` for every tool it names none for, those its server adds later too; `rule(id, revision, tool, rule)` for one),
gives an api connection a new description at the same address (`update(id, revision, api)`: inputs that still fit, a
sign-in described alike and the rules of tools it still has are kept) and an MCP server or JSON endpoint a new bearer
token (`bearer(id, revision, token)`, which its server must take). `signIn(id, revision)` answers the provider's page,
which the page opens in a tab of its own (`window.open`, in the click that asked); the provider sends the person back
to Skalet, and `signedIn(id)` resolves once the connection holds the sign-in, or throws with why it ended without one.

- A connection lists `hasSignIn` (a sign-in's or bearer token is held), `hasBearer`, `signingIn` (a sign-in waits for
  its provider) and `signInError` (why the last one ended without a token), the owner's `rules` and the app's
  `appRules` and `appDefault`, and each tool with its `gatewayName`, the name a turn's `tools` grant it by.
- A connection's id is the app's to choose, and no other connection's. An app has at most 32, and Skalet 128 in all.
- Only the app and Skalet's own turns use its connections, as connector tools like the owner's, which every app uses.
- The owner sees and controls every connection in Settings, and their word is a floor: an app's rule only tightens the
  owner's, and a connection the owner turned off stays off until they turn it on.
- Removing the app removes its connections, and tells each provider the sign-in is no longer wanted.
