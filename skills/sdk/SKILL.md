---
name: skalet-sdk
description: Build an app for Skalet with its SDK, `skalet`. Use when writing or changing an app that Skalet installs and runs (its skalet.json, its service, its pages), when a service reads what Skalet gives it (listeners, folders, runtimes, inference, Spaces, who a request is for), or when the same app should also run on its own as a standalone web app, a website or an Electron app.
---

# Building an app with Skalet's SDK

An app on Skalet is a web app: pages, and optionally a service of its own. Skalet installs it from a folder or a
`.tgz`, starts its service, puts a front of its own before each of its listeners, and opens it in skalet.app, the
desktop app. Guests on the network reach the listeners meant for them in a browser. The app's own code never binds a
public port and never decides who a request is for: Skalet's front does, and tells it.

`skalet` (the SDK, `sdk/`) is what an app's service reads that from. Skalet's core and UI come with it as `skalet/core`
and `skalet/ui`; read the `skalet-core` and `skalet-ui` skills for them. They are the SDK's **optional peers**: an app
adds `@skalet/core` and `@skalet/ui` beside `skalet`, at its own pinned versions, only when it uses them.

## The manifest

Every app has a `skalet.json` at its root. The smallest:

```json
{
  "$schema": "https://skalet.app/schemas/app.v0.json",
  "manifest": "app.v0",
  "id": "notes",
  "name": "Notes",
  "version": "0.1.0",
  "description": "Notes for this computer's owner, and a read-only page for guests.",
  "requires": { "skalet": ">=0.1.0" },
  "run": { "service": [{ "node": { "entry": "server.mjs", "engine": ">=24.11.0" } }] },
  "listeners": { "main": { "audience": "owner", "health": "/health" }, "guests": { "audience": "lan" } }
}
```

Every field, and what Skalet refuses, is in [manifest.md](manifest.md). A static app needs no service:
`"run": { "static": { "root": "web" } }`.

An app may also publish, for agents and clients, its tools, its skills and the formats of its Spaces payloads:

```json
{
  "tools": { "listener": "main", "path": "/.tools", "list": [
    { "name": "add_note", "description": "Add a note.", "input": "tools/add_note.json" },
    { "name": "list_notes", "description": "The notes.", "input": "tools/list_notes.json",
      "annotations": { "readOnlyHint": true, "idempotentHint": true } } ] },
  "skills": ["skills/notes"],
  "spaces": { "formats": { "note": "formats/note.json" } }
}
```

