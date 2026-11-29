// The SDK against a real Skalet: an app whose service is written with skalet (sdk/), installed into a Skalet built from
// this checkout, learns what Skalet gives it: its id, version and data folder, where it listens and where people open
// each listener, and who a request is for, which only one through Skalet's front says. And skalet dev runs it from its
// folder, installing it again as it changes.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { createInterface } from 'node:readline';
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
const folders: string[] = [];
/** An app on the SDK in a folder of its own, by its id: each test has its own, whatever order they run in. */
function app(id: string) {
  const folder = mkdtempSync(path.join(tmpdir(), 'skalet-sdk-app-'));
  folders.push(folder);
  writeFileSync(path.join(folder, 'skalet.json'), JSON.stringify({ ...MANIFEST, id }));
  writeFileSync(path.join(folder, 'server.mjs'), SERVER);
  return folder;
}
before(async () => {
  skalet = await startSkalet();
});
after(async () => {
  await skalet.stop();
  for (const folder of folders) rmSync(folder, { recursive: true, force: true });
});

type Said = { listener: string; id: string; version: string; data: string; at: { host: string; port: number } };
type Answer = Said & { url: string; audience: string | null };

test('an app on the SDK hears from Skalet where it listens, its own and its folders, and who a request is for', async () => {
  const listeners = await skalet.install(app('sdk-hello'));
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

test('skalet dev runs the app from its folder and installs it again when the folder changes, its data kept', async () => {
  const folder = app('sdk-dev');
  const dev = spawn(skalet.binary, ['dev', '--data', skalet.data, folder], { stdio: ['ignore', 'pipe', 'pipe'] });
  const said: string[] = [];
  const lines = createInterface({ input: dev.stdout });
  const heard = (what: RegExp) =>
    new Promise<void>((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error(`skalet dev didn't say ${what}: ${said.join(' | ')}`)), 30_000);
      const listen = (line: string) => {
        said.push(line);
        if (!what.test(line)) return;
        clearTimeout(timer);
        lines.off('line', listen);
        resolve();
      };
      lines.on('line', listen);
    });
  try {
    await heard(/^SDK hello 0\.2\.0 runs from /);
    type Listed = { apps: { id: string; listeners: { name: string; url: string | null }[] }[] };
    const { apps } = (await (await fetch(skalet.launcher + '/api/apps')).json()) as Listed;
    const front = apps.find((one) => one.id === 'sdk-dev')?.listeners.find((one) => one.name === 'main')?.url;
    assert.ok(front);
    const before = (await (await fetch(front + '/')).json()) as Answer;
    writeFileSync(path.join(before.data, 'kept.txt'), 'kept');
    writeFileSync(
      path.join(folder, 'server.mjs'),
      readFileSync(path.join(folder, 'server.mjs'), 'utf8').replace(
        'listener, id: app.id',
        'listener, changed: true, id: app.id',
      ),
    );
    await heard(/^Installed SDK hello 0\.2\.0 again\.$/);
    const after = (await (await fetch(front + '/')).json()) as Answer & { changed?: boolean };
    assert.equal(after.changed, true, 'the change runs');
    assert.equal(readFileSync(path.join(after.data, 'kept.txt'), 'utf8'), 'kept', 'its data kept');
  } finally {
    dev.kill('SIGINT');
  }
});
