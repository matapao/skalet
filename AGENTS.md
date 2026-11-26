# AGENTS.md

Skalet: a host for web apps, on a small box, a laptop as a desktop app, and later phones. One Go binary (standard
library only) in `cmd/` and `internal/`; browser TypeScript in `web/`, built with esbuild and embedded; the Electron
shell in `desktop/`; the sidebar's engine in `engine/`, a Node service with Celler inside, bundled and embedded. No
framework. These rules apply to people and agents alike.

## Commands

```sh
pnpm install --frozen-lockfile   # the TypeScript tools (Node 24; pnpm through corepack)
pnpm build                       # web/ → internal/webui/dist, which is committed; CI runs `pnpm build --check`
pnpm test                        # go test -race, then the TypeScript unit and contract tests
pnpm check                       # tsc --noEmit, strict
pnpm lint                        # oxlint --type-aware, knip, the 500-line limit
pnpm check:go                    # gofmt, vet, golangci-lint, deadcode, nilaway, stdlib only, go test -race
pnpm check:security              # lockfile, hidden characters, licences, secrets, zizmor, actionlint, hadolint; --live adds OSV-Scanner, Semgrep
go build ./cmd/skalet            # the binary, with the committed web build and engine inside
pnpm build:binaries linux/arm64  # cross-compiled binaries in bin/ (os/arch[/arm])
```

`desktop/` and `engine/` are pnpm projects of their own: `pnpm --dir desktop test`, `pnpm --dir engine build`.

## Layout

| Path | Role |
| --- | --- |
| `cmd/skalet` | the command: `serve` (the default), `install`, `update`, `remove`, `list`, `start`, `stop`, `logs`, `spaces`, `version` |
| `internal/paths`, `lock`, `device` | the data and account folders and their checks; the single-instance claim; platform, memory, LAN addresses |
| `internal/web` | HTTP helpers: headers, bodies, Host and Origin checks, binding, connection caps, errors |
| `internal/server` | one running Skalet: the claim, the launcher's API, the door, the apps, Spaces, the sidebar, shutdown |
| `internal/launcher`, `internal/door` | the owner's launcher on loopback; the guests' page on the LAN |
| `internal/front` | one front per app listener: an origin of its own, the audience's checks, static files or the proxy, `/.skalet/` |
| `internal/jsonschema`, `schemas/` | the stdlib JSON Schema validator; the schemas, which are the contracts |
| `internal/manifest`, `install`, `apps` | `skalet.json`; imports from folders and `.tgz`; processes, environment, health, backoff, logs, ports |
| `internal/harness` | a driver each for Claude Code and Codex: finding, status, sign-in, folders, hand-over |
| `internal/engine`, `engine/` | the sidebar's engine: its bundle, installed as Skalet's own app; its sources |
| `internal/activity` | the sessions and their threads, behind the launcher's sidebar |
| `internal/ws`, `jsonrpc` | RFC 6455 with subprotocols; JSON-RPC 2.0 |
| `internal/spaces` | the Spaces kernel and its transports (WebSocket, local socket, MCP); `rules/` (shared-state-v1) |
| `internal/standalone` | `skalet spaces`: Spaces for an app that hosts itself, behind the app's own listeners |
| `internal/webui` | the embedded web build |
| `web/launcher`, `web/door` | the launcher's and the door's pages |
| `web/spaces`, `web/net` | `skalet.spaces`, the browser SDK with its solo space; `@skalet/net`, zirbel-net moved |
| `desktop/` | the Electron shell |
| `skills/` | what agents read to build on Skalet (`spaces/`), embedded and served by the MCP door |
| `examples/` | small apps the tests install |
| `test/` | contract tests; `scenarios/`, Spaces scenarios as data, which Go and TypeScript both run |

## Rules

- Go is standard library only: `check:go` fails on any module. Tools run through `go run tool@version`.
- Strict TypeScript: `strict`, `noUnusedLocals`, `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes`.
- No hand-written file over 500 lines; split by responsibility. `internal/webui/dist`, `internal/engine/dist` and
  lockfiles are generated.
- Pin exact dependency versions, each at least a week old (`pnpm-workspace.yaml`), but the owner's own packages
  (`celler`, `@matapao/*`), which may come as soon as they are published. Run `pnpm check:security --live` after
  changing them.
- Validate every external input against `schemas/`: manifests, API bodies, space messages, local socket messages.
- Every change comes with a test. Contract tests wherever two implementations must agree: the Go kernel and the SDK's
  solo space, the JSON and binary lanes, every Spaces transport, Skalet's harness finding and Celler's.
- Owner surfaces bind to loopback only. Guests reach the door and apps' `lan` fronts, nothing else.
- Credentials never go into the data folder, logs or the repo. Harness folders live in the account folder, and only
  the services of apps whose manifest asks for a harness get them. Only Skalet's engine gets the owner's tools.
- Skalet enforces nothing on the harnesses: no settings, sandbox or tool limits. Celler does that inside each app and
  in the engine.
- Spaces never parses app payloads: JSON-RPC envelopes and the binary lane's header only.
- Every limit lives beside the code that enforces it, named, with Zirbel's value where it came from.
- The README and these files name only what Skalet itself uses.
- Keep changes small. Generated files come from their sources: change `web/` and run `pnpm build`, change `engine/`
  and run `pnpm --dir engine build`. Leave pushes and merges to the person.

## Extending Spaces

Spaces carries what apps send and never interprets it, so most additions are plug-ins, not kernel changes. The
scenarios in `test/scenarios/` are the shared bar: every lane and transport passes all of them.

- **Rules.** Rules interpret a space's actions and own its state (members and shared data need none). Make
  `internal/spaces/rules/<name>/` with a `rules.Factory`; its id carries its version (`tiles-v1`), and a change that
  breaks a client is a new id. Register it in `builtin` in `internal/spaces/kernel.go`. Bound everything: its config,
  each action and its state; never trust what a member says it is, the kernel says who sent each action. Add unit
  tests and a scenario. Rules can also live in an app's own service, in any language, over the local socket
  (`rules.provide`), with no change to Skalet.
- **A transport** carries one member's connection: WebSocket, the local socket and MCP today. It gives the kernel a
  `Conn` per member, has caps of its own (connections, message sizes, queues), and passes every scenario.
- **A feature** is new behaviour a client asks for in the hello (`name.v1`). Skalet turns it on only when asked, and a
  client uses only what the hello's result lists, so older clients never see it. Add it to `schemas/` and a scenario.

## Before a pull request

`pnpm test`, `pnpm check`, `pnpm lint`, `pnpm check:go` and `pnpm check:security` pass, and so do `desktop/`'s and
`engine/`'s own checks when they changed. A change in behaviour comes with a test.
