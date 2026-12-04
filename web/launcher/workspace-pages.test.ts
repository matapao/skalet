// The workspace's main window as the launcher draws it (workspace-pages.ts), with its sidebar and its own styles, on a
// stand-in Skalet whose open apps sit in the dock: whichever way an app comes to the front, the document hears which,
// and the sidebar suggests for it, clear of the dock however tall the dock grows; nothing of Skalet's shows over it.
import assert from '../testing/assert.ts';
import { test, type TestContext } from '../testing/runner.ts';
import { byId, el } from '../shared/dom.ts';
import base from '../shared/base.css' with { type: 'text' };
import layout from './layout.css' with { type: 'text' };
import sidebarStyle from './sidebar.css' with { type: 'text' };
import tiles from './tiles.css' with { type: 'text' };
import { renderApps } from './apps.ts';
import { sidebar } from './sidebar.ts';
import { showSuggestions, suggestionsBox } from './suggestions.ts';
import { workspacePages } from './workspace-pages.ts';
import { workspaceReady } from './workspace-store.ts';

const notes = 'http://127.0.0.1:4110';
const board = 'http://127.0.0.1:4111';
const ADD = '<li class="tile add"><button class="tile-open" type="button">Add an app</button></li>';

/** An app's box as Skalet's fragment of the apps has it (internal/launcherview/apps.gohtml). */
function box(id: string, name: string, origin: string) {
  const model = {
    id,
    name,
    version: '1.0.0',
    description: '',
    icon: null,
    problem: null,
    open: origin + '/',
    listeners: [{ name: 'main', audience: 'owner', url: origin }],
  };
  return el(
    'li',
    { class: 'tile', 'data-app': id, 'data-model': JSON.stringify(model) },
    el('a', { class: 'tile-open', href: origin + '/' }, el('span', { 'data-icon': '' }), el('span', {}, name)),
    el('button', { class: 'more', type: 'button', 'aria-expanded': 'false' }, '⋯'),
    el('template'),
  ).outerHTML;
}

/** What Skalet suggests: for Notes, a sentence and an action, as long as one runs; for the App menu, its own. */
const SUGGESTED: Record<string, unknown[]> = {
  '/api/suggestions?app=notes': [
    {
      id: 'dock-test:notes',
      text: 'Notes works with a runtime: sign in to it once in Settings, and every app that asks for it can use it.',
      action: { label: 'Settings', open: 'settings' },
    },
  ],
  '/api/suggestions?app=board': [{ id: 'dock-test:board', text: 'Board: its listener is down.' }],
  '/api/suggestions': [{ id: 'dock-test:skalet', text: 'Skalet suggests this.' }],
};

const json = (value: unknown, status = 200) =>
  new Response(JSON.stringify(value), { status, headers: { 'content-type': 'application/json' } });

/** Skalet as the launcher calls it: the apps, the suggestions, the sidebar's sessions and runtimes (none), and the
 *  workspace's actions with the bar at the bottom, on two setups: one app at a time, and two panes with no page. It
 *  notes what it is asked, and counts the actions it answers. */
