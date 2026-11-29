// An independent browser consumer of the packed SDK, type-checked strictly and run in Chromium (test-package.mjs).
//
// From 0.2 to 0.3, what a host changes: @skalet/ui is protocol support alone, and draws nothing of its own.
// - Gone: the shell, the workspace, views, cards and their kinds, blocks, pages, templates, records, reminders,
//   operations, checkpoints, the layout server, the terminal and browser panes, the Playwright driver, ui's own A2UI
//   catalog and theme, and the readers of office files. The app owns its data model, its flow and its look.
// - A2UI: mountSurface (renderer) draws an agent's A2UI v0.9 messages with A2UI's own Lit renderer, the basic catalog
//   after the host's own catalogs, and gives back A2UI's client-to-server messages (actions, errors). startUi (server)
//   serves the agent four tools: a2ui_capabilities, a2ui_send, a2ui_read and a2ui_surfaces; open takes onSurface and
//   onClientMessage, and a session's deliver takes what the window sends back.
// - MCP Apps: connectAppFrames bridges the frames a host makes itself (data-app-frame, data-app-resource); fromApp
//   answers an app's messages for a call (AppCall), over the host's AppsProvider; appHtml reads its HTML.
// - The choice for each connector: uiForCall, by the app's choices ('native', 'off', { registered }) and the
//   registry of the UIs it ships (uiRegistry); withRegisteredApps serves the registered MCP Apps as connectors' own.
import { BASIC_CATALOG, checkClientMessage, uiForCall, uiRegistry, type A2uiClientMessage } from '@skalet/ui';
import { connectAppFrames, mountSurface } from '@skalet/ui/renderer';
import { DynamicStringSchema } from '@a2ui/web_core/v0_9';

export async function check() {
  for (const factory of [mountSurface, connectAppFrames, uiForCall]) {
    if (typeof factory !== 'function') throw new Error('A public SDK entry point is missing');
  }
  const said: A2uiClientMessage[] = [];
  const surfaces = mountSurface(document.body, { onMessage: (message) => said.push(message) });
  const errors = surfaces.apply([
    { version: 'v0.9', createSurface: { surfaceId: 'hello', catalogId: BASIC_CATALOG } },
    {
      version: 'v0.9',
      updateComponents: { surfaceId: 'hello', components: [{ id: 'root', component: 'Text', text: 'Hi' }] },
    },
  ]);
  await customElements.whenDefined('a2ui-surface');
  const mounted = errors.length === 0 && document.querySelector('a2ui-surface[data-surface-id="hello"]') !== null;
  const refused = surfaces.apply([
    {
      version: 'v0.9',
      updateComponents: { surfaceId: 'nothing', components: [{ id: 'root', component: 'Text', text: 'x' }] },
    },
  ]);
  const errorsBack =
    refused.length > 0 && said.length === refused.length && said.every((m) => checkClientMessage(m).ok);
  surfaces.destroy();

  // A host extending the shared catalog uses the same parser as the renderer: its bounded arrays stop at their bound.
  let visited = 0;
  const schema = DynamicStringSchema.transform((value) => {
    visited++;
    return value;
  })
    .array()
    .max(1);
  const valid = schema.safeParse(['item']).success;
  const overLimit = (await schema.safeParseAsync(['one', 'two'])).success;

  const choice = uiForCall({
    connector: 'tracker',
    tool: 'list',
    listedTool: { name: 'list', _meta: { ui: { resourceUri: 'ui://tracker/list' } } },
    choices: {},
    registry: uiRegistry([]),
  });
  return { mounted, errorsBack, valid, overLimit, visited, native: choice?.source };
}
