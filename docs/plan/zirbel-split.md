# Zirbel split: what moves to Skalet, file by file

Part of [the plan](../plan.md). Read from `matapao/zirbel`, branch `pi-image`, commit `d51f5e6`. "Moves" means Skalet
rebuilds it, generalised, in Go or TypeScript; no history is copied. What Zirbel changes on its side goes in
`docs/migration.md` (step 9).

| Mark | Meaning |
| --- | --- |
| **Moves** | Skalet takes it over. Zirbel drops its own once it runs on Skalet. |
| **Splits** | The generic part moves; the part about games stays. |
| **Stays** | About games: Zirbel keeps it. |
| **Later** | Skalet's in the end, but not in this task: it stays in Zirbel until Skalet has it (plan §3.2). |
| **Pattern** | Both keep their own. Skalet starts from a copy (tooling, checks). |
| **Drops** | Zirbel removes it once it runs on Skalet, and Skalet needs nothing in its place. |

## Decisions worth a word

- **The relay and zirbel-net move** (decided in review): Rooms carries both Zirbel protocols, v1 as JSON-RPC and v2's
  app messages as the binary lane ([rooms.md](rooms.md) §7).
- **`host.ts` drops.** The headless host becomes Zirbel running as an app, its `player` listener for guests. On a small
  board Zirbel's native variant runs instead of Node.
- **The stdio MCP bridge stays** (`zirbel-host mcp`, `stdioMcp`): it bridges Zirbel's project MCP. Skalet's MCP door
  needs none, as Celler takes only HTTP servers for a run.
- **The lobby splits** (plan §3.5): codes and joining go to Rooms and the door. The games the owner offers stay.
- **The box is Later** (plan §3.2). Per-game edit codes stay in Zirbel: they grant rights inside one game.
- **`claude-sdk.ts` splits.** Its npm tarball reader becomes the model for Skalet's `.tgz` checks. Fetching the SDK
  moves only if you agree (plan question 10).
- **`desktop/src/view-game.ts` drops with Zirbel's shell.** `view_game` then renders in an installed Chrome
  (`browser-cdp.ts`), as the web editor's already does.
- **The JSON Schema validator is a Pattern.** Both need one in Go's standard library. Skalet's schemas are written by
  hand; Zirbel's are generated from Zod.

## Root and tooling

| File | What it is | Mark | In Skalet |
| --- | --- | --- | --- |
| `Dockerfile.host`, `Dockerfile.host.dockerignore` | the Go host on distroless | Moves | `Dockerfile`: `skalet` on distroless static, nonroot, `/data` |
| `Dockerfile`, `.dockerignore` | the Node host-only image | Drops | Zirbel runs as an app in Skalet's image (Node apps need an image with Node, later) |
| `.github/workflows/check.yml`, `security.yml`, `.github/dependabot.yml` | CI, security, updates | Pattern | `.github/` adapted: Go, TypeScript, size, security; Linux, macOS, Windows |
| `.gitignore`, `.gitleaks.toml`, `.golangci.yml`, `.oxlintrc.json`, `.prettierignore`, `.prettierrc.json`, `knip.json`, `tsconfig.json`, `.nvmrc` | tool settings | Pattern | the same tools, the same strictness |
| `pnpm-workspace.yaml` | release age, trust policy, build scripts | Pattern | `minimumReleaseAge: 10080`, `trustPolicy`, `blockExoticSubdeps`, `strictDepBuilds` |
| `package.json`, `pnpm-lock.yaml`, `.gitmodules`, `patches/@openai__codex-sdk@0.171.0.patch` | Zirbel's dependencies | Stays | |
| `go.mod`, `go.sum` | module `zirbel` | Stays | `skalet.app/skalet` |
| `AGENTS.md`, `README.md`, `LICENSE` | | Stays | Skalet's own; README's Host, box, desktop and security parts are where Skalet's start |
| `docs/git-store.md` | games as git repositories | Stays | |

## `contracts/`

