# Working on Skalet

Skalet is a standard-library Go host for browser apps. The CLI, sidebar, connector transports, repository tools and installer builders run in Go. TypeScript and JavaScript execute in browsers. OS packaging and service definitions use the formats required by each operating system.

## Check your work

Use the Go version in `go.mod`. Run `go run ./cmd/skalet-check --coverage --extended`, `go run ./cmd/skalet-check --first` and `go run ./cmd/skalet-build web --check`. The native esbuild version is pinned in `cmd/skalet-build`. Browser contracts run with `go run ./cmd/skalet-build browser-tests`. The coverage floor is 74 percent of Go statements. Run `skalet verify-task-tree` on a supported machine to check native isolation. CI has no macOS runner: before a push, run these checks and `go run ./cmd/skalet-build installer` on a Mac. Do not weaken isolation to make a test pass.

## Rules

- Use only Go standard-library imports outside the project for production Go code. Pin independent development tools separately.
- Validate every external input against `schemas/`: manifests, API bodies, space messages, local socket messages.
- Every change comes with a test. Contract tests wherever two implementations must agree: the Go kernel and the browser client’s solo space, the JSON and binary lanes, and every Spaces transport.
- Owner surfaces bind to loopback only (the launcher on 127.0.0.1:4100 or the next free port); from another computer,
  the owner reaches them with `skalet open --ssh user@host` over loopback-only SSH forwards. `skalet mcp` is an owner surface on stdio, never a
  port, run here or over SSH, acting only through the launcher's API; no tool signs a runtime in or takes a key.
  Skalet runs only as its own OS user (`skalet system install`) and asks every owner request for the owner's token
  (`internal/owner`; the installer's account folder holds it, Skalet its hash), used by the CLI and `skalet mcp` to
  authorize native requests and browser handoffs, and stripped by fronts. Skalet keeps no log. Guests reach the door
  (4101) and apps' `lan` fronts, nothing else, and only while the LAN is on (off by default).
- Every front checks `Host`, refuses state-changing requests and upgrades from other origins (`null` included), and
  serves `/.well-known/skalet` and `/.skalet/` itself. An app keeps its ports (4110–4999) for good: a port is an
  origin, with its storage.
- Credentials never go into the data folder, logs or the repo. Runtime folders live in the account folder, each folder
  private (0700), and only the dedicated service’s task engine gets them. An app with a runtime grant calls `runSession` from its page, through its own owner front. The engine gives each turn an expiring MCP capability. Only the sidebar gets owner controls. A runtime's folder never moves: Claude Code keeps its sign-in in the keychain, under its path.
- Add connector sign-ins at Skalet's gateway. The owner enables a connector once on that host. Calling apps receive its tools and results through isolated sessions. An app whose manifest asks (`connections`) adds connections of its own, which only it and Skalet use; the owner's rules and off hold over the app's. The gateway alone holds its provider credentials.
- Skalet never relaxes for where it runs: a container, VM or sandbox gives Skalet and the runtimes' own sandboxes what
  they need, and where it doesn't, Skalet refuses and says what is missing. The Go task runner requires a verified isolation backend. Skalet never runs as root or an
  elevated administrator (`device.Privileged`, before `serve` or `spaces` makes anything): a container gives it a user.
- The Go task runner enforces its isolation profiles and the gateway checks each turn’s grants. Every app is a web app with no server of its own: Skalet serves its pages as
  its own OS user, each app on origins of its own, and apps that don't trust each other need the OS to keep them apart (a user or VM each).
- Skalet installs no inference server and looks for none: the owner adds an endpoint (a name, an address, and a key if
  it takes one; plain http only to this computer or a private network), and Skalet checks it then, at that address
  only: `GET /v1/models`, and requests no model can run to `/v1/messages` and `/v1/responses`. It maps one way for
  every endpoint, Anthropic Messages to Claude Code and OpenAI Responses to Codex, and translates neither, so one with
  only Chat Completions serves neither (`internal/inference`). A key is a credential: a 0600 file in the account folder,
  never shown again. The gateway supplies approved inference settings and their keys privately to the engine for that turn. The task runner applies a choice through each
  runtime's own documented settings; Claude Code on a model that isn't Claude is labelled not supported by Anthropic,
  never blocked. The launcher's guides give common servers' addresses (`internal/inference/panel.gohtml`).
- A package holds regular files and folders only, with clean relative names, within `install.Default`; an install that
  fails leaves nothing. Once released, a change that would refuse a manifest Skalet took is a new `app.v1`.
- Spaces never parses app payloads: JSON-RPC envelopes and the binary lane's header only. An app publishes their formats itself (`spaces.formats`, JSON Schemas), with its skills (`skills`); Skalet checks them at install and serves each app's under its name alone (`/.skalet/spaces/formats/`, `skalet://apps/<app>/skills/`; `internal/manifest`). Credentials (invites in a
  link's fragment, tickets, resume tokens, agent grants) are compared in constant time and never go in a URL's path or
  query. An agent gets a place only through a grant its app asks for.
- Every limit lives beside the code that enforces it, named, with the reason for its value
  (`internal/spaces/limits.go`, `internal/apps/state.go`, `install.Default`).
- Apps can serve their own HTML and run Spaces with `skalet spaces`. The web launcher is the owner’s interface. Guests reach shared apps in a browser. Open it through Open Skalet, `skalet open` or `serve --open`.
- Skalet stands alone: nothing in this repository names, or is shaped for, any one app built on it.
- The programs that run agents, Claude Code and Codex, are runtimes everywhere: code, schemas, the launcher and these
  files. Only the README gives them the industry's other name, once, to explain them.
- The README speaks of concepts and runtimes, and names no product; this file names only what Skalet itself uses.
  Neither talks of hardware.

Task workspaces belong to the dedicated service account. Resuming a session reopens its bound directory, on what the session began on. Keep task access decisions in `internal/tasksandbox/profiles/` and exercise them with synthetic files and processes. One sandbox holds a session, as macOS can't start a Seatbelt sandbox inside another: Skalet's on an endpoint's model, the runtime's own, set to the task folder, on the runtime's own sign-in. Gateway traffic uses the task's own listener and credentials. Keep approvals bound to the reviewed request and connector definition.

Extending Spaces: most additions are plug-ins, and the scenarios in `test/scenarios/` are the bar every lane and
transport passes.

- **Rules** interpret a space's actions and own its state. Make `internal/spaces/rules/<name>/` with a
  `rules.Factory`; its id carries its version (`shared-state-v1`), and a change that breaks a client is a new id. Register it
  in `builtin` in `internal/spaces/kernel.go`. Bound its config, each action and its state; the kernel says who sent
  each action. Add unit tests and a scenario.
- **A transport** gives the kernel a `Conn` per member, has caps of its own, and passes every scenario.
- **A feature** is new behaviour a client asks for in the hello (`name.v1`); a client uses only what the result lists.
  Add it to `schemas/` and a scenario.

## Don't

- Push, merge, tag, publish or deploy: those are the person's.
- Add Markdown besides README.md, AGENTS.md and `.github/SECURITY.md`, a file over 500 lines, or a suppression without
  its reason.
- Edit generated files under `internal/webui/dist`. Change the source under `web/` and run `go run ./cmd/skalet-build web`.
- Add external Go module dependencies to the host.
- Change GitHub settings. Only the owner applies those changes.
