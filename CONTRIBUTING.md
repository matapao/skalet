# Contributing to Skalet

Thank you for helping. Read [AGENTS.md](AGENTS.md) first: its commands, layout and rules apply to people and agents
alike. The design is in [docs/plan.md](docs/plan.md), and the Rooms protocol in
[docs/plan/rooms.md](docs/plan/rooms.md).

## Before you open a pull request

- `pnpm test`, `pnpm check`, `pnpm lint`, `pnpm check:go` and `pnpm check:security` pass.
- A change in behaviour comes with a test. Where two implementations must agree, add or extend a contract test.
- No new Go module dependency: Skalet's core is the standard library only.
- A new npm dependency is pinned exactly and has been out for a week.

## Extending Rooms

Rooms is a small kernel with plug-in points. It carries what apps send and never interprets it, so most additions are
plug-ins, not kernel changes. Each kind below has a home, a registry entry and the tests it must pass. The Rooms
scenarios in `test/scenarios/` are the shared bar: every encoding and transport passes all of them.

### A rules plug-in

Rules interpret a room's actions and own its state (presence and shared data need none; authoritative games do).

1. Make `internal/rooms/rules/<name>/`, a package with a `Factory` that returns a `rules.Rules`. Its id carries its
   version (`tiles-v1`); a change that breaks a client is a new id.
2. Register it in `internal/rooms/rules/registry.go`.
3. Bound everything: its config, each action and its state, as `sharedstate` bounds JSON. A rule never trusts what a
   seat says it is: the kernel tells it which seat sent each action.
4. Add unit tests beside it and at least one scenario in `test/scenarios/`.

Rules can also live in an app's own service, in any language, over the local socket (`rules.provide`). That needs no
change to Skalet at all.

### An encoding

An encoding turns a connection's bytes into the kernel's messages and back.

1. Make `internal/rooms/encoding/<name>/`.
2. Name its WebSocket subprotocol `skalet.rooms.v1.<name>`, and register it with the WebSocket transport.
3. Every scenario passes over it.

### A transport

A transport carries one seat's connection: WebSocket, the local socket and MCP today; WebTransport or WebRTC later.

1. Make `internal/rooms/transport/<name>/`, which gives the kernel a `rooms.Conn` per seat.
2. Give it its own caps: connections, message sizes, queues.
3. Every scenario passes over it.

### A feature

New behaviour a client may ask for is a feature named in the hello (`name.v1`). Skalet turns it on only when asked,
and a client uses only what the hello's result lists, so older clients never see it. Add it to the feature table in
`docs/plan/rooms.md` and to `schemas/`.
