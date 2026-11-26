# Rooms: the protocol draft (`rooms.v1`)

Part of [the plan](../plan.md). Draft for review.

## 1. What it is

Rooms is Skalet's network card. Every app on the device uses the same one. What flows through it is the app's own:
Skalet carries it, addressed and within limits, and never reads it. Using it needs no inference on the device, and
Celler knows nothing about it.

| On a device's network | In Rooms |
| --- | --- |
| the network card and its driver | the kernel, shared by every app |
| a socket | a seat's connection to a room |
| addresses and ports | the room's id; a seat (`n` on the binary lane); `all`, `host`, `rules` |
| link layers | transports: WebSocket, the local socket, MCP, Skalet to Skalet |
| frame formats | encodings: JSON-RPC 2.0, the binary lane |
| the application's protocol | the app's payloads, and its rules plug-in |
| a firewall's limits | caps on sizes, rates and counts |
| loopback | the solo room in the page |

Skalet doesn't decide what an app becomes, or how well it performs. An app picks its level:

1. **Presence.** Who is here (seats: connected, away, the host), and messages between them (`room.send`, the binary
   lane). No rules.
2. **Shared data.** `shared-state-v1`: each player owns one JSON value, and everyone sees all of them. A CRDT later.
3. **Authoritative rules.** The app's own rules check every action against the seat that sent it, and own the state.
   They run in the app's service over the local socket, or are built into Skalet by contribution. Or one player's page
   runs them as the host, over the binary lane, as zirbel-net's `play()` does.

## 2. Kernel and plug-ins

The kernel does rooms; seats, joining and resuming; secret links, tickets and codes; the host role; order (sequence
and ack); snapshots and resync; fan-out; caps. It parses envelopes only, JSON-RPC's and the binary lane's header.
Payloads pass as they came, tagged with the seat that sent them.

Plug-ins, each behind a small Go interface in `internal/rooms`:
- **Rules** interpret actions and own state (§8).
- **Encodings** turn a connection's bytes into the kernel's messages and back (`json`, `bin`).
- **Transports** carry a seat's connection (`ws`, `local`, `mcp`; `peer` later).
- **Sync strategies** decide how state reaches seats after the first snapshot (`snapshot`, `delta`; a CRDT later).

```go
// What every transport gives the kernel: one seat's connection, whatever carries it.
type Conn interface {
    Send(m Out)                    // never blocks: it queues, or drops what may be dropped
    Close(code int, reason string)
    Buffered() int                 // bytes queued, so a slow reader can be dropped
}
```

## 3. Concepts