function skalet(t: TestContext, apps: { fragment: string }) {
  let open: string[] = [];
  let front: string | null = null;
  let visible = false;
  let current = 'w1';
  const answered = { count: 0, asked: [] as string[] };
  t.mock.method(globalThis, 'fetch', async (path: string, init: RequestInit = {}) => {
    answered.asked.push(path);
    const fragment = new Headers(init.headers).get('Accept') === 'text/vnd.skalet.fragment+html';
    if (path === '/api/apps' && fragment)
      return new Response(apps.fragment, { status: 200, headers: { 'content-type': 'text/html; charset=utf-8' } });
    if (path in SUGGESTED) return json({ suggestions: SUGGESTED[path] });
    if (path === '/api/apps') return json({ apps: [] });
    if (path === '/api/sessions') return json({ sessions: [] });
    if (path === '/api/settings') return json({ name: 'Skalet' });
    if (path === '/api/assistant/runtimes') return json({ runtimes: [] });
    // A view kept from the sidebar: it reopens from the sidebar's shelf, and no pane is kept for it.
    if (path === '/api/workspace')
      return json({ revision: 0, views: { orders: { title: 'Orders', panes: [{ title: 'Orders', html: '<p>1</p>' }] } } });
    if (path !== '/api/workspace/actions') return json({ error: 'Not in this test.' }, 404);
    const action = JSON.parse(String(init.body)) as { do: string; url?: string; origin?: string; setup?: string };
    if (action.do === 'show' && action.setup) {
      current = action.setup;
      visible = true;
    }
    if (action.do === 'open' && action.url) {
      current = 'w1';
      front = new URL(action.url).origin;
      if (!open.includes(front)) open.push(front);
      visible = true;
    }
    if (action.do === 'home') visible = false;
    if (action.do === 'close') {
      open = open.filter((origin) => origin !== action.origin);
      if (front === action.origin) front = open.at(-1) ?? null;
      visible &&= front !== null;
    }
    answered.count++;
    const pane = front === null ? null : { kind: 'pane', id: 'p1', origin: front };
    const single = { id: 'w1', name: 'Single', kind: 'single', tiles: { root: pane, focus: pane && 'p1' } };
    const vacant = (id: string) => ({ kind: 'pane', id, origin: null });
    const halves = { kind: 'split', id: 's1', dir: 'row', ratio: 0.5, first: vacant('p2'), second: vacant('p3') };
    const multi = { id: 'w2', name: 'Side by side', kind: 'multi', tiles: { root: halves, focus: 'p2' } };
    const setups = { list: [single, multi], current, start: 'last', bar: 'bottom' };
    return json({ revision: answered.count, layout: { layout: setups, pages: open.map((o) => o + '/'), visible } });
  });
  return answered;
}

/** The launcher's page as index.html has it, as far as the workspace and the sidebar use it. */
function launcher() {
  const side = el('aside', { id: 'sidebar', class: 'sidebar' });
  side.hidden = true;
  const kept = el('section', { id: 'saved-views' });
  kept.hidden = true;
  document.body.append(
    el(
      'header',
      { id: 'top', class: 'top' },
      el('h1', {}, 'Skalet'),
      el('button', { id: 'app-menu', type: 'button', class: 'page' }, 'App menu'),
      el('nav', { id: 'pages', class: 'pages' }),
      el('div', { class: 'actions' }, el('button', { id: 'sidebar-button', type: 'button' }, 'Sidebar')),
    ),
    el('main', {}, kept, el('ul', { id: 'apps', class: 'tiles' })),
    side,
  );
}

/** What the document hears next of the app in front. */
const heard = () =>
  new Promise<unknown>((resolve) => {
    const hear = (event: Event) => resolve(event instanceof CustomEvent ? event.detail : event);
    document.addEventListener('skalet:opened', hear, { once: true });
  });