| File | What it is | Mark | In Skalet |
| --- | --- | --- | --- |
| `validate.go`, `contracts.go`, `url.go`, `contracts_test.go` | stdlib JSON Schema validator and loader | Pattern | `internal/schema` |
| `client-message.schema.json`, `server-message.schema.json`, `reserve.schema.json` | room protocol v1 | Moves | `schemas/rooms.v1.*`, as JSON-RPC |
| `lobby-join.schema.json` | joining a session by its code | Moves | the door's join request |
| `lobby-file.schema.json`, `lobby-offer.schema.json`, `lobby-start.schema.json` | the offered games | Stays | |
| `grant.schema.json`, `mcp-tools.json`, `mcp-scene.html`, `mcp-read-file.schema.json`, `mcp-write-files.schema.json` | Zirbel's project MCP | Stays | |
| `asset-upload`, `game-document`, `game-folder`, `import-git`, `media-upload`, `note-input`, `project`, `project-bundle`, `proposal`, `release`, `saved-proposal`, `scene`, `stored-project`, `transcript`, `update-from-source` (`.schema.json`) | game contracts | Stays | |

## `desktop/`

| File | What it is | Mark | In Skalet |
| --- | --- | --- | --- |
| `src/main.ts` | windows, hardening, single instance, permissions, quit | Moves | `desktop/src/main.ts` |
| `src/editor.ts` | starts `dist/server.mjs`, reads its first line, reuses a running one, stops it | Moves | `desktop/src/core.ts`: starts `skalet` |
| `src/routes.ts` | where pages may go | Moves | the launcher and the app origins Skalet lists |
| `src/view-game.ts`, `test/view-game.test.ts`, `test/view-main.ts` | Electron renderer for `view_game` | Drops | (see above) |
| `scripts/pack.mjs`, `scripts/stage.mjs` | packs the macOS app with the editor inside | Moves | packs it with `skalet` inside |
| `package.json`, `pnpm-lock.yaml`, `pnpm-workspace.yaml`, `tsconfig.json` | its own pnpm project | Moves | a new project, the same pins policy |
| `test/app.ts`, `checks.ts`, `editor.test.ts`, `packed.ts`, `routes.test.ts`, `support.ts` | Playwright and unit tests | Moves | adapted |

## `host/` (the Go host)

| File | What it is | Mark | In Skalet |
| --- | --- | --- | --- |
| `main.go` | flags, data folder, claim, a running editor, the start-up line, signals, the browser opener; the stdio MCP bridge | Splits | `cmd/skalet`; the bridge stays |
| `lock.go`, `alive_unix.go`, `alive_windows.go` | the single-instance claim | Moves | `internal/lock` |
| `account.go`, `owner_unix.go`, `owner_windows.go` | the account folder, `privateDirectory` | Moves | `internal/paths`, named Skalet, `SKALET_ACCOUNT_DIR` |
| `http.go` | LAN addresses, headers, bodies, Host and Origin checks, binds, connection cap | Moves | `internal/web` |
| `memory_darwin.go`, `memory_linux.go`, `memory_other.go` | the system's memory | Moves | `internal/device` |
| `listener.go` | the player listener | Splits | `internal/front`: Host and private-address checks, timeouts, `sendFile`; `/zirbel-net.js` → `/.skalet/net.js`; `/mp` → `/.skalet/rooms`; game routes stay |
| `players.go` | the loopback and LAN listeners, links | Splits | `internal/front`; starting a release stays |
| `webfiles/webfiles.go`, `webfiles/webfiles_test.go` | embedded files, ETag, gzip, lazy unpacking | Splits | `internal/webfiles`; Zirbel's runtime list stays |
| `websocket.go`, `websocket_test.go` | RFC 6455 on the standard library | Moves | `internal/ws`, with subprotocols and a small client |
| `socket.go`, `socket_test.go` | a room socket: queue, slow client, heartbeat, hello timer, rate | Moves | `internal/rooms/transport/ws` |
| `rooms.go`, `room.go` | rooms, seats, tickets, invites, resume, grace, snapshots, the tick | Moves | `internal/rooms`, without releases, play permission, project ids or tessellate |
| `simulations.go` | the interface; shared state, mosslight, tessellate | Splits | interface, `sharedState`, `boundedJSON`, `compactState`, `orderedObject`, `utf16Length` → `internal/rooms/rules`; mosslight and tessellate stay as Zirbel's rules |
| `host_test.go` | simulation tests | Splits | bounded JSON and shared state move |
| `relay.go`, `relay_socket.go`, `relay_wire.go`, `relay_test.go`, `relay_client_test.go` | the zirbel-net relay | Moves | `internal/rooms` (seats by number, host role, away queue, routing), `internal/rooms/encoding/bin` |
| `sessions.go` | session codes, guests' limits | Moves | `internal/rooms` (codes), `internal/door` (limits) |
| `lobby.go`, `lobby_routes.go`, `lobby_test.go`, `lobby_routes_test.go` | the lobby | Splits | sessions and joining by code → `internal/door`; offered games stay |
| `box_pairing.go`, `box_pairpage.go`, `box_routes.go`, `box_settings.go`, `box_network.go`, `box_test.go` | pairing, the box's door, switches, own Wi-Fi | Later | owner authentication and the box |
| `box_editors.go`, `box_editpage.go`, `box_editor_access.go`, `box_editors_test.go` | per-game edit codes | Stays | |
| `release.go` | release parsing and import checks | Stays | its limits are the model for app imports (plan §6.1) |
| `mcp.go`, `mcp_files.go`, `mcp_files_test.go`, `stdio_test.go` | the project MCP endpoint and its bridge | Stays | `mcp.go` is the model for Skalet's MCP door |
| `editor.go`, `editor_projects.go`, `editor_share.go`, `projects.go`, `proposals.go`, `notes.go`, `model.go`, `bundles.go`, `gamefiles.go`, `gamepage.go`, `gamepage_test.go`, `jsjson.go`, `package.go`, `net_test.go`, `adapter_test.go` | the editor, projects, releases, game pages | Stays | |

