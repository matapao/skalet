// The main window's panes, tiled as a terminal's are (pages.ts): a tree of splits, each a row (side by side) or a
// column (one above the other), down to panes that each show one app's page, or none yet (the launcher draws what to
// choose there). Panes are kept apart by a gap whose middle pixel the launcher draws as a thin line (GAP). Every change
// makes a new tree; nothing here changes one in place. A pane can be a place: kept for what it is meant to show, an
// app (by its page's origin) or, later, a connector's view, so that opening the app shows it there, and the pane
// stays, showing the app's icon, when its page closes. What comes from the launcher or the profile's file is read only
// as it should be (readTiles, readAction). No Electron import, so its tests run on plain Node.

export type Rect = { x: number; y: number; width: number; height: number };
/** What a pane is kept for: an app, by its page's origin, or a connector's view (an MCP App), by their ids. */
export type Place = { kind: 'app'; origin: string } | { kind: 'view'; connector: string; view: string };
export type Pane = { kind: 'pane'; id: string; origin: string | null; place?: Place };
type Split = { kind: 'split'; id: string; dir: 'row' | 'column'; ratio: number; first: Tile; second: Tile };
export type Tile = Pane | Split;
/** The panes and the one with the focus: what the shell keeps of them, in its profile too. */
export type Tiles = { root: Tile | null; focus: string | null };
export type Side = 'left' | 'right' | 'up' | 'down';
/** Where each pane and each separator is, in the window's pixels. */
export type Placed = {
  panes: { id: string; origin: string | null; rect: Rect }[];
  separators: { id: string; dir: 'row' | 'column'; gap: Rect; box: Rect }[];
};
/** What the launcher (or the View menu) asks of the panes. */
export type TileAction =
  | { do: 'split'; side: Side; origin: string | null; pane?: string }
  | { do: 'place'; pane: string; url: string }
  | { do: 'keep'; url: string; pane?: string; side?: Side }
  | { do: 'unkeep'; pane: string }
  | { do: 'close'; pane?: string }
  | { do: 'focus'; pane: string }
  | { do: 'move'; side: Side }
  | { do: 'resize'; split: string; ratio: number }
  | { do: 'even'; split: string }
  | { do: 'lift'; on: boolean }
  | { do: 'menu'; origin: string; x: number; y: number };

/** The gap between two panes, in the window's pixels: wide enough to grab, while only its middle pixel is drawn. */
export const GAP = 5;
/** The narrowest or lowest a resize leaves a pane while the room allows it: room for an app's narrowest layout. */
export const MIN_PANE = 120;
/** How deep splits nest: six levels already make panes smaller than any app is usable in, and bound what a profile's
 *  file or the launcher can ask the shell to lay out. */
export const MAX_DEPTH = 6;
/** How many panes a window has at most: each is a live page with a renderer of its own, and sixteen is more than a
 *  screen shows usefully. */
export const MAX_PANES = 16;
/** A ratio is kept this far from either end, so neither side of a split ever has nothing. */
const EDGE_RATIO = 0.01;

export const NO_TILES: Tiles = { root: null, focus: null };

const SIDES: readonly Side[] = ['left', 'right', 'up', 'down'];
const ID = /^[ps][1-9]\d{0,5}$/;
/** A connector's or a view's id, as a place names them. */
const VIEW_ID = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;

/** The panes of a tree, first to last. */
export function panes(tile: Tile | null): Pane[] {
  if (!tile) return [];
  return tile.kind === 'pane' ? [tile] : [...panes(tile.first), ...panes(tile.second)];
}

function splits(tile: Tile | null): Split[] {
  if (!tile || tile.kind === 'pane') return [];
  return [tile, ...splits(tile.first), ...splits(tile.second)];
}

/** A new pane's or split's id: one more than any of its kind in the tree. */
function newId(root: Tile | null, prefix: 'p' | 's'): string {
  const taken = [...panes(root), ...splits(root)]
    .map(({ id }) => id)
    .filter((id) => id.startsWith(prefix))
    .map((id) => Number(id.slice(1)));
  return prefix + String(Math.max(0, ...taken) + 1);
}

/** The pane that shows the page on origin, if one does. */
export function paneWith(tiles: Tiles, origin: string): Pane | undefined {
  return panes(tiles.root).find((pane) => pane.origin === origin);
}

/** The pane with the focus: else the first. */
export function focused(tiles: Tiles): Pane | undefined {
  const all = panes(tiles.root);
  return all.find((pane) => pane.id === tiles.focus) ?? all[0];
}

