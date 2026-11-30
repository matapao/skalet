---
name: skalet-ui
description: Let an app's agents drive its UI through standard protocols with Skalet's UI, `@skalet/ui` (`skalet/ui`): A2UI surfaces an agent writes over MCP, MCP Apps a connector ships for its tools, and the app's choice for each connector of its provider's own app or one it registered. Use when an app on Skalet shows what its agents produce or ask, hosts a connector's MCP App, or lets an agent build a form or view for the person.
---

# Skalet's UI: protocols for agents that drive an app's UI

`@skalet/ui` is protocol support only: **A2UI** (v0.9), **MCP Apps** and an **MCP** endpoint, as their specifications
define them. It draws nothing of its own: no shell, views, cards or theme. The app owns its data model, its flow and its
look; the agent drives the window in a standard way, and the person's actions come back to it. Add it beside the SDK,
`@skalet/ui` at a pinned version, imported as `@skalet/ui` or `skalet/ui`. It has three entries:

- `@skalet/ui`: browser-safe, shared. The A2UI message stream and its checks, MCP Apps' metadata and frame policy, the
  JSON-RPC checks, and the per-connector choice.
- `@skalet/ui/server`: Node (the app's service or an Electron main process). The MCP endpoint and the host's side of MCP
  Apps.
- `@skalet/ui/renderer`: the window. `mountSurface` and `connectAppFrames`.

## A2UI: surfaces an agent writes

```js
import { startUi } from '@skalet/ui/server';

const ui = await startUi(); // one MCP endpoint on loopback, a token per session
const session = ui.open({
  onSurface: ({ messages }) => window.send(messages),   // pass each change to the window
});
// Give the agent's runtime session.mcpServer (an MCP server over HTTP, with its headers), then:
window.onAction = (message) => session.deliver(message); // the person's action, A2UI's client-to-server message
```

The agent gets four tools: `a2ui_capabilities` (the catalogs the window draws), `a2ui_send` (A2UI messages for its
surfaces, checked against A2UI's own schemas and bounded first), `a2ui_read` (what the person did, waiting a bounded
while) and `a2ui_surfaces` (the surfaces as they are). The window draws them with A2UI's own Lit renderer:

```js
import { mountSurface } from '@skalet/ui/renderer';

const surfaces = mountSurface(element, { onMessage: (message) => sendToService(message) }); // actions, and errors
surfaces.apply(messagesFromService); // A2UI's basic catalog, after any catalogs of the host's own (options.catalogs)
```

The host sends too, with the same checks, all or none: `session.send(messages)` for data it fills from its own records,
and `session.send(saved, { notify: false })` to restore surfaces the window already has. Each change tells `onSurface`
who sent it (`from: 'agent' | 'host'`). `startUi({ hostPaths: ['/results'] })` keeps places of the data model for the
host: the agent's components bind to them and read them, and an `a2ui_send` that writes at, inside or holding one is
refused. The agent points at `/results/r3`, never retypes it. Every path is a JSON Pointer read once, for the check and
the write alike: a list item only by its plain index (`0`, `12`, never `01` or `1.0`), no empty segment, and nothing
through `__proto__`, `constructor` or `prototype`. A session holds a bounded number of components and characters across
its surfaces (`MAX_SESSION_COMPONENTS`, `MAX_SESSION_CHARS`); a send past them is refused whole.

The basic catalog covers rows, columns, text, buttons, fields and lists; a host that wants its own components registers
a catalog the A2UI way, built with the `html` and `css` the renderer exports. Every surface is bounded
(`withinSurfaceLimits`) before A2UI parses it.

## MCP Apps: the UI a connector ships for its tools

A connector's tool may name a UI of its own (`_meta.ui.resourceUri`, a `ui://` resource of `text/html;profile=mcp-app`).
The host shows it in a sandboxed frame of its own making, and answers its messages over the host's own connection to
that connector:

- `connectAppFrames` (renderer): the display's bridge for each frame marked `data-app-frame`. It answers what is the
  display's own (`ui/initialize`, the frame's size, its display mode) and passes the rest to the host.
- `fromApp` (server): the app's requests, answered as the protocol asks. `tools/call` goes to its own server through the
  host, after the host's own ask. `ui/update-model-context` keeps text only. `ui/message` and `ui/open-link` reach only
  the host's hooks. `resources/read` reads only its own server's `ui://` resources.
- `appHtml` reads its HTML; `appCsp` makes its frame's policy from the domains it declares.

## Which UI a connector's calls show

For each connector the app chooses, and keeps the choice with its own settings (`@skalet/ui` stores nothing):

```js
import { uiForCall, uiRegistry } from '@skalet/ui';
import { withRegisteredApps } from '@skalet/ui/server';

const registry = uiRegistry([
  { id: 'board', connector: 'tracker', kind: 'mcp-app', uri: 'ui://notes/board', html: () => boardHtml },
]);
const shown = uiForCall({ connector: 'tracker', tool: 'list_issues', listedTool, choices, registry });
// choices.tracker: 'native' (the default)  → { source: 'native', uri }: the provider's own app
//                  { registered: 'board' } → { source: 'registered', ui }: the app's own
//                  'off'                   → undefined: none
const provider = withRegisteredApps(connections, registry); // serves a registered app as a connector's own
```

A registered UI is an MCP App the app ships (its HTML at a `ui://` address of its own) or an A2UI surface made from the
call (`kind: 'a2ui'`, its catalogs and a function from the call and result to A2UI messages). An id that names no UI,
or a UI registered for another connector, throws rather than showing a different UI; `choicesProblems` lists what is
wrong with a whole set of choices.

## What stays the app's

The UI keeps Node built-ins and Electron out of its browser entries, and runs its MCP provider in the app's service or
main process. The host owns the runtime, credentials, model, execution policy, device permissions and cancellation; the
app owns what its surfaces mean, what its data is and how its window looks. Words that steer an agent belong in the
app's own tool and catalog descriptions.
