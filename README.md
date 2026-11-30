# Skalet

[![Checks](https://github.com/matapao/skalet/actions/workflows/checks.yml/badge.svg)](https://github.com/matapao/skalet/actions/workflows/checks.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/matapao/skalet/badge)](https://scorecard.dev/viewer/?uri=github.com/matapao/skalet)

Skalet is a host for web apps: you install apps into a Skalet and use them in its desktop app. A Skalet runs on your own
computer, where the desktop app starts it, or on another one, without a screen of its own. Guests reach the apps you
share in a browser. It is one Go binary with no dependencies beyond Go's standard library. Node is needed only for apps
that are Node services, and for the sidebar's engine.

## Setup

```sh
go build ./cmd/skalet          # or pnpm build:binaries linux/arm64 for another system
```

Skalet keeps its data in `~/.skalet` (`SKALET_DATA` or `--data` choose another folder), and sign-ins in a private
account folder of the user's own: `~/Library/Application Support/Skalet`, `%LOCALAPPDATA%\Skalet` or
`~/.config/Skalet` (`SKALET_ACCOUNT_DIR`). One Skalet runs on a data folder at a time; a second start opens the one
that is running. The desktop app (`desktop/`) starts Skalet and shows its launcher in a window of its own, where the
apps open too, each below the launcher's bar on its own origin. The container image (`Dockerfile`) runs the Linux binary as nonroot, with one volume at `/skalet`: Skalet never runs as root or as an elevated administrator, anywhere.
Skalet runs best as an OS user of its own: the desktop app finishes installing it so, with the system's own password prompt once, and never a command to type. It then attaches to that service with the owner's token the install leaves you, keeps its program as new as its own without asking again, and offers Not now, which runs Skalet as you for now (`serve --as-me`, logged).

## Use

```sh
./skalet                       # Skalet without its desktop app: the launcher on 127.0.0.1:4100
./skalet --lan                 # also the door for guests on this network, at port 4101
./skalet install examples/static-hello
./skalet list                  # and update, remove, start, stop, logs, version
./skalet dev my-app            # an app while it is made: installed again as its folder changes, its data kept
./skalet address               # this Skalet's launcher, which the desktop app asks over SSH from another computer
./skalet mcp                   # Skalet's own MCP server, over stdio, for an agent that manages it
```

**Another computer.** A Skalet without a screen of its own runs `skalet serve` there. The desktop app opens it in a window of its own (Settings, Another Skalet: `user@host`) over SSH, with your key: the window's traffic goes through that connection, so the other Skalet's launcher and apps stay on its own computer's loopback.
Only SSH's port crosses the network: on one that lets few ports through, give its SSH another one (`user@host:443`); on one that keeps its devices apart, put both computers on a private network, a VPN.

**Agents managing a Skalet.** `skalet mcp` is Skalet's own MCP server, on stdio and never a port: its apps (install, update, remove, start, stop, logs), its settings, its runtimes' state, its inference endpoints without keys, and the skills. Add it to Claude Code with `claude mcp add skalet -- skalet mcp`, or for another computer's Skalet `claude mcp add box -- ssh you@box skalet mcp`, SSH being the way in; to Codex with `[mcp_servers.skalet]`, `command = "skalet"`, `args = ["mcp"]` in its `config.toml`. Signing a runtime in, and an endpoint's key, stay in skalet.app.

**The launcher** is the owner's view of a Skalet, in the desktop app: the apps, a sidebar with Skalet's own thread (ask for
things in words) and each app's session, and the settings (the network for guests, the runtimes' sign-ins, the
suggestions). The sidebar runs requests on the runtime the owner picks, through Skalet's engine (`engine/`, a Node
service that configures each run), which reaches Skalet only through the owner's tools.

**Apps.** An app is a folder or a `.tgz` package with a `skalet.json` at its top (`schemas/app.v0.schema.json`):
static files, or a service Skalet starts (a Node entry, or native binaries for each platform). Each listener is for
the `owner` (this device only) or the `lan` (guests on the network), and gets a port, so an origin, of its own. Skalet
starts an app when it is first opened, restarts it after a crash, and keeps its log. Updating keeps its data; removing
moves the data aside unless you pass `--purge`. A service learns everything from its environment:
`SKALET_LISTEN_<LISTENER>`, `SKALET_APP_DATA`, `SKALET_APP_PRIVATE`, `SKALET_PROXY_TOKEN`, and, when its manifest
asks, the runtimes and Spaces' local socket.

