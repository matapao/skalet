// The panes the desktop app tiles its window into (desktop/src/tiles.ts), as the launcher draws what lies between and
// under them (stage.ts): what the shell says of them, taken only as it should be; where a page or an app dragged onto
// a pane would go; the ratio a separator is dragged to; and what the launcher asks of the shell for each. A pane can be
// a place, kept for an app (by its page's origin) or a connector's view, which it shows when it has nothing in it. No
// DOM, so its tests run on plain Node.

export type Box = { x: number; y: number; width: number; height: number };
type PlaceView = { kind: 'app'; origin: string } | { kind: 'view'; connector: string; view: string };
export type PaneView = { id: string; origin: string | null; place: PlaceView | null; rect: Box };
export type SeparatorView = { id: string; dir: 'row' | 'column'; gap: Box; box: Box };
export type TilesView = {
  /** Whether the panes show (else the launcher's apps), and whether the views stepped aside for a dragged tab. */
  visible: boolean;
  lifted: boolean;
  focus: string | null;
  room: Box;
  panes: PaneView[];
  separators: SeparatorView[];
};
type Side = 'left' | 'right' | 'up' | 'down';
/** Where on a pane a dragged page lands: beside it on a side, or in it. */
export type Zone = Side | 'middle';
/** What the launcher asks of the panes, as the shell reads it (desktop/src/tiles.ts' readAction). */
export type TileAction =
  | { do: 'split'; side: Side; origin: string | null; pane?: string }
  | { do: 'place'; pane: string; url: string }
  | { do: 'keep'; url: string; pane?: string; side?: Side }
  | { do: 'unkeep'; pane: string }
  | { do: 'close'; pane?: string }
  | { do: 'focus'; pane: string }
  | { do: 'resize'; split: string; ratio: number }
  | { do: 'even'; split: string }
  | { do: 'lift'; on: boolean }
  | { do: 'menu'; origin: string; x: number; y: number };

/** The longest connector's or view's id a place names, as the shell bounds it. */
const VIEW_CHARS = 64;
/** The most panes taken from the shell: its own bound (MAX_PANES there). */
const MOST_PANES = 16;
/** How far into a pane, as a share of its size, its edges take a dragged page beside it rather than into it. */
const EDGE = 0.25;
/** A dragged separator's ratio is kept this far from either end, as the shell keeps it. */
const EDGE_RATIO = 0.01;

const NOWHERE: Box = { x: 0, y: 0, width: 0, height: 0 };
export const NO_TILES: TilesView = {
  visible: false,
  lifted: false,
  focus: null,
  room: NOWHERE,
  panes: [],
  separators: [],
};

const field = (value: unknown, name: string): unknown =>
  typeof value === 'object' && value !== null ? Reflect.get(value, name) : undefined;

/** A rectangle in finite numbers, sizes not below zero. */
function readBox(value: unknown): Box | undefined {
  const [x, y, width, height] = ['x', 'y', 'width', 'height'].map((name) => field(value, name));
  const fine = (n: unknown): n is number => typeof n === 'number' && Number.isFinite(n);
  if (!fine(x) || !fine(y) || !fine(width) || !fine(height) || width < 0 || height < 0) return undefined;
  return { x, y, width, height };
}

/** A place as the shell tells it, taken only as it should be: else none. */
function readPlace(value: unknown): PlaceView | null {
  const kind = field(value, 'kind');
  const origin = field(value, 'origin');
  if (kind === 'app' && typeof origin === 'string' && URL.parse(origin)?.origin === origin) return { kind, origin };
  const connector = field(value, 'connector');
  const view = field(value, 'view');
  const named = (id: unknown): id is string => typeof id === 'string' && id.length > 0 && id.length <= VIEW_CHARS;
  return kind === 'view' && named(connector) && named(view) ? { kind, connector, view } : null;
}

