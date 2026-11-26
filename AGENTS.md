# AGENTS.md

Skalet: a host for web apps, on a small box, a laptop as a desktop app, and later phones. One Go binary (standard
library only) in `cmd/` and `internal/`; browser TypeScript in `web/`, built with esbuild and embedded; the Electron
shell in `desktop/`. No framework. The design is in `docs/plan.md` and `docs/plan/`.

## Commands

```sh
pnpm install --frozen-lockfile   # the TypeScript tools (Node 24; pnpm through corepack)
pnpm build                       # web/ → internal/webui/dist, which is committed; CI runs `pnpm build --check`
pnpm test                        # go test -race, then the TypeScript unit and contract tests
pnpm check                       # tsc --noEmit, strict
pnpm lint                        # oxlint --type-aware, knip, the 500-line limit
pnpm check:go                    # gofmt, vet, golangci-lint, deadcode, nilaway, stdlib only, go test -race
pnpm check:security              # lockfile, hidden characters, licences, secrets, zizmor, actionlint, hadolint; --live adds OSV-Scanner, Semgrep
go build ./cmd/skalet            # the binary, with the committed web build inside
pnpm build:binaries linux/arm64  # cross-compiled binaries in bin/ (os/arch[/arm])
```

## Layout

| Path | Role |
| --- | --- |
| `cmd/skalet` | the command: `serve` (the default), `install`, `update`, `remove`, `list`, `start`, `stop`, `logs`, `version` |
| `internal/paths`, `lock`, `device` | the data and account folders and their checks; the single-instance claim; platform, memory, LAN addresses |
| `internal/web` | HTTP helpers: headers, bodies, Host and Origin checks, binding, connection caps, errors |
| `internal/server` | one running Skalet: the claim, the launcher, the door, the apps, Rooms, shutdown |
| `internal/launcher`, `internal/door` | the owner's launcher and API on loopback; the guests' page on the LAN |
| `internal/front` | one front per app listener: an origin of its own, the audience's checks, static files or the proxy, `/.skalet/` |
| `internal/jsonschema`, `schemas/` | the stdlib JSON Schema validator; the schemas, which are the contracts |
| `internal/manifest`, `install`, `apps` | `skalet.json`; imports from folders and `.tgz`; processes, environment, health, backoff, logs, ports |
| `internal/harness` | Claude Code and Codex: finding, status, sign-in, folders, hand-over |
| `internal/ws`, `jsonrpc` | RFC 6455 with subprotocols; JSON-RPC 2.0 |
| `internal/rooms` | the Rooms kernel; `rules/` (shared-state-v1), `transport/` (ws, local, mcp) |
| `internal/webui` | the embedded web build |
| `web/launcher`, `web/door` | the launcher's and the door's pages |
| `web/rooms`, `web/net` | `skalet.rooms`, the browser SDK with its solo room; `@skalet/net`, zirbel-net moved |
| `desktop/` | the Electron shell, a pnpm project of its own |
| `skills/rooms/` | the Rooms skill, also served as MCP resources |
| `examples/` | small apps the tests install |
| `test/` | contract tests and `scenarios/`, Rooms scenarios as data |

## Rules

- Go is standard library only: `check:go` fails on any module. Tools run through `go run tool@version`.
- Strict TypeScript: `strict`, `noUnusedLocals`, `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes`.
- No hand-written file over 500 lines; split by responsibility. `internal/webui/dist` and lockfiles are generated.
- Pin exact dependency versions, each at least a week old (`pnpm-workspace.yaml`), but the owner's own packages
  (`celler`, `@matapao/*`), which may come as soon as they are published. Run `pnpm check:security --live` after
  changing them.
- Validate every external input against `schemas/`: manifests, API bodies, room messages, local socket messages.
- Every change comes with a test. Contract tests wherever two implementations must agree: the Go kernel and the SDK's
  solo room, the JSON and binary lanes, every Rooms transport, Skalet's harness finding and Celler's.
- Owner surfaces bind to loopback only. Guests reach the door and apps' `lan` fronts, nothing else.
- Credentials never go into the data folder, logs or the repo. Harness folders live in the account folder, and only
  the services of apps whose manifest asks for a harness get them.
- Skalet enforces nothing on the harnesses: no settings, sandbox or tool limits. Celler does that inside each app.
- Rooms never parses app payloads: JSON-RPC envelopes and the binary lane's header only.
- Every limit lives beside the code that enforces it, named, with Zirbel's value where it came from.
- Keep changes small. `internal/webui/dist` is generated: change `web/` and run `pnpm build`. Leave pushes and merges
  to the person.
