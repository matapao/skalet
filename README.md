# Skalet

[![Checks](https://github.com/matapao/skalet/actions/workflows/checks.yml/badge.svg)](https://github.com/matapao/skalet/actions/workflows/checks.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/matapao/skalet/badge)](https://scorecard.dev/viewer/?uri=github.com/matapao/skalet)

Skalet hosts web apps in one workspace. Open it in a browser tab or install it as a desktop web app.
The Go service runs on the workspace computer and manages the sidebar, connectors and installed apps. JavaScript runs in the browser.

## Setup

Open the native installer on the workspace computer. It installs the Go background service. On macOS, the installer opens your browser automatically. Choose **Skalet** in Applications to reopen it. On Windows and Linux, choose **Open Skalet**. The launcher authorizes your browser using your OS login, until Skalet restarts; then reopen it the same way. The usual address is `http://127.0.0.1:4100/`. **Settings → Workspace address** shows the current port. Bookmark it, or use your browser’s install command for a separate app window. Both use the same service and saved workspace.

The service serves installed apps and runs native agents as Skalet’s dedicated, non-administrator OS user. Every folder an app names for its turns has one private directory, and beside it a private home where its runtimes keep their state and settings; resuming a session reopens both. Each turn also gets a private temporary folder, removed when it ends. The requesting app is recorded outside the folder.

| System  | Service user   | Folders                                                                                     |
| ------- | -------------- | ------------------------------------------------------------------------------------------- |
| macOS   | `_skalet`      | `/Library/Application Support/Skalet/home/tasks/<folder-id>/`, its home `<folder-id>.home/` |
| Linux   | `skalet`       | none: sessions run on macOS only                                                            |
| Windows | local `skalet` | none: sessions run on macOS only                                                            |

From source, `go run ./cmd/skalet-build installer` produces the native package in `bin/installers/`. The CLI also supports `skalet system install` as administrator, then `skalet open` from your login. A new version is installed the same way, over the one in place: install writes the service again, and says first which installed apps the new version can't read. The dedicated macOS service verifies task isolation before starting agents. `skalet open --pair` authorizes another browser profile.

## Use

```sh
./skalet open                  # open the running workspace
./skalet install examples/static-hello
./skalet list                  # and update, remove, version
./skalet dev my-app            # an app while it is made: installed again as its folder changes, its data kept
./skalet address               # the workspace's local address
./skalet mcp                   # Skalet's own MCP server, over stdio, for an agent that manages it
```

`skalet install` reads the package as you, wherever you keep it, and sends its bytes to Skalet as **Add an app** does.

**Another computer.** Run `skalet open --ssh user@host` to open the remote launcher's browser workspace. The command holds SSH forwards for the launcher and its installed owner app listeners. Keep it running while using the workspace. The ports must be available locally. Reconnect after installing an app with a new listener. An SSH configuration alias or `user@host:port` also works.

**Agents managing a Skalet.** `skalet mcp` is Skalet's own MCP server, on stdio and never a port: its apps (install, update, remove), its settings, its runtimes' state, its inference endpoints without keys, and the skills. Add it to Claude Code with `claude mcp add skalet -- skalet mcp`, or for another computer's Skalet `claude mcp add box -- ssh you@box skalet mcp`, SSH being the way in; to Codex with `[mcp_servers.skalet]`, `command = "skalet"`, `args = ["mcp"]` in its `config.toml`. The owner manages runtime sign-ins and endpoint keys in the web launcher.

**The launcher** is the owner's view of a Skalet: the apps, a sidebar with Skalet's own thread (ask for
things in words) and each app's session, and the settings (the network for guests, the runtimes' sign-ins, the
suggestions). The Go service runs sidebar requests through its isolated task runner using the selected standalone vendor executable.

**Apps.** An app is a web app with no server of its own: a folder or a `.tgz` package with a `skalet.json` at its top
(`schemas/app.v0.schema.json`) and the pages Skalet serves. Each listener is for the `owner` (this device only) or the
`lan` (guests on the network), and gets a port, so an origin, of its own. Updating keeps its data; removing moves the
data aside unless you pass `--purge`.

**Spaces** is Skalet's network layer, shared by every app: members, a leader, shared state and rules, over WebSocket
for pages, a local socket for the server of an app that hosts itself, and MCP for agents. Skalet carries what apps send and never reads it.
Pages use `/.skalet/spaces.js` (it plays alone when no space is joined) and `/.skalet/net.js` for real-time apps; `examples/shared-notes` is the smallest app on it. An app that hosts itself, outside a Skalet, gets the same Spaces from Skalet's binary run as a child: `skalet spaces --manifest skalet.json`, behind its own listeners.

**Skills** are what agents read to build on Skalet, in `skills/`: `web-apps` (a web app, its manifest and its pages), `core` (its agents' tools and approvals), `ui` (its pages, app frames and temporary views) and `spaces` (sharing it). The MCP door and `skalet mcp` serve them, and each app's own beside them: an app may publish its skills and its Spaces payloads' formats in its manifest.

**Building apps.** An app needs only its manifest and its browser files, which `"run": {"static": {"root": "web"}}` names; the host checks the package before installing. Browser code can import `/.skalet/host/browser.js` for state, granted folders and addresses, connectors and sessions.

**Runtimes** are what are commonly called agent harnesses. The installed macOS service runs its own isolation check at startup. When that check passes, it runs each session of a standalone runtime in one folder under the service account’s home, `tasks/<folder-id>/`, with the runtime's home beside it, `tasks/<folder-id>.home/`, where it keeps its caches and settings; resuming the session reopens both. Each turn gets a private gateway listener for its granted tools, and a private temporary folder, removed when the turn ends. A session on a model the owner chose runs in Skalet's Seatbelt profile, which holds the runtime and all it does to its folder, its home, its turn's temporary folder and the gateway, where the endpoint's key stays, and lets it read and run the system's developer tools: the Command Line Tools where they are installed, which a turn's tools use whatever the system selected, as an Xcode's need far more of the system. The runtime's own sandbox is off there, because macOS can't start a second Seatbelt sandbox inside the first. A session without a chosen model runs on the runtime's own sign-in, which the runtime keeps in its own folder in the account folder. There the runtime's own sandbox holds its commands to its folder, its home and its turn's temporary folder with no network, and its own rules hold its file tools. Skalet's sandbox stays off, as it would put the sign-in and the maker's servers within the tools' reach. A session resumes as it began. The checked-in profiles say all of it, and the full build offers model selection under Inference. The owner signs in with the runtime's own login, run in a Seatbelt profile of its own folder and its maker's servers. Skalet installs no runtime, and where its isolation check fails it runs no program of one: Settings says each runtime can't run here, and what is missing.

Codex and Claude Code are separately installed tools. Skalet invokes their CLI interfaces and leaves their implementation to the vendor. Their installation must be accessible to the service account under its task isolation policy.

The owner can read the running service’s verification at `/api/task-isolation`. The `skalet verify-task-tree` command runs a fresh synthetic check in the caller’s environment. It compares three generations of processes, including their access to sibling files, unrelated processes and network endpoints. On Windows the diagnostic uses the existing MXC ProcessContainer executor. Its current filesystem policy can receive extra read access from Windows package permissions, so Skalet keeps real Windows tasks disabled.

- An app's pages run in the browser, each app on origins of its own. Apps send external data only through owner-enabled connectors and granted resources, which the Door reviews when the manifest asks. Install apps you trust.
- Only the owner installs and removes apps and signs in to runtimes, on this device or with the
  `skalet` command. Guests reach only the door and the apps' `lan` listeners.
- Apps request turns with `runSession`, whose stream carries each connector call's result, reach the folders they name with `folderFiles` and remove one, with all kept for it, with `removeFolder`, use owner-enabled MCP or REST tools with `connectors`, and, when their manifest asks, add and keep connections of their own with `connections`, from `/.skalet/host/browser.js`. A removed folder's sessions on a runtime's own sign-in take their transcripts in the runtime's own folder with them; what the runtime keeps of all its sessions together stays: its prompt history, and its databases of them, which can hold a session's conversation too. A page writes nothing hidden in a folder, where runtimes find their settings, and never reaches the runtime's home beside it, where they keep their state. Skalet answers these only with the secret the launcher gave the app's frame, which `browser.js` sends: a page shows a folder's file from what `folderFiles` reads, never by linking to it. Add a connector in Settings, review its tools and turn it on once for the workspace; an app's own connections show there too, where the owner's rules and off hold over the app's. Set `"door": true` in an app manifest to review gateway requests, replies and external listener traffic in the Door. Door-managed runs require a default gateway model. Local work in a session folder stays local.
- Apps on one Skalet share a host name, and cookies follow the host, not the port: keep an app's data in its own origin's storage or its Skalet state, never in cookies.
- The LAN is plain HTTP, and space links are secrets: use Skalet on networks you trust.

The sidebar can show a temporary dashboard or analysis in one to four free-form HTML panes. Inline JavaScript runs in an offline worker and can update the HTML when someone uses a control. Keep a view to reopen it. The App menu stays available in every layout. Vacant panes show the apps. Small screens show one pane at a time. The workspace stores layouts and kept views for both the tab and the installed app.

## Develop

Use the Go version in `go.mod`. The host builds with `CGO_ENABLED=0 go build ./cmd/skalet`. To rebuild browser assets, install the pinned native compiler with `go install github.com/evanw/esbuild/cmd/esbuild@v0.28.2` and put it on PATH or set `ESBUILD` to its executable.

```sh
go run ./cmd/skalet-build web --check
go run ./cmd/skalet-check --coverage
go run ./cmd/skalet-build browser-tests
go run ./cmd/skalet-build binaries linux/amd64 linux/arm64
```

The browser suite uses Chromium. Set `CHROME` to a browser executable, or use `browser-tests --manual` to open the printed local test page in an existing browser. Use `--variant first` with the build commands for the smaller feature set.

## Security

Report a vulnerability privately, as [.github/SECURITY.md](.github/SECURITY.md) says.

## License

MIT, see [LICENSE](LICENSE).