/** The panes as the shell tells them, taken only as they should be: else none. */
export function readTiles(value: unknown): TilesView {
  const room = readBox(field(value, 'room'));
  const panes = field(value, 'panes');
  const separators = field(value, 'separators');
  if (!room || !Array.isArray(panes) || !Array.isArray(separators) || panes.length > MOST_PANES) return NO_TILES;
  const readPane = (pane: unknown): PaneView | undefined => {
    const id = field(pane, 'id');
    const origin = field(pane, 'origin');
    const rect = readBox(field(pane, 'rect'));
    if (typeof id !== 'string' || (origin !== null && typeof origin !== 'string') || !rect) return undefined;
    return { id, origin, place: readPlace(field(pane, 'place')), rect };
  };
  const readSeparator = (separator: unknown): SeparatorView | undefined => {
    const id = field(separator, 'id');
    const dir = field(separator, 'dir');
    const gap = readBox(field(separator, 'gap'));
    const box = readBox(field(separator, 'box'));
    if (typeof id !== 'string' || (dir !== 'row' && dir !== 'column') || !gap || !box) return undefined;
    return { id, dir, gap, box };
  };
  const read = panes.map(readPane);
  const lines = separators.map(readSeparator);
  // A tree of splits has one separator fewer than it has panes.
  if (read.some((pane) => !pane) || lines.some((line) => !line) || lines.length !== Math.max(0, read.length - 1))
    return NO_TILES;
  const focus = field(value, 'focus');
  const kept = read.filter((pane): pane is PaneView => pane !== undefined);
  return {
    visible: field(value, 'visible') === true,
    lifted: field(value, 'lifted') === true,
    focus: typeof focus === 'string' && kept.some((pane) => pane.id === focus) ? focus : null,
    room,
    panes: kept,
    separators: lines.filter((line): line is SeparatorView => line !== undefined),
  };
}

/** Where a page dragged to (x, y) on a pane lands: beside it, by the edge it is near, or in it. */
export function zoneAt(rect: Box, x: number, y: number): Zone {
  const across = rect.width > 0 ? (x - rect.x) / rect.width : 0.5;
  const down = rect.height > 0 ? (y - rect.y) / rect.height : 0.5;
  const nearest: [Side, number][] = [
    ['left', across],
    ['right', 1 - across],
    ['up', down],
    ['down', 1 - down],
  ];
  const [side, distance] = nearest.reduce((best, each) => (each[1] < best[1] ? each : best));
  return distance < EDGE ? side : 'middle';
}

/** What shows where a page would land: the half of the pane on that side, or the whole pane. */
export function zoneBox(rect: Box, zone: Zone): Box {
  const halfWidth = Math.round(rect.width / 2);
  const halfHeight = Math.round(rect.height / 2);
  switch (zone) {
    case 'left':
      return { ...rect, width: halfWidth };
    case 'right':
      return { ...rect, x: rect.x + rect.width - halfWidth, width: halfWidth };
    case 'up':
      return { ...rect, height: halfHeight };
    case 'down':
      return { ...rect, y: rect.y + rect.height - halfHeight, height: halfHeight };
    case 'middle':
      return rect;
  }
}

/** What the shell is asked when a page lands: beside a pane, in it, or as the one pane where there are none. */
export function dropAction(pane: PaneView | undefined, zone: Zone, origin: string): TileAction {
  if (!pane) return { do: 'split', side: 'right', origin };
  if (zone === 'middle') return { do: 'place', pane: pane.id, url: origin + '/' };
  return { do: 'split', side: zone, origin, pane: pane.id };
}

/** What the shell is asked when an app's tile lands: its page in the pane, or beside it, kept there as the app's
 *  place; or as the one pane where there are none. */
export function dropAppAction(pane: PaneView | undefined, zone: Zone, url: string): TileAction {
  if (!pane) return { do: 'keep', url };
  if (zone === 'middle') return { do: 'keep', url, pane: pane.id };
  return { do: 'keep', url, pane: pane.id, side: zone };
}

/** The ratio a separator dragged to (x, y) gives its split: the first part's share of the room beside the gap. */
export function ratioAt(separator: SeparatorView, x: number, y: number): number {
  const { box, gap } = separator;
  const row = separator.dir === 'row';
  const room = row ? box.width - gap.width : box.height - gap.height;
  const at = row ? x - box.x - gap.width / 2 : y - box.y - gap.height / 2;
  const ratio = room > 0 ? at / room : 0.5;
  return Math.min(1 - EDGE_RATIO, Math.max(EDGE_RATIO, ratio));
}

/** The focused pane, when there are panes to tell apart: the one drawn with an edge in the accent's colour. */
export function focusedPane(tiles: TilesView): PaneView | undefined {
  if (tiles.panes.length < 2) return undefined;
  return tiles.panes.find((pane) => pane.id === tiles.focus);
}
