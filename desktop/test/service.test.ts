// Skalet's service as the shell reaches it (service.ts): the launcher it announces, read only as the start schema's
// record of a Skalet that runs; the owner's token from the person's own account folder; the origins the token goes to,
// the service's own and no other (fast-check), and only while it proves it holds the token's hash; the person's choice;
// and attaching only to a service that answers.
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
  OwnerOrigins,
  PROOF_FRESH_MS,
  PROOF_PATH,
  accountFolder,
  announcePath,
  attach,
  ownerOrigin,
  ownerOrigins,
  proofOf,
  readAnnounced,
  readChoice,
  readHealth,
  readOwnerToken,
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

/** A stand-in for Skalet's service on loopback: it proves with hashOf (undefined: it can't), redirects /api/apps to
 *  redirect when given, and notes the owner's header on each request. */
async function service(token: string | undefined, redirect?: string) {
  const seen: [string, string | undefined][] = [];
  let apps: unknown = { apps: [] };
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? '/', 'http://x');
    seen.push([url.pathname, request.headers[OWNER_HEADER] as string | undefined]);
    const port = (server.address() as AddressInfo).port;
    if (url.pathname === '/api/health') response.writeHead(200).end('{"skalet":"test","boot":"b"}');
    else if (url.pathname === PROOF_PATH && token)
      response
        .writeHead(200)
        .end(JSON.stringify({ boot: 'b', proof: proofOf(token, url.searchParams.get('nonce') ?? '', port) }));
    else if (url.pathname === '/api/apps' && redirect) response.writeHead(302, { location: redirect }).end();
    else if (url.pathname === '/api/apps') response.writeHead(200).end(JSON.stringify(apps));
    else response.writeHead(404).end();
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const launcher = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  return {
    launcher,
    seen,
    list: (value: unknown) => (apps = value),
    close: () => new Promise((resolve) => server.close(resolve)),
  };
}

test("a Skalet's health gives its version and its boot; one without a boot, or no Skalet, gives none", async () => {
  const s = await service(undefined);
  try {
    assert.deepEqual(await readHealth(s.launcher), { skalet: 'test', boot: 'b' });
  } finally {
    await s.close();
  }
  const answers = ['{"boot":"b2"}', '{"skalet":"1.0.0"}', 'null', 'not json'];
  const server = createServer((_request, response) => response.writeHead(200).end(answers.shift()));
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const at = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  try {
    assert.deepEqual(await readHealth(at), { skalet: '', boot: 'b2' }, 'a version it leaves out is none');
    assert.equal(await readHealth(at), undefined, 'no boot: not a Skalet');
    assert.equal(await readHealth(at), undefined);
    assert.equal(await readHealth(at), undefined);
  } finally {
    await new Promise((resolve) => server.close(resolve));
  }
});

test('the shell attaches only to a service that answers its health as a Skalet, sending no token, and leaves it running', async () => {
  const s = await service(undefined);
  try {
    const core = await attach(s.launcher);
    assert.equal(core?.launcher, s.launcher);
    assert.equal(core?.owned, false);
    assert.deepEqual(s.seen, [['/api/health', undefined]]);
    await core?.stop();
  } finally {
    await s.close();
  }
  assert.equal(await attach(s.launcher, 500), undefined, 'nothing answers there any more');
  const other = createServer((_request, response) => response.writeHead(200).end('not a Skalet'));
  await new Promise<void>((resolve) => other.listen(0, '127.0.0.1', resolve));
  try {
    assert.equal(await attach(`http://127.0.0.1:${(other.address() as AddressInfo).port}`), undefined, 'not a Skalet');
  } finally {
    await new Promise((resolve) => other.close(resolve));
  }
});

test("a proof is the one Skalet's internal/owner gives: the same vector as its Go test, as openssl computes it", () => {
  const nonce = '0123456789abcdef'.repeat(4);
  assert.equal(proofOf('the-token', nonce, 4100), '32da960fb619b4ea75e06eca43fa3a56a0352f5ec8227ac946d53cd4fd5e46bc');
  assert.notEqual(proofOf('the-token', nonce, 4101), proofOf('the-token', nonce, 4100), 'bound to the port');
});

