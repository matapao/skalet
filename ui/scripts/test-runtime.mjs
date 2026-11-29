// Run the public provider on the consumer's Node, including versions older than our build tools.
import assert from 'node:assert/strict';
import test from 'node:test';
import { BASIC_CATALOG, surfaceOf } from '@skalet/ui';
import { startUi } from '@skalet/ui/server';
import { Client, StreamableHTTPClientTransport } from '@modelcontextprotocol/client';

test("an agent sends a surface over MCP, and reads the person's action back", async (t) => {
  const provider = await startUi({ mcpTokenIn: 'header' });
  const client = new Client({ name: 'runtime-check', version: '1' });
  t.after(async () => {
    try {
      await client.close();
    } finally {
      await provider.close();
    }
  });
  const changes = [];
  const session = provider.open({ onSurface: (change) => changes.push(change) });
  await client.connect(
    new StreamableHTTPClientTransport(new URL(session.mcpServer.url), {
      requestInit: { headers: session.mcpServer.headers },
    }),
  );
  const sent = await client.callTool({
    name: 'a2ui_send',
    arguments: { messages: surfaceOf('hello', BASIC_CATALOG, [{ id: 'root', component: 'Text', text: 'Hi' }]) },
  });
  assert.ok(!sent.isError, JSON.stringify(sent.content));
  assert.deepEqual(
    changes.at(-1)?.surfaces.map((s) => s.surfaceId),
    ['hello'],
  );
  const action = {
    version: 'v0.9',
    action: {
      name: 'ok',
      surfaceId: 'hello',
      sourceComponentId: 'root',
      timestamp: new Date(0).toISOString(),
      context: {},
    },
  };
  assert.equal(session.deliver(action), undefined);
  const read = await client.callTool({ name: 'a2ui_read', arguments: {} });
  assert.deepEqual(JSON.parse(read.content[0].text), { messages: [action], dropped: 0 });
});