- **Room.** Belongs to one app. Opened by the app's service, by an owner page, or by a guest page where the app allows
  it. It has:
  - an id (12 hex);
  - rules, or none, and their config (bounded JSON);
  - the listener it was opened for: its fronts may join it, and so may the app's owner fronts, which only the device
    reaches;
  - seats (players and spectators, within the app's limits);
  - a grace and an idle limit;
  - an invite, and optionally a code.
- **Seat.** It has:
  - `id`, a UUID, for JSON and MCP; `n` (1–253) for the binary lane;
  - `name` (1–24 characters);
  - `role`: `player` acts, `spectator` watches; `kind`: `person` or `agent`;
  - connected or away, a resume token, and its `ack`.
- **Credentials.** All are secrets, compared in constant time:
  - an **invite**, in a room's link; it lasts 4 hours by default;
  - a **ticket**, one-time: 30 s from a link, 5 min from a code or the app;
  - a seat's **resume** token, valid while the seat is held;
  - an **agent grant** (§10).
- **Link.** `<listener URL><join path>#skalet.room=<room>&skalet.invite=<invite>`, in the fragment so no server logs
  it. The door hands out the same with `skalet.ticket`. Closing the room revokes it.
- **Code.** Four characters, without 0, O, 1 or I. A guest types it on the door, or in the app. Wrong codes are
  limited per address: 10 a minute, as in Zirbel.
- **Host role** (`host.v1`). The first player holds it. When the host leaves, or has been away 2.5 s, the lowest
  connected seat takes it.
- **Grace.** A dropped seat is held for the room's grace. Zirbel uses 90 s for its JSON rooms and 15 s for net games.
  While away, a seat misses unreliable binary messages. Reliable ones queue up to 256 KiB; past that, the seat leaves.
- **Order.**
  - A seat's actions carry `seq`, rising. One at or below the seat's `ack` is stale, and `ack` comes back in
    `room.state`.
  - Messages from one connection reach the others in the order sent, across both lanes. Unreliable ones may be
    dropped, never reordered.
- **Snapshots.** A full state on join and on resync. After that, full states or deltas, as the rules choose and the
  client agreed.
- **End.** A room closes when:
  - its owner or app closes it;
  - it reaches its idle limit with nobody connected;
  - its invite has expired with nobody in it;
  - its app updates, or stops and its rules can't restore (§8).

## 4. WebSocket

- **Path.** `/.skalet/rooms` on the app's own front, so a page connects to its own origin (`connect-src 'self'`).
- **Subprotocols** (`Sec-WebSocket-Protocol`):
  - `skalet.rooms.v1.json`: JSON-RPC 2.0 in text frames. A binary frame closes the connection with 1003.
  - `skalet.rooms.v1.bin`: the same, plus the binary lane in binary frames.

  The client lists both, in order. Skalet picks the first it speaks, and refuses with 400 when it speaks none. `v1`
  is the major version; everything else is negotiated in the hello.
- **Origin.** The front's own. `null`, an opaque-origin sandboxed frame such as Zirbel's games, only for a connection
  that then presents a credential. Any other origin, another app's included, is refused with 403.
- **Compression.** Per-message compression is never offered or accepted.
- **Timing.** The hello must come within 5 s, and at most 32 connections per front may be waiting on theirs. A ping
  goes every 30 s, and a missed pong drops the connection.
- **Limits.** Those of the room and the app (§13). A slow reader past its queue is closed with 1008.

| Close code | When |
| --- | --- |
| 1000 | left, or closed normally |
| 1001 | Skalet is stopping |
| 1003 | a binary frame on `skalet.rooms.v1.json` |
| 1007 | invalid JSON or UTF-8 |
| 1008 | policy: rate, protocol, slow reader, no hello in time |
| 1009 | a message over its limit |
| 4001 | the seat connected again elsewhere (as Zirbel's) |
| 4002 | the room closed |
| 4003 | the credential expired |

## 5. JSON-RPC 2.0

The hello and its feature negotiation:

```json
{"jsonrpc":"2.0","id":1,"method":"room.hello","params":{
  "protocol":1, "room":"3f9a0c21b7d4",
  "credential":{"invite":"…","name":"Kari","role":"player"},
  "features":["host.v1","bin.v1","time.v1","state.delta.v1"],
  "client":{"name":"skalet-rooms","version":"0.1.0"},
  "expect":{"rules":"shared-state-v1"}}}

{"jsonrpc":"2.0","id":1,"result":{
  "protocol":1, "features":["seats.v1","state.v1","host.v1","bin.v1","time.v1"],
  "seat":{"id":"6c1e…","n":2,"name":"Kari","role":"player","kind":"person"},
  "resume":"…", "ack":0, "host":1, "rules":{"id":"shared-state-v1"},
  "limits":{"jsonBytes":16384,"binaryBytes":1048576,"messagesPerSecond":60},
  "time":1764158400000}}
```

`credential` is one of `{resume}`, `{ticket}` or `{invite, name, role}`.

Skalet turns on the features it has among those asked for, plus `seats.v1` and `state.v1`, which are always on. A
client uses only what the result lists, and Skalet ignores names it doesn't know. So a contribution adds a feature
without breaking older clients. A full `room.state` follows the result.

From a client:

| Method | Kind | Params | Result, or what follows |
| --- | --- | --- | --- |
| `room.hello` | request, first | above | above |
| `room.act` | notification | `seq`, `action` (any JSON) | to the rules: `ack` in the next `room.state`, or `room.rejected` |
| `room.send` | notification | `to` (`"all"`, `"host"` or a seat's `n`), `channel` (0–255), `data` | `room.message` to them, tagged with the sender |
| `room.resync` | request | none | `{tick, ack, seats, state}` |
| `room.time` | request | `t`, the client's clock | `{t, time}` (`time.v1`) |
| `room.leave` | request | none | `null`, then close 1000 |

From Skalet, all notifications:

| Method | Params |
| --- | --- |
| `room.state` | `{tick, ack, seats, state}` in full, or `{tick, ack, delta}` with `state.delta.v1` |
| `room.seats` | `{seats: [{id, n, name, role, kind, connected, away}]}`, on any change |
| `room.host` | `{host}`: a seat's `n` (`host.v1`) |
| `room.message` | `{from, channel, data}`: `from` is a seat's `n`, or `"rules"` |
| `room.rejected` | `{seq, code, message}`; `code` is `invalid-action`, `stale-action`, `forbidden` or `unavailable` |
| `room.closed` | `{reason, message}`; `reason` is `closed`, `idle`, `expired`, `app-stopped` or `app-updated`; then close 4002 |

Errors on requests are JSON-RPC's own (`-32700`, `-32600`, `-32601`, `-32602`), and Skalet's:

| Code | Name |
| --- | --- |
| `-32010` | protocol |
| `-32011` | expired |
| `-32012` | full |
| `-32013` | forbidden |
| `-32014` | closed |
| `-32015` | rate |
| `-32016` | unavailable |

Each comes with `data: {code}`, the name as a word. Before a seat is held, any error ends the connection.

| Feature | Means |
| --- | --- |
| `seats.v1`, `state.v1` | seats, and full states (always on) |
| `state.delta.v1` | deltas after the first full state, when the rules send them |
| `bin.v1` | the binary lane (only on `skalet.rooms.v1.bin`) |
| `host.v1` | the host role |
| `time.v1` | `room.time` |
| `peer.v1` | reserved: Skalet to Skalet (§11) |
| `sync.*` | reserved: sync strategies, such as a CRDT |

## 6. The binary lane

This is zirbel-net's frame without its system messages, which are now JSON-RPC.

```
frame    = kind:u8 (0)  message+
message  = channel:u8  peer:u8  lenflags:varint  payload[len]
lenflags = len * 2 + (unreliable ? 1 : 0)              varint: unsigned LEB128
peer     to Skalet:   0 everyone else · 255 the host · 254 the rules · 1–253 a seat
         from Skalet: the sender's seat · 254 the rules · 0 Skalet
```

- Skalet reads the header and routes by it, never reading the payload.
- It rewrites `peer` to the sender, and sends a seat's messages as one frame per flush, reliable ones first, as
  Zirbel's relay does.
- An unreliable message for a seat that is away, or whose backlog is over 16 KiB, is dropped.
- A payload over the room's `binaryBytes` (at most 1 MiB) closes the connection with 1009.
- `@skalet/net` keeps channels 0–15 for `play()` and gives games 16 and up, as zirbel-net does today.

## 7. From Zirbel's two protocols

| Zirbel | Rooms v1 |
| --- | --- |
| `hello {version, credential, releaseId}` | `room.hello`. `releaseId` becomes `expect.rules`, and rooms close when their app updates |
| `welcome {seat, resume, ack}` | `room.hello`'s result |
| `action {sequence, action}` | `room.act {seq, action}` |
| `resync`, `leave` | `room.resync`, `room.leave` |
| `snapshot {tick, ack, seats, state}` | `room.state`, with `room.seats` apart |
| `error {code, message}`, `closed` | JSON-RPC errors, `room.rejected`, `room.closed` |
| `POST /rooms/reserve`, `GET /rooms/info` | a hello with an invite; `GET /.skalet/rooms/<id>` with a credential |
| v2 `HELLO`, `WELCOME` | `room.hello` and its result |
| v2 `JOIN`, `LEAVE`, `AWAY`, `BACK` | `room.seats` |
| v2 `HOST` | `room.host` |
| v2 `PING`, `PONG` | `room.time` |
| v2 `ERROR` | errors and `room.closed` |
| v2 `REVISION` | the app's own message, from its service through `room.send` |
| v2 app messages to `ALL`, `HOST` or a seat | the binary lane, unchanged |

## 8. Rules in three places

One interface, taken from Zirbel's simulations (`add`, `remove`, `suspend`, `apply`, `tick`, `snapshot`), with three
changes:
- `Back`, so rules can tell when a seat returns;
- an outcome from `Act` that can say "publish now", where Zirbel's kernel names tessellate;
- optional deltas.

**Built into Skalet**, in Go:

```go
type Rules interface {
    Join(seat Seat)                                 // a player took a seat; spectators never reach rules
    Leave(seat string)                              // it left for good
    Away(seat string)                               // its connection dropped; the seat is held
    Back(seat string)                               // it came back
    Act(seat string, action json.RawMessage) Outcome
    Tick(dt time.Duration) (changed bool)
    Snapshot() json.RawMessage
}
type Outcome struct { Reject *Rejection; PublishNow bool }
type Deltas interface { Delta(since uint64) (json.RawMessage, bool) } // optional
type Factory func(room RoomInfo, config json.RawMessage) (Rules, error)
```

The kernel calls a room's rules one call at a time, with the room's lock held. A factory registers under its id.

`shared-state-v1` is Zirbel's `sharedState`:
- Each player's value is bounded JSON: depth 8, 256 values, strings of 2,048 and keys of 128 UTF-16 units.
- The compact value fits in `config.stateChars`: 4,096 UTF-16 units by default, at most 65,536.
- The state is one object keyed by seat, in join order, keeping each sender's key order.
- It publishes on the next tick.

**In an app's service**, over the local socket (§9), the same calls as JSON-RPC:

| Rules | Skalet → app | App → Skalet |
| --- | --- | --- |
| a room opens with these rules | `rules.create {room, rules, config, restore?}`, a request | its result, or an error that refuses the room |
| `Join`, `Leave`, `Away`, `Back` | `rules.join`, `rules.leave`, `rules.away`, `rules.back` with `{room, seat}` | none |
| `Act` | `rules.act {room, seat, seq, action}` | `room.reject {room, seat, seq, code, message}` to refuse; `room.publish` when the state changed |
| `Tick` | `rules.tick {room, dt}`, only if it asked for ticks | `room.publish` |
| `Snapshot` | `rules.snapshot {room}`, a request, rare: Skalet keeps the last state published | `{state}` |
| deltas | none | `room.publish {room, delta}` |
| the room ends | `rules.dispose {room}` | none |

If the app's rules connection goes, those rooms refuse actions as `unavailable` and keep their seats. When the app is
back, Skalet calls `rules.create` again, with `restore` set to the last state published. Rules that can't restore
refuse it, and the room closes as `app-stopped`.

**Mapped to MCP** (§10), for an agent holding a seat. An agent is a seat like any other, of kind `agent`, and rules see
its actions as they see anyone's.

| Rules | The agent |
| --- | --- |
| `Join` | `room_join` |
| `Act`, and its refusal | `room_act`: its result, or an `isError` result with the refusal |
| `Snapshot`, published states | `room://<id>/state`, at most once per `agentIntervalMs` (at least 1 s), and in each tool's result |
| `Away`, `Back`, `Leave` | its MCP session ends or comes back; `room_leave`, or the grant expires |
| `Tick` | never: agents get no ticks |

## 9. The local socket, for app services

- `SKALET_ROOMS` is a Unix socket (0600, in the account folder's `run/`), or `tcp:127.0.0.1:<port>` on Windows.
- It carries newline-delimited JSON-RPC 2.0, at most 1 MiB a line.
- The first line is `app.hello {token: SKALET_ROOMS_TOKEN, protocol: 1, features}`. The token and the socket name the
  app, and the app reaches only its own rooms.

| App → Skalet | Does |
| --- | --- |
| `rules.provide {ids, tickMs?}` | this connection serves these rules (ids from `rooms.rules` in its manifest) |
| `room.open {rules, config, listener, seats, grace?, code?, binary?}` | opens a room; result `{room, link, code?}` |
| `room.close {room}`, `room.list {}`, `room.info {room}` | |
| `room.ticket {room, name, role}` | a one-time ticket, for the app's own lobby |
| `room.grant {room, role, name, ttl}` | an agent's seat: `{url, headers}` for its MCP server (§10) |
| `room.revoke {grant}` | ends that agent's seat |
| `room.publish`, `room.reject`, `room.send` | from its rules: a state, a refusal, a message as `"rules"` |
| `app.status {busy}` | work in progress, which the desktop shell asks about before quitting |
| `harness.request {name}` | asks the owner to install or sign in a harness (plan §7, if agreed) |

From Skalet come the `rules.*` calls of §8, and `room.closed {room, reason}`.

## 10. The MCP door, for agents

The app that runs an agent decides whether it gets a seat; nothing else does:
1. It asks Skalet for a grant (`room.grant`): one room, a role, a name, an expiry.
2. It gives the agent's run that MCP server:
   `{name: "skalet-rooms", transport: "http", url: "http://127.0.0.1:4100/.skalet/mcp", headers: {authorization: "Bearer <grant>"}}`.
   The secret goes in a header, never in the URL, which Codex gets on its command line.
3. Celler, when the app uses it, passes the server to the harness as it is.

The door is MCP's Streamable HTTP, on the launcher's loopback port.

| | Name | Does |
| --- | --- | --- |
| tool | `room_join {name?}` | takes the grant's seat; returns the seat, seats, rules and state |
| tool | `room_act {action}` | an action from that seat; returns `ack` and the state, or `isError` with the refusal |
| tool | `room_leave {}` | leaves; the grant is spent |
| tool | `room_state {}` | the state and seats now |
| tool | `room_wait {since, timeoutMs?}` | waits up to 25 s for a state newer than tick `since`, and returns it, or the same tick when none came |
| resource | `room://<id>/state` | read: the state and seats. Subscribe: `notifications/resources/updated`, at most once per `agentIntervalMs` |
| resources | `skalet://guides/rooms`, `…/levels`, `…/sdk`, `…/plugins` | the Rooms skill's text (step 6), readable with any grant |

`initialize`'s instructions say which room, rules and role the grant holds. Throttling is Skalet's: an agent never
gets every tick. Claude Code and Codex may not act on resource updates, so `room_state` and `room_wait` give an agent
the same through tools (plan question 11).

## 11. Skalet to Skalet: designed now, built later

A Skalet whose players can't reach the hosting one, for example on its own Wi-Fi, relays for them:
- It opens one WebSocket to the host's front with `skalet.rooms.v1.bin` and `peer.v1`, and carries its local seats over
  it, each with its own `room.hello` and credential.
- The hosting Skalet stays the authority, and the relay never interprets anything.
- The hello's `credential` takes new kinds and its `features` new names. So TLS and authentication across the internet
  can come without a new protocol version.

## 12. The browser SDK and `@skalet/net`

`/.skalet/rooms.js` on every front, and later the npm package `@skalet/rooms` for apps hosted elsewhere:

```js
import { rooms } from '/.skalet/rooms.js';
const room = await rooms.join();                 // the link in location.hash, or a solo room when there is none
room.seat; room.seats; room.state;
room.on('state', draw); room.on('seats', list); room.on('message', (from, channel, data) => {});
room.act({ type: 'move', x: 1, y: 0 });          // to the rules
room.send('all', 3, { cursor: [10, 20] });       // to the others, no rules
room.binary?.stream('host', 16, bytes);          // the binary lane, when negotiated
room.leave();

const shared = await rooms.open({ rules: 'shared-state-v1', listener: 'guests', seats: { players: 8 } }); // owner pages
shared.link;                                     // the secret link to hand out
```

- **Solo.** With no link, `join()` gives a room in the page: one seat, the host, no network. Rooms without rules, and
  `shared-state-v1`, run there in TypeScript, as Zirbel's `sharedState`, and the contract tests hold it to the kernel.
  For rules in an app's service, `join({ solo: 'device' })` opens a one-seat room on the device's Skalet, as Zirbel's
  playtests do. The same build plays alone and together.
- **Frames.** A page that runs content in a sandboxed frame keeps the connection and its credentials itself
  (`rooms.bridge(frame)`). The frame gets a room without secrets, over a MessageChannel. This is how Zirbel's player and
  `game-sdk.ts` work, and zirbel-net's `bridge.ts`.
- **`@skalet/net`** (`/.skalet/net.js`) is zirbel-net, moved: `play()` and its modes (snapshot, predict, actions,
  events, lockstep), channels, codecs, the network simulator and the overlay. It is unchanged above its connection,
  which speaks `skalet.rooms.v1.bin` instead of protocol v2.

## 13. Limits

The app declares its own ceilings in `skalet.json` (`rooms.limits`), and opens each room within them. Skalet's caps
bound everything.

| Limit | Skalet's cap | What Zirbel declares |
| --- | --- | --- |
| players in a room | 64 | 16 for net games; it opens shared-state rooms with 4, tessellate with 2 |
| spectators in a room | 16 | 4 |
| a JSON message in | 64 KiB | 16 KiB |
| a binary message | 1 MiB | 1 MiB |
| messages a second, per connection | 240 | 60 |
| a `shared-state-v1` value per seat | 65,536 UTF-16 units | 4,096 |
| open rooms, per app and on the device | 32 and 64 | 24 |
| seat grace | 5 s to 10 min | 90 s; net games 15 s |
| invite lifetime, idle room | 24 h each | 4 h, 20 min |
| agent updates | at least 1 s apart | none yet |
| queued for one connection: JSON, binary, an away seat | 256 KB, 8 MiB, 256 KiB | Zirbel's values |
| queued on the whole device | 64 MiB; 16 MiB with less than 1 GB of memory | none yet |
| connections in their hello, per front | 32 | 32 |

A declaration over a cap is refused at install, so an app learns early.

## 14. Safety

Zirbel's rules, kept:
- **Room links are secrets.** Invites live in URL fragments, are compared in constant time and expire. Closing a room
  revokes them.
- **Every action is checked against the seat that sent it.** The kernel tags every message with its sender, and no
  client can claim another seat or `"rules"`.
- **Every message is limited** in size and rate, and so is every queue.
- **A room belongs to one app.** Other apps' origins are refused, and the local socket reaches only the app's own
  rooms. Guests reach a room only through the lan listener it was opened for.
- **An agent gets a seat only through a grant** from the app that runs it.
- **No credential travels in a URL's path or query.**

## 15. Not now, but not blocked

| Later | Where it plugs in |
| --- | --- |
| WebTransport, WebRTC data channels | transports, and the hello's features |
| a CRDT sync strategy | `sync.*` features, and a sync plug-in beside the rules |
| rules as WebAssembly inside Skalet | needs a runtime, which conflicts with "standard library only". Until then, rules run out of process over the local socket |
| rooms across the internet | `peer.v1`, new kinds of credential, TLS on the fronts |

## 16. Contract tests

Scenarios are data, in `test/scenarios/*.json`: steps such as "a joins with an invite", "b sends three actions",
"a expects this state". Two runners read the same files:
- **A Go runner** drives the kernel over every transport: the JSON lane, the binary lane, the local socket (an app's
  rules) and MCP (an agent).
- **A TypeScript runner** drives the built `skalet` from Node's own WebSocket. It also drives the SDK's in-page solo
  room, for the scenarios marked `solo`.

The scenarios come from Zirbel's tests:
- joining, the hello's result and the first state; resuming within the grace, and expiry after it;
- full rooms, and spectators that can't act;
- stale and invalid actions, with a resync;
- size and rate caps; leaving; closing;
- shared-state bounds and key order;
- relay routing to all, to the host and to one seat; the host role handed over;
- away seats: unreliable messages dropped, reliable ones delivered on return;
- rules restored after the app restarts;
- an agent's grant reaching one room only.

## 17. Adding to it (for CONTRIBUTING.md, step 6)

| To add | Where | Requires |
| --- | --- | --- |
| rules | `internal/rooms/rules/<id>/`, registered in the registry | a version in its id (`-v1`), unit tests, at least one scenario, bounded config and state |
| an encoding | `internal/rooms/encoding/<name>/` | a subprotocol `skalet.rooms.v1.<name>`; the kernel's messages both ways; every scenario passes over it |
| a transport | `internal/rooms/transport/<name>/` | a `Conn` per seat, its own caps; every scenario passes over it |
