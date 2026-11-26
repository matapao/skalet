# Skalet: plan for the first build

Draft for review, 26 November 2026. Nothing is implemented until you approve it.

No hand-written file may pass 500 lines, so the plan is five files:

| File | Holds |
| --- | --- |
| this one | sources; decisions; where the kickoff and the code disagree; the shape; folders, listeners and trust; apps; the desktop shell; builds; repo layout; rules; order of work; risks; questions |
| [plan/zirbel-split.md](plan/zirbel-split.md) | what moves from Zirbel and what stays, file by file |
| [plan/manifest.md](plan/manifest.md) | `skalet.json` (`app.v0`), filled in for Zirbel; the environment contract |
| [plan/rooms.md](plan/rooms.md) | the Rooms protocol draft |
| [plan/harnesses.md](plan/harnesses.md) | harness accounts: finding, status, sign-in, folders, hand-over |

## 1. Sources

All three checkouts were clean, with no uncommitted changes, and were only read.

| Project | Path | Remote | Branch | Commit |
| --- | --- | --- | --- | --- |
| Zirbel | `~/code/zirbel` | `github.com/matapao/zirbel` | `pi-image`, 64 commits ahead of `main` (`7171b90`) | `d51f5e6` "Move to celler 0.7.0, now the package celler", 2026-11-26 |
| Celler | `~/code/celler` | `github.com/matapao/celler` | `main` | `66bb60e` "celler 0.7.0", 2026-11-26 |
| Vindu | `~/code/vindu` | `github.com/matapao/vindu` | `main` | `44ef094` "0.1.5: a panel that follows one that waits waits too, and its view is drawn", 2026-11-26 |

Also on disk, not used: `~/code/vindu.app` (`matapao/vindu.app`, an Electron app around Vindu; question 4) and
`~/code/zirbel.app` (no remote). `~/code/skalet` was empty and isn't a git repository yet.

Read in full:
- **Every repository:** the READMEs and AGENTS.md files.
- **Zirbel, `packages/`:** `server/{cli,account,service-lock,host,hosting,parent,http,player-listener,relay-socket,local-harnesses,claude-sdk}.ts`, `core/{rooms,relay}.ts`, `sdk/{contracts,client,bounded}.ts`, `games/simulations.ts`, `web/{game-sdk,harness-accounts}.ts`, `net/{README.md,protocol.ts}`.
- **Zirbel, the rest:** `host/{main,lock,account,http,listener,websocket,socket,rooms,room,simulations,release,package}.go`, `desktop/src/{main,editor,routes}.ts`, `scripts/build-host.mjs`, `Dockerfile.host`.
- **Celler:** `src/harness/{agents,programs,processes,setup,index}.ts`, `sandbox/places.ts`, and the health and sign-in part of `runtime.ts`.

Every other Zirbel file I read by its header comment and its tests' names.

## 2. Decided in review so far

You settled these while I was reading:

1. **The net layer is Skalet's.** The zirbel-net relay (`/mp`, protocol v2) and its client (`packages/net`) move with
   the v1 room protocol. Rooms carries both, as JSON-RPC and as a binary lane.
2. **Rooms is the device's network card.** It is one service for every app. The payloads it carries are the apps' own,
   and it never interprets them. It works the same with or without inference on the device.
3. **Celler is the inference side and knows nothing of Rooms.** The MCP door is Skalet's own endpoint. An app hands it
   to its agent's run as one more MCP server (`{ name, transport: 'http', url, headers }`), as Zirbel's `turn-mcp.ts`
   does today, and Celler passes it on. No Celler change.
4. **A web app needs neither Celler nor Vindu.**
   - **Skalet gives access:** a harness's program, and a signed-in folder, to the service of an app that asks.
   - **Raw use** runs the harness as it comes, with its own defaults.
   - **Celler's role** is to configure it for each run: its sandbox settings, MCP servers, no settings files, Codex's
     features, grants.
   - Skalet enforces neither.
   - Installing a missing harness is Skalet's, on the owner's yes (question 9).