/** How many splits are above the tile with this id, if it is in the tree. */
function depthOf(tile: Tile, id: string, depth = 0): number | undefined {
  if (tile.id === id) return depth;
  if (tile.kind === 'pane') return undefined;
  return depthOf(tile.first, id, depth + 1) ?? depthOf(tile.second, id, depth + 1);
}

/** The tree with the tile of this id made anew by by. */
function replace(tile: Tile, id: string, by: (tile: Tile) => Tile): Tile {
  if (tile.id === id) return by(tile);
  if (tile.kind === 'pane') return tile;
  return { ...tile, first: replace(tile.first, id, by), second: replace(tile.second, id, by) };
}

/** The tree without the pane: its sibling takes its split's place. Null when it was the only pane. */
function without(tile: Tile, id: string): Tile | null {
  if (tile.kind === 'pane') return tile.id === id ? null : tile;
  const first = without(tile.first, id);
  const second = without(tile.second, id);
  if (first === null) return second;
  if (second === null) return first;
  return first === tile.first && second === tile.second ? tile : { ...tile, first, second };
}

/** The tile beside the one with this id, under the same split. */
function siblingOf(tile: Tile, id: string): Tile | undefined {
  if (tile.kind === 'pane') return undefined;
  if (tile.first.id === id) return tile.second;
  if (tile.second.id === id) return tile.first;
  return siblingOf(tile.first, id) ?? siblingOf(tile.second, id);
}

/** Shows the page on origin: its pane gets the focus; else the focused pane shows it; else it is the one pane. */
export function showPage(tiles: Tiles, origin: string): Tiles {
  const has = paneWith(tiles, origin);
  if (has) return { ...tiles, focus: has.id };
  const pane = focused(tiles);
  if (!tiles.root || !pane) return { root: { kind: 'pane', id: 'p1', origin }, focus: 'p1' };
  return { root: replace(tiles.root, pane.id, () => ({ ...pane, origin })), focus: pane.id };
}

/** Closes a pane (else the focused one): its sibling takes its room, and the focus, when it had it. */
export function closePane(tiles: Tiles, id?: string): Tiles {
  const pane = id === undefined ? focused(tiles) : panes(tiles.root).find((each) => each.id === id);
  if (!tiles.root || !pane) return tiles;
  const root = without(tiles.root, pane.id);
  if (!root) return NO_TILES;
  if (tiles.focus !== pane.id && panes(root).some((each) => each.id === tiles.focus))
    return { root, focus: tiles.focus };
  const sibling = siblingOf(tiles.root, pane.id);
  return { root, focus: panes(sibling ?? root)[0]?.id ?? null };
}

/** The page on origin closed: its pane closes too, but a place, which stays with nothing in it. */
export function dropPage(tiles: Tiles, origin: string): Tiles {
  const pane = paneWith(tiles, origin);
  if (!pane || !tiles.root) return tiles;
  if (pane.place) return { ...tiles, root: replace(tiles.root, pane.id, () => ({ ...pane, origin: null })) };
  return closePane(tiles, pane.id);
}

/** The pane kept for what place names, if one is. */
export function paneFor(tiles: Tiles, place: Place): Pane | undefined {
  return panes(tiles.root).find((pane) => pane.place !== undefined && samePlace(pane.place, place));
}

function samePlace(a: Place, b: Place): boolean {
  if (a.kind === 'app' && b.kind === 'app') return a.origin === b.origin;
  return a.kind === 'view' && b.kind === 'view' && a.connector === b.connector && a.view === b.view;
}

/** A pane kept for place: no other pane is kept for it any more. */
export function keep(tiles: Tiles, id: string, place: Place): Tiles {
  if (!tiles.root || !panes(tiles.root).some((pane) => pane.id === id)) return tiles;
  let root: Tile = tiles.root;
  const before = paneFor(tiles, place);
  if (before && before.id !== id) root = replace(root, before.id, (tile) => forget(tile));
  return { ...tiles, root: replace(root, id, (tile) => ({ ...tile, place })) };
}

/** A pane kept for nothing: it stays as it is, as any pane. */
export function unkeep(tiles: Tiles, id: string): Tiles {
  if (!tiles.root || !panes(tiles.root).some((pane) => pane.id === id)) return tiles;
  return { ...tiles, root: replace(tiles.root, id, forget) };
}

