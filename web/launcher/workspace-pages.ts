import { browserLayout } from './browser-layout.ts';
import { byId, el } from '../shared/dom.ts';
import { icon, installedApps } from './apps.ts';
import { appOf, frontChanges, NONE, pageName } from './pages.ts';
import { setupsBar } from './setups-bar.ts';
import { NO_SETUPS } from './setups.ts';
import { DRAGGED, DRAGGED_APP, stage } from './stage.ts';
import { NO_TILES, type TileAction } from './tiles.ts';

/** Wires the bar of pages, when the launcher runs in the workspace's main window. */
export function workspacePages() {
  const workspace = browserLayout();
  /** The page a launcher dialog hid, to restore on a regular dismissal. Choosing the menu clears it. */
  const home = byId('app-menu');
  home.hidden = false;
  home.addEventListener('click', () => {
    for (const dialog of document.querySelectorAll<HTMLDialogElement>('dialog[open]')) dialog.close();
    workspace.show(null);
  });

  document.body.classList.add('workspace');
  const nav = byId('pages');
  const bar = byId('top');
  const side = byId('sidebar');
  /** The bar of open apps at the bottom, as a dock, when the person put it there. */
  const dock = el('div', { id: 'dock', class: 'dock' });
  dock.hidden = true;
  document.body.append(dock);
  let current = NONE;
  let tiles = NO_TILES;
  let setups = NO_SETUPS;
  const ask = (action: TileAction) => workspace.tiles(action);
  const panes = stage(ask);
  const dots = setupsBar((action) => workspace.setups(action));
  if (dots) bar.insertBefore(dots.element, bar.querySelector('.actions'));

  const room = () => {
    const bottom = dock.hidden ? 0 : dock.offsetHeight;
    document.body.style.setProperty('--dock', `${String(bottom)}px`);
    workspace.inset(bar.getBoundingClientRect().bottom, side.hidden ? 0 : side.offsetWidth, bottom);
  };
  /** The bar of open apps where the person put it: in the bar at the top, or in the dock at the bottom. */
  const placeBar = () => {
    const bottom = setups.bar === 'bottom';
    document.body.classList.toggle('bar-bottom', bottom);
    if (bottom && nav.parentElement !== dock) dock.append(nav);
    if (!bottom && nav.parentElement !== bar) bar.insertBefore(nav, dots?.element ?? bar.querySelector('.actions'));
    dock.hidden = !bottom || nav.hidden;
  };
  /** A tab's menu, which the launcher draws over the panes: at the pointer, or below its ⋯. */
  const menu = (origin: string, x: number, y: number) =>
    ask({ do: 'menu', origin, x: Math.max(0, Math.round(x)), y: Math.max(0, Math.round(y)) });
  const draw = () => {
    const { open, shown } = current;
    nav.hidden = open.length === 0;
    document.body.classList.toggle('showing', shown !== null || tiles.visible);
    const at = (here: boolean) => (here ? { 'aria-current': 'page' } : {});
    const apps = panes ? !tiles.visible : shown === null;
    if (apps) home.setAttribute('aria-current', 'page');
    else home.removeAttribute('aria-current');
    const items = open.map((page) => {
      const app = appOf(page.origin, installedApps());
      const name = pageName(page, app);
      const inPane = tiles.visible && tiles.panes.some((pane) => pane.origin === page.origin);
      const button = el(
        'button',
        {
          class: inPane ? 'page in-pane' : 'page',
          type: 'button',
          title: name,
          ...at(page.origin === shown),
          ...(panes ? { draggable: 'true' } : {}),
        },
        app ? icon(app) : null,
        el('span', {}, name),
      );
      button.addEventListener('click', () => workspace.show(page.origin));
      const close = el('button', { class: 'page-close', type: 'button', 'aria-label': 'Close ' + name }, '×');
      close.addEventListener('click', () => workspace.close(page.origin));
      if (!panes) return el('span', { class: 'page-item' }, button, close);
      button.addEventListener('contextmenu', (event) => {
        event.preventDefault();
        menu(page.origin, event.clientX, event.clientY);
      });
      button.addEventListener('dragstart', (event) => {
        event.dataTransfer?.setData(DRAGGED, page.origin);
        if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move';
        panes.dragging(page.origin);
      });
      button.addEventListener('dragend', () => panes.dragging(null));
      const more = el(
        'button',
        { class: 'page-more', type: 'button', 'aria-label': 'More for ' + name, 'aria-haspopup': 'menu' },
        '⋯',
      );
      more.addEventListener('click', () => {
        const box = more.getBoundingClientRect();
        menu(page.origin, box.left, box.bottom);
      });
      return el('span', { class: 'page-item' }, button, more, close);
    });
    nav.replaceChildren(...items);
    placeBar();
    dots?.draw(setups);
    panes?.draw(tiles, open);
    room();
  };

  const opened = frontChanges(installedApps);
  workspace.onPages((value) => {
    current = value;
    tiles = value.tiles;
    setups = value.setups;
    draw();
    opened(value);
  });
  // An app's tile dragged onto a pane keeps the pane as the app's place: the pages step aside while it is dragged.
  if (panes) {
    document.addEventListener('dragstart', (event) => {
      const tile = event.target instanceof Element ? event.target.closest('#apps .tile a.tile-open') : null;
      const url = tile instanceof HTMLAnchorElement ? tile.href : '';
      if (!url || !event.dataTransfer) return;
      event.dataTransfer.setData(DRAGGED_APP, url);
      event.dataTransfer.effectAllowed = 'copyMove';
      panes.draggingApp(url);
    });
    document.addEventListener('dragend', () => panes.draggingApp(null));
  }
  document.addEventListener('skalet:apps', draw);
  document.addEventListener('skalet:kept-views', draw);
  new ResizeObserver(room).observe(bar);
  new ResizeObserver(room).observe(side);
  new ResizeObserver(room).observe(dock);
  new MutationObserver(room).observe(side, { attributes: true, attributeFilter: ['hidden'] });
  room();
}