5. **Games in Zirbel are web apps that Zirbel hosts.** Zirbel sets each game up and serves it, inside its own
   ecosystem with the editor; games don't install into Skalet as apps of their own. Zirbel keeps only its part of the
   multiplayer (its rules, its lobby's offers) and reuses Skalet's Rooms for the rest.
6. **After the review:** base the split on `pi-image`, keep the box for later, `git init` here. I decided the rest (§14).

## 3. Where the kickoff and the code disagree

I picked nothing silently. Each item has my recommendation, and needs your yes or another answer.

1. **Branch.** Zirbel's checkout is `pi-image`, 64 commits past `main`, with the relay, the lobby, box mode, the Pi image
   and the git store. I based the split on it. Recommendation: keep it so.
2. **The box is already built.** `pi-image` has:
   - owner pairing (`box_pairing.go`, `box-routes.ts`) and the box's door;
   - its switches;
   - its own Wi-Fi and setup hotspot (NetworkManager, in Python in `pi/setup/`);
   - avahi.

   The kickoff puts all of this out of scope. Recommendation: mark it **Later**, so it stays in Zirbel until Skalet
   takes it, in a later task. Meanwhile Zirbel on Skalet loses editing from paired devices, as owner surfaces stay
   loopback-only until Skalet has owner authentication. Python against "Go standard library only" is decided when the
   setup service moves.
3. **Cookies don't follow ports.** One port per app does give each app its own origin: its own storage, service
   workers and permissions. But cookies are scoped by host, not port.
   - App B's page on `127.0.0.1:4111` receives, and its scripts can read, app A's non-HttpOnly cookies from
     `127.0.0.1:4110`.
   - The two count as one site, so `SameSite` doesn't help.

   Recommendation:
   - Every front refuses cross-origin state-changing requests and WebSocket upgrades, by `Origin` and
     `Sec-Fetch-Site`.
   - The README tells apps to keep sessions in HttpOnly cookies.
   - Per-app host names isolate cookies later: `<id>.localhost` on the owner side (Chromium and Firefox resolve it;
     Safari to check), and `*.skalet.internal` on the LAN, which is planned already.
4. **Zirbel has two hosts.** Its Go host (`host/`) is a second implementation of the editor, without harness chat, for
   32-bit boards and small memory. Recommendation: the manifest takes an ordered list of ways to run (Node, then native
   per platform), and Skalet takes the first that fits the device. Zirbel's Node-against-Go contract tests stay Zirbel's.
5. **The lobby is half multiplayer.**
   - Its session codes, wrong-code limits and "join with a code" are joining, so they go to Rooms.
   - Skalet's guest page (the door) lists the apps with LAN listeners, and takes a code for any app's room.
   - "The games the owner offers" (`lobby.json`) stays in Zirbel, as a page on its player listener.
6. **Solo rooms in Zirbel are rooms on the server.** A playtest is a real one-seat room on loopback, and tessellate
   even adds a bot seat. Recommendation:
   - The SDK's solo room runs in the page for rooms without rules and for `shared-state-v1`.
   - For rules in an app's service, it opens a one-seat room on the device's Skalet, as Zirbel does.
   - The API is the same either way.
7. **The kernel knows a game.** `room.go:316` and `rooms.ts:184` broadcast at once after an action only for
   tessellate. The rules interface returns "publish now" instead.
8. **The harness hand-over needs no Celler change, but isn't quite as the kickoff writes it.**
   - `claudeAgent` takes `{ claude, words }`, with no `home`. Claude's folder reaches Celler only as the process's
     `CLAUDE_CONFIG_DIR`, which Celler reads (`setup.ts`, `homeOf`) and keeps for runs (`programs.ts`, `KEPT`).
   - Claude Code has no device-code sign-in. Its `auth login --claudeai` prints a page and takes a pasted code, which
     works from another device. Codex's device-code sign-in is `codex login --device-auth`.
9. **Zirbel's account folder holds more than sign-ins:** `turns/` (threads' folders and harness sessions), the fetched
   Claude Agent SDK, box pairings and git secrets. Recommendation: Skalet gives each app a private folder in the account
   folder (`SKALET_APP_PRIVATE`, mode 0700), never in the data folder.
