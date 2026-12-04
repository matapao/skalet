// Launcher content in a pane that has no open page. It is usable before any app is installed.
import { keptMenuEntries } from './views.ts';
import { api } from '../shared/api.ts';
import { byId, dialogById, el } from '../shared/dom.ts';
import { icon, installedApps } from './apps.ts';
import { appOf, pageName, type OpenPage } from './pages.ts';

type Entry = { text: string; at: string };
type History = { sessions: { entries: Entry[] }[] };
const button = (label: string, act: () => void) => {
  const node = el('button', { type: 'button' }, label);
  node.addEventListener('click', act);
  return node;
};

export function paneMenu(
  open: readonly OpenPage[],
  shown: Set<string>,
  place: (url: string) => void,
  pin: (id: string) => void,
): HTMLElement {
  const apps = installedApps();
  const items: HTMLElement[] = [];
  for (const page of open) {
    if (!shown.has(page.origin))
      items.push(button(pageName(page, appOf(page.origin, apps)), () => place(page.origin + '/')));
  }
  for (const app of apps) {
    const url = app.open;
    if (!url || open.some((page) => page.origin === URL.parse(url)?.origin)) continue;
    const launch = button(app.name, () => place(url));
    launch.prepend(icon(app));
    items.push(launch);
  }
  for (const entry of keptMenuEntries()) {
    const id = entry.dataset.view;
    if (id) items.push(button('Keep ' + (entry.textContent ?? 'view') + ' here', () => pin(id)));
  }
  return el(
    'section',
    { class: 'pane-home', 'aria-label': 'Pane app menu' },
    el('h2', {}, 'Apps'),
    el(
      'div',
      { class: 'pane-actions' },
      ...items,
      button('Add an app', () => dialogById('add').showModal()),
    ),
    button('App menu', () => byId('app-menu').click()),
  );
}

/** One live activity surface per stage, moved between redraws so an update keeps its focus and the current entries. */
export function activityPane() {
  const list = el('ul', { class: 'pane-activity' });
  const root = el(
    'section',
    { class: 'pane-home', 'aria-label': 'Recent activity' },
    el('h2', {}, 'Recent activity'),
    list,
    button('Open sidebar', () => {
      if (byId('sidebar').hidden) byId('sidebar-button').click();
    }),
  );
  let refresh: Promise<void> | undefined;
  let loaded = false;
  function load() {
    if (refresh) return;
    refresh = api<History>('/api/sessions')
      .then(({ sessions }) => {
        const rows = sessions
          .flatMap((s) => s.entries)
          .toSorted((a, b) => b.at.localeCompare(a.at))
          .slice(0, 3);
        list.replaceChildren(...rows.map((row) => el('li', {}, row.text)));
        loaded = true;
      })
      .catch(() => {
        list.replaceChildren();
      })
      .finally(() => {
        refresh = undefined;
      });
  }
  document.addEventListener('skalet:apps', () => {
    if (root.isConnected) load();
  });
  return () => {
    if (!loaded) load();
    return root;
  };
}
