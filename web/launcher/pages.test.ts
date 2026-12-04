import assert from '../testing/assert.ts';
import { test } from '../testing/runner.ts';
import type { AppView } from './apps.ts';
import { appOf, frontChanges, pageName } from './pages.ts';

const notes = 'http://127.0.0.1:4110';
const board = 'http://127.0.0.1:4111';

function app(id: string, name: string, urls: (string | null)[]): AppView {
  return {
    id,
    name,
    version: '1.0.0',
    description: '',
    icon: null,
    problem: null,
    open: urls[0] ?? null,
    listeners: urls.map((url, at) => ({ name: 'l' + at, audience: at === 0 ? 'owner' : 'lan', url })),
  };
}

test("a page goes by its app's name, whichever of the app's listeners it is on; else its title; else its origin", () => {
  const apps = [app('notes', 'Notes', [notes + '/', null]), app('board', 'Board', ['http://127.0.0.1:4112', board])];
  assert.equal(appOf(notes, apps)?.id, 'notes');
  assert.equal(appOf(board, apps)?.id, 'board', "the app's second listener");
  assert.equal(appOf('http://127.0.0.1:4113', apps), undefined);
  assert.equal(pageName({ origin: board, title: 'A board' }, appOf(board, apps)), 'Board');
  assert.equal(pageName({ origin: 'http://127.0.0.1:4113', title: 'An app' }, undefined), 'An app');
  assert.equal(pageName({ origin: 'http://127.0.0.1:4113', title: '' }, undefined), 'http://127.0.0.1:4113');
});

test('the document hears which app came to the front, once, by any of its pages; and the App menu as no app', (t) => {
  const apps = [app('notes', 'Notes', [notes + '/', null]), app('board', 'Board', ['http://127.0.0.1:4112', board])];
  const heard: unknown[] = [];
  const hear = (event: Event) => heard.push(event instanceof CustomEvent ? event.detail : event);
  document.addEventListener('skalet:opened', hear);
  t.after(() => document.removeEventListener('skalet:opened', hear));
  const opened = frontChanges(() => apps);
  const front = (shown: string | null) => opened({ open: [], shown });
  front(null); // the App menu, as the launcher starts
  front(notes); // an app's tile
  front(notes); // drawn again, as on a resize
  front(board); // the dock
  front('http://127.0.0.1:4112'); // the same app's other page
  front(null); // the App menu
  front('http://127.0.0.1:4113'); // a page no app serves
  assert.deepEqual(heard, ['notes', 'board', '']);
});
