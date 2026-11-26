# Skalet

Skalet is a host for web apps. It runs on a small box (a Raspberry Pi that can open its own Wi-Fi), on a laptop as a
desktop app, and later on phones. People open its main page in a browser and use the apps installed on it. The same
Skalet behaves the same on every device; only what the device allows differs.

Skalet itself is one Go binary with no dependencies beyond Go's standard library, so it runs on a Raspberry Pi Zero
2 W (512 MB) without Node. Node is needed only for apps that are Node services, and for the sidebar's engine.

## Run

```sh
go build ./cmd/skalet          # or pnpm build:binaries linux/arm64 for another system
./skalet                       # the launcher at http://127.0.0.1:4100/
./skalet --lan                 # also the door for guests on this network
./skalet install examples/static-hello
```

Skalet keeps its data in `~/.skalet` (`SKALET_DATA` or `--data` choose another folder). It keeps sign-ins in a
private account folder of the user's own: `~/Library/Application Support/Skalet`, `%LOCALAPPDATA%\Skalet` or
`~/.config/Skalet` (`SKALET_ACCOUNT_DIR`). Only one Skalet runs on a data folder at a time. A second start opens the
one that is running.

The desktop app (`desktop/`) starts Skalet and shows its launcher in a window of its own, and Node apps run on its
Electron. The container image (`Dockerfile`) runs the Linux binary as nonroot, with one volume at `/skalet`.

## The launcher

The launcher is the owner's page, on this device only. Its home is the apps: each one's icon and name, which open it,
with its few actions behind ⋯, and a box to add one. Top right are two buttons. The first opens the sidebar: Skalet's
own thread, where the owner asks for things in words, and each app's session with what happened to it. The second
opens the settings: the network for guests, the harnesses' sign-ins and the suggestions.

The sidebar runs requests on the harness the owner picks (Claude Code or Codex, signed in once in the settings)
through Skalet's engine (`engine/`), a Node service with [Celler](https://github.com/matapao/celler) inside, which
configures each run. The engine's runs reach Skalet only through the owner's tools: they list, open, start, stop and
restart apps, open the network or close it, and read what happened lately. Without a harness, the sidebar answers a
few plain requests by rule.

## Apps

An app is a folder or an npm-style `.tgz` with a `skalet.json` at its top (`schemas/app.v0.schema.json`): static files
Skalet serves, or a service Skalet starts (a Node entry, or native binaries for each platform). Each of its listeners
has an audience:

- `owner`: reachable on this device only (loopback);
- `lan`: reachable by guests on the network.

Each listener gets a port, and so an origin, of its own, which keeps each app's storage apart. Skalet starts an app
when it is first opened, restarts it after a crash, and keeps a log for each. Updating an app keeps its data; removing
one moves its data aside unless you pass `--purge`. A service learns everything from its environment: where to listen
(`SKALET_LISTEN_<LISTENER>`), its data and private folders (`SKALET_APP_DATA`, `SKALET_APP_PRIVATE`), the token
Skalet's proxy sends (`SKALET_PROXY_TOKEN`), and, when its manifest asks, the harnesses and Spaces' local socket.

## Trust

- **Installing an app is installing software.** Its service runs as you, with access to your files. Skalet's
  boundaries protect you from web content and from guests, not from the code of the apps you install. Install apps
  you trust.
- **Only the owner installs**, updates, removes, starts and stops apps, and signs in to harnesses: through the
  launcher on this device's loopback address, or the `skalet` command.
- **Guests reach only the door** (the apps that have `lan` listeners, and joining a space by its code) and those apps'
  `lan` listeners. They never reach the launcher, an app's owner pages or the settings.
- **Pages never see harness sign-ins.** Only the service of an app whose manifest asks for a harness gets its
  program's path and its signed-in folder, through its environment. Only Skalet's engine gets the owner's tools.
- **Cookies are kept by host name, not port.** Apps on one Skalet share a host, so keep sessions in HttpOnly cookies.
  Every front refuses state-changing requests from other origins.
- **The LAN is plain HTTP.** Space links are secrets: share them only with the people you invite, and close a space to
  revoke its link. Use Skalet on networks you trust. Behind Docker's port publishing every client looks local, so
  publish the ports only on a trusted network.

Report vulnerabilities privately through the repository's security advisories.

## Spaces

Spaces is Skalet's network layer, shared by every app, as a device's network card is: members, a leader, shared state
and authoritative rules, over WebSocket for pages, a local socket for an app's own service, and MCP for agents. Skalet
carries what apps send and never interprets it. Pages use `/.skalet/spaces.js`, whose solo space runs on the page
itself when no space is joined, so one build works alone and together; `/.skalet/net.js` adds the codecs,
interpolation and `sync()` for real-time apps on the binary lane. `examples/shared-notes` is the smallest app on it,
and `skills/spaces/` is what agents read to build on it, which the MCP door serves them too. An app that hosts
itself, outside a Skalet, gets the same Spaces from Skalet's binary run as a child: `skalet spaces --manifest
skalet.json`, behind its own listeners, with the same code it runs inside a Skalet.

## Harnesses

Claude Code and Codex are harnesses: the programs that run, schedule and control agents. Skalet has a driver for each.
It finds the program, shows whether you are signed in, and runs its sign-in, on this device or from another one, so
you sign in once for every app. It keeps one Claude Code config folder and one Codex home in your account folder, and
hands them to the apps that ask. It sets no policies, sandbox or limits on them: an app that wants those uses Celler.

## Licence

MIT, see [LICENSE](LICENSE).