function forget(tile: Tile): Tile {
  if (tile.kind !== 'pane' || !tile.place) return tile;
  return { kind: 'pane', id: tile.id, origin: tile.origin };
}

/** Splits a pane (else the focused one) on side, the new pane showing origin, or nothing yet (null), and with the
 *  focus. A page another pane shows moves there, and that pane closes; the pane split keeps its place with nothing
 *  when it was the page's own. With no panes, the page is the one pane. Refused (the same tiles) past MAX_PANES or
 *  MAX_DEPTH. */
export function split(tiles: Tiles, side: Side, origin: string | null, at?: string): Tiles {
  const target = at === undefined ? focused(tiles) : panes(tiles.root).find((pane) => pane.id === at);
  if (!tiles.root || !target) return origin === null ? tiles : showPage(tiles, origin);
  if (panes(tiles.root).length >= MAX_PANES || (depthOf(tiles.root, target.id) ?? 0) >= MAX_DEPTH) return tiles;
  let root: Tile = tiles.root;
  const shown = origin === null ? undefined : paneWith(tiles, origin);
  // The pane the page leaves stays, with nothing in it, when it is the one split or a place; else it closes.
  if (shown && (shown.id === target.id || shown.place))
    root = replace(root, shown.id, () => ({ ...shown, origin: null }));
  else if (shown) root = without(root, shown.id) ?? root;
  const pane: Pane = { kind: 'pane', id: newId(root, 'p'), origin };
  const id = newId(root, 's');
  const dir = side === 'left' || side === 'right' ? 'row' : 'column';
  const before = side === 'left' || side === 'up';
  root = replace(root, target.id, (tile) => ({
    kind: 'split',
    id,
    dir,
    ratio: 0.5,
    first: before ? pane : tile,
    second: before ? tile : pane,
  }));
  return { root, focus: pane.id };
}

/** Shows the page on origin in a pane, with the focus: a pane that showed it already shows what this one did. */
export function place(tiles: Tiles, id: string, origin: string): Tiles {
  const target = panes(tiles.root).find((pane) => pane.id === id);
  if (!tiles.root || !target) return showPage(tiles, origin);
  const shown = paneWith(tiles, origin);
  let root = replace(tiles.root, target.id, () => ({ ...target, origin }));
  if (shown && shown.id !== target.id) root = replace(root, shown.id, () => ({ ...shown, origin: target.origin }));
  return { root, focus: target.id };
}

export function focusPane(tiles: Tiles, id: string): Tiles {
  return panes(tiles.root).some((pane) => pane.id === id) ? { ...tiles, focus: id } : tiles;
}

/** A split's first part at this ratio of its room, kept off either end. */
export function resize(tiles: Tiles, id: string, ratio: number): Tiles {
  if (!tiles.root || !splits(tiles.root).some((each) => each.id === id)) return tiles;
  const kept = Math.min(1 - EDGE_RATIO, Math.max(EDGE_RATIO, ratio));
  return { ...tiles, root: replace(tiles.root, id, (tile) => ({ ...tile, ratio: kept })) };
}

/** A split's two parts made even. */
export function even(tiles: Tiles, id: string): Tiles {
  return resize(tiles, id, 0.5);
}

/** A split's first part of room, in whole pixels: at its ratio, and kept to MIN_PANE on each side while the room
 *  allows both. */
function firstPart(room: number, ratio: number): number {
  const wanted = Math.round(room * ratio);
  if (room >= 2 * MIN_PANE) return Math.min(room - MIN_PANE, Math.max(MIN_PANE, wanted));
  return Math.min(room, Math.max(0, wanted));
}

/** Where every pane and separator goes in room: the panes and the gaps between them fill it exactly, and never
 *  overlap. */
export function arrange(root: Tile | null, room: Rect): Placed {
  const placed: Placed = { panes: [], separators: [] };
  const walk = (tile: Tile, at: Rect) => {
    if (tile.kind === 'pane') {
      placed.panes.push({ id: tile.id, origin: tile.origin, rect: at });
      return;
    }
    const row = tile.dir === 'row';
    const length = row ? at.width : at.height;
    const gap = Math.min(GAP, length);
    const first = firstPart(length - gap, tile.ratio);
    const second = length - gap - first;
    if (row) {
      walk(tile.first, { ...at, width: first });
      placed.separators.push({ id: tile.id, dir: tile.dir, gap: { ...at, x: at.x + first, width: gap }, box: at });
      walk(tile.second, { ...at, x: at.x + first + gap, width: second });
    } else {
      walk(tile.first, { ...at, height: first });
      placed.separators.push({ id: tile.id, dir: tile.dir, gap: { ...at, y: at.y + first, height: gap }, box: at });
      walk(tile.second, { ...at, y: at.y + first + gap, height: second });
    }
  };
  if (root) walk(root, room);
  return placed;
}