async function until(what: string, done: () => boolean) {
  for (let tries = 0; tries < 300; tries++) {
    if (done()) return;
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  throw new Error(what + ' did not happen');
}

/** Each suggestion is in the sidebar, ends above the dock, and is what the window shows at its middle. */
function clearOfTheDock() {
  const chips = [...document.querySelectorAll('.suggestion')];
  assert.ok(chips.length > 0 && suggestionsBox.checkVisibility(), 'the sidebar shows its suggestions');
  const dock = byId('dock').getBoundingClientRect();
  for (const chip of chips) {
    assert.ok(byId('sidebar').contains(chip), 'a suggestion shows only in the sidebar');
    const { x, y, width, height, bottom } = chip.getBoundingClientRect();
    assert.ok(bottom <= dock.top, `a suggestion ends at ${String(bottom)}, past the dock's top at ${String(dock.top)}`);
    const seen = document.elementFromPoint(x + width / 2, y + height / 2);
    assert.ok(seen !== null && chip.contains(seen), 'a suggestion lies under ' + String(seen?.nodeName));
  }
}

test('an app put in front from its box, the sidebar or the dock is heard; the sidebar suggests for it', async (t) => {
  const style = el('style', {}, base + layout + sidebarStyle + tiles);
  document.head.append(style);
  t.after(() => {
    style.remove();
    document.body.removeAttribute('class');
    document.body.removeAttribute('style');
  });
  // A link the launcher would follow, in place of its page, would end the tests: none is.
  let followed = false;
  const follow = (event: Event) => {
    if (!(event.target instanceof Element) || !event.target.closest('a[href]') || event.defaultPrevented) return;
    event.preventDefault();
    followed = true;
  };
  window.addEventListener('click', follow);
  t.after(() => window.removeEventListener('click', follow));
  // As the launcher's start has it (main.ts).
  const suggest = (event: Event) => {
    if (event instanceof CustomEvent && typeof event.detail === 'string')
      void showSuggestions(() => undefined, event.detail);
  };
  document.addEventListener('skalet:opened', suggest);
  t.after(() => document.removeEventListener('skalet:opened', suggest));
  const apps = { fragment: box('notes', 'Notes', notes) + box('board', 'Board', board) + ADD };
  const answered = skalet(t, apps);
  launcher();
  await workspaceReady();
  workspacePages();
  await renderApps(byId('apps'));
  sidebar(() => undefined);

  const fronts: unknown[] = [];
  let next = heard();
  document.querySelector<HTMLElement>('#apps a.tile-open')?.click();
  fronts.push(await next);
  next = heard();
  document.dispatchEvent(new CustomEvent('skalet:open-app', { detail: board + '/' }));
  fronts.push(await next);
  await until("Board's suggestions", () => suggestionsBox.textContent.includes('Board'));
  next = heard();
  document.querySelector<HTMLElement>('#dock button.page[title="Notes"]')?.click();
  fronts.push(await next);
  assert.deepEqual(fronts, ['notes', 'board', 'notes'], 'the App menu, the sidebar, then the dock');
  assert.ok(!followed, "an app's box opens it in the workspace");
  await until("Notes' suggestions", () => suggestionsBox.textContent.includes('Notes works'));
  assert.ok(!suggestionsBox.checkVisibility(), 'with the sidebar closed, nothing of it shows over the app');

  byId('sidebar-button').click();
  await until('the sidebar opening', () => document.activeElement === document.getElementById('ask'));
  const dock = byId('dock');
  // The dock as it is, and grown as larger text would grow it.
  for (const grown of ['', '6rem']) {
    byId('pages').style.minHeight = grown;
    const room = () => document.body.style.getPropertyValue('--dock') === `${String(dock.offsetHeight)}px`;
    await until('the dock taking its room', room);
    clearOfTheDock();
  }
  next = heard();
  byId('app-menu').click();
  assert.equal(await next, '', 'the App menu is no app');
  await until("Skalet's own suggestions", () => suggestionsBox.textContent.includes('Skalet suggests'));
  clearOfTheDock();

  // Two panes with no page in them: each offers the apps, and nothing of the sidebar's, its kept view included.
  byId('sidebar-button').click();
  const asked = answered.asked.length;
  document.querySelector<HTMLElement>('.setup-dot[title="Side by side"]')?.click();
  await until('two vacant panes', () => document.querySelectorAll('#stage .split-home').length === 2);
  for (const pane of document.querySelectorAll('#stage .split-home')) {
    assert.equal(pane.firstElementChild?.getAttribute('aria-label'), 'Pane app menu');
    const offered = [...pane.querySelectorAll('.pane-actions button')].map((button) => button.textContent);
    assert.deepEqual(offered, ['Notes', 'Board', 'Add an app'], 'a vacant pane offers ' + offered.join(', '));
  }
  assert.ok(byId('saved-views').textContent.includes('Orders'), "the sidebar's shelf has the view kept");
  assert.ok(!answered.asked.slice(asked).includes('/api/sessions'), "a vacant pane asks for none of the sidebar's");

  // The apps and their pages go, so that nothing here acts on the tests after.
  for (const name of ['Notes', 'Board']) {
    const before = answered.count;
    document.querySelector<HTMLElement>(`#dock button.page-close[aria-label="Close ${name}"]`)?.click();
    await until(name + ' closing', () => answered.count > before);
  }
  const before = answered.count;
  apps.fragment = ADD;
  await renderApps(byId('apps'));
  await until('the workspace taking no apps', () => answered.count > before && !document.querySelector('iframe'));
});
