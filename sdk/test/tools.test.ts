// The app's tools as its service answers them for Skalet (tools.ts): only a call that carries Skalet's proxy token and
// who calls, its input held to the tool's own schema file, its function's answer as JSON, a refusal in its own words
// and a failure in none; any other request left to the app; a declaration and its functions held to each other.
import assert from 'node:assert/strict';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { after, test } from 'node:test';
import { appTools, skaletApp, ToolRefusal, type ToolCall } from '../src/index.ts';

const TOKEN = 'stand-in-proxy-token';
const dir = mkdtempSync(path.join(tmpdir(), 'skalet-sdk-tools-'));
after(() => rmSync(dir, { recursive: true, force: true }));
mkdirSync(path.join(dir, 'tools'));
const tools = {
  listener: 'main',
  path: '/.tools',
  list: [
    { name: 'add_note', description: 'Add a note.', input: 'tools/add_note.json' },
    { name: 'list_notes', description: 'The notes.', input: 'tools/list_notes.json' },
  ],
};
writeFileSync(path.join(dir, 'skalet.json'), JSON.stringify({ id: 'notes', tools }));
writeFileSync(
  path.join(dir, 'tools', 'add_note.json'),
  JSON.stringify({ type: 'object', properties: { text: { type: 'string', minLength: 1 } }, required: ['text'] }),
);
writeFileSync(
  path.join(dir, 'tools', 'list_notes.json'),
  JSON.stringify({ type: 'object', additionalProperties: false }),
);

const env = {
  SKALET_VERSION: '0.1.0',
  SKALET_APP_ID: 'notes',
  SKALET_APP_VERSION: '1.0.0',
  SKALET_APP_DIR: dir,
  SKALET_APP_DATA: path.join(dir, 'data'),
  SKALET_APP_PRIVATE: path.join(dir, 'private'),
  SKALET_PROXY_TOKEN: TOKEN,
};

