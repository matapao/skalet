// The app as the Skalet that runs it says (app.ts): its environment read as Skalet writes it (internal/apps/env.go),
// a request through the front known by its token alone (fast-check), and the service ending with Skalet. And the app
// on its own, as it gives itself: checked, Skalet's word winning inside a Skalet, and no request ever through a front.
import assert from 'node:assert/strict';
import { PassThrough } from 'node:stream';
import { test } from 'node:test';
import fc from 'fast-check';
import { endWithSkalet, NotInSkalet, skaletApp } from '../src/index.ts';

const TOKEN = 'stand-in-proxy-token';
const ENV = {
  SKALET_VERSION: '0.1.0',
  SKALET_APP_ID: 'notes',
  SKALET_APP_VERSION: '1.2.0',
  SKALET_APP_DIR: '/data/apps/notes/1.2.0',
  SKALET_APP_DATA: '/data/app-data/notes',
  SKALET_APP_PRIVATE: '/account/apps/notes',
  SKALET_PROXY_TOKEN: TOKEN,
  SKALET_PLATFORM: 'linux/arm64',
  SKALET_MEMORY_MB: '8192',
  SKALET_EXIT_WITH_STDIN: '1',
  SKALET_LISTEN_MAIN: '127.0.0.1:53111',
  SKALET_URL_MAIN: 'http://127.0.0.1:4110',
  SKALET_LISTEN_MY_PAGES: '127.0.0.1:53112',
  SKALET_URL_MY_PAGES: 'http://192.168.1.20:4111',
  CLAUDE_CONFIG_DIR: '/account/runtimes/claude',
  SKALET_CLAUDE_PATH: '/usr/local/bin/claude',
  CODEX_HOME: '/account/runtimes/codex',
  SKALET_SPACES: 'unix:/account/run/spaces.sock',
  SKALET_SPACES_TOKEN: 'spaces-token',
};

test("the app's own, its folders and its listeners, as Skalet gives them", () => {
  const app = skaletApp(ENV);
  assert.deepEqual(
    [app.id, app.version, app.skalet, app.dir, app.data, app.private, app.platform, app.memoryMB],
    ['notes', '1.2.0', '0.1.0', ENV.SKALET_APP_DIR, ENV.SKALET_APP_DATA, ENV.SKALET_APP_PRIVATE, 'linux/arm64', 8192],
  );
  assert.deepEqual(app.listen('main'), { host: '127.0.0.1', port: 53111 });
  assert.deepEqual(app.listen('my-pages'), { host: '127.0.0.1', port: 53112 }, 'a listener named as Skalet names it');
  assert.equal(app.url('my-pages'), 'http://192.168.1.20:4111');
  assert.throws(() => app.listen('other'), NotInSkalet);
  assert.throws(() => app.url('other'), /no listener named other/);
});

test('the runtimes and Spaces it asked for, and nothing it did not', () => {
  const app = skaletApp(ENV);
  assert.deepEqual(app.runtime('claude-code'), { home: '/account/runtimes/claude', program: '/usr/local/bin/claude' });
  assert.deepEqual(app.runtime('codex'), { home: '/account/runtimes/codex', program: undefined }, 'Codex not found');
  assert.deepEqual(app.spaces, { address: 'unix:/account/run/spaces.sock', token: 'spaces-token' });
  const bare = skaletApp({ ...ENV, CLAUDE_CONFIG_DIR: '', CODEX_HOME: undefined, SKALET_SPACES: undefined });
  assert.equal(bare.runtime('claude-code'), undefined);
  assert.equal(bare.runtime('codex'), undefined);
  assert.equal(bare.spaces, undefined);
  const plain = skaletApp({ ...ENV, SKALET_PLATFORM: undefined, SKALET_MEMORY_MB: 'x' });
  assert.equal(plain.platform, `${process.platform}/${process.arch}`);
  assert.equal(plain.memoryMB, 0);
});

test("outside a Skalet with nothing of its own, short of what Skalet always gives, or with a listener's address that isn't one, it says so", () => {
  assert.equal(skaletApp(ENV).inSkalet, true);
  assert.throws(() => skaletApp({ ...ENV, SKALET_APP_ID: undefined }), /No Skalet started this app.*\(standalone\)/);
  assert.throws(() => skaletApp({}), NotInSkalet);
  for (const name of ['SKALET_PROXY_TOKEN', 'SKALET_APP_DATA', 'SKALET_APP_PRIVATE'])
    assert.throws(() => skaletApp({ ...ENV, [name]: undefined }), new RegExp(`${name} isn't set, though a Skalet`));
  for (const address of ['53111', ':53111', '127.0.0.1:', '127.0.0.1:0', '127.0.0.1:70000', '127.0.0.1:x'])
    assert.throws(() => skaletApp({ ...ENV, SKALET_LISTEN_MAIN: address }).listen('main'), NotInSkalet, address);
});

const OWN = {
  id: 'notes',
  version: '1.2.0',
  dir: '/srv/notes',
  data: '/srv/notes-data',
  private: '/srv/notes-private',
  listeners: {
    main: { host: '0.0.0.0', port: 8080, url: 'https://notes.example' },
    'my-pages': { host: '127.0.0.1', port: 8081, url: 'http://127.0.0.1:8081' },
  },
};

