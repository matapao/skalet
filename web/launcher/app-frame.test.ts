import assert from '../testing/assert.ts';
import { test } from '../testing/runner.ts';
import { el } from '../shared/dom.ts';
import { appFrame, siblingListeners } from './app-frame.ts';
import { renderApps } from './apps.ts';

const app = {
  id: 'desk',
  name: 'Desk',
  version: '0.1.0',
  description: 'A desk.',
  icon: null,
  open: 'http://127.0.0.1:4110',
  listeners: [
    { name: 'main', audience: 'owner', url: 'http://127.0.0.1:4110' },
    { name: 'frames', audience: 'owner', url: 'http://127.0.0.1:4111' },
    { name: 'previews', audience: 'owner', url: null },
    { name: 'guests', audience: 'lan', url: 'http://127.0.0.1:4112' },
  ],
  problem: null,
};

test("opening an app authorizes its other owner listeners that serve, never its guests' or the one opened", () => {
  assert.deepEqual(
    siblingListeners(app, 'main').map((l) => l.name),
    ['frames'],
  );
  assert.deepEqual(
    siblingListeners(app, 'frames').map((l) => l.name),
    ['main'],
  );
  assert.deepEqual(siblingListeners({ ...app, listeners: [app.listeners[0]] }, 'main'), []);
});

test('an app’s frame lets its page open a tab of its own, such as a provider’s sign-in, and nothing more', () => {
  const frame = appFrame('http://127.0.0.1:4999', 'http://127.0.0.1:4999/') as HTMLIFrameElement;
  assert.deepEqual([...frame.sandbox].sort(), [
    'allow-downloads',
    'allow-forms',
    'allow-modals',
    'allow-popups',
    'allow-popups-to-escape-sandbox',
    'allow-same-origin',
    'allow-scripts',
  ]);
});

test('an app’s frame opens through the ticket the launcher gives it, at the page asked', async (t) => {
  const origin = 'http://127.0.0.1:4999';
  const desk = { ...app, open: origin + '/', listeners: [{ name: 'main', audience: 'owner', url: origin }] };
  const ADD = '<li class="tile add"><button class="tile-open" type="button">Add an app</button></li>';
  const box = el(
    'li',
    { class: 'tile', 'data-app': desk.id, 'data-model': JSON.stringify(desk) },
    el('a', { class: 'tile-open', href: origin + '/' }, el('span', { 'data-icon': '' })),
    el('button', { class: 'more', type: 'button', 'aria-expanded': 'false' }, '⋯'),
    el('template'),
  ).outerHTML;
  let apps = box + ADD;
  t.mock.method(globalThis, 'fetch', async (url: string) => {
    if (url === '/api/apps')
      return new Response(apps, { status: 200, headers: { 'content-type': 'text/html; charset=utf-8' } });
    if (url === '/api/apps/desk/browser/main') return Response.json({ ticket: 'TICKET', nonce: 'NONCE', proof: 'PROOF' });
    if (url === origin + '/.skalet/listener?nonce=NONCE') return Response.json({ proof: 'PROOF' });
    return Response.json({ error: 'Not in this test.' }, { status: 404 });
  });
  const list = el('ul');
  await renderApps(list);
  t.after(async () => {
    apps = ADD;
    await renderApps(list);
  });
  const frame = appFrame(origin, origin + '/notes?day=1#top') as HTMLIFrameElement;
  document.body.append(frame);
  t.after(() => frame.remove());
  for (let tries = 0; !frame.getAttribute('src') && tries < 100; tries++)
    await new Promise((resolve) => setTimeout(resolve, 10));
  const opened = new URL(frame.getAttribute('src') ?? '');
  frame.remove();
  assert.equal(opened.origin + opened.pathname, origin + '/.skalet/open');
  assert.deepEqual(Object.fromEntries(new URLSearchParams(opened.hash.slice(1))), {
    ticket: 'TICKET',
    path: '/notes?day=1#top',
  });
});
