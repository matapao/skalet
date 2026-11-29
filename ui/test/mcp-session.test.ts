// A session's MCP endpoint, as an agent's runtime reaches it: A2UI alone. What the agent sends is checked whole against
// A2UI's schema and the window (its catalogs, a surface made once), applied to the session's surfaces and passed to the
// host; what the window sends back is kept for the agent, which reads it, waiting for it if it asks to. The endpoint
// checks its Host, a browser's Origin and the session's token before anything, and a session's token is revoked when it
// closes. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import { Server } from 'node:net';
import { vi } from 'vitest';
import { startUi, type SurfaceChange } from '../src/server/index.js';
import { BASIC_CATALOG, surfaceOf } from '../src/catalog-id.js';
import { MAX_QUEUED, MAX_SURFACES } from '../src/server/limits.js';
import { getRaw, mcpClient } from './helpers.js';
import { heldOf, stockProcessor } from './stock-a2ui.js';

const hello = (id: string, text = 'Hello') => surfaceOf(id, BASIC_CATALOG, [{ id: 'root', component: 'Text', text }]);
const action = (surfaceId: string, name = 'press') => ({
  version: 'v0.9',
  action: { name, surfaceId, sourceComponentId: 'root', timestamp: '2026-11-29T12:00:00.000Z', context: { n: 1 } },
});

test('an agent learns what the window draws, sends it a surface and changes it, and the host is passed each change exactly', async () => {
  const ui = await startUi();
  const changes: SurfaceChange[] = [];
  const session = ui.open({ onSurface: (c) => changes.push(c) });
  const { mcp, json, call } = await mcpClient(session.mcpServer.url);
  try {
    assert.deepEqual((await mcp.listTools()).tools.map((t) => t.name).sort(), [
      'a2ui_capabilities',
      'a2ui_read',
      'a2ui_send',
      'a2ui_surfaces',
    ]);
    assert.match(mcp.getInstructions() ?? '', /A2UI \(v0\.9\)/);
    assert.deepEqual(await json('a2ui_capabilities', {}), { 'v0.9': { supportedCatalogIds: [BASIC_CATALOG] } });
    assert.deepEqual(await json('a2ui_send', { messages: hello('greeting') }), { surfaces: ['greeting'] });
    const update = { version: 'v0.9', updateDataModel: { surfaceId: 'greeting', path: '/name', value: 'Ada' } };
    assert.deepEqual(await json('a2ui_send', { messages: [update] }), { surfaces: ['greeting'] });
    assert.deepEqual(changes[0]?.messages, hello('greeting'));
    assert.deepEqual(changes[1]?.messages, [update]);
    assert.deepEqual(changes[1]?.surfaces[0]?.data, { name: 'Ada' });
    // what the window holds now, as messages that make it from nothing, which a strict A2UI processor takes
    const { messages } = (await json('a2ui_surfaces', {})) as { messages: Record<string, unknown>[] };
    assert.deepEqual(messages, session.snapshot());
    const processor = stockProcessor([]);
    processor.processMessages(structuredClone(messages) as Parameters<typeof processor.processMessages>[0]);
    assert.deepEqual(heldOf(processor, 'greeting')?.data, { name: 'Ada' });
    const gone = await call('a2ui_send', { messages: [{ version: 'v0.9', deleteSurface: { surfaceId: 'greeting' } }] });
    assert.deepEqual(JSON.parse(gone.text), { surfaces: [] });
    assert.deepEqual(changes[2]?.gone, ['greeting']);
    assert.deepEqual(session.surfaces(), []);
  } finally {
    await mcp.close();
    await ui.close();
  }
});