## `packages/server/`

| File | What it is | Mark | In Skalet |
| --- | --- | --- | --- |
| `cli.ts` | entry: headless host, git hook, editor | Splits | the launch role → `skalet`; `git-hook` stays |
| `main.ts` | the editor: flags, ports, claim, a running editor, listening, box wiring, API | Splits | lifecycle and listening → Skalet; the API stays |
| `host.ts` | the headless host | Drops | |
| `hosting.ts` | `Players`, `readPort`, `readLanHost`, `stopOnSignal`, `everyInterface`; `importReleases`, `readRelease` | Splits | listeners, LAN on demand, links → `internal/front`; releases stay |
| `account.ts` | `privateDirectory`, `accountDirectory` | Moves | `internal/paths`; Zirbel reads `SKALET_APP_PRIVATE` |
| `service-lock.ts` | the claim | Moves | `internal/lock` |
| `parent.ts` | ends with the program that started it | Moves | `SKALET_EXIT_WITH_STDIN`; Zirbel keeps the few lines that obey it |
| `http.ts` | reply, body, `checkOrigin`, `secure`, `requestUrl`, `lanAddresses`, `listen`, `roomLink` | Splits | helpers → `internal/web`, `roomLink` → Rooms; Zirbel keeps what its service needs |
| `player-listener.ts` | player HTTP and the room WebSocket | Splits | `/rooms/<id>/socket`, `/rooms/reserve`, `/rooms/info` → Rooms; game pages, `/join`, `/runtime` stay |
| `relay-socket.ts` | `/mp` | Moves | `/.skalet/rooms` with `skalet.rooms.v1.bin` |
| `lobby-routes.ts` | the lobby on a player listener | Splits | as `lobby.go` |
| `runtime-files.ts` | runtime, three.js, net and lobby files | Splits | the net client and skill → Skalet |
| `local-harnesses.ts` | Celler's agents, status, sign-in, Codex home, `reuseCodexSignIn` | Splits | status, sign-in, folders → `internal/harness`; runs stay, reading Skalet's variables |
| `processors.ts` | `Processor`, `SignInStatus` | Splits | `SignInStatus`'s shape → the accounts API |
| `claude-sdk.ts` | fetches and checks the Claude Agent SDK | Splits | (see above) |
| `box-pairing.ts`, `box-routes.ts`, `box-settings.ts`, `box-network.ts`, `box-page.ts` | box mode | Later | |
| `box-editors.ts`, `box-edit-routes.ts`, `box-roles.ts` | per-game editors | Stays | |
| `activity-log.ts`, `ask-summary.ts`, `authors.ts`, `browser-app.ts`, `browser-cdp.ts`, `chat-routes.ts`, `chat-runs.ts`, `game-page.ts`, `git-hook.ts`, `git-http.ts`, `git-routes.ts`, `git-tokens.ts`, `harness-activity.ts`, `harness-chat.ts`, `mcp.ts`, `mcp-files.ts`, `mcp-guides.ts`, `scene-app.ts`, `text-diff.ts`, `thread-turns.ts`, `threads.ts`, `turn-folder.ts`, `turn-mcp.ts`, `turn-tools.ts`, `view-game.ts` | turns, threads, git, MCP, view_game | Stays | |
| `guides/files.md`, `game-format.md`, `overview.md`, `revisions.md`, `multiplayer.md` | MCP guides | Stays | `multiplayer.md` points to Skalet's Rooms skill |