/** How much two spans overlap. */
const overlap = (from: number, length: number, otherFrom: number, otherLength: number) =>
  Math.min(from + length, otherFrom + otherLength) - Math.max(from, otherFrom);

/** The pane next to this one on side: the nearest whose edge faces it, across it most. */
export function neighbour(placed: Placed, from: string | null, side: Side): string | undefined {
  const at = placed.panes.find((pane) => pane.id === from)?.rect;
  if (!at) return placed.panes[0]?.id;
  let best: { id: string; distance: number; across: number } | undefined;
  for (const { id, rect } of placed.panes) {
    if (id === from) continue;
    const across =
      side === 'left' || side === 'right'
        ? overlap(at.y, at.height, rect.y, rect.height)
        : overlap(at.x, at.width, rect.x, rect.width);
    const distances: Record<Side, number> = {
      right: rect.x - (at.x + at.width),
      left: at.x - (rect.x + rect.width),
      down: rect.y - (at.y + at.height),
      up: at.y - (rect.y + rect.height),
    };
    const distance = distances[side];
    if (across <= 0 || distance < 0) continue;
    if (!best || distance < best.distance || (distance === best.distance && across > best.across))
      best = { id, distance, across };
  }
  return best?.id;
}

export type MenuItem = { label: string; action: TileAction; enabled: boolean; checked?: boolean };

/** The menu of a page's tab: the page beside the focused pane, or below it; its pane kept as the app's place, where
 *  panes are split (multi), or kept no more; and its own pane closed. */
export function tabMenu(tiles: Tiles, origin: string, multi = true): MenuItem[] {
  const pane = paneWith(tiles, origin);
  const kept = pane?.place?.kind === 'app' && pane.place.origin === origin;
  const items: MenuItem[] = [
    { label: 'Split Right', action: { do: 'split', side: 'right', origin }, enabled: true },
    { label: 'Split Down', action: { do: 'split', side: 'down', origin }, enabled: true },
  ];
  if (multi)
    items.push({
      label: 'Keep Here',
      action:
        kept && pane
          ? { do: 'unkeep', pane: pane.id }
          : { do: 'keep', url: origin + '/', ...(pane ? { pane: pane.id } : {}) },
      enabled: !!pane,
      checked: kept,
    });
  items.push({ label: 'Close Pane', action: pane ? { do: 'close', pane: pane.id } : { do: 'close' }, enabled: !!pane });
  return items;
}

const field = (value: unknown, name: string): unknown =>
  typeof value === 'object' && value !== null ? Reflect.get(value, name) : undefined;
const isId = (value: unknown, prefix: 'p' | 's'): value is string =>
  typeof value === 'string' && ID.test(value) && value.startsWith(prefix);
const isSide = (value: unknown): value is Side => typeof value === 'string' && SIDES.includes(value as Side);
const isRatio = (value: unknown): value is number =>
  typeof value === 'number' && Number.isFinite(value) && value > 0 && value < 1;
const isCoordinate = (value: unknown): value is number =>
  typeof value === 'number' && Number.isFinite(value) && value >= 0 && value <= 100_000;

/** A place as the profile's file has it: an app by a page's origin (origin()), or a connector's view by their ids. */
export function readPlace(value: unknown, origin: (value: unknown) => string | undefined): Place | undefined {
  const kind = field(value, 'kind');
  if (kind === 'app') {
    const page = origin(field(value, 'origin'));
    return page ? { kind, origin: page } : undefined;
  }
  const connector = field(value, 'connector');
  const view = field(value, 'view');
  if (kind !== 'view' || typeof connector !== 'string' || typeof view !== 'string') return undefined;
  return VIEW_ID.test(connector) && VIEW_ID.test(view) ? { kind, connector, view } : undefined;
}

/** A tree as the profile's file or the launcher has it, taken only as it should be: every id once and of its kind,
 *  every ratio in (0, 1), every origin a page's (origin()), each shown once, each place a place and kept by one pane,
 *  within MAX_DEPTH and MAX_PANES. */
