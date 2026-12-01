// The panes' stage in the desktop app's main window: what the launcher draws under and between the panes the shell
// tiles its window into (tiles.ts, desktop/src/tiles.ts). The apps' pages lie over it, so only the gaps between them
// show it: there, one thin line, which a drag moves and a double-click evens out, and the focused pane's edge in the
// accent's colour. A pane that shows no page yet shows what it could: the pages open, and the apps. While a tab is
// dragged, the pages step aside, and each pane shows where the page would land. Its elements are kept by their pane's
// or split's id from one drawing to the next, so a separator being dragged keeps the pointer.
import { el } from '../shared/dom.ts';
import { installedApps } from './apps.ts';
import { appOf, pageName, type OpenPage } from './pages.ts';
import {
  dropAction,
  focusedPane,
  ratioAt,
  zoneAt,
  zoneBox,
  type Box,
  type PaneView,
  type SeparatorView,
  type TileAction,
  type TilesView,
  type Zone,
} from './tiles.ts';

/** The type a dragged tab carries its page's origin as. */
export const DRAGGED = 'application/x-skalet-page';

/** Places an element at a box of the window, as the stage's own child. */
function at(node: HTMLElement, box: Box, room: Box, grow = 0) {
  node.style.left = `${box.x - room.x - grow}px`;
  node.style.top = `${box.y - room.y - grow}px`;
  node.style.width = `${box.width + 2 * grow}px`;
  node.style.height = `${box.height + 2 * grow}px`;
}

export type Stage = {
  draw(tiles: TilesView, open: readonly OpenPage[]): void;
  /** The origin of the tab being dragged, which the drop zones take; null once it is dropped or let go. */
  dragging(origin: string | null): void;
};