test("the token goes only to a service that proves it holds its hash, never on the proof's own request", async () => {
  const token = 'the-owners-token';
  const genuine = await service(token);
  const impostor = await service('another-owners-token');
  const none = await service(undefined);
  try {
    genuine.list({ apps: [{ open: 'http://127.0.0.1:4111', listeners: [] }] });
    const owner = new OwnerOrigins(genuine.launcher, token, fetch);
    assert.equal(await owner.proof(), 'proven');
    assert.deepEqual([...(await owner.current())].sort(), [genuine.launcher, 'http://127.0.0.1:4111'].sort());
    const page = { [OWNER_HEADER.toUpperCase()]: 'a page forged this', accept: '*/*' };
    assert.deepEqual(await owner.headers(genuine.launcher + '/api/settings', page), {
      accept: '*/*',
      [OWNER_HEADER]: token,
    });
    assert.deepEqual(await owner.headers('http://127.0.0.1:4111/', {}), { [OWNER_HEADER]: token });
    for (const elsewhere of [
      genuine.launcher + PROOF_PATH + '?nonce=x',
      'http://127.0.0.1:4112/',
      'https://example.com/',
    ])
      assert.deepEqual(await owner.headers(elsewhere, page), { accept: '*/*' }, elsewhere);
    assert.deepEqual(
      genuine.seen.map(([at, header]) => [at, header === token]),
      [
        [PROOF_PATH, false],
        ['/api/apps', true],
      ],
      'proved without the token, then listed with it',
    );
    for (const [s, proof] of [
      [impostor, 'failed'],
      [none, 'none'],
    ] as const) {
      const other = new OwnerOrigins(s.launcher, token, fetch);
      assert.equal(await other.proof(), proof, 'another hash fails; a Skalet run as the person has none to prove');
      assert.deepEqual(await other.headers(s.launcher + '/api/settings', {}), {});
      assert.ok(
        s.seen.every(([, header]) => header === undefined),
        "a service that can't prove the hash never sees the token",
      );
    }
  } finally {
    await Promise.all([genuine.close(), impostor.close(), none.close()]);
  }
});

test('a proof serves PROOF_FRESH_MS, and once the service stops proving, the token goes nowhere', async () => {
  const token = 'the-owners-token';
  const s = await service(token);
  let now = 0;
  const owner = new OwnerOrigins(s.launcher, token, fetch, () => now);
  try {
    assert.equal(await owner.proof(), 'proven');
    now = PROOF_FRESH_MS - 1;
    await Promise.all([owner.current(), owner.current()]);
    assert.equal(s.seen.filter(([at]) => at === PROOF_PATH).length, 1, 'still fresh: no proof asked again');
    now = PROOF_FRESH_MS;
    await Promise.all([owner.current(), owner.current(), owner.current()]);
    assert.equal(s.seen.filter(([at]) => at === PROOF_PATH).length, 2, 'stale: proved again, once for all');
  } finally {
    await s.close();
  }
  now += PROOF_FRESH_MS;
  assert.equal(await owner.proof(), 'failed');
  assert.deepEqual(await owner.headers(s.launcher + '/api/settings', {}), {});
});

test('the shell follows no redirect with the token: the apps it lists then are the launcher alone', async () => {
  const token = 'the-owners-token';
  const elsewhere = await service(undefined);
  const s = await service(token, elsewhere.launcher + '/caught');
  try {
    const owner = new OwnerOrigins(s.launcher, token, fetch);
    assert.deepEqual([...(await owner.current())], [s.launcher]);
    assert.deepEqual(elsewhere.seen, [], 'the redirect was not followed');
  } finally {
    await Promise.all([s.close(), elsewhere.close()]);
  }
});
