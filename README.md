# Skalet

Skalet is a host for web apps. It runs on a small box (a Raspberry Pi that can open its own Wi-Fi), on a laptop as a
desktop app, and later on phones. People open its main page in a browser and use the apps installed on it. The same
Skalet behaves the same on every device; only what the device allows differs.

Skalet itself is one Go binary with no dependencies beyond Go's standard library, so it runs on a Raspberry Pi Zero
2 W (512 MB) without Node. Node is needed only for apps that are Node services.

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

## Apps

An app is a folder or an npm-style `.tgz` with a `skalet.json` at its top: static files Skalet serves, or a service
Skalet starts (a Node entry, or native binaries for each platform). Each of its listeners has an audience:

- `owner`: reachable on this device only (loopback);
- `lan`: reachable by guests on the network.

Each listener gets a port, and so an origin, of its own, which keeps each app's storage apart. Skalet starts an app
when it is first opened, restarts it after a crash, and keeps a log for each. Updating an app keeps its data; removing
one moves its data aside unless you pass `--purge`. The manifest is described in
[docs/plan/manifest.md](docs/plan/manifest.md).

## Trust

- **Installing an app is installing software.** Its service runs as you, with access to your files. Skalet's
  boundaries protect you from web content and from guests, not from the code of the apps you install. Install apps
  you trust.
- **Only the owner installs**, updates, removes, starts and stops apps, and signs in to harnesses: through the
  launcher on this device's loopback address, or the `skalet` command.
- **Guests reach only the door** (the apps that have `lan` listeners, and joining a room by its code) and those apps'
  `lan` listeners. They never reach the launcher, an app's owner pages or the accounts page.
- **Pages never see harness sign-ins.** Only the service of an app whose manifest asks for a harness gets its
  program's path and its signed-in folder, through its environment.
- **Cookies are kept by host name, not port.** Apps on one Skalet share a host, so keep sessions in HttpOnly cookies.
  Every front refuses state-changing requests from other origins.
- **The LAN is plain HTTP.** Room links are secrets: share them only with the people you invite, and end a room to
  revoke its link. Use Skalet on networks you trust. Behind Docker's port publishing every client looks local, so
  publish the ports only on a trusted network.

Report vulnerabilities privately through the repository's security advisories.

## Rooms

Rooms is Skalet's network layer, shared by every app: presence, shared data and authoritative rules, over WebSocket
for pages, a local socket for an app's own service, and MCP for agents. Skalet carries what apps send and never
interprets it. Pages use `/.skalet/rooms.js`, which plays alone in a solo room when no room is joined, so one build
works single-player and multiplayer. See [skills/rooms/SKILL.md](skills/rooms/SKILL.md) and
[docs/plan/rooms.md](docs/plan/rooms.md).

## Harness accounts

Skalet finds Claude Code and Codex, shows whether you are signed in, and runs their sign-ins, so you sign in once for
every app. It keeps one Claude Code config folder and one Codex home in your account folder, and hands them to the
apps that ask. It sets no policies, sandbox or limits on them: an app that wants those uses
[celler](https://github.com/matapao/celler).

## Licence

MIT, see [LICENSE](LICENSE).
