// The app as the Skalet that runs it says (app.ts): its environment read as Skalet writes it (internal/apps/env.go),
// a request through the front known by its token alone (fast-check), and the service ending with Skalet.
import assert from 'node:assert/strict';
import { PassThrough } from 'node:stream';
import { test } from 'node:test';
import fc from 'fast-check';
import { endWithSkalet, NotInSkalet, skaletApp } from '../src/index.ts';

const TOKEN = '0123456789abcdef0123456789abcdef';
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

test("outside a Skalet, or with a listener's address that isn't one, it says so", () => {
  for (const name of ['SKALET_APP_ID', 'SKALET_PROXY_TOKEN', 'SKALET_APP_DATA', 'SKALET_APP_PRIVATE'])
    assert.throws(() => skaletApp({ ...ENV, [name]: undefined }), new RegExp(`${name} isn't set: an app runs inside`));
  for (const address of ['53111', ':53111', '127.0.0.1:', '127.0.0.1:0', '127.0.0.1:70000', '127.0.0.1:x'])
    assert.throws(() => skaletApp({ ...ENV, SKALET_LISTEN_MAIN: address }).listen('main'), NotInSkalet, address);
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
