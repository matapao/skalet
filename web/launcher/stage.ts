// The panes' stage in the workspace's main window: what the launcher draws under and between the panes the workspace
// tiles its window into (tiles.ts, layout/tiles.ts). The apps' pages lie over it, so only the gaps between them
// show it: there, one thin line, which a drag moves and a double-click evens out, and the focused pane's edge in the
// accent's colour. A pane that shows no page yet shows what it could: the pages open, and the apps; or, when it is a
// place kept for an app, that app's icon and name, which open it there. While a tab or an app's tile is dragged, the
// pages step aside, and each pane shows where it would land; an app dropped there keeps the pane as its place. Its
// elements are kept by their pane's or split's id from one drawing to the next, so a separator being dragged keeps the
// pointer.
import { el } from '../shared/dom.ts';
import { icon, installedApps } from './apps.ts';
import { keptMenuEntries } from './views.ts';
import { keptViews } from './workspace-store.ts';
import { viewFrames } from './view-frames.ts';
import { activityPane, paneMenu } from './pane-menu.ts';
import { appOf, pageName, type OpenPage } from './pages.ts';
import {
  dropAction,
  dropAppAction,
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
/** The type a dragged app's tile carries the address it opens at as. */
export const DRAGGED_APP = 'application/x-skalet-app';

/** Places an element at a box of the window, as the stage's own child. */
function at(node: HTMLElement, box: Box, room: Box, grow = 0) {
  node.style.left = `${box.x - room.x - grow}px`;
  node.style.top = `${box.y - room.y - grow}px`;
  node.style.width = `${box.width + 2 * grow}px`;
  node.style.height = `${box.height + 2 * grow}px`;
}

type Stage = {
  draw(tiles: TilesView, open: readonly OpenPage[]): void;
  /** The origin of the tab being dragged, which the drop zones take; null once it is dropped or let go. */
  dragging(origin: string | null): void;
  /** The address of the app whose tile is being dragged, as a tab's; null once it is dropped or let go. */
  draggingApp(url: string | null): void;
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
  let draggedApp: string | null = null;

  /** A separator's line: dragged to resize its split, double-clicked to even it out. */
  function line(id: string): HTMLElement {
    const known = lines.get(id);
    if (known) return known;
    const node = el('div', { class: 'split-line', role: 'separator', title: 'Drag to resize. Double-click to even.' });
    node.addEventListener('pointerdown', (event) => {
      if (event.button !== 0) return;
      event.preventDefault();
      node.setPointerCapture(event.pointerId);
      node.classList.add('dragging');
    });
    node.addEventListener('pointermove', (event) => {
      const sep = views.get(id);
      if (!sep || !node.hasPointerCapture(event.pointerId)) return;
      const ratio = ratioAt(sep, event.clientX, event.clientY);
      const row = sep.dir === 'row';
      const offset = row
        ? sep.box.x + ratio * (sep.box.width - sep.gap.width) - sep.gap.x
        : sep.box.y + ratio * (sep.box.height - sep.gap.height) - sep.gap.y;
      node.style.translate = row ? offset + 'px 0' : '0 ' + offset + 'px';
    });
    node.addEventListener('pointerup', (event) => {
      const sep = views.get(id);
      if (!node.hasPointerCapture(event.pointerId)) return;
      node.releasePointerCapture(event.pointerId);
      if (sep) ask({ do: 'resize', split: id, ratio: ratioAt(sep, event.clientX, event.clientY) });
    });
    node.addEventListener('lostpointercapture', () => {
      node.style.translate = '';
      node.classList.remove('dragging');
    });
    node.addEventListener('dblclick', () => ask({ do: 'even', split: id }));
    lines.set(id, node);
    return node;
  }

  const activity = activityPane();
  const showing = new Map<string, { id: string; node: HTMLElement; content: ReturnType<typeof viewFrames> }>();

  /** Every available pane is a live launcher surface until an app occupies it. */
  function home(pane: PaneView, tiles: TilesView, open: readonly OpenPage[], recent: boolean): HTMLElement {
    const shown = new Set(tiles.panes.flatMap((each) => (each.origin ? [each.origin] : [])));
    const content = recent
      ? activity()
      : paneMenu(
          open,
          shown,
          (url) => ask({ do: 'place', pane: pane.id, url }),
          (view) => ask({ do: 'keep-view', pane: pane.id, view }),
        );
    return el('div', { class: 'split-home', 'data-pane': pane.id }, content);
  }

  /** A pane kept as an app's place, with nothing in it: the app's icon and name, quiet, which show it there; an app no
   *  longer installed is named by its address, and its place can be forgotten. A kept view, by its title. */
  function kept(pane: PaneView, place: NonNullable<PaneView['place']>): HTMLElement {
    const node = el('div', { class: 'split-place', 'data-pane': pane.id });
    node.addEventListener('pointerdown', (event) => {
      if (event.target === node) ask({ do: 'focus', pane: pane.id });
    });
    if (place.kind === 'view') {
      const saved = keptMenuEntries().find((entry) => entry.dataset.view === place.view);
      if (saved) {
        const active = showing.get(pane.id);
        if (active?.id === place.view) return active.node;
        const open = el('button', { type: 'button', class: 'split-place-app' }, saved.textContent);
        open.addEventListener('click', () => {
          const view = keptViews().get(place.view);
          if (!view) return;
          const content = viewFrames(view);
          const close = el('button', { type: 'button' }, 'Close view');
          close.addEventListener('click', () => {
            content.close();
            showing.delete(pane.id);
            document.dispatchEvent(new Event('skalet:kept-views'));
          });
          const expand = el('button', { type: 'button' }, 'Expand');
          expand.addEventListener('click', () => saved.click());
          node.className = 'split-view';
          node.setAttribute('role', 'region');
          node.setAttribute('aria-label', view.title);
          node.replaceChildren(el('header', {}, el('h2', {}, view.title), expand, close), content.grid);
          showing.set(pane.id, { id: place.view, node, content });
          content.show(true);
        });
        node.append(open);
      } else node.append(el('span', { class: 'muted' }, 'Saved view unavailable'));
      const forget = el('button', { type: 'button' }, 'Forget this place');
      forget.addEventListener('click', () => ask({ do: 'unkeep', pane: pane.id }));
      node.append(forget);
      return node;
    }
    const app = appOf(place.origin, installedApps());
    if (!app) {
      const forget = el('button', { type: 'button' }, 'Forget this place');
      forget.addEventListener('click', () => ask({ do: 'unkeep', pane: pane.id }));
      node.append(el('span', { class: 'muted' }, place.origin), forget);
      return node;
    }
    const open = el(
      'button',
      { type: 'button', class: 'split-place-app', title: 'Open ' + app.name },
      icon(app),
      el('span', {}, app.name),
    );
    open.addEventListener('click', () => ask({ do: 'place', pane: pane.id, url: app.open ?? place.origin + '/' }));
    node.append(open);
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
      const types = event.dataTransfer?.types ?? [];
      if (!types.includes(DRAGGED) && !types.includes(DRAGGED_APP)) return;
      event.preventDefault();
      if (event.dataTransfer) event.dataTransfer.dropEffect = 'move';
      zone = pane ? zoneAt(box, event.clientX, event.clientY) : 'middle';
      mark.hidden = false;
      at(mark, zoneBox(box, zone), box);
    });
    node.addEventListener('dragleave', () => {
      mark.hidden = true;
    });
    node.addEventListener('drop', (event) => {
      const url = event.dataTransfer?.getData(DRAGGED_APP) || draggedApp;
      const origin = event.dataTransfer?.getData(DRAGGED) || dragged;
      if (!url && !origin) return;
      event.preventDefault();
      dragged = null;
      draggedApp = null;
      ask(url ? dropAppAction(pane, zone, url) : dropAction(pane, zone, origin ?? ''));
    });
    return node;
  }

  function draw(tiles: TilesView, open: readonly OpenPage[]) {
    current = tiles;
    root.hidden = !tiles.visible;
    if (!tiles.visible) {
      for (const view of showing.values()) view.content.show(false);
      return;
    }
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
        const node = pane.place ? kept(pane, pane.place) : home(pane, tiles, open, pane.activity === true);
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
        drops.push(dropZone(pane, pane.rect, room, (pane.origin && names.get(pane.origin)) || 'App menu'));
    }
    const wanted = new Set<Element>(children);
    for (const [pane, view] of showing) {
      if (wanted.has(view.node)) view.content.show(!tiles.lifted);
      else {
        view.content.close();
        showing.delete(pane);
      }
    }
    // Retain mounted documents and keyboard focus when the workspace reports new bounds for the same pane.
    for (const child of under.querySelectorAll(':scope > *')) if (!wanted.has(child)) child.remove();
    for (const child of children) if (child.parentElement !== under) under.append(child);
    above.replaceChildren(...drops);
  }

  /** The pages step aside while something is dragged, and come back once it is let go. */
  const lift = (on: boolean) => {
    if (on) ask({ do: 'lift', on: true });
    else if (current?.lifted) ask({ do: 'lift', on: false });
  };
  return {
    draw,
    dragging: (origin) => {
      dragged = origin;
      lift(origin !== null);
    },
    draggingApp: (url) => {
      draggedApp = url;
      lift(url !== null);
    },
  };
}
