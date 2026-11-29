// Skalet's service as the shell reaches it (service.ts): the launcher it announces, read only as the start schema's
// record of a Skalet that runs; the owner's token from the person's own account folder; the origins the token goes to,
// the service's own and no other (fast-check); the person's choice; and attaching only to a service that answers.
import assert from 'node:assert/strict';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { after, test } from 'node:test';
import fc from 'fast-check';
import {
  OWNER_HEADER,
  accountFolder,
  announcePath,
  attach,
  ownerOrigin,
  ownerOrigins,
  readAnnounced,
  readChoice,
  readOwnerToken,
  setupCommand,
  writeChoice,
} from '../src/service.js';

const dir = mkdtempSync(path.join(tmpdir(), 'skalet-service-'));
after(() => rmSync(dir, { recursive: true, force: true }));

test('the service announces its launcher where each system keeps its folders', () => {
  assert.equal(announcePath('darwin', {}), '/Library/Application Support/Skalet/run/launcher');
  assert.equal(announcePath('linux', {}), '/run/skalet/launcher');
  assert.equal(announcePath('win32', { ProgramData: 'D:\\Data\\' }), 'D:\\Data\\Skalet\\run\\launcher');
  assert.equal(announcePath('win32', { ProgramData: 'relative' }), 'C:\\ProgramData\\Skalet\\run\\launcher');
});

test('an announced launcher is taken only as the record of a Skalet that runs, on loopback', () => {
  const record = { existing: true, skalet: '0.1.0', launcher: 'http://127.0.0.1:4100', pid: 42 };
  const of = (value: unknown) => () => JSON.stringify(value);
  assert.equal(readAnnounced('x', of(record)), 'http://127.0.0.1:4100');
  for (const bad of [
    { ...record, launcher: 'http://192.168.1.2:4100' },
    { ...record, launcher: 'https://127.0.0.1:4100' },
    { ...record, existing: false },
    { ...record, extra: 1 },
    { skalet: '0.1.0', launcher: 'http://127.0.0.1:4100', door: null, pid: 1, data: '/d' },
    [record],
    null,
  ])
    assert.equal(readAnnounced('x', of(bad)), undefined, JSON.stringify(bad));
  assert.equal(
    readAnnounced('x', () => '{'),
    undefined,
    'not JSON',
  );
  assert.equal(
    readAnnounced('x', () => ' '.repeat(5000)),
    undefined,
    'far longer than a record',
  );
  assert.equal(readAnnounced(path.join(dir, 'missing')), undefined, 'no service here');
});

test("the owner's token is read from the person's account folder, as internal/paths finds it", () => {
  assert.equal(accountFolder('darwin', {}, '/Users/me'), '/Users/me/Library/Application Support/Skalet');
  assert.equal(accountFolder('linux', {}, '/home/me'), '/home/me/.config/Skalet');
  assert.equal(accountFolder('linux', { XDG_CONFIG_HOME: '/cfg' }, '/home/me'), '/cfg/Skalet');
  assert.equal(accountFolder('linux', { SKALET_ACCOUNT_DIR: '/acct' }, '/home/me'), '/acct');
  assert.equal(accountFolder('win32', { LOCALAPPDATA: 'C:\\L' }, 'C:\\Users\\me'), path.join('C:\\L', 'Skalet'));
  const files: Record<string, string> = { [path.join('/a', 'owner-token')]: ' the-token\n' };
  const read = (file: string) =>
    files[file] ??
    (() => {
      throw new Error('missing');
    })();
  assert.equal(readOwnerToken('/a', read), 'the-token');
  assert.equal(readOwnerToken('/b', read), undefined);
  assert.equal(
    readOwnerToken('/a', () => 'x'.repeat(200)),
    undefined,
    'far longer than a token',
  );
});

test("the token goes to the service's own origins only: its launcher and its apps' owner fronts", () => {
  const apps = {
    apps: [
      { open: 'http://127.0.0.1:4111', listeners: [{ audience: 'owner', url: 'http://127.0.0.1:4111' }] },
      {
        open: null,
        listeners: [
          { audience: 'lan', url: 'http://192.168.1.2:4112' },
          { audience: 'owner', url: null },
        ],
      },
      { open: 'http://127.0.0.1:4113/path', listeners: 'not a list' },
    ],
  };
  const origins = ownerOrigins('http://127.0.0.1:4100', apps);
  assert.deepEqual([...origins].sort(), ['http://127.0.0.1:4100', 'http://127.0.0.1:4111', 'http://127.0.0.1:4113']);
  assert.ok(ownerOrigin('http://127.0.0.1:4111/page?x', origins));
  for (const other of ['http://127.0.0.1:4112/', 'http://localhost:4111/', 'http://192.168.1.2:4111/', 'https://x/'])
    assert.equal(ownerOrigin(other, origins), false, other);
  assert.deepEqual([...ownerOrigins('http://127.0.0.1:4100', null)], ['http://127.0.0.1:4100']);
  fc.assert(
    fc.property(fc.webUrl(), (url) => {
      if (ownerOrigin(url, origins)) assert.ok(origins.has(new URL(url).origin), url);
    }),
  );
});

test("the person's choice is kept in the shell's profile, and only a choice is read back", () => {
  const file = path.join(dir, 'skalet-user.json');
  assert.equal(readChoice(file), undefined, 'not chosen yet');
  writeChoice(file, 'as-me', new Date('2026-11-30T00:00:00Z'));
  assert.equal(readChoice(file), 'as-me');
  assert.deepEqual(JSON.parse(readFileSync(file, 'utf8')), { choice: 'as-me', at: '2026-11-30T00:00:00.000Z' });
  writeChoice(file, 'own-user');
  assert.equal(readChoice(file), 'own-user');
  assert.equal(
    readChoice('x', () => '{"choice":"root"}'),
    undefined,
  );
  assert.equal(
    readChoice('x', () => 'null'),
    undefined,
  );
});

test("the setup command is the shell's own skalet, as an administrator", () => {
  assert.equal(setupCommand('darwin', '/Apps/Skalet.app/skalet'), 'sudo "/Apps/Skalet.app/skalet" system install');
  assert.equal(setupCommand('win32', 'C:\\Skalet\\skalet.exe'), '"C:\\Skalet\\skalet.exe" system install');
});

test('the shell attaches only to a service that answers, with the owner token, and leaves it running', async () => {
  let seen: string | undefined;
  const server = createServer((request, response) => {
    seen = request.headers[OWNER_HEADER] as string | undefined;
    response.writeHead(request.url === '/api/health' ? 200 : 404).end('{}');
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const launcher = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  try {
    const core = await attach(launcher, 'the-token');
    assert.equal(core?.launcher, launcher);
    assert.equal(core?.owned, false);
    assert.equal(seen, 'the-token');
    await core?.stop();
  } finally {
    await new Promise((resolve) => server.close(resolve));
  }
  assert.equal(await attach(launcher, undefined, 500), undefined, 'nothing answers there any more');
});