A tool is a function: its name, what it does, its input's JSON Schema (a file in the package) and MCP's hints. The app
writes no MCP. Skalet calls the function on its service, `POST /.tools/<name>`, with input already held to its schema,
its proxy token and who calls (`x-skalet-origin`, `owner-agent` for the owner's agents); no front passes a request to
that path on. Skalet offers the tools to the owner's agents as `<app>__<tool>` in `skalet mcp`, once the owner turns
them on in skalet.app (off by default). Names Skalet keeps for the core and the person are refused (`approve`, `send`,
`commit`, `hand_over`): what changes something is the person's act in the app, never a tool. The SDK answers the calls:

```js
import { appTools, skaletApp, ToolRefusal } from 'skalet';

const app = skaletApp();
const tools = appTools(app, {
  add_note: ({ text }, { origin }) => ({ added: notes.push({ text, by: origin }) }),
  list_notes: () => ({ notes }),
}); // each declared tool needs its function; a ToolRefusal's message reaches the agent, any other error doesn't
createServer(async (request, response) => {
  if (await tools.handle(request, response)) return; // the tools, for Skalet alone
  // … the app's own requests
}).listen(app.listen('main').port, app.listen('main').host);
```

Skalet serves each skill file as `skalet://apps/<app>/skills/<skill>/<file>` and each format at
`/.skalet/spaces/formats/<name>.json`, each app's under its own name. Spaces still never reads a payload: the formats are
for the app's pages and agents. `examples/tools-hello` publishes all three.

## The service: `skaletApp()`

```js
import { createServer } from 'node:http';
import { endWithSkalet, skaletApp } from 'skalet';

const app = skaletApp(); // what Skalet gave this service; it throws NotInSkalet when none started it
endWithSkalet(); // end when the Skalet that started this does (its stdin closes)

for (const listener of ['main', 'guests']) {
  const { host, port } = app.listen(listener);
  createServer((request, response) => {
    if (request.url === '/health') return response.end('ok');
    const audience = app.audience(request.headers); // 'owner', 'lan', or undefined: not through Skalet's front
    if (!audience) return void response.writeHead(403).end();
    response.end(audience === 'owner' ? 'Your notes' : 'Notes, read only');
  }).listen(port, host);
}
```

What `skaletApp()` gives, inside a Skalet:

- `id`, `version`, `skalet` (Skalet's version), `inSkalet` (true), `platform` (`darwin/arm64`), `memoryMB`.
- `dir`: the app's installed files. `data`: its data folder, kept across updates and put aside when it is removed.
  `private`: its folder for credentials, in the person's account folder (0700). Never write credentials anywhere else.
- `listen(name)`: where the service listens for a listener of the manifest; `url(name)`: the address people open it
  at, its front's origin. Each listener keeps its port for good: a port is an origin, with its storage.
- `audience(headers)`: who a request through the front is for, checked against Skalet's token in constant time. A
  request without it did not come through Skalet: refuse it.
- `runtime('claude-code' | 'codex')`: the runtime's folder (its sign-in) and program, when the manifest asks for it.
- `inference(runtime)`: the models the owner allowed that runtime (below).
- `spaces`: Skalet's local socket, which every app's service gets: for `status` below, and for its spaces when the
  manifest asks for Spaces (the `skalet-spaces` skill).
- `status({ busy, needs })`: says how the app is now, which the launcher shows as the dot on its box. `needs`, what
  waits for the person (a question, an approval), shows first, blue ("Needs you"); then `busy`, its work in progress,
  amber and breathing ("Working"); else green ("Running"). Each is a count from 0 to 1000; what it leaves out is 0.

## Saying how the app is

Report whenever it changes; the SDK keeps one connection to Skalet's local socket and opens it again quietly while
something is still reported (Skalet takes back what an app said once the connection that said it ends, or the app
stops). Where the app runs on its own, `status` does nothing.

```js
app.status({ busy: 1 }); // a run started: Working
app.status({ busy: 0, needs: 1 }); // it asks the person something: Needs you
app.status({}); // nothing working, nothing waiting: Running
```

An app on the core reports its runs under way as `busy`, and the approvals and questions waiting in its inbox as
`needs`, each time one starts, ends, arrives or is answered.

## Runtimes and their sign-in

An app that runs agents asks for runtimes: `"runtimes": ["claude-code", "codex"]`. Skalet then hands its service each
runtime's folder (`CLAUDE_CONFIG_DIR`, `CODEX_HOME`) and program. **A runtime signs in only with its own login, by the
person, in skalet.app** (Settings, Runtimes): an app never signs a runtime in, never asks for a key or a token for it,
and never copies its sign-in. Run agents through the core's runtime (`skalet/core/runtime`), which runs each in its own
sandbox and refuses when that sandbox can't start.

## Inference: the models a runtime may use

The owner adds inference endpoints in skalet.app (Settings, Inference): any server that speaks Anthropic Messages
(`/v1/messages`) or OpenAI Responses (`/v1/responses`), such as Ollama, llama.cpp's `llama-server`, vLLM, LM Studio or a
company's gateway. For each app and each runtime it asks for, the owner allows some of their models and may set a
default. Skalet maps one way: **Claude Code uses Messages endpoints, Codex uses Responses endpoints**; a server that
only speaks Chat Completions serves neither. Claude Code on a model that isn't Claude is labelled "Not supported by
Anthropic", and still runs. With nothing chosen, each runtime keeps its own default: Claude through Claude Code's own
sign-in, OpenAI through Codex's.

Skalet gives the choice to the app's service as `SKALET_INFERENCE`, JSON by runtime id, and each endpoint's key, when it
has one, in a variable of its own, `SKALET_INFERENCE_KEY_<ID>`:

```json
{ "codex": { "provider": "3f9c0a1b2d", "name": "Ollama here", "url": "http://127.0.0.1:11434", "model": "gpt-oss:20b",
  "contextTokens": 65536, "supported": true,
  "allowed": [{ "provider": "3f9c0a1b2d", "name": "Ollama here", "url": "http://127.0.0.1:11434",
    "model": "gpt-oss:20b", "contextTokens": 65536, "supported": true }] } }
```

A runtime's entry holds its default's fields, when it has one, and `allowed`; an entry with a key names it in
`keyVariable`. Read it with `app.inference('codex')`: `{ default?, allowed[] }` of `{ provider, name, url, model,
contextTokens?, supported, key? }`, each key read from its variable. Hand it to the core's runtime as its `inference`
(`new AgentRuntime(codexAgent, host, { inference: app.inference('codex') })`): a node of the app's graph picks one of
`allowed` for its run, and the core applies it through the runtime's own documented settings. A key is a credential:
only the runtime's own client gets it, never a page, a log or the data folder.

## Running on its own

Skalet is an app's default host, never its only one. The same app runs as a standalone web app, a website's server or
an Electron app, its `skalet.json` unread. Give `skaletApp` what Skalet would have:

```js
const app = skaletApp(process.env, {
  id: 'notes', version: '0.1.0', data: './data', private: './private',
  listeners: { main: { host: '127.0.0.1', port: 8080, url: 'http://127.0.0.1:8080' } },
});
```

Inside a Skalet, Skalet's values win over these. On its own, `inSkalet` is false, `skalet` is undefined, and
`audience()` never names anyone: there is no front, so the app decides itself who a request is from. It may also pass
`runtimes`, `inference` and `spaces` (a socket of its own `skalet spaces`). Write the service against `skaletApp()` from
the start, and it runs both ways.

## Making and installing

- `skalet dev <folder>`: installs the app from its folder, starts it, and installs it again whenever a file changes,
  its data kept, until Ctrl-C. Use it while building.
- `skalet install <folder|.tgz>` installs it, or updates it to a newer version (`--force`: any version);
  `skalet remove <id>` puts its data aside (`--purge`: removes it too); `skalet logs <id>` shows its log.
- `skalet spaces --manifest skalet.json`: Spaces for an app that hosts itself, behind its own listeners.
- `skalet mcp`: Skalet's own MCP server over stdio, for an agent that installs, starts and checks apps on a Skalet,
  locally or over SSH (`ssh you@box skalet mcp`).

A package holds regular files and folders only, with clean relative names; an install that fails leaves nothing.
