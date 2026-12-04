// Browser geometry and menu commands for the layout returned by the host.
import type { Box as Rect, TileAction } from '../tiles.ts';
export type { Rect, TileAction };
/** What a pane is kept for: an app, by its page's origin, or a kept view, by its id. */
type Place = { kind: 'app'; origin: string } | { kind: 'view'; view: string };
export type Pane = { kind: 'pane'; id: string; origin: string | null; place?: Place };
type Split = { kind: 'split'; id: string; dir: 'row' | 'column'; ratio: number; first: Tile; second: Tile };
export type Tile = Pane | Split;
/** The panes and the one with the focus: what the workspace keeps of them. */
export type Tiles = { root: Tile | null; focus: string | null };
type Side = 'left' | 'right' | 'up' | 'down';
/** Where each pane and each separator is, in the window's pixels. */
type Placed = {
  panes: { id: string; origin: string | null; rect: Rect }[];
  separators: { id: string; dir: 'row' | 'column'; gap: Rect; box: Rect }[];
};
/** The gap between two panes, in the window's pixels: wide enough to grab, while only its middle pixel is drawn. */
export const GAP = 5;
/** The narrowest or lowest a resize leaves a pane while the room allows it: room for an app's narrowest layout. */
export const MIN_PANE = 120;
/** The panes of a tree, first to last. */
export function panes(tile: Tile | null): Pane[] {
  if (!tile) return [];
  return tile.kind === 'pane' ? [tile] : [...panes(tile.first), ...panes(tile.second)];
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

type MenuItem = { label: string; action: TileAction; enabled: boolean; checked?: boolean };

/** The menu of a page's tab: the page beside the focused pane, or below it; its pane kept as the app's place, where
 *  panes are split (multi), or kept no more; and its own pane closed. */
export function tabMenu(tiles: Tiles, origin: string, multi = true): MenuItem[] {
  const pane = panes(tiles.root).find((p) => p.origin === origin);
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
