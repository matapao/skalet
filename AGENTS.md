# Working on Skalet

Skalet is a host for web apps. It is one Go binary (Go 1.27, standard library only) in `cmd/` and `internal/`; browser
TypeScript in `web/`, built with esbuild and embedded; the Electron shell in `desktop/`; the sidebar's engine in
`engine/`, a Node service with Skalet's core inside, bundled and embedded; `sdk/` (`skalet`), the SDK apps build with,
which brings in two libraries, each also usable alone: `core/` (`@skalet/core`: an agent runtime's MCP gateway, with grants, delegation, an audit log in SQLite
and an approval inbox for what leaves the host) and `ui/` (`@skalet/ui`: protocol support only, for agents that drive
an app's UI: A2UI, MCP Apps and an MCP provider, with nothing drawn of its own).
`desktop/`, `engine/`, `core/`, `ui/` and `sdk/` are pnpm projects of their own. The tooling runs on Node 26 and pnpm 12. No
framework. This file is for the people and coding agents who change Skalet.

## Check your work

- Setup: Node 26.13.1 (`.nvmrc`), pnpm 12.22.0 (`packageManager`; `npx -y pnpm@12.22.0` the first time, no corepack),
  Go 1.27.4, then `pnpm install --frozen-lockfile` (in `desktop/`, `engine/`, `core/`, `ui/` and `sdk/` too, for
  those; the engine and the SDK link the core and the UI, so build those first; `ui/` also needs `pnpm browsers` once, its Chromium).
- `pnpm check` must pass before you say a change works. It runs `typecheck` (tsc), `lint` (oxlint, knip),
  `format:check` (Prettier), `check:files` (500 lines a file, only these Markdown files, suppressions with reasons),
  `check:go` (gofmt, go mod, standard library only, vet, golangci-lint, deadcode, nilaway) and `test` (Go with
  `-race -shuffle=on -count=1`, then node:test over `test/` and `web/`; the contract tests build the binary themselves).
- CI runs `pnpm check --coverage`, with floors: TypeScript 80 % of lines, 70 % of branches, 75 % of functions; Go 74 %
  of statements across packages (`scripts/coverage-go.mjs`; raise it, never lower it). CI has no macOS runners (their
  cost): on a Mac, `pnpm check:mac` before a push to main or a release tag (the core there, the shell's windows).
- `pnpm check:security` after changing dependencies, workflows, the Dockerfile or code that handles secrets (each
  lockfile one YAML document, hidden characters, licences, secrets, zizmor, actionlint, hadolint); `--live` adds
  OSV-Scanner, Semgrep and govulncheck.
- After changing `web/`, `pnpm build` (CI runs `pnpm build --check`); after `engine/`, `pnpm --dir engine build`.
  `pnpm build:binaries linux/arm64` cross-compiles into `bin/`. In `desktop/`: `pnpm typecheck`, `pnpm lint`,
  `pnpm test`, and `pnpm test:e2e` (Electron, after `go build -o bin/skalet ./cmd/skalet` and `pnpm electron:fetch`).
  In `engine/`: `pnpm typecheck`, `pnpm lint` and `pnpm test` (its bundle's tests wait for `pnpm build`). In `core/`:
  `pnpm typecheck`, `pnpm lint`, `pnpm test` (node:test on `dist/`) and `pnpm check:package` (publint, attw). In `ui/`:
  `pnpm typecheck`, `pnpm lint`, `pnpm test` (Vitest in Node and Chromium; files in random order, its seed printed,
  `--sequence.seed=<seed>` to rerun; the tests in a file keep their order), `pnpm test:package` (the packed SDK in a
  browser consumer), `pnpm check:package`, and `node --test scripts/test-runtime.mjs` after a build, on Node 22.0.0
  and 24 (`engines.node`). Their floors: the core's 80/70/75; the UI's lines 78, branches 79, functions 85 as measured
  (`vitest.config.ts`): raise them, never lower them. In `sdk/`: `pnpm typecheck`, `pnpm lint`, `pnpm test` (Node runs
  its TypeScript as it is) and `pnpm build`; `test/sdk.test.ts` runs an app on it in a real Skalet.
- Tests are deterministic. They run in random order with the seed printed; rerun one with
  `node --test --test-random-seed=<seed> …` or `go test -shuffle=<seed> …`. Every TypeScript test process starts with
  `test/setup.ts` (the shell's and the engine's own in their `test/`): TZ=UTC, fast-check's fixed seed
  (`FC_SEED=<n>` to rerun or explore), and no Web Storage (Node 26's sessionStorage would carry state from one test to
  the next). No retries, no `.only`, no snapshots written in CI, no network beyond loopback, no model calls, no sleeps
  for timing in a new test (the core's clock tests and about 90 of the UI's older waits still sleep, to be replaced).
  The shell's e2e files are steps of one session and keep their order; a test of the core still going after 30 s fails,
  and so does a core test file whose process still runs a second after its tests, naming what it left open
  (`core/test/setup.mjs`). A test closes what it opens; a race's own limit on a wait is
  `delay(ms, value, { ref: false })` from `node:timers/promises`, which doesn't hold the process.
- Go parsers of outside input have fuzz targets (`FuzzXxx`, whose seeds `go test` runs; `fuzz.yml` fuzzes each weekly);
  explore with `go test -run '^$' -fuzz '^FuzzRead$' ./internal/ws`. TypeScript parsers have fast-check properties.

## Layout

| Path                                     | Role                                                                                                           |
| ---------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| `cmd/skalet`                             | the command: `serve` (the default), `install`, `update`, `remove`, `list`, `start`, `stop`, `logs`, `spaces` … |
| `internal/paths`, `lock`, `device`       | the data and account folders; the single-instance claim; platform, memory, LAN                                 |
| `internal/system`                        | `skalet system`: Skalet as a service of its own OS user, at boot; install, uninstall, status, `--dry-run`      |
| `internal/web`, `files`                  | HTTP helpers, Host and Origin checks, binding, caps; atomic JSON files                                         |
| `internal/server`                        | one running Skalet: the launcher's API, the door, the apps, Spaces, the sidebar                                |
| `internal/launcher`, `door`, `discovery` | the owner's launcher on loopback; the guests' page on the LAN; `/.well-known/skalet`                           |
| `internal/front`                         | one front per app listener: its own origin, the audience's checks, files or the proxy                          |
| `internal/jsonschema`, `schemas/`        | the stdlib JSON Schema validator; the schemas, which are the contracts                                         |
| `internal/manifest`, `install`, `apps`   | `skalet.json`; imports from folders and `.tgz`; processes, environment, health, logs                           |
| `internal/runtime`, `activity`           | a driver each for Claude Code and Codex; the sessions behind the sidebar                                       |
| `internal/inference`                     | the inference endpoints the owner adds, checked then, and the models each app's runtimes may use               |
| `internal/engine`, `engine/`             | the sidebar's engine: its bundle, installed as Skalet's own app; its sources                                   |
| `internal/ws`, `jsonrpc`                 | RFC 6455 with subprotocols; JSON-RPC 2.0                                                                       |
| `internal/spaces`                        | the Spaces kernel and its transports (WebSocket, local socket, MCP); `rules/`                                  |
| `internal/admin`                         | `skalet mcp`: Skalet's own MCP server, over stdio, through the launcher's API                                  |
| `internal/standalone`                    | `skalet spaces`: Spaces for an app that hosts itself, behind its own listeners                                 |
| `internal/webui`                         | the embedded web build                                                                                         |
| `web/launcher`, `door`, `shared`         | the launcher's and the door's pages                                                                            |
| `web/spaces`, `web/net`                  | `/.skalet/spaces.js`, the browser SDK with its solo space; `/.skalet/net.js`                                   |
| `desktop/`                               | the Electron shell                                                                                             |
| `core/`                                  | `@skalet/core`: `createApp`, runs, calls, the inbox and store (`src/`); `runtime/`: Claude Code and Codex runs |
| `ui/`                                    | `@skalet/ui`: A2UI, MCP Apps, the per-connector choice (`src/`); `renderer/`, `server/`; `examples/`           |
| `sdk/`                                   | `skalet`: `skaletApp()` (`src/app.ts`), and `skalet/core/…` and `skalet/ui/…`, each a subpath of theirs        |
| `skills/`                                | the skills agents read: `sdk/`, `core/`, `ui/`, `spaces/`; the MCP door and `skalet mcp` serve them            |
| `examples/`                              | small apps the tests install                                                                                   |
| `test/`                                  | `setup.ts`; contract tests; `scenarios/`, Spaces scenarios as data, run by Go and TS                           |
| `scripts/`                               | `check.mjs` (the gate), the checks and builds; `github-settings.mjs` (the owner's)                             |

## Rules

- Go is standard library only: `check:go` fails on any module. Tools run through `go run tool@version`.
- Strict TypeScript (`strict`, `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes` and the rest in
  `tsconfig.json`), erasable syntax only: Node only strips types, so no enums, namespaces or parameter properties.
  No nested ternaries, no `any`, named exports only.
- Pin exact dependency versions, each at least a week old (`pnpm-workspace.yaml`), but the owner's own packages
  (`skalet`, `@skalet/*`), which may come as soon as they are published. Run `pnpm check:security --live` after
  changing them.
- Validate every external input against `schemas/`: manifests, API bodies, space messages, local socket messages.
- Every change comes with a test. Contract tests wherever two implementations must agree: the Go kernel and the SDK's
  solo space, the JSON and binary lanes, every Spaces transport, Skalet's runtime finding and the core's.
- Owner surfaces bind to loopback only (the launcher on 127.0.0.1:4100 or the next free port); from another computer,
  the owner reaches them over their own SSH, which the desktop app holds open as a SOCKS proxy for a window of its
  own (`desktop/src/remote.ts`): Skalet opens nothing more for it. `skalet mcp` is an owner surface on stdio, never a
  port, run here or over SSH, acting only through the launcher's API; no tool signs a runtime in or takes a key. As
  its own OS user (`skalet system install`), Skalet asks every owner request for the owner's token (`internal/owner`;
  the installer's account folder holds it, Skalet its hash), sent by the desktop app, the CLI and `skalet mcp`, and
  stripped by fronts; as anyone else, only by the person's choice, `--as-me`, logged at every start. Guests reach the
  door (4101) and apps' `lan` fronts, nothing else, and only while the LAN is on (off by default).
- Every front checks `Host`, refuses state-changing requests and upgrades from other origins (`null` included), and
  serves `/.well-known/skalet` and `/.skalet/` itself. An app keeps its ports (4110–4999) for good: a port is an
  origin, with its storage.
- Credentials never go into the data folder, logs or the repo. Runtime folders live in the account folder, each folder
  private (0700), and only the services of apps whose manifest asks for a runtime get them; only Skalet's engine gets
  the owner's tools. A runtime's folder never moves: Claude Code keeps its sign-in in the keychain, under its path.
- Skalet never relaxes for where it runs: a container, VM or sandbox gives Skalet and the runtimes' own sandboxes what
  they need, and where it doesn't, Skalet refuses and says what is missing. The core runs no agent whose runtime's
  sandbox can't start; an app built on Skalet without the core decides for itself. Skalet never runs as root or an
  elevated administrator (`device.Privileged`, before `serve` or `spaces` makes anything): a container gives it a user.
- Skalet's binary enforces nothing on the runtimes: no settings, sandbox or tool limits. The core does that, inside
  each app that uses it and in the engine. Every app's service runs as Skalet's own OS user and can reach what that
  user can: apps that don't trust each other need the OS to keep them apart (a user or VM each).
- Skalet installs no inference server and looks for none: the owner adds an endpoint (a name, an address, and a key if
  it takes one; plain http only to this computer or a private network), and Skalet checks it then, at that address
  only: `GET /v1/models`, and requests no model can run to `/v1/messages` and `/v1/responses`. It maps one way for
  every endpoint, Anthropic Messages to Claude Code and OpenAI Responses to Codex, and translates neither, so one with
  only Chat Completions serves neither (`internal/inference`). A key is a credential: a 0600 file in the account folder,
  never shown again, given in its own variable (`SKALET_INFERENCE_KEY_<ID>`) only to the apps whose manifest asks for
  a runtime the owner allowed that endpoint for, beside `SKALET_INFERENCE`. The core applies a choice through each
  runtime's own documented settings; Claude Code on a model that isn't Claude is labelled not supported by Anthropic,
  never blocked. The launcher's guides give common servers' addresses (`web/launcher/inference-choices.ts`).
- A package holds regular files and folders only, with clean relative names, within `install.Default`; an install that
  fails leaves nothing. Once released, a change that would refuse a manifest Skalet took is a new `app.v1`.
- Spaces never parses app payloads: JSON-RPC envelopes and the binary lane's header only. An app publishes their formats itself (`spaces.formats`, JSON Schemas), with its skills (`skills`) and its tools (`tools`: functions it declares, which Skalet calls on its service, input held to each one's schema, and offers agents over MCP itself, as `<app>__<tool>` in `skalet mcp` once the owner turns them on; the app writes no MCP, no front passes a request to its tools on, and what changes something is the person's act, never a tool); Skalet checks them at install and serves each app's under its name alone (`/.skalet/spaces/formats/`, `skalet://apps/<app>/skills/`; `internal/manifest`, `internal/apps/tools.go`). Credentials (invites in a
  link's fragment, tickets, resume tokens, agent grants) are compared in constant time and never go in a URL's path or
  query. An agent gets a place only through a grant its app asks for.
- Every limit lives beside the code that enforces it, named, with the reason for its value
  (`internal/spaces/limits.go`, `internal/apps/app.go`, `install.Default`); the core's all in `core/src/limits.ts`.
- Skalet is an app's default host, never its only one. Inside a Skalet, an app runs on the person's own computer, where
  the desktop app starts it, or on another one, headless. An app built on the SDK, the core and the UI also runs on its
  own, its `skalet.json` unread: a standalone web app, a website, an Electron app. There it gives `skaletApp` what
  Skalet would have, decides itself who a request is from, and hosts Spaces with `skalet spaces`. The desktop app is the owner's interface, and guests' and collaborators' where they want it; guests also
  reach what is shared with them in a browser. Nothing opens a browser for the owner but `--open`.
- Skalet stands alone: nothing in this repository names, or is shaped for, any one app built on it.
- The programs that run agents, Claude Code and Codex, are runtimes everywhere: code, schemas, the launcher and these
  files. Only the README gives them the industry's other name, once, to explain them.
- The README speaks of concepts and runtimes, and names no product; this file names only what Skalet itself uses.
  Neither talks of hardware.

The core keeps these invariants, each with its test:

1. Nothing leaves without an approved, frozen packet; a send uses exactly the bytes the person saw. A delivery is
   recorded as sent before anything checks its response, and a crash never replays a send.
2. Approval states change only by compare-and-set along `lifecycle` in `core/src/store.ts`. A published revision never
   changes. Every call is checked against the run's grants, the live policy and the whole delegation chain.
3. The runtime sees only the core's own error messages, never raw host, adapter or database errors; a reason a host
   writes for the agent (`NotSent`'s `reason`) passes as written, on one line, within `reasonChars`.
4. An agent's commands reach no network, write only in the run's folder (their scratch in `.core/` inside it) and
   never the agents' own settings, and read nothing of the person's home, the host's data, the environment or the
   system's temporary folders. Each agent's own sandbox settings say so, one file per agent per system
   (`core/src/runtime/sandbox/`), each asserted against the same rule.
5. The core keeps only what it must: a sent packet as approved; of what never went, its state, when it changed and its
   hashes; an answer until its run has heard it, then its hash; a run's output as its hash (`core/src/tables.ts`).
6. An agent SDK updated: `agentVersions` in `limits.ts` becomes its agent's version; each feature Codex's
   `codex features list` turns on is read in its source and decided on in `codex-features.ts`.

The UI is protocol support only: MCP, MCP Apps and A2UI, as their specifications define them, and no UI element of
its own (no shell, views, cards or theme). An agent drives an app's window through it in a standard way, and the app
owns its data model, its flow and its look. `startUi` serves each session's agent A2UI over MCP (`a2ui_capabilities`,
`a2ui_send`, `a2ui_read`, `a2ui_surfaces`); `mountSurface` draws those surfaces with A2UI's own Lit renderer, the
basic catalog after the host's own catalogs; `connectAppFrames` and `fromApp` host a connector's MCP Apps over the
host's own connection. For each connector the app chooses which UI its calls show (`uiForCall`): the provider's own
MCP App (`'native'`, the default), one it registered with skalet/ui (`{ registered: id }`, an MCP App it ships or an
A2UI surface), or none (`'off'`); the choices are the app's data. The UI keeps Node built-ins and Electron out of its
browser entries, and runs its provider in the host's backend or main process: the host owns the runtime,
credentials, model, execution policy, device permissions and cancellation. A2UI's Zod advisory GHSA-mrhx-c7xc-m3w5 is
covered by `ui/patches/` and the bounds before A2UI parses anything (`withinSurfaceLimits`, `guardA2uiArrays`);
accepted advisories, with reasons and expiry, are in `ui/osv-scanner.toml`.

Extending Spaces: most additions are plug-ins, and the scenarios in `test/scenarios/` are the bar every lane and
transport passes.

- **Rules** interpret a space's actions and own its state. Make `internal/spaces/rules/<name>/` with a
  `rules.Factory`; its id carries its version (`tiles-v1`), and a change that breaks a client is a new id. Register it
  in `builtin` in `internal/spaces/kernel.go`. Bound its config, each action and its state; the kernel says who sent
  each action. Add unit tests and a scenario. Rules can also live in an app's own service, over the local socket
  (`rules.provide`), with no change to Skalet.
- **A transport** gives the kernel a `Conn` per member, has caps of its own, and passes every scenario.
- **A feature** is new behaviour a client asks for in the hello (`name.v1`); a client uses only what the result lists.
  Add it to `schemas/` and a scenario.

Releasing: a tag names a package and its version, `core/v0.8.2`, `ui/v0.3.0` or `sdk/v0.1.3`, and the version in its
`package.json` (the core's `VERSION` in `core/src/server.ts` too, which a test holds to it). The person pushes the tag,
after `pnpm check:mac`. The Publish workflow (`publish.yml`) waits for the commit's Checks on main, runs Security, packs
the package once, attests the tarball and attaches it to the tag's release with its attestation and SBOM, then, once the
owner approves the `npm` environment, publishes it by trusted publishing. A tarball's address keeps the tag's slash
(`…/releases/download/core/v0.8.2/skalet-core-0.8.2.tgz`): encoded (`core%2Fv0.8.2`), Node's ESM loader refuses it under pnpm.

## Don't

- Push, merge, tag, publish or deploy: those are the person's.
- Add Markdown besides README.md, AGENTS.md and `.github/SECURITY.md`, a file over 500 lines, or a suppression without
  its reason.
- Edit generated files: `internal/webui/dist` (change `web/`, run `pnpm build`), `internal/engine/dist` (change
  `engine/`, run `pnpm --dir engine build`), lockfiles, `core/dist`, `ui/dist`, `ui/out`, `patches/` (`pnpm patch`).
- Add a Go module, ESLint or typescript-eslint, or a dependency less than a week old (but the owner's own).
- Change GitHub's settings: `pnpm github:settings` shows what differs, and only the owner applies it.
