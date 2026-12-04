// Where the launcher keeps the grant a ticket opens: a window opened here keeps it in the browser's storage for the
// launcher, one opened over SSH in its tab alone; and it goes only to the launcher's own API. A ready launcher's page
// prepares its install, so the installed window pairs on its own.
import assert from '../testing/assert.ts';
import test from '../testing/runner.ts';
import { el } from './dom.ts';
import { browserReady, ownerFetch, useTicket } from './browser.ts';

test('a grant opened for a tab stays in the tab, and one opened here in the launcher’s storage', async (t) => {
  const KEY = 'skalet-browser-access';
  const clear = () => {
    localStorage.removeItem(KEY);
    sessionStorage.removeItem(KEY);
  };
  clear();
  t.after(clear);
  let credential = 'TAB';
  const sent: (string | null)[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    if (url === '/api/browser/redeem') return Response.json({ credential });
    sent.push(new Headers(init.headers).get('x-skalet-browser'));
    return new Response(null, { status: 204 });
  });
  assert.equal(await useTicket('one', 'sessionStorage'), true);
  assert.equal(sessionStorage.getItem(KEY), 'TAB');
  assert.equal(localStorage.getItem(KEY), null);
  credential = 'HERE';
  assert.equal(await useTicket('two'), true);
  assert.equal(localStorage.getItem(KEY), 'HERE');
  await ownerFetch('/api/health');
  await ownerFetch('/launcher/app.js');
  assert.deepEqual(sent, ['HERE', null]);
});

test('a page the launcher calls ready prepares its install, and one not ready asks nothing more', async (t) => {
  const INSTALL = 'skalet-pwa-install';
  localStorage.removeItem(INSTALL);
  const manifest = el('link', { rel: 'manifest', href: '/launcher/manifest.webmanifest' });
  document.head.prepend(manifest);
  t.after(() => {
    manifest.remove();
    localStorage.removeItem(INSTALL);
  });
  let ready = false;
  const asked: string[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string) => {
    asked.push(url);
    if (url === '/api/browser/status') return Response.json({ ready });
    if (url === '/api/browser/install/prepare') return Response.json({ selector: 'SELECTOR' });
    return new Response(null, { status: 404 });
  });
  assert.equal(await browserReady(), false);
  assert.deepEqual(asked, ['/api/browser/status']);
  ready = true;
  assert.equal(await browserReady(), true);
  assert.deepEqual(asked.slice(1), ['/api/browser/status', '/api/browser/install/prepare']);
  assert.equal(new URL(manifest.getAttribute('href') ?? '', location.href).search, '?install=SELECTOR');
  assert.equal(localStorage.getItem(INSTALL), 'SELECTOR');
});
