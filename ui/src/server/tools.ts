// The tools a session's agent drives its window with: A2UI, exactly as A2UI v0.9 defines its messages. A2UI defines
// no way of its own to travel over MCP, so these are plain MCP tools whose arguments and results are A2UI's messages:
// the window's capabilities (client capabilities), the agent's messages to it (server-to-client), what it holds now,
// and what the person did and what it could not draw (client-to-server). Nothing of a view, a card or a layout.
import { McpServer } from '@modelcontextprotocol/server';
import { z } from 'zod';
import { A2UI_VERSION } from '../catalog-id.js';
import { MAX_SEND_MESSAGES, MAX_WAIT_MS } from './limits.js';
import type { SurfaceSession } from './session.js';

/** What the agent is told of the window when it connects. */
const INSTRUCTIONS = `You can show the person UI with A2UI (${A2UI_VERSION}), and hear what they do in it. a2ui_capabilities says which catalogs this window draws. a2ui_send takes A2UI server-to-client messages exactly as A2UI defines them (createSurface, updateComponents, updateDataModel, deleteSurface), checked whole: none applies if one is wrong. a2ui_read gives the person's actions and the window's errors, as A2UI client-to-server messages. a2ui_surfaces gives what the window holds now. The surfaces, their data and what happens next are yours: there is nothing else.`;

const READS = { readOnlyHint: true, openWorldHint: false } as const;
const text = (t: string, isError = false) => ({
  content: [{ type: 'text' as const, text: t }],
  ...(isError ? { isError } : {}),
});

/** The MCP server for one session: a new one for each request, as the handler asks, over the session's own state. */
export function serverFor(
  session: SurfaceSession,
  capabilities: () => Record<string, unknown>,
  hostPaths: readonly string[] = [],
): McpServer {
  // The places the host fills itself, said to the agent: bind to them and read them, never write them.
  const kept = hostPaths.length
    ? ` The host fills these places of the data model itself: ${hostPaths.join(', ')}. Bind your components to them to show what is there; an updateDataModel at, inside or holding one is refused.`
    : '';
  const server = new McpServer({ name: 'ui', version: '0.3.2' }, { instructions: INSTRUCTIONS + kept });
  server.registerTool(
    'a2ui_capabilities',
    {
      description:
        "What this window draws, as A2UI's client capabilities: the ids of the catalogs it has (supportedCatalogIds), and their definitions where the host gives them (inlineCatalogs).",
      inputSchema: z.strictObject({}),
      annotations: READS,
    },
    () => text(JSON.stringify(capabilities())),
  );
  server.registerTool(
    'a2ui_send',
    {
      description: `Send the window A2UI ${A2UI_VERSION} server-to-client messages, in order, exactly as A2UI defines them: createSurface (a catalog the window draws), updateComponents, updateDataModel, deleteSurface. Checked whole against A2UI's schema and the window: if one is wrong, none applies, and the result says which and why. Returns the surfaces there are after them.${kept}`,
      inputSchema: z.strictObject({
        messages: z.array(z.record(z.string(), z.unknown())).min(1).max(MAX_SEND_MESSAGES),
      }),
      annotations: { readOnlyHint: false, destructiveHint: false, idempotentHint: false, openWorldHint: false },
    },
    ({ messages }) => {
      const sent = session.send(messages);
      return sent.ok
        ? text(JSON.stringify({ surfaces: sent.value }))
        : text(`Not sent; nothing applied:\n${sent.errors.join('\n')}`, true);
    },
  );
  server.registerTool(
    'a2ui_read',
    {
      description: `The window's messages since your last read, oldest first, as A2UI client-to-server messages: the person's actions (action: name, surfaceId, sourceComponentId, timestamp, context) and what the window could not draw (error). waitMs: how long to wait for the first when there is none yet (at most ${MAX_WAIT_MS}). dropped: how many went unread past the window's limit.`,
      inputSchema: z.strictObject({ waitMs: z.number().int().min(0).max(MAX_WAIT_MS).optional() }),
      annotations: READS,
    },
    async ({ waitMs }) => text(JSON.stringify(await session.read(waitMs ?? 0))),
  );
  server.registerTool(
    'a2ui_surfaces',
    {
      description:
        'What the window holds now: the A2UI messages that make each of your surfaces from nothing (its creation, its components and its data model).',
      inputSchema: z.strictObject({}),
      annotations: READS,
    },
    () => text(JSON.stringify({ messages: session.snapshot() })),
  );
  return server;
}