/** A service answering the tools, and a call to it. */
async function serve(functions: Parameters<typeof appTools>[1], app = skaletApp(env)) {
  const answered = appTools(app, functions);
  const server = createServer((request, response) => {
    void answered.handle(request, response).then((done) => {
      if (!done) response.end('the app');
    });
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const address = server.address();
  const base = `http://127.0.0.1:${typeof address === 'object' && address ? address.port : 0}`;
  after(() => server.close());
  return async (url: string, init: { method?: string; body?: string; headers?: Record<string, string> } = {}) => {
    const response = await fetch(base + url, {
      method: init.method ?? 'POST',
      headers: { 'content-type': 'application/json', ...init.headers },
      ...(init.body === undefined ? {} : { body: init.body }),
    });
    return { status: response.status, text: await response.text() };
  };
}

const skalet = { 'x-skalet-proxy': TOKEN, 'x-skalet-audience': 'owner', 'x-skalet-origin': 'owner-agent' };

test("a call from Skalet reaches the tool's function with its input and who calls, and its answer comes back as JSON", async () => {
  const calls: [Record<string, unknown>, ToolCall][] = [];
  const call = await serve({
    add_note: (input, by) => (calls.push([input, by]), { added: 1 }),
    list_notes: () => undefined,
  });
  assert.deepEqual(await call('/.tools/add_note', { body: '{"text":"milk"}', headers: skalet }), {
    status: 200,
    text: '{"added":1}',
  });
  assert.deepEqual(calls, [[{ text: 'milk' }, { origin: 'owner-agent' }]]);
  assert.deepEqual(await call('/.tools/list_notes', { body: '{}', headers: skalet }), { status: 200, text: 'null' });
  assert.deepEqual(await call('/elsewhere', { method: 'GET' }), { status: 200, text: 'the app' }, "the app's own");
});

test("only Skalet calls a tool: its proxy token, the owner's audience and who calls, each needed", async () => {
  let reached = 0;
  const call = await serve({ add_note: () => ++reached, list_notes: () => ++reached });
  const body = '{"text":"milk"}';
  for (const headers of [
    {},
    { ...skalet, 'x-skalet-proxy': 'someone else' },
    { ...skalet, 'x-skalet-audience': 'lan' },
    { 'x-skalet-proxy': TOKEN, 'x-skalet-audience': 'owner' },
    { ...skalet, 'x-skalet-origin': '' },
  ])
    assert.equal((await call('/.tools/add_note', { body, headers })).status, 403, JSON.stringify(headers));
  const standalone = await serve(
    { add_note: () => ++reached, list_notes: () => ++reached },
    skaletApp({}, { id: 'notes', version: '1.0.0', dir, data: dir, private: dir, listeners: {} }),
  );
  assert.equal(
    (await standalone('/.tools/add_note', { body, headers: skalet })).status,
    403,
    'no Skalet calls on its own',
  );
  assert.equal(reached, 0);
});

test("a call that isn't one is refused, the input held to the tool's schema, and a failure says nothing of the app", async () => {
  const call = await serve({
    add_note: (input) => {
      if (input.text === 'refuse') throw new ToolRefusal('That note is taken.');
      throw new Error('a stack trace with secrets');
    },
    list_notes: () => [],
  });
  const at = (url: string, body: string, method = 'POST') => call(url, { method, body, headers: skalet });
  assert.equal((await at('/.tools/remove_note', '{}')).status, 404);
  assert.equal((await call('/.tools/add_note', { method: 'GET', headers: skalet })).status, 405);
  assert.equal((await at('/.tools/add_note', '{')).status, 400);
  assert.deepEqual(await at('/.tools/add_note', '{}'), {
    status: 400,
    text: '{"error":"The input isn\'t right: /text: required"}',
  });
  assert.equal((await at('/.tools/add_note', '[]')).status, 400);
  assert.equal((await at('/.tools/list_notes', '{"more":1}')).status, 400);
  assert.equal((await at('/.tools/add_note', JSON.stringify({ text: 'x'.repeat((1 << 20) + 1) }))).status, 413);
  assert.deepEqual(await at('/.tools/add_note', '{"text":"refuse"}'), {
    status: 422,
    text: '{"error":"That note is taken."}',
  });
  const failed = await at('/.tools/add_note', '{"text":"fail"}');
  assert.equal(failed.status, 500);
  assert.ok(!failed.text.includes('secret'), failed.text);
});

test('each declared tool needs its function and each function a declared tool, and the declaration must be sound', () => {
  const app = skaletApp(env);
  assert.throws(() => appTools(app, { add_note: () => 1 }), /no function for list_notes/);
  assert.throws(() => appTools(app, { add_note: () => 1, list_notes: () => 1, more: () => 1 }), /more not declared/);
  const other = mkdtempSync(path.join(tmpdir(), 'skalet-sdk-tools-bad-'));
  after(() => rmSync(other, { recursive: true, force: true }));
  const app2 = skaletApp({ ...env, SKALET_APP_DIR: other });
  writeFileSync(path.join(other, 'skalet.json'), JSON.stringify({ id: 'x' }));
  assert.throws(() => appTools(app2, {}), /declares no tools/);
  writeFileSync(
    path.join(other, 'skalet.json'),
    JSON.stringify({ tools: { path: '/.t', list: [{ name: 'a', input: '../x.json' }] } }),
  );
  assert.throws(() => appTools(app2, { a: () => 1 }), /outside the app/);
  writeFileSync(path.join(other, 'skalet.json'), JSON.stringify({ tools: { path: '/.t', list: [{ name: 'a' }] } }));
  assert.throws(() => appTools(app2, { a: () => 1 }), /a name and an input/);
  const answered = appTools(app, { add_note: () => 1, list_notes: () => 1 });
  assert.deepEqual([answered.path, answered.names], ['/.tools', ['add_note', 'list_notes']]);
});
