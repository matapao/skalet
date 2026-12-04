// Launcher content in a pane that has no open page: the apps. It is usable before any app is installed.
import { keptMenuEntries } from './views.ts';
import { byId, dialogById, el } from '../shared/dom.ts';
import { icon, installedApps } from './apps.ts';
import { appOf, pageName, type OpenPage } from './pages.ts';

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