test('a send that A2UI or the window would refuse applies nothing, and says which message and why', async () => {
  const ui = await startUi({
    catalogIds: [BASIC_CATALOG, 'urn:host:cards'],
    inlineCatalogs: [{ catalogId: 'urn:host:cards' }],
  });
  const changes: SurfaceChange[] = [];
  const session = ui.open({ onSurface: (c) => changes.push(c) });
  const { call, json } = await mcpClient(session.mcpServer.url);
  try {
    assert.deepEqual(await json('a2ui_capabilities', {}), {
      'v0.9': {
        supportedCatalogIds: [BASIC_CATALOG, 'urn:host:cards'],
        inlineCatalogs: [{ catalogId: 'urn:host:cards' }],
      },
    });
    const refused = async (messages: unknown[], why: RegExp) => {
      const r = await call('a2ui_send', { messages });
      assert.equal(r.ok, false, JSON.stringify(messages).slice(0, 80));
      assert.match(r.text, /^Not sent; nothing applied:\n/);
      assert.match(r.text, why);
    };
    await refused([{ version: 'v0.9', createSurface: { surfaceId: 'x' } }], /^\/0/m); // A2UI's own schema
    await refused([{ version: 'v1.0', deleteSurface: { surfaceId: 'x' } }], /^\/0/m);
    await refused(
      surfaceOf('x', 'urn:other', [{ id: 'root', component: 'Text', text: 'x' }]),
      /the window draws no catalog urn:other/,
    );
    await refused(
      [{ version: 'v0.9', updateDataModel: { surfaceId: 'nothing', path: '/', value: {} } }],
      /no surface nothing; create it first/,
    );
    await refused([...hello('twice'), ...hello('twice')], /\/2: the surface twice exists/);
    // the first of two messages is good, the second is not: neither applies
    await refused(
      [...hello('half'), { version: 'v0.9', deleteSurface: { surfaceId: 'other' } }],
      /\/2: no surface other/,
    );
    assert.deepEqual(session.surfaces(), []);
    assert.equal(changes.length, 0);
    assert.deepEqual(
      await json('a2ui_send', { messages: surfaceOf('cards', 'urn:host:cards', [{ id: 'root', component: 'Deal' }]) }),
      {
        surfaces: ['cards'],
      },
    );
    const many = Array.from({ length: MAX_SURFACES }, (_, i) => hello(`s${i}`)).flat();
    await refused(many, new RegExp(`at most ${MAX_SURFACES} surfaces`));
  } finally {
    await ui.close();
  }
});

test("the person's actions and the window's errors wait for the agent's read; a read waits for the first when asked to", async () => {
  const ui = await startUi();
  const told: unknown[] = [];
  const session = ui.open({ onClientMessage: (m) => told.push(m) });
  const { json } = await mcpClient(session.mcpServer.url);
  try {
    await json('a2ui_send', { messages: hello('form') });
    assert.deepEqual(await json('a2ui_read', {}), { messages: [], dropped: 0 });
    assert.equal(session.deliver(action('form')), undefined);
    const error = {
      version: 'v0.9',
      error: { code: 'VALIDATION_FAILED', surfaceId: 'form', path: '/components/0', message: 'no' },
    };
    assert.equal(session.deliver(error), undefined);
    assert.deepEqual(told, [action('form'), error], 'the host hears each as it comes');
    assert.deepEqual(await json('a2ui_read', {}), { messages: [action('form'), error], dropped: 0 });
    // a read that waits: it returns once the window sends something, not when its wait is over
    const reading = session.read(20_000);
    assert.equal(session.deliver(action('form', 'later')), undefined);
    assert.deepEqual(await reading, { messages: [action('form', 'later')], dropped: 0 });
    session.deliver(action('form', 'by mcp'));
    assert.deepEqual(await json('a2ui_read', { waitMs: 20_000 }), { messages: [action('form', 'by mcp')], dropped: 0 });
    // what A2UI refuses, or an action from a surface the agent never made, is not kept
    assert.match(session.deliver({ version: 'v0.9', action: { name: 'x' } }) ?? '', /Invalid input/);
    assert.equal(session.deliver(action('elsewhere')), 'no surface elsewhere in this session');
    assert.match(
      session.deliver({
        version: 'v0.9',
        action: { ...action('form').action, context: { big: 'x'.repeat(70_000) } },
      }) ?? '',
      /exceeds the limits/,
    );
    // past the queue's limit the oldest go, and are counted
    for (let i = 0; i < MAX_QUEUED + 3; i++) session.deliver(action('form', `a${i}`));
    const read = (await session.read()) as { messages: { action?: { name: string } }[]; dropped: number };
    assert.equal(read.messages.length, MAX_QUEUED);
    assert.equal(read.dropped, 3);
    assert.equal(read.messages[0]?.action?.name, 'a3');
  } finally {
    await ui.close();
  }
});

