// How a host uses @skalet/ui, in Node, end to end (examples.test.ts runs it):
// 1. An agent drives an A2UI surface over the session's MCP endpoint: it learns what the window draws, sends a form,
//    reads the person's action (which the window delivers, as A2UI's client-to-server message) and answers it.
// 2. A connector's MCP App, by the app's choice for that connector: the provider's own ('native'), one the app
//    registered with skalet/ui ({ registered }), or none ('off'). Either app is read, and answered, the same way.
// The window here is the host's code: in a browser it is @skalet/ui/renderer's mountSurface and connectAppFrames.
import { Client, StreamableHTTPClientTransport } from '@modelcontextprotocol/client';
import { BASIC_CATALOG, surfaceOf, uiForCall, uiRegistry, type UiChoices } from '../src/index.js';
import { appHtml, startUi, withRegisteredApps, type AppsProvider } from '../src/server/index.js';

/** The agent's side: an MCP client of the session's endpoint, calling its tools. */
async function agentOf(url: string, headers: Record<string, string>) {
  const client = new Client({ name: 'agent', version: '1' });
  await client.connect(new StreamableHTTPClientTransport(new URL(url), { requestInit: { headers } }));
  const call = async (name: string, args: Record<string, unknown> = {}) => {
    const r = (await client.callTool({ name, arguments: args })) as { content: { text: string }[]; isError?: boolean };
    if (r.isError) throw new Error(r.content[0]?.text);
    return JSON.parse(r.content[0]?.text ?? 'null') as Record<string, unknown>;
  };
  return { call, close: () => client.close() };
}

export async function drivingASurface(): Promise<{ catalogs: unknown; heard: unknown; greeting: unknown }> {
  const ui = await startUi(); // the window draws A2UI's basic catalog
  const session = ui.open({
    // the host passes each change to its window; here, the window clicks the button as the person would
    onSurface: ({ messages }) => {
      if (messages.some((m) => m.createSurface))
        session.deliver({
          version: 'v0.9',
          action: {
            name: 'greet',
            surfaceId: 'hello',
            sourceComponentId: 'go',
            timestamp: new Date(0).toISOString(),
            context: { name: 'Ada' },
          },
        });
    },
  });
  const agent = await agentOf(session.mcpServer.url, session.mcpServer.headers);
  try {
    const catalogs = await agent.call('a2ui_capabilities');
    await agent.call('a2ui_send', {
      messages: surfaceOf(
        'hello',
        BASIC_CATALOG,
        [
          { id: 'root', component: 'Column', children: ['greeting', 'go'] },
          { id: 'greeting', component: 'Text', text: { path: '/greeting' } },
          { id: 'go_label', component: 'Text', text: 'Greet' },
          {
            id: 'go',
            component: 'Button',
            child: 'go_label',
            action: { event: { name: 'greet', context: { name: 'Ada' } } },
          },
        ],
        { greeting: '' },
      ),
    });
    const heard = await agent.call('a2ui_read', { waitMs: 5000 });
    const name = (heard.messages as { action: { context: { name: string } } }[])[0]?.action.context.name;
    await agent.call('a2ui_send', {
      messages: [
        { version: 'v0.9', updateDataModel: { surfaceId: 'hello', path: '/greeting', value: `Hello, ${name}` } },
      ],
    });
    return { catalogs, heard, greeting: session.surfaces()[0]?.data?.greeting };
  } finally {
    await agent.close();
    await ui.close();
  }
}

export async function choosingAConnectorsApp(): Promise<Record<string, string>> {
  // the host's connection to a connector (core's gateway, or its own client): its tools, its resources, its calls
  const tracker: AppsProvider = {
    tools: () => [{ name: 'list_issues', _meta: { ui: { resourceUri: 'ui://tracker/issues' } } }],
    read: async (_connector, uri) => ({ contents: [{ uri, text: '<p>the tracker’s own list</p>' }] }),
    call: async () => ({ content: [{ type: 'text', text: '2 issues' }] }),
  };
  const registry = uiRegistry([
    {
      id: 'board',
      connector: 'tracker',
      kind: 'mcp-app',
      uri: 'ui://host/board',
      html: () => '<p>the app’s own board</p>',
    },
  ]);
  const connection = withRegisteredApps(tracker, registry);
  const shown: Record<string, string> = {};
  const choices: Record<string, UiChoices> = {
    native: {},
    registered: { tracker: { registered: 'board' } },
    off: { tracker: 'off' },
  };
  for (const [name, choice] of Object.entries(choices)) {
    const listedTool = (tracker.tools('tracker') as { name: string }[])[0];
    const ui = uiForCall({ connector: 'tracker', tool: 'list_issues', listedTool, choices: choice, registry });
    if (!ui) shown[name] = 'none';
    else if (ui.source === 'native') shown[name] = (await appHtml(connection, 'tracker', ui.uri)).html;
    else if (ui.ui.kind === 'mcp-app') shown[name] = (await appHtml(connection, 'tracker', ui.ui.uri)).html;
  }
  return shown;
}