export function readTiles(value: unknown, origin: (value: unknown) => string | undefined): Tiles | undefined {
  const seen = new Set<string>();
  const origins = new Set<string>();
  const places: Place[] = [];
  let count = 0;
  const read = (tile: unknown, depth: number): Tile | undefined => {
    if (depth > MAX_DEPTH) return undefined;
    const id = field(tile, 'id');
    const kind = field(tile, 'kind');
    if (typeof id !== 'string' || seen.has(id)) return undefined;
    seen.add(id);
    if (kind === 'pane' && isId(id, 'p')) {
      const shown = field(tile, 'origin');
      const page = shown === null ? null : origin(shown);
      if (page === undefined || (page !== null && origins.has(page)) || ++count > MAX_PANES) return undefined;
      if (page !== null) origins.add(page);
      const kept = field(tile, 'place');
      if (kept === undefined) return { kind, id, origin: page };
      const place = readPlace(kept, origin);
      if (!place || places.some((each) => samePlace(each, place))) return undefined;
      places.push(place);
      return { kind, id, origin: page, place };
    }
    const dir = field(tile, 'dir');
    const ratio = field(tile, 'ratio');
    if (kind !== 'split' || !isId(id, 's') || (dir !== 'row' && dir !== 'column') || !isRatio(ratio)) return undefined;
    const first = read(field(tile, 'first'), depth + 1);
    const second = first && read(field(tile, 'second'), depth + 1);
    return first && second ? { kind, id, dir, ratio, first, second } : undefined;
  };
  const root = field(value, 'root');
  if (root === null) return NO_TILES;
  const tile = read(root, 0);
  if (!tile) return undefined;
  const focus = field(value, 'focus');
  const ids = panes(tile).map((pane) => pane.id);
  return { root: tile, focus: typeof focus === 'string' && ids.includes(focus) ? focus : (ids[0] ?? null) };
}

/** What the launcher asks of the panes, taken only as it should be: ids of their kind, sides, ratios in (0, 1), a
 *  page's origin (origin()), an app's local address (url()), and a menu's place in the window. */
export function readAction(
  value: unknown,
  origin: (value: unknown) => string | undefined,
  url: (value: unknown) => string | undefined,
): TileAction | undefined {
  const pane = field(value, 'pane');
  const side = field(value, 'side');
  switch (field(value, 'do')) {
    case 'split': {
      const shown = field(value, 'origin');
      const page = shown === null ? null : origin(shown);
      if (!isSide(side) || page === undefined || (pane !== undefined && !isId(pane, 'p'))) return undefined;
      return pane === undefined ? { do: 'split', side, origin: page } : { do: 'split', side, origin: page, pane };
    }
    case 'place': {
      const address = url(field(value, 'url'));
      return isId(pane, 'p') && address ? { do: 'place', pane, url: address } : undefined;
    }
    case 'keep': {
      const address = url(field(value, 'url'));
      if (!address || (pane !== undefined && !isId(pane, 'p')) || (side !== undefined && !isSide(side)))
        return undefined;
      return {
        do: 'keep',
        url: address,
        ...(pane === undefined ? {} : { pane }),
        ...(side === undefined ? {} : { side }),
      };
    }
    case 'unkeep':
      return isId(pane, 'p') ? { do: 'unkeep', pane } : undefined;
    case 'close':
      if (pane === undefined) return { do: 'close' };
      return isId(pane, 'p') ? { do: 'close', pane } : undefined;
    case 'focus':
      return isId(pane, 'p') ? { do: 'focus', pane } : undefined;
    case 'move':
      return isSide(side) ? { do: 'move', side } : undefined;
    case 'resize': {
      const id = field(value, 'split');
      const ratio = field(value, 'ratio');
      return isId(id, 's') && isRatio(ratio) ? { do: 'resize', split: id, ratio } : undefined;
    }
    case 'even': {
      const id = field(value, 'split');
      return isId(id, 's') ? { do: 'even', split: id } : undefined;
    }
    case 'lift': {
      const on = field(value, 'on');
      return typeof on === 'boolean' ? { do: 'lift', on } : undefined;
    }
    case 'menu': {
      const page = origin(field(value, 'origin'));
      const x = field(value, 'x');
      const y = field(value, 'y');
      return page && isCoordinate(x) && isCoordinate(y) ? { do: 'menu', origin: page, x, y } : undefined;
    }
    default:
      return undefined;
  }
}