test('the endpoint checks its host, a browser origin and the session token before dispatch; a closed session is gone', async () => {
  const ui = await startUi();
  try {
    const session = ui.open();
    const { origin, pathname, port } = new URL(session.mcpServer.url);
    assert.equal(port, String(ui.port));
    assert.equal(await getRaw(origin, pathname, { host: `other.example:${port}` }), 403);
    assert.equal(await getRaw(origin, pathname, { origin: 'https://other.example' }), 403);
    assert.equal(await getRaw(origin, pathname, { origin: 'null' }), 403);
    assert.equal(await getRaw(origin, '//invalid'), 400);
    assert.equal(await getRaw(origin, pathname + '/extra'), 404);
    assert.equal(await getRaw(origin, `/mcp/${'0'.repeat(32)}`), 404);
    for (const requestInit of [undefined, { headers: { origin } }]) {
      const { mcp } = await mcpClient(session.mcpServer.url, requestInit);
      assert.ok((await mcp.listTools()).tools.length > 0);
      await mcp.close();
    }
    session.close();
    session.close(); // closing twice is closing once
    assert.equal(await getRaw(origin, pathname), 404);
    assert.equal(session.deliver(action('x')), 'this session has closed');
  } finally {
    await ui.close();
  }
  await ui.close(); // and the provider's close is one close
  assert.throws(() => ui.open(), /has closed/);
});

test('a session can carry its token as Authorization: Bearer, out of the URL; the path form keeps working', async () => {
  const ui = await startUi({ mcpTokenIn: 'header' });
  try {
    const session = ui.open();
    const { url, headers } = session.mcpServer;
    assert.match(url, /\/mcp$/);
    const token = /^Bearer ([a-f0-9]{32})$/.exec(headers.Authorization ?? '')?.[1];
    assert.ok(token);
    const { origin } = new URL(url);
    assert.equal(await getRaw(origin, '/mcp'), 404);
    assert.equal(await getRaw(origin, '/mcp', { authorization: `Bearer ${'0'.repeat(32)}` }), 404);
    for (const [at, init] of [
      [url, { headers }],
      [`${url}/${token}`, undefined],
    ] as const) {
      const { mcp } = await mcpClient(at, init);
      assert.ok((await mcp.listTools()).tools.some((t) => t.name === 'a2ui_send'));
      await mcp.close();
    }
  } finally {
    await ui.close();
  }
});

test('a provider whose endpoint cannot bind rejects its start; one that names no catalog is refused', async () => {
  const error = new Error('Local listener unavailable');
  const spy = vi.spyOn(Server.prototype, 'listen').mockImplementation(function (this: Server) {
    queueMicrotask(() => this.emit('error', error));
    return this;
  });
  try {
    await assert.rejects(startUi(), error);
  } finally {
    spy.mockRestore();
  }
  await assert.rejects(startUi({ catalogIds: [] }), /names the catalogs/);
  await assert.rejects(startUi({ catalogIds: [''] }), /names the catalogs/);
});

const dataAt = (surfaceId: string, path: string | undefined, value: unknown) => ({
  version: 'v0.9',
  updateDataModel: { surfaceId, ...(path === undefined ? {} : { path }), value },
});