**Spaces** is Skalet's network layer, shared by every app: members, a leader, shared state and rules, over WebSocket
for pages, a local socket for an app's service, and MCP for agents. Skalet carries what apps send and never reads it.
Pages use `/.skalet/spaces.js` (it plays alone when no space is joined) and `/.skalet/net.js` for real-time apps; `examples/shared-notes` is the smallest app on it. An app that hosts itself, outside a Skalet, gets the same Spaces from Skalet's binary run as a child: `skalet spaces --manifest skalet.json`, behind its own listeners.

**Skills** are what agents read to build on Skalet, in `skills/`: `sdk` (an app, its manifest, runtimes and inference), `core` (its agents' tools and approvals), `ui` (the protocols that drive its UI) and `spaces` (sharing it). The MCP door and `skalet mcp` serve them, and each app's own beside them: an app may publish its skills, its tools (functions Skalet speaks MCP for, once the owner turns them on) and its Spaces payloads' formats in its manifest.

**Libraries.** Apps build with `skalet` (`sdk/`), Skalet's SDK: what a service learns from the Skalet that runs it
(`skaletApp()`: its listeners, folders, runtimes and Spaces, and who a request through the front is for), with Skalet's
two packages as `skalet/core` and `skalet/ui`, each also usable alone (its optional peers: an app adds `@skalet/core` and `@skalet/ui` beside it as it uses them). Skalet is an app's default host, never its only one: an app built on them runs on its own too, as a standalone web app, a website or an Electron app, its `skalet.json` unread, and gives `skaletApp()` its own folders and listeners. `@skalet/core` (`core/`) is an agent harness
gateway, the gateway for the runtimes: a published graph of cells and tools over MCP, with grants, delegation, an audit log and an approval inbox,
so nothing leaves the host unless a person approved it; it starts each run of a runtime in a sandbox of its own.
`@skalet/ui` (`ui/`) is protocol support for agents that drive an app's UI, and draws nothing of its own: an agent
writes A2UI surfaces over MCP and hears what the person does in them, and a connector's MCP Apps are hosted in the
app's window. For each connector the app chooses the provider's own app, one it registered with `@skalet/ui`, or none.
The app keeps its data model, its flow and its look; the host keeps the runtime, the credentials and the
conversation.

**Runtimes** are what are commonly called agent harnesses: the programs on the device that turn a model into an agent,
driving it and its tools, keeping its sessions and holding its protocol clients. Skalet finds them, shows whether
you are signed in and runs their sign-ins, so you sign in once for every app. It hands their folders to the apps that
ask, and sets no policies or limits on them. Besides Claude and OpenAI through their own sign-ins, you can add inference endpoints in the launcher: an OpenAI- or Anthropic-format server on this computer or your network, or a company's gateway, by its address and its key if it takes one. Skalet installs nothing and looks for nothing (the launcher's guides give common servers' addresses); it checks an endpoint only when you add or recheck it, maps Anthropic's Messages API to Claude Code and OpenAI's Responses API to Codex, for each app and runtime you allow, and keeps a key in the account folder, given only to those apps. Claude Code on a model that isn't Claude is marked as not supported by Anthropic. Agents need a model of about 30B parameters with a 64K context.

What to know:

- Installing an app is installing software: its service runs as you, with your files. Install apps you trust.
- Only the owner installs, starts, stops and removes apps and signs in to runtimes, on this device or with the
  `skalet` command. Guests reach only the door and the apps' `lan` listeners.
- Pages never see runtime sign-ins: only the services of apps that ask for a runtime get its folder.
- Apps on one Skalet share a host name, and cookies follow the host, not the port: keep sessions in HttpOnly cookies.
- The LAN is plain HTTP, and space links are secrets: use Skalet on networks you trust. In a container, every client
  of a published port looks local, so publish the ports only on a trusted network.

## Develop

```sh
pnpm install --frozen-lockfile && pnpm check
```

[AGENTS.md](AGENTS.md) has the rest: the checks, the layout and the rules.

## Security

Report a vulnerability privately, as [.github/SECURITY.md](.github/SECURITY.md) says.

## License

MIT, see [LICENSE](LICENSE).
