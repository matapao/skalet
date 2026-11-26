// The Claude Agent SDK the bundled engine fetches on its first Claude Code turn, from a registry standing in for npm's:
// kept only when its tarball matches the lockfile's hash, only as the regular files of its own package, and never when
// it is larger than an SDK is; fetched once for the turns after. Borrowed from Zirbel's test/claude-sdk.test.ts.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { mkdirSync, mkdtempSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterEach, test, type TestContext } from 'node:test';
import { gzipSync } from 'node:zlib';
import { ClaudeSdk } from '../src/claude-sdk.ts';

const SLOT = Symbol.for('skalet.claude-agent-sdk');
afterEach(() => {
  Reflect.deleteProperty(globalThis, SLOT);
});

interface Entry {
  name: string;
  content?: string | Buffer;
  type?: string;
}

/** A gzipped ustar archive, as npm publishes a package. */
function tarball(entries: Entry[]): Buffer {
  const blocks: Buffer[] = [];
  for (const { name, content = '', type = '0' } of entries) {
    const body = Buffer.from(content);
    const header = Buffer.alloc(512);
    header.write(name, 0, 100);
    header.write('0000644\0', 100);
    header.write(`${body.length.toString(8).padStart(11, '0')}\0`, 124);
    header.write('        ', 148);
    header.write(type, 156);
    header.write('ustar\x0000', 257);
    const sum = header.reduce((total, byte) => total + byte, 0);
    header.write(`${sum.toString(8).padStart(6, '0')}\0 `, 148);
    blocks.push(header, body, Buffer.alloc((512 - (body.length % 512)) % 512));
  }
  return gzipSync(Buffer.concat([...blocks, Buffer.alloc(1024)]));
}

const integrity = (bytes: Buffer) => `sha512-${createHash('sha512').update(bytes).digest('base64')}`;
const sdkPackage = (version: string, extra: Entry[] = [], name = '@anthropic-ai/claude-agent-sdk') =>
  tarball([
    { name: 'package/package.json', content: JSON.stringify({ name, version }) },
    { name: 'package/sdk.mjs', content: `export const query = () => 'sdk ${version}';` },
    ...extra,
  ]);
const loaded = () => (Reflect.get(globalThis, SLOT) as { query(): string } | undefined)?.query();

