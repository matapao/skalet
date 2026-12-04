// The panes the launcher tiles its window into (layout/tiles.ts), as the launcher draws what lies between and
// under them (stage.ts): what the controller reports of them, taken only as it should be; where a page or an app dragged onto
// a pane would go; the ratio a separator is dragged to; and what the launcher asks of the workspace for each. A pane can be
// a place, kept for an app (by its page's origin) or a kept view, which it shows when it has nothing in it.

export type Box = { x: number; y: number; width: number; height: number };
type PlaceView = { kind: 'app'; origin: string } | { kind: 'view'; view: string };
export type PaneView = { activity?: boolean; id: string; origin: string | null; place: PlaceView | null; rect: Box };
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
/** What the launcher asks of the panes, as browser-layout.ts applies it. */
export type TileAction =
  | { do: 'split'; side: Side; origin: string | null; pane?: string }
  | { do: 'place'; pane: string; url: string }
  | { do: 'keep'; url: string; pane?: string; side?: Side }
  | { do: 'keep-view'; pane: string; view: string }
  | { do: 'unkeep'; pane: string }
  | { do: 'close'; pane?: string }
  | { do: 'focus'; pane: string }
  | { do: 'move'; side: Side }
  | { do: 'resize'; split: string; ratio: number }
  | { do: 'even'; split: string }
  | { do: 'lift'; on: boolean }
  | { do: 'menu'; origin: string; x: number; y: number };

/** How far into a pane, as a share of its size, its edges take a dragged page beside it rather than into it. */
const EDGE = 0.25;
/** A dragged separator's ratio is kept this far from either end, as the workspace keeps it. */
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

/** What the workspace is asked when a page lands: beside a pane, in it, or as the one pane where there are none. */
export function dropAction(pane: PaneView | undefined, zone: Zone, origin: string): TileAction {
  if (!pane) return { do: 'split', side: 'right', origin };
  if (zone === 'middle') return { do: 'place', pane: pane.id, url: origin + '/' };
  return { do: 'split', side: zone, origin, pane: pane.id };
}

/** What the workspace is asked when an app's tile lands: its page in the pane, or beside it, kept there as the app's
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