test('on its own, a standalone web app or an Electron app, it runs with what it gave itself', () => {
  const app = skaletApp({}, OWN);
  assert.deepEqual(
    [app.inSkalet, app.id, app.version, app.skalet, app.dir, app.data, app.private, app.spaces],
    [false, 'notes', '1.2.0', undefined, '/srv/notes', '/srv/notes-data', '/srv/notes-private', undefined],
  );
  assert.equal(app.platform, `${process.platform}/${process.arch}`);
  assert.ok(app.memoryMB > 0, "this computer's memory");
  assert.deepEqual(app.listen('main'), { host: '0.0.0.0', port: 8080 });
  assert.equal(app.url('my-pages'), 'http://127.0.0.1:8081');
  assert.throws(() => app.listen('other'), /notes gave itself no listener named other/);
  assert.throws(() => app.url('other'), RangeError);
  assert.equal(app.runtime('claude-code'), undefined, 'none it found');
  const { id, version, data, listeners } = OWN;
  const found = skaletApp(
    {},
    {
      id,
      version,
      data,
      private: OWN.private,
      listeners,
      runtimes: { codex: { home: '/home/me/.codex', program: '/usr/bin/codex' } },
      spaces: { address: 'tcp:127.0.0.1:4200', token: 'own-spaces-token' },
    },
  );
  assert.equal(found.dir, process.cwd(), 'the working folder');
  assert.deepEqual(found.runtime('codex'), { home: '/home/me/.codex', program: '/usr/bin/codex' });
  assert.deepEqual(found.spaces, { address: 'tcp:127.0.0.1:4200', token: 'own-spaces-token' });
});

test("inside a Skalet, Skalet's word is the app's, whatever it gave itself", () => {
  const app = skaletApp(ENV, OWN);
  assert.equal(app.inSkalet, true);
  assert.equal(app.data, ENV.SKALET_APP_DATA);
  assert.deepEqual(app.listen('main'), { host: '127.0.0.1', port: 53111 });
});

test('on its own, no request is ever one through a front: the app decides who it is from', () => {
  const app = skaletApp({}, OWN);
  fc.assert(
    fc.property(fc.string(), fc.constantFrom('owner', 'lan'), (proxy, audience) => {
      assert.equal(app.audience({ 'x-skalet-proxy': proxy, 'x-skalet-audience': audience }), undefined);
    }),
  );
  assert.equal(app.audience(new Headers({ 'x-skalet-proxy': TOKEN, 'x-skalet-audience': 'owner' })), undefined);
});

test('what an app gives itself is checked: its names and folders, and each listener a host, a port and an address', () => {
  for (const missing of ['id', 'version', 'data', 'private'])
    assert.throws(() => skaletApp({}, { ...OWN, [missing]: '' }), new RegExp(`gives skaletApp its ${missing}`));
  for (const main of [
    { host: '', port: 8080, url: 'http://x' },
    { host: 'h', port: 0, url: 'http://x' },
    { host: 'h', port: 70_000, url: 'http://x' },
    { host: 'h', port: 80.5, url: 'http://x' },
    { host: 'h', port: 8080, url: 'not an address' },
    { host: 'h', port: 8080, url: 'ftp://x' },
  ])
    assert.throws(
      () => skaletApp({}, { ...OWN, listeners: { main } }),
      /listener main needs a host/,
      JSON.stringify(main),
    );
});

test("a request through the front is known by Skalet's token, in Node's headers or a Fetch's", () => {
  const app = skaletApp(ENV);
  assert.equal(app.audience({ 'x-skalet-proxy': TOKEN, 'x-skalet-audience': 'owner' }), 'owner');
  assert.equal(app.audience(new Headers({ 'x-skalet-proxy': TOKEN, 'x-skalet-audience': 'lan' })), 'lan');
  assert.equal(app.audience({ 'x-skalet-proxy': [TOKEN, 'x'], 'x-skalet-audience': 'lan' }), 'lan');
  assert.equal(app.audience({ 'x-skalet-audience': 'owner' }), undefined, 'no token');
  assert.equal(app.audience({ 'x-skalet-proxy': TOKEN, 'x-skalet-audience': 'admin' }), undefined, 'no such audience');
  assert.equal(app.audience(new Headers({ 'x-skalet-proxy': TOKEN })), undefined, 'no audience');
});

test('whatever a request says, only the exact token makes it one through the front', () => {
  const app = skaletApp(ENV);
  fc.assert(
    fc.property(fc.string(), fc.constantFrom('owner', 'lan'), (proxy, audience) => {
      const said = app.audience({ 'x-skalet-proxy': proxy, 'x-skalet-audience': audience });
      assert.equal(said, proxy === TOKEN ? audience : undefined);
    }),
  );
});

test('the service ends when the Skalet that started it does, and only when Skalet asks it to', () => {
  const input = new PassThrough();
  let ended = 0;
  endWithSkalet(ENV, input, () => ended++);
  input.end();
  return new Promise<void>((resolve) =>
    setImmediate(() => {
      assert.equal(ended, 1);
      const other = new PassThrough();
      endWithSkalet({ ...ENV, SKALET_EXIT_WITH_STDIN: undefined }, other, () => ended++);
      other.end();
      setImmediate(() => {
        assert.equal(ended, 1, 'not asked');
        resolve();
      });
    }),
  );
});
