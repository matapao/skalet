# Rules in the app's own service

An app whose spaces need rules of their own (a game that must not trust its players, a document with an owner) runs
them in its service, in any language, over Skalet's local socket. Skalet asks the rules what each action does; the
rules publish the state, and refuse what isn't allowed.

## Connecting

The service gets two variables when its manifest has a `spaces` block:

- `SKALET_SPACES`: the socket's address, `unix:/path` (or `tcp:127.0.0.1:port` on Windows);
- `SKALET_SPACES_TOKEN`: the app's own token.

The socket speaks JSON-RPC 2.0, one message per line. The first line is the hello:

```json
{"jsonrpc":"2.0","id":1,"method":"app.hello","params":{"token":"<SKALET_SPACES_TOKEN>","protocol":1}}
```

Then the service says which rules it provides, each one named in its manifest's `spaces.rules`, and how often it wants
a tick (optional):

```json
{"jsonrpc":"2.0","id":2,"method":"rules.provide","params":{"ids":["tiles-v1"],"tickMs":100}}
```

## What Skalet sends the rules

- `rules.create` (a request): `{space, rules, config, restore?}` when a space with these rules opens, `restore` being
  the last state the rules published, when the app's service started again. Answer `{}` to take the space, or an
  error to refuse it (a config the rules don't accept).
- `rules.join` `{space, member}`, with the member as `{id, n, name, kind}`: a participant came in (observers never
  reach the rules). `rules.leave`, `rules.away` and `rules.back` `{space, member}`, with the member's id: an away
  member may come back; one that left is gone.
- `rules.dispose` `{space}`: the space closed; forget it.
- `rules.act` `{space, member, seq, action}`: a member's action, any JSON the page sent with `space.act()`. The member
  id is Skalet's: never trust what an action says about who sent it.
- `rules.tick` `{space, dt}`: the time passing, in milliseconds, at the rate asked for.

## What the rules send Skalet

- `space.publish` `{space, state}`: the whole state now, any JSON. Every member gets it, and each one's actions up to
  now count as taken.
- `space.reject` `{space, member, seq, code, message}`: an action refused. `code` is `invalid-action`,
  `stale-action`, `forbidden` or `unavailable`; the message is shown to the member.
- `space.send` `{space, to, channel, data}`: a message from the rules to `"all"`, `"leader"` or a member's number.

## Spaces from the service

The service may open and run spaces itself, as a page may:

- `space.open` `{rules, listener, members?, code?, binary?, config?, graceSeconds?}`: returns `{space, link, code?}`.
  `code` is `true` for a code Skalet picks, or the code itself: four of `23456789ABCDEFGHJKLMNPQRSTUVWXYZ`, which only
  the service may choose. An app with codes of its own (rooms that aren't spaces) picks every code from one set, and
  none collide; a code another space has is refused as `taken`. `graceSeconds` (5 to 600, within the manifest's) is
  how long a dropped member's place is held.
- `space.list`, `space.info` `{space}`, `space.close` `{space}`: its own spaces only.
- `space.member` `{space, proof}`: the member a page's proof names (`space.proof()` on its own connection): `{member}`
  with its id, number, name, role and kind, once; a used or expired proof is refused as `expired`. A page proves who
  it is this way: never trust a member id a page sends.
- `space.ticket` `{space, name, role, ttl?}`: a single-use link for one member. With `{space, member}` instead, a
  single-use link that hands that member's own place over to another page or device: the same member, number, role
  and state; its old page is told it was replaced (4001), and can't take it back. Hand over only a member a proof
  named; a page hands its own place over itself with `space.handover()`.
- `space.grant` `{space, name, role, ttl?}`: a place for an agent, through the MCP door; `space.revoke` `{grant}`.

## Bounds

Bound everything: the config, each action and the state. The state goes to every member on every publish, within the
space's JSON limit. Rules that keep a large world send what changed as messages and publish a small state.