test("the host sends surfaces and data of its own, each change said to be the host's, and a restore told to no one", async () => {
  const ui = await startUi({ hostPaths: ['/results'] });
  const changes: SurfaceChange[] = [];
  const session = ui.open({ onSurface: (c) => changes.push(c) });
  const { mcp, json } = await mcpClient(session.mcpServer.url);
  try {
    // restored after a restart: the window has it already, so onSurface is not told, and the agent sees it as before
    assert.deepEqual(session.send(hello('task'), { notify: false }), { ok: true, value: ['task'] });
    assert.equal(changes.length, 0);
    assert.deepEqual((await json('a2ui_surfaces', {})).messages, session.snapshot());
    // what the host fills from its own records, in a place only it writes
    assert.deepEqual(session.send([dataAt('task', '/results/r3', { total: 12 })]), { ok: true, value: ['task'] });
    assert.equal(changes[0]?.from, 'host');
    assert.deepEqual(changes[0]?.surfaces[0]?.data, { results: { r3: { total: 12 } } });
    // the host's sends are checked as the agent's are, all or none
    const bad = session.send([dataAt('task', '/results/r4', 1), dataAt('nowhere', '/x', 1)]);
    assert.equal(bad.ok, false);
    assert.deepEqual(session.surfaces()[0]?.data, { results: { r3: { total: 12 } } }, 'nothing of it applied');
    assert.equal(session.send('not messages').ok, false);
    // the agent's own sends are the agent's
    await json('a2ui_send', { messages: [dataAt('task', '/note', 'checked')] });
    assert.equal(changes.at(-1)?.from, 'agent');
  } finally {
    await mcp.close();
    await ui.close();
  }
});

test('the agent reads the places the host keeps and never writes them: at, inside or holding one, and nothing of such a send applies', async () => {
  const ui = await startUi({ hostPaths: ['/results', '/records/open'] });
  const session = ui.open();
  const { mcp, call, json } = await mcpClient(session.mcpServer.url);
  try {
    assert.match(
      mcp.getInstructions() ?? '',
      /fills these places of the data model itself: \/results, \/records\/open/,
    );
    const send = (await mcp.listTools()).tools.find((t) => t.name === 'a2ui_send');
    assert.match(send?.description ?? '', /\/results, \/records\/open/);
    await json('a2ui_send', { messages: hello('task') });
    session.send([dataAt('task', '/results/r3', 7)]);
    for (const path of [
      '/results',
      '/results/r3',
      '/results/r3/total',
      '/records',
      '/records/open/x',
      '/',
      undefined,
    ]) {
      const refused = await call('a2ui_send', { messages: [dataAt('task', path, 1)] });
      assert.equal(refused.ok, false, String(path));
      assert.match(refused.text, /is the host's \(it keeps \/results, \/records\/open\): read it, and write elsewhere/);
    }
    // places beside them are the agent's
    for (const path of ['/resultsheet', '/records/closed', '/note'])
      await json('a2ui_send', { messages: [dataAt('task', path, 2)] });
    // one refused message keeps the rest of its send from applying
    const mixed = await call('a2ui_send', {
      messages: [dataAt('task', '/summary', 'x'), dataAt('task', '/results/r9', 9)],
    });
    assert.equal(mixed.ok, false);
    const data = session.surfaces()[0]?.data as Record<string, unknown>;
    assert.equal('summary' in data, false);
    assert.deepEqual(data.results, { r3: 7 }, "the host's data as the host wrote it");
  } finally {
    await mcp.close();
    await ui.close();
  }
});

test("startUi takes only places of the data model as the host's: a JSON Pointer, never / itself, few and short", async () => {
  for (const hostPaths of [
    ['/'],
    ['results'],
    ['/results/'],
    ['//x'],
    [''],
    Array.from({ length: 17 }, (_, i) => `/p${i}`),
    ['/' + 'x'.repeat(200)],
  ])
    await assert.rejects(
      startUi({ hostPaths }),
      /hostPaths names at most 16 places/,
      JSON.stringify(hostPaths).slice(0, 40),
    );
});
