// The launcher in Skalet's desktop app. There, an app the launcher opens shows in the same window, below the
// launcher's bar, in a page of its own on its own origin (the shell's pages: desktop/src/pages.ts), tiled with the
// others in panes as a terminal's are (stage.ts). The bar lists the pages open by their apps' names: a click shows one,
// Apps shows the launcher's apps, and × closes one; ⋯ or a right-click opens its menu (Split Right, Split Down, Close
// Pane), and a tab dragged onto a pane shows its page beside it or in it. The pages leave the room the bar and the
// sidebar take, and step aside while one of the launcher's dialogs is open. In a browser there is no shell and no such
// bar: an app opens in a tab of its own.
import { byId, el } from '../shared/dom.ts';
import { icon, installedApps } from './apps.ts';
import { appOf, NONE, pageName, readPages } from './pages.ts';
import { DRAGGED, stage } from './stage.ts';
import { NO_TILES, readTiles, type TileAction } from './tiles.ts';

/** The shell's way, from its preload (desktop/src/preload.cts); tiles comes with the shell that tiles its pages. */
type Shell = {
  show(origin: string | null): void;
  close(origin: string): void;
  inset(top: number, right: number): void;
  onPages(listener: (pages: unknown) => void): void;
  tiles?: (action: TileAction) => void;
};

/** The desktop app's way to open another Skalet, by its SSH destination, in a window of its own; undefined in a browser,
 *  or in a desktop app from before it could. */
export function connectAnother(): ((destination: string) => void) | undefined {
  const value: unknown = Reflect.get(window, 'skaletDesktop');
  if (typeof value !== 'object' || value === null) return undefined;
  const connect: unknown = Reflect.get(value, 'connect');
  return typeof connect === 'function' ? (destination) => void Reflect.apply(connect, value, [destination]) : undefined;
}

/** The shell's way, when the launcher runs in the desktop app's main window. */
function shell(): Shell | undefined {
  const value: unknown = Reflect.get(window, 'skaletDesktop');
  if (typeof value !== 'object' || value === null) return undefined;
  const calls = ['show', 'close', 'inset', 'onPages'];
  return calls.every((name) => typeof Reflect.get(value, name) === 'function') ? (value as Shell) : undefined;
}

/** Wires the bar of pages, when the launcher runs in the desktop app's main window. */
export function desktopPages() {
  const desktop = shell();
  if (!desktop) return;
  document.body.classList.add('desktop');
  const nav = byId('pages');
  const bar = byId('top');
  const side = byId('sidebar');
  let current = NONE;
  let tiles = NO_TILES;
  /** The page a dialog of the launcher hid while it is open, to show again once none is. */
  let held: string | null = null;
  const ask = (action: TileAction) => desktop.tiles?.(action);
  const panes = desktop.tiles ? stage(ask) : undefined;

  const room = () => desktop.inset(bar.getBoundingClientRect().bottom, side.hidden ? 0 : side.offsetWidth);
  /** A tab's menu, which the shell draws over the panes: at the pointer, or below its ⋯. */
  const menu = (origin: string, x: number, y: number) =>
    ask({ do: 'menu', origin, x: Math.max(0, Math.round(x)), y: Math.max(0, Math.round(y)) });
  const draw = () => {
    const { open, shown } = current;
    nav.hidden = open.length === 0;
    document.body.classList.toggle('showing', shown !== null);
    const at = (here: boolean) => (here ? { 'aria-current': 'page' } : {});
    const apps = panes ? !tiles.visible : shown === null;
    const home = el('button', { class: 'page', type: 'button', ...at(apps) }, el('span', {}, 'Apps'));
    home.addEventListener('click', () => desktop.show(null));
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
      button.addEventListener('click', () => desktop.show(page.origin));
      const close = el('button', { class: 'page-close', type: 'button', 'aria-label': 'Close ' + name }, '×');
      close.addEventListener('click', () => desktop.close(page.origin));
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
    nav.replaceChildren(home, ...items);
    panes?.draw(tiles, open);
    room();
  };

  desktop.onPages((value) => {
    current = readPages(value);
    tiles = readTiles(typeof value === 'object' && value !== null ? Reflect.get(value, 'tiles') : undefined);
    draw();
  });
  document.addEventListener('skalet:apps', draw);
  new ResizeObserver(room).observe(bar);
  new ResizeObserver(room).observe(side);
  new MutationObserver(room).observe(side, { attributes: true, attributeFilter: ['hidden'] });
  const dialogs = [...document.querySelectorAll('dialog')];
  new MutationObserver(() => {
    const open = dialogs.some((dialog) => dialog.open);
    if (open && current.shown !== null) {
      held = current.shown;
      desktop.show(null);
    } else if (!open && held !== null) {
      desktop.show(held);
      held = null;
    }
  }).observe(document.body, { subtree: true, attributes: true, attributeFilter: ['open'] });
  room();
}
