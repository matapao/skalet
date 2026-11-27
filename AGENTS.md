# Working on Skalet

Skalet is a host for web apps, on a small box (a Raspberry Pi Zero 2 W and up), a laptop as a desktop app, and later
phones. It is one Go binary (Go 1.27, standard library only) in `cmd/` and `internal/`; browser TypeScript in `web/`,
built with esbuild and embedded; the Electron shell in `desktop/`; and the sidebar's engine in `engine/`, a Node service
with Celler inside, bundled and embedded. `desktop/` and `engine/` are pnpm projects of their own. The tooling runs on
Node 26 and pnpm 12. No framework. This file is for the people and coding agents who change Skalet.

## Check your work

- Setup: Node 26.13.1 (`.nvmrc`), pnpm 12.22.0 (`packageManager`; `npx -y pnpm@12.22.0` the first time, no corepack),
  Go 1.27.4, then `pnpm install --frozen-lockfile` (in `desktop/` and `engine/` too, for those).
- `pnpm check` must pass before you say a change works. It runs `typecheck` (tsc), `lint` (oxlint, knip),
  `format:check` (Prettier), `check:files` (500 lines a file, only these Markdown files, suppressions with reasons),
  `check:go` (gofmt, go mod, standard library only, vet, golangci-lint, deadcode, nilaway) and `test` (Go with
  `-race -shuffle=on -count=1`, then node:test over `test/` and `web/`; the contract tests build the binary themselves).
- CI runs `pnpm check --coverage`, with floors: TypeScript 80 % of lines, 70 % of branches, 75 % of functions; Go 74 %
  of statements across packages (`scripts/coverage-go.mjs`; raise it, never lower it).
- `pnpm check:security` after changing dependencies, workflows, the Dockerfile or code that handles secrets (each
  lockfile one YAML document, hidden characters, licences, secrets, zizmor, actionlint, hadolint); `--live` adds
  OSV-Scanner, Semgrep and govulncheck.