/** A registry serving the tarballs by version, which says what it was asked for and can hold its answers back. */
async function registry(t: TestContext, tarballs: Record<string, Buffer>, hold?: Promise<void>) {
  const asked: string[] = [];
  const server = createServer((request, response) => {
    const url = request.url ?? '';
    asked.push(url);
    const prefix = '/@anthropic-ai/claude-agent-sdk/-/claude-agent-sdk-';
    const version = url.startsWith(prefix) && url.endsWith('.tgz') ? url.slice(prefix.length, -'.tgz'.length) : '';
    const body = Object.hasOwn(tarballs, version) ? tarballs[version] : undefined;
    void Promise.resolve(hold).then(() => response.writeHead(body ? 200 : 404).end(body));
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(() => server.close());
  return { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}`, asked };
}

const privateFolder = (t: TestContext) => {
  const folder = mkdtempSync(join(tmpdir(), 'skalet-claude-sdk-'));
  t.after(() => rmSync(folder, { recursive: true, force: true }));
  return folder;
};

test('the bundled engine fetches the SDK on its first Claude Code turn, keeps it if it matches, and only then', async (t) => {
  const sdk100 = sdkPackage('1.0.0');
  const npm = await registry(t, { '1.0.0': sdk100 });
  const folder = privateFolder(t);
  const pin = { version: '1.0.0', integrity: integrity(sdk100) };
  const sdk = new ClaudeSdk(folder, { pin, registry: npm.url });
  assert.equal(await sdk.ready(), true);
  assert.equal(loaded(), 'sdk 1.0.0');
  assert.equal(await sdk.ready(), false);
  // The next engine finds the one kept, and asks npm for nothing.
  Reflect.deleteProperty(globalThis, SLOT);
  assert.equal(await new ClaudeSdk(folder, { pin, registry: npm.url }).ready(), false);
  assert.equal(loaded(), 'sdk 1.0.0');
  assert.deepEqual(npm.asked, ['/@anthropic-ai/claude-agent-sdk/-/claude-agent-sdk-1.0.0.tgz']);
  assert.deepEqual(readdirSync(folder), ['1.0.0']);
  assert.deepEqual(readdirSync(join(folder, '1.0.0')).sort(), ['package.json', 'sdk.mjs']);
});

test('an engine run from the sources fetches nothing: Celler loads the SDK from node_modules', async () => {
  const folder = mkdtempSync(join(tmpdir(), 'skalet-claude-sdk-'));
  assert.equal(await new ClaudeSdk(folder, { pin: null, registry: 'http://127.0.0.1:9' }).ready(), false);
  assert.equal(await new ClaudeSdk(folder).ready(), false, 'no build wrote a pin into the sources');
  assert.deepEqual(readdirSync(folder), []);
  assert.equal(loaded(), undefined);
  assert.throws(
    () => new ClaudeSdk(folder, { pin: { version: '../1', integrity: 'sha512-x' } }),
    /not a version and a sha512/,
  );
  rmSync(folder, { recursive: true, force: true });
});

test("a tarball that doesn't match the lockfile's hash is not kept", async (t) => {
  const sent = sdkPackage('1.0.0', [{ name: 'package/core.mjs', content: 'changed' }]);
  const npm = await registry(t, { '1.0.0': sent });
  const folder = privateFolder(t);
  const pin = { version: '1.0.0', integrity: integrity(sdkPackage('1.0.0')) };
  await assert.rejects(
    new ClaudeSdk(folder, { pin, registry: npm.url }).ready(),
    /doesn't match the engine's lockfile/,
  );
  assert.deepEqual(readdirSync(folder), []);
  assert.equal(loaded(), undefined);
});

test('a tarball larger than an SDK is, sent or unpacked, is not kept', async (t) => {
  const large = sdkPackage('1.0.0', [{ name: 'package/large.mjs', content: Buffer.alloc(256 * 1024, 7) }]);
  const npm = await registry(t, { '1.0.0': large });
  const pin = { version: '1.0.0', integrity: integrity(large) };
  const sent = privateFolder(t);
  // What it sends is counted as it comes: refused once it passes the limit, by a byte.
  await assert.rejects(
    new ClaudeSdk(sent, { pin, registry: npm.url, limits: { tarball: large.length - 1 } }).ready(),
    /larger than the SDK is, so it wasn't kept/,
  );
  // Small gzipped, large unpacked: refused as it unpacks.
  assert.ok(large.length < 64 * 1024);
  const unpacked = privateFolder(t);
  await assert.rejects(
    new ClaudeSdk(unpacked, { pin, registry: npm.url, limits: { unpacked: 64 * 1024 } }).ready(),
    /larger unpacked than an SDK is/,
  );
  // More files than an SDK has.
  const files = privateFolder(t);
  await assert.rejects(new ClaudeSdk(files, { pin, registry: npm.url, limits: { files: 2 } }).ready(), /more files/);
  for (const folder of [sent, unpacked, files]) assert.deepEqual(readdirSync(folder), []);
  assert.equal(loaded(), undefined);
});

test("a tarball that isn't the SDK's own regular files is not kept", async (t) => {
  const cases: [Buffer, RegExp][] = [
    [sdkPackage('1.0.0', [{ name: 'package/bin', type: '2' }]), /holds a link or a special file/],
    [sdkPackage('1.0.0', [{ name: 'package/../escape.mjs' }]), /a file is outside the package/],
    [sdkPackage('1.0.0', [{ name: 'other/file.mjs' }]), /a file is outside the package/],
    [sdkPackage('1.0.0', [], 'another-package'), /not the Claude Agent SDK the engine was built with/],
    [sdkPackage('2.0.0'), /not the Claude Agent SDK the engine was built with/],
    [
      tarball([
        { name: 'package/package.json', content: '{"name": "@anthropic-ai/claude-agent-sdk", "version": "1.0.0"}' },
      ]),
      /not the Claude Agent SDK/,
    ],
    [Buffer.from('not a tarball'), /could not be unpacked/],
  ];
  for (const [sent, refusal] of cases) {
    const npm = await registry(t, { '1.0.0': sent });
    const folder = privateFolder(t);
    const pin = { version: '1.0.0', integrity: integrity(sent) };
    await assert.rejects(new ClaudeSdk(folder, { pin, registry: npm.url }).ready(), refusal);
    assert.deepEqual(
      readdirSync(folder).filter((name) => !name.startsWith('.')),
      [],
      refusal.source,
    );
    assert.equal(loaded(), undefined);
  }
});

test('what npm lacks or a registry it cannot reach is said, and an earlier version goes once a newer is kept', async (t) => {
  const sdk100 = sdkPackage('1.0.0');
  const sdk110 = sdkPackage('1.1.0');
  const npm = await registry(t, { '1.0.0': sdk100, '1.1.0': sdk110 });
  const folder = privateFolder(t);
  const missing = new ClaudeSdk(folder, { pin: { version: '2.0.0', integrity: integrity(sdk110) }, registry: npm.url });
  await assert.rejects(missing.ready(), /didn't send Claude Code's SDK \(HTTP 404\)/);
  const closed = new ClaudeSdk(folder, {
    pin: { version: '1.0.0', integrity: integrity(sdk100) },
    registry: 'http://127.0.0.1:9',
  });
  await assert.rejects(closed.ready(), /could not be fetched from the npm registry/);
  await new ClaudeSdk(folder, { pin: { version: '1.0.0', integrity: integrity(sdk100) }, registry: npm.url }).ready();
  Reflect.deleteProperty(globalThis, SLOT);
  await new ClaudeSdk(folder, { pin: { version: '1.1.0', integrity: integrity(sdk110) }, registry: npm.url }).ready();
  assert.equal(loaded(), 'sdk 1.1.0');
  assert.deepEqual(readdirSync(folder), ['1.1.0']);
});

test('a kept SDK that no longer loads goes, and the next turn fetches it again', async (t) => {
  const sdk100 = sdkPackage('1.0.0');
  const npm = await registry(t, { '1.0.0': sdk100 });
  const folder = privateFolder(t);
  mkdirSync(join(folder, '1.0.0'));
  writeFileSync(join(folder, '1.0.0', 'package.json'), '{}');
  writeFileSync(join(folder, '1.0.0', 'sdk.mjs'), 'export const query = ;');
  const pin = { version: '1.0.0', integrity: integrity(sdk100) };
  await assert.rejects(new ClaudeSdk(folder, { pin, registry: npm.url }).ready(), /didn't load, so it was removed/);
  assert.deepEqual(readdirSync(folder), []);
  assert.equal(await new ClaudeSdk(folder, { pin, registry: npm.url }).ready(), true);
  assert.equal(loaded(), 'sdk 1.0.0');
});

test('a turn stopped while the SDK is fetched stops waiting, and the fetch still finishes for the next turn', async (t) => {
  const sdk100 = sdkPackage('1.0.0');
  const answer = Promise.withResolvers<void>();
  const npm = await registry(t, { '1.0.0': sdk100 }, answer.promise);
  const sdk = new ClaudeSdk(privateFolder(t), {
    pin: { version: '1.0.0', integrity: integrity(sdk100) },
    registry: npm.url,
  });
  const stop = new AbortController();
  const stopped = sdk.ready(stop.signal);
  const next = sdk.ready();
  while (!npm.asked.length) await new Promise((resolve) => setImmediate(resolve));
  stop.abort(new Error('Stopped.'));
  await assert.rejects(stopped, /Stopped/);
  answer.resolve();
  assert.equal(await next, true);
  assert.equal(loaded(), 'sdk 1.0.0');
  assert.equal(npm.asked.length, 1);
});
