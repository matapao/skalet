// Where the shell's pages may go (routes.ts): the launcher's origin, apps' own pages on loopback, blank pages, the web
// in the system browser, and nothing else.
import assert from 'node:assert/strict';
import test from 'node:test';
import { launcherOrigin, mayNavigate, mayOpen, place } from '../src/routes.js';

const launcher = 'http://127.0.0.1:41000';

test('only plain http on 127.0.0.1 with a port is taken as the launcher', () => {
  assert.equal(launcherOrigin('http://127.0.0.1:41000'), launcher);
  assert.equal(launcherOrigin('http://127.0.0.1:41000/'), launcher);
  const refused = [
    'https://127.0.0.1:41000',
    'http://example.com:41000',
    'http://localhost:41000',
    'http://[::1]:41000',
    'http://192.168.1.20:41000',
    'http://127.0.0.1',
    'http://127.0.0.1:0',
    'http://127.0.0.1:80',
    'http://user:secret@127.0.0.1:41000',
    'http://127.0.0.1.example.com:41000',
    'file:///tmp/launcher',
    'not an address',
  ];
  for (const address of refused) assert.equal(launcherOrigin(address), undefined, address);
});

test("the main window stays on the launcher's origin", () => {
  assert.equal(place(launcher + '/?app=1#x', launcher), 'launcher');
  assert.ok(mayNavigate(place(launcher + '/api/health', launcher), true));
  for (const url of ['http://127.0.0.1:41001/', 'http://localhost:41000/', 'https://example.com/', 'about:blank'])
    assert.ok(!mayNavigate(place(url, launcher), true), url);
});

test("child windows open on the launcher, an app's own loopback origin or a blank page, and may navigate there", () => {
  const allowed = [
    '',
    'about:blank',
    launcher + '/x',
    'http://127.0.0.1:41001/notes/#today',
    'http://localhost:4174/',
    'http://[::1]:4174/',
  ];
  for (const url of allowed) {
    assert.ok(mayOpen(place(url, launcher)), url);
    assert.ok(mayNavigate(place(url, launcher), false), url);
  }
  assert.equal(place('http://localhost:41000/', launcher), 'local', "the launcher's port by another name is local");
});

test('other web addresses are for the system browser, and other schemes for nothing', () => {
  const web = [
    'https://example.com/',
    'http://192.168.1.20:4174/join/a',
    'https://127.0.0.1:41000/',
    'http://127.0.0.1/',
    'http://localhost/',
    'http://127.0.0.1.example.com:41000/',
    'http://127.0.0.1:41000@example.com/',
  ];
  for (const url of web) assert.equal(place(url, launcher), 'web', url);
  const other = [
    'file:///etc/hosts',
    'javascript:alert(1)',
    'data:text/html,hi',
    'mailto:a@example.com',
    'chrome://gpu',
    'skalet-test://elsewhere',
    'x',
  ];
  for (const url of other) assert.equal(place(url, launcher), 'other', url);
  for (const where of ['web', 'other'] as const) {
    assert.ok(!mayOpen(where));
    assert.ok(!mayNavigate(where, false) && !mayNavigate(where, true));
  }
});

test('before Skalet has started, nothing is the launcher', () => {
  assert.equal(place(launcher + '/', ''), 'local');
  assert.ok(!mayNavigate(place(launcher + '/', ''), true));
});