## `packages/core/`, `packages/sdk/`, `packages/games/`

| File | What it is | Mark | In Skalet |
| --- | --- | --- | --- |
| `core/rooms.ts` | the Node room kernel | Moves | the Go kernel; its shared state → the SDK's solo room |
| `core/relay.ts` | the Node relay | Moves | the Go relay; kept as an in-memory test relay for `@skalet/net`'s tests, held to Go by the scenarios |
| `core/lobby.ts` | offers, codes, limits | Splits | `newCode`, limits, wrong-code counts → Skalet; offers stay |
| `core/bundles.ts`, `bytes.ts`, `chat.ts`, `errors.ts`, `game-files.ts`, `git-source.ts`, `git-tree.ts`, `git.ts`, `history.ts`, `migrate.ts`, `operations.ts`, `projects.ts`, `releases.ts` | projects and releases | Stays | |
| `sdk/contracts.ts` | Zod contracts | Splits | `ClientMessage`, `ServerMessage`, `PROTOCOL_VERSION`, seats, `lobbyJoin` → `schemas/`; the rest stays |
| `sdk/client.ts` | `RoomClient`: reconnect, ack, resume | Moves | `web/rooms` |
| `sdk/bounded.ts` | bounded JSON for game frames | Pattern | the SDK and `shared-state-v1` use the same bounds |
| `sdk/game.ts` | game documents, `SHARED_PLAYERS`, `NET_PLAYERS` | Stays | the counts become Zirbel's room declarations |
| `sdk/activity.ts`, `chat-control.ts`, `chat-stream.ts`, `model-settings.ts` | editor and turns | Stays | |
| `games/simulations.ts` | `Simulation`, mosslight, tessellate | Splits | the interface → the rules interface; the two games stay as Zirbel's rules |
| `games/quest.ts`, `games/templates.ts` | templates | Stays | |

## `packages/net/` (zirbel-net)

All of it moves to `web/net`, served as `/.skalet/net.js` (published later as `@skalet/net`), with its MIT licence.

| File | What it is | Change |
| --- | --- | --- |
| `protocol.ts`, `codec.ts`, `internal.ts` | the wire and its codec | the framing becomes the binary lane's; system messages become JSON-RPC |
| `client.ts`, `sender.ts`, `connection.ts`, `launch.ts`, `bridge.ts`, `env.ts`, `emitter.ts` | the connection | speaks `skalet.rooms.v1.bin`; `launch.ts` reads Skalet's links |
| `play.ts`, `hooks.ts`, `game.ts`, `snapshot.ts`, `log.ts`, `lockstep.ts`, `transfer.ts`, `interp.ts`, `channels.ts`, `pack.ts`, `local-net.ts` | `play()` and its modes | unchanged above the connection |
| `netsim.ts`, `overlay.ts` | simulator and stats | unchanged |
| `index.ts`, `README.md`, `LICENSE` | entry, guide, licence | renamed; the README joins the Rooms skill |

## `packages/web/`, `public/`

