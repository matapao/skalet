---
name: skalet-core
description: Give an app's agents tools through Skalet's core, `@skalet/core` (`skalet/core`): a published graph of nodes over MCP, grants and delegation, and an approval inbox so nothing leaves without a person's yes. Use when an app on Skalet runs agents (Claude Code or Codex) that call the app's tools, delegate to one another, or send anything to a third party, or when wiring a run's runtime, sandbox and inference.
---

# Skalet's core: tools for an app's agents, with the person as the gate

`@skalet/core` is the gateway between an app's agents and everything they may do. The app publishes a graph of
**nodes**; an agent's runtime connects to its run's MCP server and sees only the tools its run may reach; anything that
moves data to a third party is prepared as a packet, frozen, shown to a person, and sent exactly as approved. The core
keeps its state in SQLite (`node:sqlite`) in the app's data folder. It runs inside the app's own service: the app, not
Skalet's binary, enforces what its agents may do. Add it beside the SDK: `@skalet/core` at a pinned version, imported as
`@skalet/core` or `skalet/core`.

## The graph

A graph is a list of nodes, each a `cell` or a `tool`. Publish it with `app.publish(nodes)`, which checks it and returns
its revision; a published revision never changes.

```js
const nodes = [
  { kind: 'cell', id: 'desk', title: 'Desk', profile: 'claude', context: ['You keep the owner\'s notes in order.'],
    exports: ['notes.read', 'mail.send', 'research'], pins: ['notes.read'] },
  { kind: 'tool', id: 'notes.read', target: { adapter: 'notes.read' },
    definition: { description: 'Read a note by its title.', annotations: { readOnlyHint: true },
      inputSchema: { type: 'object', properties: { title: { type: 'string' } }, required: ['title'] } } },
  { kind: 'tool', id: 'mail.send', target: { adapter: 'mail.send' },
    definition: { description: 'Send a mail.', inputSchema: { type: 'object', properties: {
      to: { type: 'string' }, subject: { type: 'string' }, body: { type: 'string' } }, required: ['to', 'body'] } } },
  { kind: 'cell', id: 'researcher', title: 'Researcher', profile: 'codex', context: ['Find facts.'], exports: [] },
  { kind: 'tool', id: 'research', target: { cell: 'researcher' },
    definition: { description: 'Ask the researcher.', inputSchema: { type: 'object', properties: {
      question: { type: 'string' } }, required: ['question'] } } },
];
```

- **A cell** is where an agent works. `profile` names the runtime that runs it (a cell without one only groups nodes).
  `context` is its instructions. `exports` are the nodes its run can reach; `pins` stay listed up front when a long
  list moves to search (`discover` and `invoke`).
- **A tool** is one MCP tool, named by its node id. Its `target` is an **adapter**, a capability of the host, or a
  **cell**: calling it delegates, starting a run of that cell, which answers in text (so it has no `outputSchema`).
- Cycles through exports or delegation are refused. Ids are `A–Z a–z 0–9 _ . -`, up to 128 characters.

## Adapters: what a tool does

An adapter is either a call, for what changes nothing outside, or a prepared write, for everything that leaves:

```js
const adapters = new Map([
  ['notes.read', { call: async (run, { title }) => ({ content: [{ type: 'text', text: await readNote(title) }] }) }],
  ['mail.send', {
    prepare: async (run, args) => mailPacket(args),          // the complete packet, nothing left to fill in
    verify: (run, write) => checkStillOurs(write),          // refuse a packet this adapter wouldn't make now
    send: async (run, write, key) => deliver(write, key),   // exactly the approved packet; key is its idempotency key
  }],
]);
```

A `prepare` makes the call wait in the **approval inbox** until a person decides: `app.human.inbox(owner)` lists what
waits, `review` shows a packet, `approve` sends it, `decline` refuses it, and `reconcile` settles a delivery whose answer
was lost. Show a packet to the person with `@skalet/core/preview` (`showApproval`, `showWrite`), browser code that marks
what a reviewer could otherwise not see: invisible characters, controls, look-alikes. Throw `NotSent` from `send` when a
request never reached the service: its run hears the `reason` you give, on one line. The core's own connectors cover two
common cases: `readMcp`, a read through one upstream MCP tool, and `postJson`, the approved JSON to one fixed https
address with the approval id as its Idempotency-Key. `createBroker` runs workspace tools (files) in a program of the
host's own.

## Runs, grants and delegation

```js
import { DatabaseSync } from 'node:sqlite';
import { createApp } from '@skalet/core';

const app = createApp({ database: new DatabaseSync(join(skalet.data, 'core.sqlite')), platform, adapters });
const revision = app.publish(nodes);
const result = await app.start({ owner: 'owner', revision, entry: 'desk', workspace: '/path/to/its/folder',
  input: 'Tidy this week\'s notes, then mail the summary to me.' });
```

A run starts at an entry cell. What it may reach is, on every listing and every call, the intersection of its grants,
the host's live policy (`platform.allowed(run, id)`), and its whole delegation chain: a delegated run never reaches more
than the run that started it. `app.grants(owner, runId)` says what a run may reach now; `app.end(owner, runId)` ends it
and every run it delegated. The `platform` starts the runtime for a run: see [runtime.md](runtime.md).

## What the core keeps, and the rules an app keeps with it

1. Nothing leaves without an approved, frozen packet, and a send uses exactly the bytes the person saw. A delivery is
   recorded as sent before anything checks its answer, and a crash never sends it again.
2. Approval states move only forward, by compare-and-set. Every call is checked against the run's grants, the live
   policy and the whole delegation chain.
3. The agent sees only the core's own error messages, never raw host, adapter or database errors; a `NotSent` reason
   passes as written, on one line.
4. An agent's commands reach no network, write only in the run's folder (their scratch in `.core/` inside it) and never
   the agents' own settings, and read nothing of the person's home, the host's data, the environment or the system's
   temporary folders. Each agent's own sandbox settings say so.
5. The core keeps only what it must: a sent packet as approved; of what never went, its state and hashes; an answer
   until its run has heard it, then its hash; a run's output as its hash.

So an app gives the core complete packets (never one a person would have to imagine), keeps its own credentials in its
private folder (`skaletApp().private`) and out of packets, logs and errors, and lets every outbound action go through an
adapter's `prepare`.
