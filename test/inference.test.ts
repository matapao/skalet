// SKALET_INFERENCE, as Skalet writes it and both its readers read it: the core's (the engine's, and any app on the core)
// and the SDK's, held to the same answers and the same refusals. And a real Skalet: the owner adds an endpoint with its
// key, lets an app's Codex use one of its models, and the app, on the SDK, is given it with that key, which reached
// only the account folder and that app.
import assert from 'node:assert/strict';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { createServer, type Server } from 'node:http';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { after, before, test } from 'node:test';
import { pathToFileURL } from 'node:url';
import { startSkalet, type Skalet } from './support/skalet.ts';

const repo = path.resolve(import.meta.dirname, '..');
const SDK = pathToFileURL(path.join(repo, 'sdk', 'src', 'index.ts')).href;
const CORE = pathToFileURL(path.join(repo, 'core', 'dist', 'runtime', 'index.js')).href;
type Read = (text: string | undefined, env?: NodeJS.ProcessEnv) => unknown;

const local = {
  provider: 'a1b2c3d4e5',
  name: 'Ollama',
  url: 'http://127.0.0.1:11434',
  model: 'gpt-oss:20b',
  supported: true,
};
const keyed = {
  provider: 'f6e5d4c3b2',
  name: 'Team gateway',
  url: 'https://gateway.example.com/anthropic',
  model: 'claude-sonnet-4-5',
  contextTokens: 200000,
  supported: true,
  keyVariable: 'SKALET_INFERENCE_KEY_F6E5D4C3B2',
};

test('the core and the SDK read SKALET_INFERENCE alike: the same runtimes and keys, and the same refusals', async () => {
  const core = ((await import(CORE)) as { readInference: Read }).readInference;
  const sdk = ((await import(SDK)) as { readInference: Read }).readInference;
  const env = { SKALET_INFERENCE_KEY_F6E5D4C3B2: 'stand-in-key' };
  const read = [
    undefined,
    JSON.stringify({ codex: { ...local, allowed: [local] }, 'claude-code': { allowed: [local, keyed] } }),
    JSON.stringify({ 'claude-code': { ...keyed, allowed: [keyed] } }),
  ];
  for (const text of read) assert.deepEqual(sdk(text, env), core(text, env), String(text));
  const refused = [
    '{',
    '[1]',
    '{"codex":{"allowed":"x"}}',
    JSON.stringify({ codex: { allowed: [{ ...local, url: 'ftp://x' }] } }),
    JSON.stringify({ codex: { allowed: [{ ...local, supported: 1 }] } }),
    JSON.stringify({ codex: { allowed: [{ ...local, contextTokens: 1.5 }] } }),
    JSON.stringify({ codex: { allowed: [keyed] } }),
    JSON.stringify({ codex: { ...keyed, allowed: [local] } }),
  ];
  for (const text of refused) {
    const said = (reader: Read) => {
      try {
        reader(text, {});
        return 'read';
      } catch (err) {
        return (err as Error).message;
      }
    };
    assert.equal(said(sdk), said(core), text);
    assert.notEqual(said(core), 'read', text);
  }
});

// An endpoint on loopback, as an OpenAI- and Anthropic-format server answers with a key, that runs no model.
const KEY = 'sk-contract-test-key';
let endpoint: Server;
let endpointURL = '';
let skalet: Skalet;
const folders: string[] = [];
before(async () => {
  endpoint = createServer((request, response) => {
    if (request.headers.authorization !== 'Bearer ' + KEY) {
      response.writeHead(401).end();
    } else if (request.method === 'GET' && request.url === '/v1/models') {
      response.setHeader('content-type', 'application/json');
      response.end(JSON.stringify({ data: [{ id: 'gpt-oss:20b', max_model_len: 131072 }] }));
    } else if (request.method === 'POST' && (request.url === '/v1/responses' || request.url === '/v1/messages')) {
      response.writeHead(400, { 'content-type': 'application/json' }).end('{"error":{"message":"model is required"}}');
    } else {
      response.writeHead(404).end('404 page not found');
    }
  });
  await new Promise<void>((resolve) => endpoint.listen(0, '127.0.0.1', resolve));
  const address = endpoint.address();
  endpointURL = 'http://127.0.0.1:' + (typeof address === 'object' && address ? address.port : 0);
  skalet = await startSkalet();
});
after(async () => {
  await skalet.stop();
  endpoint.close();
  for (const folder of folders) rmSync(folder, { recursive: true, force: true });
});

/** The launcher's API, as the launcher's own page calls it. */
async function launcher(method: string, route: string, body?: unknown) {
  const response = await fetch(skalet.launcher + route, {
    method,
    headers: { 'content-type': 'application/json', origin: skalet.launcher },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  const text = await response.text();
  return { status: response.status, text, json: (text ? JSON.parse(text) : null) as Record<string, unknown> };
}

test("an app on the SDK is given the endpoint's model the owner allowed its Codex, with the endpoint's key", async () => {
  const added = await launcher('POST', '/api/inference/endpoints', { name: 'Ollama', url: endpointURL, key: KEY });
  assert.equal(added.status, 201, added.text);
  assert.equal(added.text.includes(KEY), false, 'no answer carries the key');
  const id = String(added.json.id);
  const folder = mkdtempSync(path.join(tmpdir(), 'skalet-inference-app-'));
  folders.push(folder);
  writeFileSync(
    path.join(folder, 'skalet.json'),
    JSON.stringify({
      manifest: 'app.v0',
      id: 'inference-reader',
      name: 'Inference reader',
      version: '0.1.0',
      description: 'An app on the SDK that says which models its runtimes may use.',
      requires: { skalet: '>=0.1.0' },
      runtimes: ['codex'],
      run: { service: [{ node: { entry: 'server.mjs', engine: '>=24.11.0' } }] },
      listeners: { main: { audience: 'owner', health: '/health' } },
    }),
  );
  writeFileSync(
    path.join(folder, 'server.mjs'),
    `import { createServer } from 'node:http';
import { endWithSkalet, skaletApp } from ${JSON.stringify(SDK)};
const app = skaletApp();
endWithSkalet();
const at = app.listen('main');
createServer((request, response) => {
  if (request.url === '/health') return response.end('ok');
  response.setHeader('content-type', 'application/json');
  response.end(JSON.stringify({ codex: app.inference('codex') ?? null, claude: app.inference('claude-code') ?? null }));
}).listen(at.port, at.host);
`,
  );
  const [main] = await skalet.install(folder);
  const choice = { endpoint: id, model: 'gpt-oss:20b' };
  const set = await launcher('PUT', '/api/inference/apps/inference-reader', {
    runtimes: { codex: { allowed: [choice], default: choice } },
  });
  assert.equal(set.status, 200, set.text);
  const restarted = await launcher('POST', '/api/apps/inference-reader/restart');
  assert.equal(restarted.status, 200, restarted.text);
  const said = (await (await fetch(String(main?.url) + '/')).json()) as {
    codex: { default: Record<string, unknown>; allowed: Record<string, unknown>[] } | null;
    claude: unknown;
  };
  const expected = {
    provider: id,
    name: 'Ollama',
    url: endpointURL,
    model: 'gpt-oss:20b',
    contextTokens: 131072,
    supported: true,
    key: KEY,
  };
  assert.deepEqual(said.codex, { default: expected, allowed: [expected] });
  assert.equal(said.claude, null, 'a runtime it asked for no model of: its own default');
});