- After changing `web/`, `pnpm build` (CI runs `pnpm build --check`); after `engine/`, `pnpm --dir engine build`.
  `pnpm build:binaries linux/arm64` cross-compiles into `bin/`. In `desktop/`: `pnpm typecheck`, `pnpm lint`,
  `pnpm test`, and `pnpm test:e2e` (Electron, after `go build -o bin/skalet ./cmd/skalet` and `pnpm electron:fetch`).
  In `engine/`: `pnpm typecheck`, `pnpm lint` and `pnpm test` (its bundle's tests wait for `pnpm build`).
- Tests are deterministic. They run in random order with the seed printed; rerun one with
  `node --test --test-random-seed=<seed> …` or `go test -shuffle=<seed> …`. Every TypeScript test process starts with
  `test/setup.ts` (the shell's and the engine's own in their `test/`): TZ=UTC, fast-check's fixed seed
  (`FC_SEED=<n>` to rerun or explore), and no Web Storage (Node 26's sessionStorage would carry state from one test to
  the next). No retries, no `.only`, no snapshots written in CI, no network beyond loopback, no model calls, no sleeps
  for timing. The shell's e2e files are steps of one session and keep their order.
- Go parsers of outside input have fuzz targets (`FuzzXxx`, whose seeds `go test` runs); explore with
  `go test -run '^$' -fuzz '^FuzzRead$' ./internal/ws`. `fuzz.yml` fuzzes each weekly. TypeScript parsers have
  fast-check properties.

## Layout

| Path                                     | Role                                                                                                           |
| ---------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| `cmd/skalet`                             | the command: `serve` (the default), `install`, `update`, `remove`, `list`, `start`, `stop`, `logs`, `spaces` … |
| `internal/paths`, `lock`, `device`       | the data and account folders; the single-instance claim; platform, memory, LAN                                 |
| `internal/web`, `files`                  | HTTP helpers, Host and Origin checks, binding, caps; atomic JSON files                                         |
| `internal/server`                        | one running Skalet: the launcher's API, the door, the apps, Spaces, the sidebar                                |
| `internal/launcher`, `door`, `discovery` | the owner's launcher on loopback; the guests' page on the LAN; `/.well-known/skalet`                           |
| `internal/front`                         | one front per app listener: its own origin, the audience's checks, files or the proxy                          |
| `internal/jsonschema`, `schemas/`        | the stdlib JSON Schema validator; the schemas, which are the contracts                                         |
| `internal/manifest`, `install`, `apps`   | `skalet.json`; imports from folders and `.tgz`; processes, environment, health, logs                           |
| `internal/harness`, `activity`           | a driver each for Claude Code and Codex; the sessions behind the sidebar                                       |
| `internal/engine`, `engine/`             | the sidebar's engine: its bundle, installed as Skalet's own app; its sources                                   |
| `internal/ws`, `jsonrpc`                 | RFC 6455 with subprotocols; JSON-RPC 2.0                                                                       |
| `internal/spaces`                        | the Spaces kernel and its transports (WebSocket, local socket, MCP); `rules/`                                  |
| `internal/standalone`                    | `skalet spaces`: Spaces for an app that hosts itself, behind its own listeners                                 |
| `internal/webui`                         | the embedded web build                                                                                         |
| `web/launcher`, `door`, `shared`         | the launcher's and the door's pages                                                                            |
| `web/spaces`, `web/net`                  | `/.skalet/spaces.js`, the browser SDK with its solo space; `/.skalet/net.js`                                   |
| `desktop/`                               | the Electron shell                                                                                             |
| `skills/`                                | what agents read to build on Skalet (`spaces/`), embedded and served by the MCP door                           |
| `examples/`                              | small apps the tests install                                                                                   |
| `test/`                                  | `setup.ts`; contract tests; `scenarios/`, Spaces scenarios as data, run by Go and TS                           |
| `scripts/`                               | `check.mjs` (the gate), the checks and builds; `github-settings.mjs` (the owner's)                             |

## Rules

- Go is standard library only: `check:go` fails on any module. Tools run through `go run tool@version`.
- Strict TypeScript (`strict`, `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes` and the rest in
  `tsconfig.json`), erasable syntax only: Node only strips types, so no enums, namespaces or parameter properties.
  No nested ternaries, no `any`, named exports only.
- Pin exact dependency versions, each at least a week old (`pnpm-workspace.yaml`), but the owner's own packages
  (`celler`, `@matapao/*`), which may come as soon as they are published. Run `pnpm check:security --live` after
  changing them.
- Validate every external input against `schemas/`: manifests, API bodies, space messages, local socket messages.
- Every change comes with a test. Contract tests wherever two implementations must agree: the Go kernel and the SDK's
  solo space, the JSON and binary lanes, every Spaces transport, Skalet's harness finding and Celler's.
- Owner surfaces bind to loopback only (the launcher on 127.0.0.1:4100 or the next free port). Guests reach the door
  (4101) and apps' `lan` fronts, nothing else, and only while the LAN is on (off by default).
- Every front checks `Host`, refuses state-changing requests and upgrades from other origins (`null` included), and
  serves `/.well-known/skalet` and `/.skalet/` itself. An app keeps its ports (4110–4999) for good: a port is an
  origin, with its storage.
- Credentials never go into the data folder, logs or the repo. Harness folders live in the account folder, every
  folder there private (0700), and only the services of apps whose manifest asks for a harness get them. Only
  Skalet's engine gets the owner's tools.
- Skalet enforces nothing on the harnesses: no settings, sandbox or tool limits. Celler does that inside each app and
  in the engine.
- A package holds regular files and folders only, with clean relative names, within `install.Default`; an install that
  fails leaves nothing. Once released, a change that would refuse a manifest Skalet took is a new `app.v1`.
- Spaces never parses app payloads: JSON-RPC envelopes and the binary lane's header only. Credentials (invites in a
  link's fragment, tickets, resume tokens, agent grants) are compared in constant time and never go in a URL's path or
  query. An agent gets a place only through a grant its app asks for.
- Every limit lives beside the code that enforces it, named, with Zirbel's value where it came from
  (`internal/spaces/limits.go`, `internal/apps/app.go`, `install.Default`).
- The README speaks of concepts, runtimes and kinds of hardware, and names no product; this file names only what
  Skalet itself uses.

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

## Don't

- Push, merge, tag, publish or deploy: those are the person's.
- Add Markdown besides README.md, AGENTS.md and `.github/SECURITY.md`, a file over 500 lines, or a suppression without
  its reason.
- Edit generated files: `internal/webui/dist` (change `web/`, run `pnpm build`), `internal/engine/dist` (change
  `engine/`, run `pnpm --dir engine build`), lockfiles.
- Add a Go module, ESLint or typescript-eslint, or a dependency less than a week old (but the owner's own).
- Change GitHub's settings: `pnpm github:settings` shows what differs, and only the owner applies it.
