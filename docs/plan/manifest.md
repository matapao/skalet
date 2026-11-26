# skalet.json: the app manifest (`app.v0`)

Part of [the plan](../plan.md). Draft for review. Step 4 writes it as `schemas/app.v0.schema.json` (JSON Schema
2020-12, the subset Zirbel's Go validator takes) and validates it the way Zirbel validates releases:
- first the schema, every object strict, so an unknown field is refused;
- then the checks a schema can't make;
- then the package's content.

The file is `skalet.json`, not `app.json`, which Expo and Heroku already use.

## 1. Fields

| Field | Required | Value |
| --- | --- | --- |
| `manifest` | yes | `"app.v0"`: the manifest's own version |
| `id` | yes | `^[a-z0-9][a-z0-9-]{0,62}$`, not `skalet`, `launcher`, `door`, `accounts` or `api` |
| `name` | yes | 1–60 characters, trimmed |
| `version` | yes | semver: `1.2.3`, or `1.2.3-beta.1` |
| `description` | yes | 1–300 characters |
| `icon` | no | a `.svg` or `.png` in the package, at most 256 KB; without one, the launcher draws a letter |
| `homepage` | no | an `https:` URL without user or password |
| `requires.skalet` | yes | the lowest Skalet it runs on: `>=0.1.0` (only `>=` in v0) |
| `run` | yes | exactly one of `static` and `service` |
| `run.static.root` | | a folder in the package with an `index.html` at its top |
| `run.service` | | 1 to 4 ways to run, in order of preference: Skalet takes the first that runs on this device |
| `run.service[].node` | | `{ "entry": "<.js or .mjs>", "engine": ">=24.11.0" }`: needs Node at that version |
| `run.service[].native` | | `{ "<platform>": "<path>" }` for `linux-arm64`, `linux-arm`, `linux-x64`, `darwin-arm64`, `darwin-x64`, `win32-x64`, `win32-arm64` |
| `run.service[].args` | | up to 16 arguments, passed as they are |
| `run.service[].minMemoryMB` | | skip this way on a device with less memory |
| `listeners` | yes | 1 to 8, by name (`^[a-z][a-z0-9-]{0,31}$`); each gets its own port, so its own origin |
| `listeners.<name>.audience` | yes | `owner`: loopback (later also through owner authentication); `lan`: guests on the network |
| `listeners.<name>.health` | no | a path that answers 2xx once the listener is ready (services); without one, a TCP accept counts |
| `open` | no | the owner listener the launcher opens; the first owner listener otherwise |
| `harnesses` | no | `["claude-code", "codex"]`, each at most once: what Skalet hands the app's service (plan §7) |
| `rooms` | no | what the app does with Rooms ([rooms.md](rooms.md)) |
| `rooms.builtin` | | built-in rules it opens rooms with: `shared-state-v1` |
| `rooms.rules` | | ids of the rules its service provides over the local socket (services only) |
| `rooms.binary` | | `true`: its pages may negotiate the binary lane |
| `rooms.open` | | who may open rooms from a page: `["owner"]` (the default), or `["owner", "lan"]`, then within Skalet's limits per address |
| `rooms.join` | | for each lan listener, the page a room's link and the door send people to: `{ "player": "/join" }`; `/` otherwise |
| `rooms.limits` | | the app's ceilings, each within Skalet's caps ([rooms.md](rooms.md) §13): `players`, `spectators`, `jsonBytes`, `binaryBytes`, `messagesPerSecond`, `openRooms`, `graceSeconds`, `agentIntervalMs` |
| `basedOn` | no | `{ "id", "version" }`: the app this one is a variant of. The Rooms skill tells agents to save a collaborative version as a variant |

A static app has no process. Each of its listeners serves its `root`, and `health`, `harnesses` and `rooms.rules` are
refused for it.

## 2. Zirbel's `skalet.json`

```json
{
  "$schema": "https://skalet.app/schemas/app.v0.json",
  "manifest": "app.v0",
  "id": "zirbel",
  "name": "Zirbel",
  "version": "0.2.0",
  "description": "Make, play and host web games. Describe a game, and Claude Code or Codex writes it.",
  "icon": "icon.svg",
  "homepage": "https://zirbel.app",
  "requires": { "skalet": ">=0.1.0" },
  "run": {
    "service": [
      { "node": { "entry": "dist/server.mjs", "engine": ">=24.11.0" }, "args": ["--skalet"], "minMemoryMB": 2048 },
      {
        "native": {
          "linux-arm64": "bin/zirbel-host-linux-arm64",
          "linux-arm": "bin/zirbel-host-linux-armv7",
          "linux-x64": "bin/zirbel-host-linux-amd64",
          "darwin-arm64": "bin/zirbel-host-darwin-arm64",
          "win32-x64": "bin/zirbel-host-windows-amd64.exe"
        },
        "args": ["--skalet"]
      }
    ]
  },
  "listeners": {
    "editor": { "audience": "owner", "health": "/api/health" },
    "player": { "audience": "lan", "health": "/health" }
  },
  "open": "editor",
  "harnesses": ["claude-code", "codex"],
  "rooms": {
    "builtin": ["shared-state-v1"],
    "rules": ["mosslight-v1", "tessellate-v1"],
    "binary": true,
    "open": ["owner", "lan"],
    "join": { "player": "/join" },
    "limits": {
      "players": 16, "spectators": 4, "jsonBytes": 16384, "binaryBytes": 1048576,
      "messagesPerSecond": 60, "openRooms": 24, "graceSeconds": 90
    }
  }
}
```

What each choice stands for:
- **Two ways to run.** The Node editor, with harness chat, where there is Node and 2 GB of memory. Zirbel's box already
  asks for 2 GB before it runs harnesses. Otherwise the Go host, which has no harness chat, for 32-bit boards and
  512 MB.
- **`editor` is the owner's, `player` the guests'**, as Zirbel's loopback editor and its LAN player listener are today.
  Playtests are rooms on `player` that the owner reaches on its 127.0.0.1 address, as Zirbel's `localLink` does now.
- **`rooms.open` includes `lan`** because Zirbel's lobby lets a guest start a session of a game the owner offers. Its
  limits per address (three sessions each, sixteen in all) become Skalet's.
- **Limits are Zirbel's own.** `players: 16` is its ceiling, for net games. It opens each room within it, as its code
  does now. A shared-state game, over the local socket:

  ```json
  {"jsonrpc":"2.0","id":7,"method":"room.open","params":{"rules":"shared-state-v1","config":{"stateChars":4096},
    "listener":"player","seats":{"players":4,"spectators":4},"code":true}}
  ```

  A net game opens with `"rules": null`, up to 16 players, `"binary": true` and a 15-second grace. Tessellate opens
  with two players.

## 3. The environment contract

Every service process starts with only these variables. Nothing else of Skalet's own environment reaches it, apart
from the allowlist in the last row.

| Variable | Given to | Example | Notes |
| --- | --- | --- | --- |
| `SKALET_VERSION` | every service | `0.1.0` | |
| `SKALET_APP_ID`, `SKALET_APP_VERSION` | every service | `zirbel`, `0.2.0` | |
| `SKALET_APP_DIR` | every service | `~/.skalet/apps/zirbel/0.2.0` | also its working folder; never write here |
| `SKALET_APP_DATA` | every service | `~/.skalet/app-data/zirbel` | 0700, kept across updates, removed with the app only by `--purge` |
| `SKALET_APP_PRIVATE` | every service, if agreed | `~/Library/Application Support/Skalet/apps/zirbel` | 0700, in the account folder: the app's own secrets (plan §3.9) |
| `SKALET_LISTEN_<NAME>` | every service | `SKALET_LISTEN_EDITOR=127.0.0.1:53124` | where to listen for that listener: loopback, a port Skalet chose. Its front forwards to it |
| `SKALET_URL_<NAME>` | every service | `SKALET_URL_EDITOR=http://127.0.0.1:4110`, `SKALET_URL_PLAYER=http://192.168.1.20:4111` | the base URL people reach the listener by. Per request, `x-forwarded-host` names the host a device used |
| `SKALET_PROXY_TOKEN` | every service | 32 random bytes, base64url | the front sends it as `x-skalet-proxy`: refuse requests without it |
| `SKALET_ROOMS`, `SKALET_ROOMS_TOKEN` | every service | `unix:/…/Skalet/run/rooms.sock`, or `tcp:127.0.0.1:41234` on Windows | the local socket ([rooms.md](rooms.md) §9) and its first message's secret |
| `SKALET_PLATFORM`, `SKALET_MEMORY_MB` | every service | `darwin-arm64`, `16384` | |
| `SKALET_EXIT_WITH_STDIN` | every service | `1` | stdin is a pipe that closes when Skalet goes: exit then |
| `CLAUDE_CONFIG_DIR` | apps with `claude-code` | `<account>/harnesses/claude` | Claude Code's signed-in config folder |
| `SKALET_CLAUDE_PATH` | apps with `claude-code`, when found | `/Users/kari/.local/bin/claude` | |
| `CODEX_HOME` | apps with `codex` | `<account>/harnesses/codex` | its `config.toml` as Celler's `CODEX_HOME_CONFIG` |
| `SKALET_CODEX_PATH` | apps with `codex`, when found | `/opt/homebrew/bin/codex` | npm's wrapper or the program itself; Celler resolves the wrapper |
| `ELECTRON_RUN_AS_NODE` | Node apps under the desktop shell | `1` | the shell's Electron is their Node |
| `PATH`, `HOME`, `USER`, `LOGNAME`, `SHELL`, `LANG`, `LC_*`, `TZ`, `TERM`, the proxy and certificate variables, and on Windows its system variables | every service | Skalet's own | Celler's `KEPT` list. API keys and tokens in Skalet's shell never pass |

- `<NAME>` is the listener's name in capitals, `-` as `_`: `my-pages` → `SKALET_LISTEN_MY_PAGES`.
- A static app has no process, so no environment.
- Pages read `/.skalet/app.json` on their own front: the app's id, version, and the URLs of its listeners for that
  audience. On a lan front, that means lan listeners only. Pages never see harness paths or folders.

## 4. Other apps it must describe

**A static, collaborative app** (`examples/shared-notes`): an owner page opens a room for guests.

```json
{
  "manifest": "app.v0", "id": "shared-notes", "name": "Shared notes", "version": "0.1.0",
  "description": "Notes everyone in the room edits together.", "requires": { "skalet": ">=0.1.0" },
  "run": { "static": { "root": "web" } },
  "listeners": { "main": { "audience": "owner" }, "guests": { "audience": "lan" } },
  "rooms": { "builtin": ["shared-state-v1"], "limits": { "players": 8 } }
}
```

**A Node service** (`examples/service-hello`): `run.service[0].node`, an owner listener and a lan listener, nothing
else. Its test checks every variable above.

**Vindu.** I haven't designed anything for it: what its app contains is your call (plan question 4). I only checked
that the manifest can say what its SDK and `vindu.app` need:
- a Node service;
- more than one owner listener, as Vindu keeps pages on an origin of their own (`pagesPort`, `frame-src`);
- a native module inside the package (`@lydell/node-pty`'s prebuilt `.node` files, regular files the import checks
  allow);
- `harnesses`.

```json
{
  "manifest": "app.v0", "id": "vindu", "name": "Vindu", "version": "0.1.0", "description": "…",
  "requires": { "skalet": ">=0.1.0" },
  "run": { "service": [{ "node": { "entry": "server/main.mjs", "engine": ">=24.11.0" } }] },
  "listeners": { "desktop": { "audience": "owner" }, "pages": { "audience": "owner" } },
  "harnesses": ["claude-code", "codex"]
}
```

## 5. Checks beyond the schema

Made at install, in this order. The first failure refuses the package, and nothing of it stays.

1. The schema, strict.
2. Every path it names is inside the package, normalised, and the right kind of regular file or folder: `icon`,
   `run.static.root` (with its `index.html`), `node.entry`, each native binary.
3. The way to run fits the device: at least one `run.service` entry could ever run here, or the install warns that it
   can't run on this device and installs anyway, for a later device.
4. `open` names an owner listener. `rooms.join` names lan listeners. `rooms.rules` only with `service`.
5. `rooms.limits` within Skalet's caps; `engine` and `requires.skalet` parse; `requires.skalet` allows this Skalet.
6. On update: the same `id`, and a higher `version`, unless `--force`.

## 6. Versions of the manifest

`app.v0` until Skalet's first release. After that, a change that would refuse an existing manifest is a new
version, `app.v1`. Skalet keeps reading every version it ever accepted, as Zirbel reads its version-1 projects.