10. **Plumbing to add.** `websocket.go` has no subprotocol negotiation, and Zirbel's rooms are tied to a release (its
    id is in `hello`). Skalet adds negotiation, and ties a room to an app and a rules id.

## 4. The shape of it

```
 browsers on this device                           phones and laptops on the network
        │ 127.0.0.1 (owner)                                 │ LAN, private addresses (guests)
 ┌──────┴───────────────────────────────────────────────────┴─────────────────────┐
 │ skalet: one Go binary, standard library only                                   │
 │  launcher and accounts (owner) · door (guests) · /.well-known/skalet            │
 │  fronts: a port, so an origin, for each app listener, with /.skalet/ on each    │
 │  Rooms: kernel, shared-state-v1, JSON-RPC and binary lanes; WebSocket for       │
 │         pages, a local socket for app services, MCP for agents                  │
 │  apps: install, start, stop, health, restart with backoff, logs, environment    │
 │  harnesses: find, status, sign in; folders handed to apps that ask              │
 └──────┬─────────────────────────────────────────┬───────────────────────────────┘
   static files                         services: env, a loopback port per listener, the local socket
   (no process)                         native or Node; inside one, optionally Celler (→ claude, codex) or Vindu
```

Three layers:

| Layer | Is |
| --- | --- |
| Skalet | the device. It knows nothing about what apps do |
| apps | web apps, static or a service, reaching Skalet through their environment, `/.skalet/` on their own origin, and the local socket |
| inside an app, optional | Celler (inference: it configures each harness run, with grants, a sandbox per run, audit, approvals), Vindu (panes) |

## 5. Folders, listeners and trust

### 5.1 The data folder

`~/.skalet`, or `SKALET_DATA`, or `--data`, made with mode 0700.

