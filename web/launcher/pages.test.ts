// The bar of pages in the desktop app (pages.ts): what the shell says is open, taken only as it should be, for any
// value (fast-check), and the name each page goes by: its app's, then its title, then its origin.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { inspect } from 'node:util';
import fc from 'fast-check';
import type { AppView } from './apps.ts';
import { appOf, pageName, readPages } from './pages.ts';

const notes = 'http://127.0.0.1:4110';
const board = 'http://127.0.0.1:4111';

function app(id: string, name: string, urls: (string | null)[]): AppView {
  return {
    id,
    name,
    version: '1.0.0',
    description: '',
    icon: null,
    state: 'running',
    problem: null,
    static: false,
    open: urls[0] ?? null,
    listeners: urls.map((url, at) => ({ name: 'l' + at, audience: at === 0 ? 'owner' : 'lan', url })),
    tools: 0,
    toolsOn: false,
  };
}

test('the pages the shell tells are taken as they are, and the one shown only if it is open', () => {
  const told = { open: [{ origin: notes, title: 'Notes' }], shown: notes };
  assert.deepEqual(readPages(told), told);
  assert.deepEqual(readPages({ ...told, shown: board }), { ...told, shown: null }, 'a page shown that is not open');
  assert.deepEqual(readPages({ ...told, shown: null }), { ...told, shown: null });
  assert.deepEqual(readPages({ open: [], shown: null }), { open: [], shown: null });
});

test('what is not a list of pages is none, and a page without its origin and title is left out', () => {
  for (const value of [null, undefined, 'pages', 4, [], { open: 'x' }, { shown: notes }])
    assert.deepEqual(readPages(value), { open: [], shown: null }, inspect(value));
  const told = {
    open: [
      { origin: notes },
      { title: 'Board' },
      { origin: 4, title: 'x' },
      null,
      { origin: board, title: 'Board', x: 1 },
    ],
    shown: board,
  };
  assert.deepEqual(readPages(told), { open: [{ origin: board, title: 'Board' }], shown: board });
});

test('whatever the shell sends, the pages are origins with titles, and the one shown is one of them or none', () => {
  const page = fc.record({ origin: fc.string(), title: fc.string() }, { requiredKeys: [] });
  const told = fc.oneof(
    fc.anything(),
    fc.record({ open: fc.array(fc.oneof(page, fc.anything())), shown: fc.oneof(fc.string(), fc.anything()) }),
  );
  fc.assert(
    fc.property(told, (value) => {
      const { open, shown } = readPages(value);
      for (const one of open) {
        assert.deepEqual(Object.keys(one), ['origin', 'title']);
        assert.ok(typeof one.origin === 'string' && typeof one.title === 'string');
      }
      assert.ok(shown === null || open.some((one) => one.origin === shown));
    }),
  );
});

test("a page goes by its app's name, whichever of the app's listeners it is on; else its title; else its origin", () => {
  const apps = [app('notes', 'Notes', [notes + '/', null]), app('board', 'Board', ['http://127.0.0.1:4112', board])];
  assert.equal(appOf(notes, apps)?.id, 'notes');
  assert.equal(appOf(board, apps)?.id, 'board', "the app's second listener");
  assert.equal(appOf('http://127.0.0.1:4113', apps), undefined);
  assert.equal(pageName({ origin: board, title: 'A board' }, appOf(board, apps)), 'Board');
  assert.equal(pageName({ origin: 'http://127.0.0.1:4113', title: 'An app' }, undefined), 'An app');
  assert.equal(pageName({ origin: 'http://127.0.0.1:4113', title: '' }, undefined), 'http://127.0.0.1:4113');
});