| File | What it is | Mark | In Skalet |
| --- | --- | --- | --- |
| `web/harness-accounts.ts` | the Harnesses dialog | Moves | `web/launcher`: the accounts page |
| `web/lobby.ts`, `public/lobby.html`, `public/lobby.css` | the lobby page | Splits | the code box and sessions → `web/door`; offered games stay |
| `web/lobby-address.ts`, `web/qr.ts` | the lobby's address and QR codes | Pattern | the launcher shows LAN links with QR codes |
| `web/box.ts`, `web/box-setup.ts` | Box settings, how a box comes online | Later | |
| `web/editors.ts` | Invite editors… | Stays | |
| `web/game-sdk.ts`, `web/player.ts` | the in-game SDK and the player page | Stays | they reach rooms through Skalet's SDK and its frame bridge |
| `web/activity-rows.ts`, `ask-card.ts`, `chat-settings.ts`, `chat.ts`, `desk.ts`, `dialogs.ts`, `edit-mode.ts`, `editor-ui.ts`, `garden-3d.ts`, `git.ts`, `inspector.ts`, `library.ts`, `menu.ts`, `model-picker.ts`, `proposals.ts`, `scene.ts`, `state.ts`, `thread.ts`, `topbar.ts`, `turn-runner.ts`, `viewport.ts`, `workspace.ts` | the editor | Stays | |
| `public/index.html`, `workspace.css`, `player.html`, `player.css`, `favicon.svg` | | Stays | |

## `pi/`, `scripts/`, `skills/`

| File | What it is | Mark | In Skalet |
| --- | --- | --- | --- |
| `pi/image/build.mjs`, `chroot-app.sh`, `chroot-base.sh`, `provision.sh`, `setup-install.sh`, `pi/write-card.sh` | the Pi image | Later | |
| `pi/image/files/sshd.conf`, `wifi-awake.conf`, `zirbel-go.service`, `zirbel-node.service`, `zirbel-report.service`, `zirbel-report.sh`, `zirbel-report.timer`, `zirbel.avahi.xml` | system files | Later | avahi is how a box would advertise `skalet.local` |
| `pi/setup/portal.py`, `network.py`, `own_network.py`, `policy.py`, `editor.py`, `zirbel_setup.py`, `90-zirbel-setup`, `zirbel-setup.path`, `zirbel-setup.service`, `zirbel-setup.tmpfiles`, `test_*.py` | the Wi-Fi setup service (Python) | Later | Python or Go is decided when it moves |
| `scripts/build-host.mjs` | cross-compiles the Go host with files embedded | Moves | `scripts/build-binaries.mjs` |
| `scripts/build.mjs` | builds `dist/` | Pattern | `scripts/build.mjs` builds `web/` with esbuild |
| `scripts/check-size.mjs`, `check-go.mjs`, `check-security.mjs`, `coverage-go.mjs` | checks | Pattern | |
| `scripts/contracts.ts` | Zod → JSON Schema | Stays | Skalet goes schema → TypeScript types |
| `skills/zirbel-multiplayer/SKILL.md` | making a game multiplayer | Moves | `skills/rooms/SKILL.md` |

## `test/`

| File | Mark | In Skalet |
| --- | --- | --- |
| `rooms.test.ts`, `relay.test.ts`, `relay-socket.test.ts` | Moves | Rooms scenarios |
| `net-fixture.ts`, `net-play.test.ts`, `net-modes.test.ts`, `net-tools.test.ts` | Moves | `@skalet/net`'s tests |
| `host.contract.test.ts` | Splits | rooms and relay checks → scenarios; game pages stay |
| `lobby.test.ts`, `lobby.contract.test.ts` | Splits | codes and joining → the door's tests |
| `parent.test.ts` | Moves | exit-with-stdin |
| `harness.test.ts`, `claude-sdk.test.ts` | Splits | sign-in and tarball checks move |
| `helpers.ts`, `fake-harnesses.ts` | Pattern | fake programs and launch helpers |
| `box.test.ts`, `box.contract.test.ts`, `box-fixtures.ts`, `browser-box.mjs` | Later | |
| `activity`, `ask-summary`, `box-editors`, `chat-control`, `claude-sdk`, `game-folder`, `git-store`, `mcp`, `mcp-files`, `projects`, `threads`, `three-package`, `turn-folder`, `view-game` (`.test.ts`); `editor`, `game-page`, `git`, `git-box`, `mcp` (`.contract.test.ts`); `browser*.mjs`, `host-browser.ts`, `fixture-editor.ts`, `git-fixtures.ts`, `fixtures/` | Stays | |