| Path | Holds |
| --- | --- |
| `service.json` | the single-instance claim: pid, boot id, launcher port, version (Zirbel's `claimDirectory`: a hard link, dead owners recovered) |
| `state/apps.json` | each app's current and previous version, and when it runs (always, or once opened) |
| `state/ports.json` | each app listener's port, kept for good for that app id |
| `state/settings.json` | the instance's name; whether the LAN is on |
| `apps/<id>/<version>/` | an installed app, as unpacked |
| `app-data/<id>/` | the app's own data (`SKALET_APP_DATA`), kept across updates |
| `removed-app-data/<id>.<date>/` | a removed app's data, unless removed with `--purge` |
| `logs/` | `skalet.log` and `<id>.log`, 1 MiB each, with one older file kept |
| `staging/` | installs in progress |

### 5.2 The account folder

This is Zirbel's `accountDirectory()`, named Skalet: `~/Library/Application Support/Skalet`, `%LOCALAPPDATA%\Skalet`,
or `$XDG_CONFIG_HOME/Skalet` (falling back to `~/.config/Skalet`).
- `SKALET_ACCOUNT_DIR` overrides it, and must be absolute.
- Every folder in it passes Zirbel's `privateDirectory` checks: a real folder, this user's, mode 0700, refused
  otherwise.
- A data folder inside it, or around it, is refused.

| Path | Holds |
| --- | --- |
| `harnesses/claude/` | Claude Code's config folder (`CLAUDE_CONFIG_DIR`) |
| `harnesses/codex/` | Codex's home (`CODEX_HOME`); its `config.toml` exactly `cli_auth_credentials_store = "file"\n` |
| `harnesses/programs.json` | where the owner showed Skalet a program, by full path |
| `apps/<id>/` | the app's private folder (`SKALET_APP_PRIVATE`), if you agree (§3.9) |
| `run/` | the local Rooms socket (0600) |

### 5.3 Listeners, fronts and origins

Skalet binds every socket itself: the trust boundary moves to it, as the kickoff says. Each listener an app declares
gets a **front**: a port of its own, so an origin of its own.
- **Binding.** An owner front binds `127.0.0.1` only. A lan front binds every interface (`::`, else `0.0.0.0`) while
  the LAN is on, and answers only private IPv4 ranges, IPv6 link-local and unique local addresses, and loopback.
- **Checks.** Every front checks `Host` against DNS rebinding (Zirbel's `checkHost`) and refuses cross-origin
  state-changing requests and upgrades (§3.3). It caps connections and request headers' time, at Zirbel's values: 256
  connections, 10 s.
- **`/.skalet/`.** A front serves `/.well-known/skalet` and `/.skalet/` itself: the Rooms socket, `rooms.js`,
  `net.js`, the skill, and `app.json`. The same paths in an app are shadowed, and the README says so.
- **Everything else is the app's.** For a static app, files from its folder (ETag and gzip, as Zirbel's `sendFile`).
  For a service:
  - It listens on a loopback port Skalet chooses (`SKALET_LISTEN_<NAME>`), and the front forwards each request and
    WebSocket to it.
  - The front sets `Forwarded` and `X-Forwarded-*` itself, and drops any a client sent.
  - It adds `x-skalet-proxy: <SKALET_PROXY_TOKEN>`, so the app can refuse requests that bypassed Skalet.

Why a front, rather than the app's own socket:
- One place owns audiences, Host and Origin checks, and starting an app when it is first opened, which helps on 512 MB.
- Later, the same place holds owner authentication and TLS.
- The cost is one loopback hop for an app's own HTTP. Rooms traffic doesn't take it.
- Passing the bound socket to the app is a later optimisation, if measurements call for it (Unix only).

Ports:
- **The launcher:** `127.0.0.1:4100`, or the next free port, printed in the start-up line.
- **The door:** port 80 on a box where Skalet may bind it, else 4101.
- **App fronts:** from 4110–4999. An app keeps its ports for good, because a port is an origin:
  - moving an app to another port would lose its storage;
  - giving its old port to another app would hand that app the storage.

  If an app's port is taken when it starts, Skalet says so, and doesn't move it.

### 5.4 Discovery

`GET /.well-known/skalet` on the launcher, the door and every front answers `{"skalet": "0.1.0", "name":
"skalet-kari"}`, the name from settings (question 7).

mDNS:
- **Linux with avahi** (the Pi image): avahi publishes `skalet.local`.
- **Linux without avahi:** a minimal standard-library responder, for `skalet.local` only (`internal/mdns`, later).
- **macOS and Windows:** none, as the system's responder owns port 5353. The launcher shows the LAN address and a QR
  code instead.

### 5.5 Trust (said plainly in the README)

- **Installing an app is installing software.** Its service runs as you, with your files. Skalet's boundaries protect
  against web content and guests, not against an app's own code.
- **Only the owner** installs, updates, removes, starts, stops and signs in, through the launcher on loopback or the
  `skalet` command.
- **Guests** reach the door and apps' lan fronts, and nothing else: no launcher, no owner fronts, no accounts.
- **Pages never see harness paths or sign-ins.** Only the service processes of apps that ask for a harness get them.

## 6. Apps

### 6.1 Installing

From a local folder, or a `.tgz` in npm pack's format (entries under `package/`); npm names and git URLs later. The
checks follow Zirbel's imports, and its tarball reader in `claude-sdk.ts`:
- **Entries.** Regular files and folders only: no symlinks, hard links, devices or FIFOs.
- **Paths.** Relative and normalised: no `..`, no leading `/`, no `\`, no NUL, no drive letters, no names that collide
  once case is folded. At most 240 characters, and 32 levels deep.
- **Sizes.** At most 20,000 files, 100 MB a file and 512 MB unpacked. Gunzip's output is capped, so a gzip bomb stops
  there. These caps get checked against Zirbel's real package in step 9.
- **Folders.** Each file is read through one handle (`O_NOFOLLOW` where the system has it, then fstat, then read),
  never through a link, and copied, never linked.
- **The manifest.** `skalet.json` sits at the top, and passes `app.v0` and the checks of
  [manifest.md](plan/manifest.md) §5.
- **The id.** Not reserved; on an update, the same as the installed app's.

The package lands in `staging/`, is renamed into `apps/<id>/<version>/`, then recorded in `state/apps.json`, written
atomically. An install that fails leaves nothing.

### 6.2 Updating and removing

**Update** installs the new version beside the old, stops the app and starts the new one:
- The old version's folder stays until the new one is healthy; the version before it goes then.
- `app-data/<id>/` and `SKALET_APP_PRIVATE` stay.
- The app's open rooms close (`app-updated`).

**Remove** stops the app and removes `apps/<id>/`. It moves `app-data/<id>/` to `removed-app-data/`, unless
`--purge`. The app's ports stay reserved.

### 6.3 Running

- **Start.** A clean environment ([manifest.md](plan/manifest.md) §3), its install folder as working folder, and stdin
  a pipe that closes when Skalet goes (`SKALET_EXIT_WITH_STDIN=1`, Zirbel's `parent.ts`). It runs in a process group of
  its own; on Windows, a job object, through `syscall`.
- **Health.** Healthy once every listener answers: its `health` path with 2xx, or a TCP accept. It has 60 s.
- **Stop.** SIGTERM to the group, 10 s, then SIGKILL. On Windows, CTRL_BREAK, then terminate.
- **Crashes.** A crash restarts the app after 1, 2, 4 … up to 60 s. Five crashes in ten minutes stop it until the
  owner starts it again, and five healthy minutes reset the count.
- **Logs.** Its stdout and stderr, and Skalet's lines about it (started, exited with code), in `logs/<id>.log`. Skalet
  never logs environments, tokens, or what a sign-in printed.
- **When it runs.** Once opened (the front starts it and holds the request until it is healthy, up to 30 s), or
  always, with Skalet. The default is once opened.
- **Node.** Node apps need Node at the version their manifest names: the system's `node`, or the desktop app's own
  Electron (`ELECTRON_RUN_AS_NODE`), as Zirbel's desktop app runs its editor today.

### 6.4 The launcher, the door and the command

- **The launcher** (owner, loopback):
  - the installed apps, with icon, version and state;
  - per app: open its `open` listener, its lan links with QR codes, start, stop, update, remove, its log;
  - installing from a folder or a `.tgz`;
  - the LAN switch, and the accounts page (§7).
- **The door** (guests, LAN): the apps with lan listeners, and a code box that seats a guest in any app's room by its
  code, with Zirbel's lobby limits.
- **Building them.** Both are TypeScript (strict), built with esbuild and embedded in the binary, with no framework,
  as Zirbel's pages are.
- **The command.** `skalet` runs `serve` by default, plus `install`, `update`, `remove`, `list`, `start`, `stop`,
  `logs` and `version`. While a Skalet runs, the command talks to it over its owner API on loopback, found through
  `service.json` and checked by its boot id. Otherwise it takes the claim itself for the change.

## 7. Harness accounts

In full in [plan/harnesses.md](plan/harnesses.md). In short:
- **Finding and status.** Skalet finds `claude` and `codex` as Celler's `findProgram` does, and shows whether they are
  signed in (`claude auth status --json`, `codex login status`).
- **Signing in.** It runs their sign-ins: `claude auth login --claudeai`; `codex login`, or
  `codex login --device-auth` from another device.
- **Folders and hand-over.** It keeps one Claude config folder and one Codex home in the account folder, and hands
  them, with the programs' paths, only to services of apps that ask: `CLAUDE_CONFIG_DIR`, `SKALET_CLAUDE_PATH`,
  `CODEX_HOME`, `SKALET_CODEX_PATH`.
- **Nothing configured.** Raw use runs a harness as it comes; Celler configures each run. Celler needs no change.
- **Proposed.** Installing a missing harness, and one Claude Agent SDK per device (questions 9 and 10).

## 8. The desktop shell

`desktop/`: Electron in strict TypeScript, a pnpm project of its own, as in Zirbel. It keeps Zirbel's hardening:
- every window sandboxed: context isolation, no Node, no preload, no webview, no Web Bluetooth;
- no permission but fullscreen, and no device permissions;
- the window-open and navigation guard;
- the single-instance lock;
- a `userData` folder of its own (`Skalet Desktop`).

**Starting.** It starts the bundled `skalet` for its platform (`serve`, stdin piped, so Skalet ends with it), and reads
the first line: `{"skalet": …, "launcher": "http://127.0.0.1:4100", "pid": …}`. When a Skalet already owns the data
folder, the line says `"existing": true`, and the shell opens that one and leaves it running.

**Windows and links.**
- The launcher opens in the main window.
- An app's owner listener opens in a window of its own, with the same hardening.
- The loopback origins Skalet lists stay inside the app.
- Other web addresses open in the system browser, and other schemes are refused.

**Quitting** stops the Skalet the shell started: SIGTERM, then SIGKILL after 10 s. While an app reports work in
progress (`app.status {busy}`), the shell asks first, as Zirbel's does while a turn runs.

**Node.** The shell gives Skalet its own Electron to run Node apps with (`SKALET_NODE`).

**Packing.** macOS first: ad hoc for local use; Developer ID and notarization for distribution. Windows and Linux
after.

## 9. Building and packaging

- **Binaries.** `skalet` cross-compiles with `CGO_ENABLED=0 -trimpath -ldflags=-s -w`, with its web files embedded, as
  Zirbel's `build-host.mjs` does.
- **Targets.** `linux/arm64`, `linux/arm/7`, `linux/amd64`, `darwin/arm64`, `darwin/amd64`, `windows/amd64` and
  `windows/arm64`, and `linux/arm/6` for the Pi Zero W v1.
- **Docker.** `Dockerfile`, from Zirbel's `Dockerfile.host`:
  - distroless static, nonroot, `/data` a volume, running `skalet serve --data /data --lan`;
  - built for amd64, arm64 and arm/v7;
  - it runs static and native apps; Node apps need an image with Node (later);
  - harness sign-ins in a container need the account folder as a second volume;
  - behind Docker's port publishing, every client looks private (Zirbel's caveat), and the README says so.
- **The Pi image** is later, with the box (§3.2).

## 10. Repo layout

```
skalet/
  AGENTS.md README.md CONTRIBUTING.md LICENSE
  go.mod                     module skalet.app/skalet, standard library only
  cmd/skalet/                the command
  internal/
    paths/ lock/ device/     folders and privateDirectory; the claim; platform, memory, LAN addresses
    web/ webfiles/           HTTP helpers (headers, bodies, Host, Origin); embedded files with ETag and gzip
    front/                   fronts with audiences, the proxy, /.well-known/skalet, /.skalet/
    launcher/ door/          the owner's launcher and API; the guests' page
    schema/ manifest/        the stdlib JSON Schema validator (from Zirbel's validate.go); skalet.json
    install/ apps/           imports, versions, removal; processes, environment, health, backoff, logs, ports
    harness/                 finding, status, sign-in, folders, hand-over
    jsonrpc/ ws/             JSON-RPC 2.0; RFC 6455 with subprotocols, and a small client
    rooms/                   the kernel
    rooms/rules/             the rules interface and registry; sharedstate/
    rooms/encoding/          json, bin
    rooms/transport/         ws, local, mcp; peer later
  schemas/                   app.v0, rooms.v1 (WebSocket, local socket, MCP tools), discovery
  web/                       browser TypeScript, built into internal/*/dist and embedded
    launcher/ door/          the pages
    rooms/                   skalet.rooms: the SDK, its in-page solo room and the frame bridge
    net/                     zirbel-net, moved
  desktop/                   the Electron shell, its own pnpm project
  skills/rooms/SKILL.md
  examples/                  static-hello/ service-hello/ shared-notes/
  test/                      contract tests (node:test), scenarios/ (Rooms scenarios as data)
  docs/                      plan.md plan/ migration.md
  scripts/                   build.mjs build-binaries.mjs schema-types.mjs check-size.mjs check-go.mjs check-security.mjs
  Dockerfile package.json pnpm-workspace.yaml pnpm-lock.yaml tsconfig.json .oxlintrc.json knip.json .golangci.yml .github/
```

The schemas are written by hand, in the subset of JSON Schema that Zirbel's Go validator takes, and they are the
source. Go validates against them with `internal/schema`. TypeScript's types are generated from them by
`schema-types.mjs`, and CI checks that they are current: Zirbel's `pnpm contracts`, the other way round.

## 11. Working rules (AGENTS.md)

Zirbel's rules, adapted:
- strict TypeScript (`strict`, `noUnusedLocals`);
- Go standard library only: `check-go` fails on any module, and tools run through `go run tool@version`;
- no hand-written file over 500 lines;
- exact pinned versions, each at least a week old (`minimumReleaseAge: 10080`, `trustPolicy: no-downgrade`,
  `blockExoticSubdeps`, `strictDepBuilds`);
- every external input validated against `schemas/`;
- every change covered by a test;
- contract tests wherever two implementations must agree: the Go kernel and the in-page solo room, the JSON and binary
  lanes, every transport, Skalet's harness finding and Celler's;
- owner surfaces on loopback only;
- credentials never in data folders, logs or the repo;
- small changes; generated files never edited; pushes and merges left to you.

The checks:
- `pnpm test`: the build, Go tests with `-race`, TypeScript unit and contract tests;
- `pnpm lint`: oxlint type-aware, knip, the size check;
- `pnpm check:go`: gofmt, vet, golangci-lint, deadcode, nilaway, standard library only;
- `pnpm check:security`: lockfile sources, hidden characters, licences, secrets, zizmor, actionlint, hadolint.

CI runs them on Linux and macOS, and the Go tests on Windows too.

## 12. Order of work

Each step lands as a few small commits, each with its tests.

2. **Scaffold.** `git init` and the `matapao/skalet` remote (question 14), `go.mod`, AGENTS.md, README.md (with §5.5),
   LICENSE (MIT, `Copyright (c) 2026 Skalet contributors`), CONTRIBUTING.md (its Rooms parts come in step 6), the check
   scripts, CI (`check.yml`, `security.yml`, Dependabot).
3. **Core.** Folders and `privateDirectory`; the claim, and "already running"; the launcher's and the door's listeners,
   with audiences; `/.well-known/skalet`; an empty launcher page; `skalet serve` and `version`. Tests:
   - two processes on one folder, and a dead owner's claim;
   - private folders refused;
   - Host and Origin checks; a LAN request from a public address refused;
   - the discovery answer against its schema.
4. **Apps.** The `app.v0` schema and checks; install, update and remove; fronts and the proxy; the process manager;
   `examples/static-hello` and `examples/service-hello`. Tests:
   - the schema's valid and invalid fixtures; hostile `.tgz` files and folders;
   - data kept across an update;
   - health, crash backoff and stop; the exact environment;
   - stable ports; owner fronts unreachable from the LAN;
   - HTTP, streaming and WebSocket through the proxy.
5. **Rooms.**
   - The WebSocket with subprotocols; the kernel; the JSON and binary lanes; `shared-state-v1`.
   - The browser SDK with its in-page solo room; rules over the local socket; the MCP door.
   - zirbel-net, moved and switched to the binary lane, with its tests.
   - `examples/shared-notes`, collaborative at the "shared data" level.
   - The contract tests: the same scenarios over each transport.
6. **Guidance.** `skills/rooms/SKILL.md`, the same text as MCP resources and at `/.skalet/skills/rooms/SKILL.md`, and
   CONTRIBUTING's parts on adding rules, an encoding or a transport.
7. **Harness accounts.** Finding, status, sign-in, folders, hand-over, the accounts page. Tests with fake `claude` and
   `codex` programs, and a contract test against Celler's `findProgram` and environment rules (Celler as a pinned dev
   dependency, for tests only).
8. **Desktop shell.** Carried over from Zirbel's, with its Playwright tests.
9. **`docs/migration.md`.** What Zirbel changes to become a Skalet app:
   - its `skalet.json`;
   - Skalet's variables instead of `ZIRBEL_DATA`, `ZIRBEL_ACCOUNT_DIR` and its ports;
   - its rooms on Skalet Rooms, with `mosslight-v1` and `tessellate-v1` as its rules over the local socket;
   - its net games on `@skalet/net`, and its lobby's offers on its player listener;
   - no desktop shell of its own.

   It also says that Celler needs nothing, and covers what Vindu needs once you've told me what its app is.

## 13. Risks

1. **The proxy hop costs CPU on a Pi Zero 2 W** for apps' own HTTP; Rooms traffic doesn't take it. I measure it in step
   4. Handing the bound socket to the app is the fallback.
2. **512 MB of memory.** Caps multiply (rooms × seats × queues), so Rooms keeps one device-wide budget for queued bytes
   ([rooms.md](plan/rooms.md) §13). Zirbel's Node editor won't fit on such a device; its native variant does.
3. **The macOS Keychain.** On macOS, Claude Code may keep its token in the login Keychain, keyed by the config folder,
   rather than in the folder itself. I check this in step 7. It changes what "the sign-in lives in that folder" means
   there, not the hand-over.
4. **Refresh races.** Several apps refreshing one sign-in at once (Codex's `auth.json`, Claude's credentials) may race
   and sign everyone out. To test in step 7. Skalet can't serialise the harnesses' own refreshes.
5. **Unix socket paths are short:** 104 bytes on macOS. Skalet checks the length, and falls back to a private folder
   under `/tmp`.
6. **One shared Claude config folder.** An app's raw use can add hooks or MCP servers that then run in other apps' raw
   use. Celler's runs aren't affected (§7).
7. **Plain HTTP on the LAN**, as Zirbel. Room links are secrets in URL fragments, but anyone on the Wi-Fi can read the
   traffic. TLS comes later.
8. **`/.skalet/` shadows** the same paths in an app.
9. **Rules over the local socket** cost a hop per action, and rules that tick at 20 Hz in many rooms add load. They may
   publish on their own clock instead of taking Skalet's ticks.
10. **Electron's Node** must meet the version an app names.
11. **mDNS.** A responder in Skalet could clash with avahi or the system's own; hence Linux only, and only without
    avahi.
12. **A headless box has no owner surface** until owner authentication lands. The owner uses the `skalet` command over
    SSH, or an SSH tunnel to the launcher.

## 14. Decisions on the open questions

You answered 1, 2 (the box), 4 and 14. I decided the rest, on 26 November 2026.

| # | Question | Decision |
| --- | --- | --- |
| 1 | the split's base | `pi-image` (yours) |
| 2 | the box; the lobby | the box **Later** (yours); the lobby split as in §3.5 |
| 3 | cookies | the Origin guard on every front now, and HttpOnly sessions in the README; per-app host names later, with `*.skalet.internal` |
| 4 | the Vindu app | `matapao/vindu.app` (yours). Nothing designed for it beyond what the manifest can say; `docs/migration.md` lists what it needs |
| 5 | `findSkalet()` | its source isn't on disk. `/.well-known/skalet` answers same-origin and non-browser clients, with no CORS, until we know which origins need it |
| 6 | ports | 4100 for the launcher, 80 or 4101 for the door, 4110–4999 for apps |
| 7 | the default name | `skalet-<host>`, from the host name: lower case, `[a-z0-9-]`, at most 32 characters. The owner can change it |
| 8 | `SKALET_APP_PRIVATE` | yes |
| 9 | installing harnesses | later, not in this task. The accounts page says a harness is missing and links to its maker's install page |
| 10 | one Claude Agent SDK per device | later. Apps fetch their own, as Zirbel does, into `SKALET_APP_PRIVATE` |
| 11 | `room_state`, `room_wait` | yes, beside the resource |
| 12 | the LAN by default | off. `--lan` or the launcher's switch turns it on, and a box runs with `--lan` |
| 13 | removing keeps data | yes, unless `--purge` |
| 14 | `git init`, the remote | yes (yours). No push |
| 15 | Electron's Node for Node apps | yes |
| 16 | `linux/arm/6` | yes, among the build targets |
| 17 | per-game edit codes | Zirbel's, until Skalet has owner authentication |