export function stage(ask: (action: TileAction) => void): Stage {
  // Three layers: under the lines, the focused pane's edge and the panes with no page; the lines, kept as they are; and
  // over them, while a tab is dragged, where it would land.
  const under = el('div', { class: 'stage-layer' });
  const above = el('div', { class: 'stage-layer' });
  const lining = el('div', { class: 'stage-layer' });
  const root = el('div', { id: 'stage', class: 'stage' }, under, lining, above);
  root.hidden = true;
  document.body.append(root);
  const lines = new Map<string, HTMLElement>();
  const views = new Map<string, SeparatorView>();
  let current: TilesView | undefined;
  let dragged: string | null = null;

  /** A separator's line: dragged to resize its split, double-clicked to even it out. */
  function line(id: string): HTMLElement {
    const known = lines.get(id);
    if (known) return known;
    const node = el('div', { class: 'split-line', role: 'separator', title: 'Drag to resize. Double-click to even.' });
    let frame = 0;
    let last: { x: number; y: number } | undefined;
    node.addEventListener('pointerdown', (event) => {
      if (event.button !== 0) return;
      event.preventDefault();
      node.setPointerCapture(event.pointerId);
      node.classList.add('dragging');
    });
    node.addEventListener('pointermove', (event) => {
      if (!node.hasPointerCapture(event.pointerId)) return;
      last = { x: event.clientX, y: event.clientY };
      if (frame) return;
      frame = requestAnimationFrame(() => {
        frame = 0;
        const separator = views.get(id);
        if (separator && last) ask({ do: 'resize', split: id, ratio: ratioAt(separator, last.x, last.y) });
      });
    });
    const release = (event: PointerEvent) => {
      if (node.hasPointerCapture(event.pointerId)) node.releasePointerCapture(event.pointerId);
      node.classList.remove('dragging');
    };
    node.addEventListener('pointerup', release);
    node.addEventListener('pointercancel', release);
    node.addEventListener('dblclick', () => ask({ do: 'even', split: id }));
    lines.set(id, node);
    return node;
  }

  /** What a pane with no page shows: the pages open elsewhere and the apps, each a button that shows it there. */
  function empty(pane: PaneView, tiles: TilesView, open: readonly OpenPage[]): HTMLElement {
    const shown = new Set(tiles.panes.map((each) => each.origin));
    const apps = installedApps();
    const choices: HTMLElement[] = [];
    for (const page of open) {
      if (shown.has(page.origin)) continue;
      const button = el('button', { type: 'button' }, pageName(page, appOf(page.origin, apps)));
      button.addEventListener('click', () => ask({ do: 'place', pane: pane.id, url: page.origin + '/' }));
      choices.push(button);
    }
    const opened = new Set(open.map((page) => page.origin));
    for (const app of apps) {
      const origin = app.open ? URL.parse(app.open)?.origin : undefined;
      if (!app.open || !origin || opened.has(origin)) continue;
      const address = app.open;
      const button = el('button', { type: 'button' }, app.name);
      button.addEventListener('click', () => ask({ do: 'place', pane: pane.id, url: address }));
      choices.push(button);
    }
    const node = el(
      'div',
      { class: 'split-empty', 'data-pane': pane.id },
      el('p', {}, 'Choose what this pane shows, or drag a tab here.'),
      el('div', { class: 'split-choices' }, ...choices),
    );
    node.addEventListener('pointerdown', () => ask({ do: 'focus', pane: pane.id }));
    return node;
  }

  /** Where the dragged page would land on a pane (or on the room, with no panes), shown as the pointer moves. */
  function dropZone(pane: PaneView | undefined, box: Box, room: Box, name: string): HTMLElement {
    const node = el('div', { class: 'split-drop', ...(pane ? { 'data-pane': pane.id } : {}) }, el('span', {}, name));
    const mark = el('div', { class: 'split-zone' });
    mark.hidden = true;
    node.append(mark);
    at(node, box, room);
    let zone: Zone = 'middle';
    node.addEventListener('dragover', (event) => {
      if (!event.dataTransfer?.types.includes(DRAGGED)) return;
      event.preventDefault();
      event.dataTransfer.dropEffect = 'move';
      zone = pane ? zoneAt(box, event.clientX, event.clientY) : 'middle';
      mark.hidden = false;
      at(mark, zoneBox(box, zone), box);
    });
    node.addEventListener('dragleave', () => {
      mark.hidden = true;
    });
    node.addEventListener('drop', (event) => {
      const origin = event.dataTransfer?.getData(DRAGGED) || dragged;
      if (!origin) return;
      event.preventDefault();
      dragged = null;
      ask(dropAction(pane, zone, origin));
    });
    return node;
  }

  function draw(tiles: TilesView, open: readonly OpenPage[]) {
    current = tiles;
    root.hidden = !tiles.visible;
    if (!tiles.visible) return;
    const room = tiles.room;
    at(root, room, { x: 0, y: 0, width: 0, height: 0 });
    const names = new Map(open.map((page) => [page.origin, pageName(page, appOf(page.origin, installedApps()))]));
    const children: HTMLElement[] = [];
    const drops: HTMLElement[] = [];
    const focus = focusedPane(tiles);
    if (focus) {
      const edge = el('div', { class: 'split-focus' });
      at(edge, focus.rect, room, 1);
      children.push(edge);
    }
    for (const pane of tiles.panes)
      if (pane.origin === null) {
        const node = empty(pane, tiles, open);
        at(node, pane.rect, room);
        children.push(node);
      }
    views.clear();
    for (const separator of tiles.separators) {
      views.set(separator.id, separator);
      const node = line(separator.id);
      node.dataset.dir = separator.dir;
      node.setAttribute('aria-orientation', separator.dir === 'row' ? 'vertical' : 'horizontal');
      at(node, separator.gap, room);
      if (!node.isConnected) lining.append(node);
    }
    for (const [id, node] of lines)
      if (!views.has(id)) {
        node.remove();
        lines.delete(id);
      }
    if (tiles.lifted) {
      if (tiles.panes.length === 0) drops.push(dropZone(undefined, room, room, 'Drop here to show it'));
      for (const pane of tiles.panes)
        drops.push(dropZone(pane, pane.rect, room, (pane.origin && names.get(pane.origin)) || 'Empty pane'));
    }
    under.replaceChildren(...children);
    above.replaceChildren(...drops);
  }

  return {
    draw,
    dragging: (origin) => {
      dragged = origin;
      if (origin === null && current?.lifted) ask({ do: 'lift', on: false });
      if (origin !== null) ask({ do: 'lift', on: true });
    },
  };
}
