// The SDK against a real Skalet: an app whose service is written with skalet (sdk/), installed into a Skalet built from
// this checkout, learns what Skalet gives it: its id, version and data folder, where it listens and where people open
// each listener, and who a request is for, which only one through Skalet's front says.
import assert from 'node:assert/strict';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { after, before, test } from 'node:test';
import { pathToFileURL } from 'node:url';
import { startSkalet, type Skalet } from './support/skalet.ts';

const SDK = pathToFileURL(path.resolve(import.meta.dirname, '..', 'sdk', 'src', 'index.ts')).href;
const MANIFEST = {
  manifest: 'app.v0',
  id: 'sdk-hello',
  name: 'SDK hello',
  version: '0.2.0',
  description: "An app on Skalet's SDK, for its contract test.",
  requires: { skalet: '>=0.1.0' },
  run: { service: [{ node: { entry: 'server.mjs', engine: '>=24.11.0' } }] },
  listeners: { main: { audience: 'owner', health: '/health' }, 'my-pages': { audience: 'owner' } },
};
// The service answers with what the SDK read; each listener says which one it is.
const SERVER = `import { createServer } from 'node:http';
import { endWithSkalet, skaletApp } from ${JSON.stringify(SDK)};
const app = skaletApp();
endWithSkalet();
for (const listener of ['main', 'my-pages']) {
  const at = app.listen(listener);
  createServer((request, response) => {
    if (request.url === '/health') return response.end('ok');
    response.setHeader('content-type', 'application/json');
    response.end(JSON.stringify({ listener, id: app.id, version: app.version, data: app.data, at,
      url: app.url(listener), audience: app.audience(request.headers) ?? null }));
  }).listen(at.port, at.host);
}
`;

let skalet: Skalet;
let folder: string;
before(async () => {
  folder = mkdtempSync(path.join(tmpdir(), 'skalet-sdk-app-'));
  writeFileSync(path.join(folder, 'skalet.json'), JSON.stringify(MANIFEST));
  writeFileSync(path.join(folder, 'server.mjs'), SERVER);
  skalet = await startSkalet();
});
after(async () => {
  await skalet.stop();
  rmSync(folder, { recursive: true, force: true });
});

type Said = { listener: string; id: string; version: string; data: string; at: { host: string; port: number } };
type Answer = Said & { url: string; audience: string | null };

test('an app on the SDK hears from Skalet where it listens, its own and its folders, and who a request is for', async () => {
  const listeners = await skalet.install(folder);
  for (const name of ['main', 'my-pages']) {
    const front = listeners.find((one) => one.name === name)?.url;
    assert.ok(front, name);
    const answer = (await (await fetch(front + '/')).json()) as Answer;
    assert.deepEqual(
      [answer.listener, answer.id, answer.version, answer.url, answer.audience, answer.at.host],
      [name, 'sdk-hello', '0.2.0', front, 'owner', '127.0.0.1'],
      'through the front',
    );
    assert.match(answer.data, /sdk-hello$/);
    assert.notEqual(new URL(front).port, String(answer.at.port), "the service's own port is not the front's");
    const forged = { 'x-skalet-audience': 'owner', 'x-skalet-proxy': 'not-the-token' };
    const direct = (await (await fetch(`http://127.0.0.1:${answer.at.port}/`, { headers: forged })).json()) as Answer;
    assert.equal(direct.audience, null, "a request that didn't come through the front is no one's, whatever it says");
  }
});
