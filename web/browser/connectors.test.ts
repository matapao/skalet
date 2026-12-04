import assert from '../testing/assert.ts';
import test from '../testing/runner.ts';
import { connectorClient, type ConnectionQuestion } from './connectors.ts';

const question: ConnectionQuestion = {
  method: 'elicitation/create',
  params: { message: 'Send it?', requestedSchema: { type: 'object', properties: { sure: { type: 'boolean' } } } },
};

test('a call whose server asks comes back with the question, and goes again with the answer and the state', async (t) => {
  const bodies: Record<string, unknown>[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    assert.equal(url, '/.skalet/host/connectors');
    bodies.push(JSON.parse(init.body as string) as Record<string, unknown>);
    if (bodies.length === 1)
      return Response.json({ resultType: 'input_required', inputRequests: { elicitation: question }, requestState: 'STATE' });
    return Response.json({ content: [{ type: 'text', text: 'sent' }] });
  });
  const asked: ConnectionQuestion[] = [];
  const connectors = connectorClient('/.skalet/host/connectors');
  const result = await connectors.call('gw___mail__send', { to: 'a' }, undefined, 'rev', async (q) => {
    asked.push(q);
    return { action: 'accept', content: { sure: true } };
  });
  assert.deepEqual(result.content, [{ type: 'text', text: 'sent' }]);
  assert.deepEqual(asked, [question]);
  assert.deepEqual(bodies, [
    { name: 'gw___mail__send', arguments: { to: 'a' }, revision: 'rev', ask: true },
    {
      name: 'gw___mail__send',
      arguments: { to: 'a' },
      revision: 'rev',
      requestState: 'STATE',
      inputResponses: { elicitation: { action: 'accept', content: { sure: true } } },
    },
  ]);
  bodies.length = 0;
  await connectors.call('gw___mail__send', {});
  assert.equal('ask' in (bodies[0] ?? {}), false);
});

test('a page lists, reads and gets a connection’s resources and prompts by its id', async (t) => {
  const sent: { url: string; body?: unknown }[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit = {}) => {
    sent.push({ url, ...(init.body ? { body: JSON.parse(init.body as string) as unknown } : {}) });
    assert.equal(init.redirect, 'error');
    if (url.includes('?endpoint=')) return Response.json({ id: 'records', revision: 'rev', tools: [] });
    if (url.includes('/resources?'))
      return Response.json({ resources: [{ name: 'Today', uri: 'records://today' }], resourceTemplates: [] });
    if (url.includes('/prompts?')) return Response.json({ prompts: [{ name: 'summarize' }] });
    if (url.endsWith('/read') && (JSON.parse(init.body as string) as { uri: string }).uri === 'records://missing')
      return Response.json(
        { error: 'The connection’s server answered with an error: Resource not found', providerError: { code: -32602, message: 'Resource not found' } },
        { status: 502 },
      );
    if (url.endsWith('/read')) return Response.json({ contents: [{ uri: 'records://today', text: 'hello' }] });
    if (url.endsWith('/prompt') && (JSON.parse(init.body as string) as { name: string }).name === 'summarize')
      return Response.json({ messages: [] });
    return new Response(null, { status: 409 });
  });
  const connectors = connectorClient('/.skalet/host/connectors');
  assert.equal((await connectors.resolve('https://records.example/mcp', 'http')).id, 'records');
  assert.equal((await connectors.resources('records', { revision: 'rev' })).resources[0]?.uri, 'records://today');
  assert.deepEqual(await connectors.prompts('records'), [{ name: 'summarize' }]);
  assert.deepEqual((await connectors.read('records', 'records://today')).contents, [{ uri: 'records://today', text: 'hello' }]);
  await assert.rejects(connectors.read('records', 'records://missing'), (error: Error & { providerError?: { code: number } }) => {
    assert.equal(error.providerError?.code, -32602);
    assert.match(error.message, /Resource not found/);
    return true;
  });
  assert.deepEqual((await connectors.prompt('records', 'summarize', { topic: 'rain' }, { revision: 'rev' })).messages, []);
  await assert.rejects(connectors.prompt('records', 'gone'), (error: Error & { delivery?: string }) => error.delivery === 'not-sent');
  assert.deepEqual(sent, [
    { url: '/.skalet/host/connectors?endpoint=https%3A%2F%2Frecords.example%2Fmcp&kind=http' },
    { url: '/.skalet/host/connectors/resources?connection=records&revision=rev' },
    { url: '/.skalet/host/connectors/prompts?connection=records' },
    { url: '/.skalet/host/connectors/read', body: { connection: 'records', uri: 'records://today' } },
    { url: '/.skalet/host/connectors/read', body: { connection: 'records', uri: 'records://missing' } },
    { url: '/.skalet/host/connectors/prompt', body: { connection: 'records', name: 'summarize', revision: 'rev', arguments: { topic: 'rain' } } },
    { url: '/.skalet/host/connectors/prompt', body: { connection: 'records', name: 'gone' } },
  ]);
});
