// The main window's setups (pages.ts): whole arrangements of its panes (tiles.ts), one shown at a time and switched
// between by a swipe, keys, the View menu or the bar's dots. A setup is single, one page at a time as a browser's tab
// shows one, or multi, split in any arrangement, its panes kept as places for apps. The person adds, renames, reorders
// and removes their own, and says which one shows at start (the last one used, unless they say otherwise) and whether
// the bar of open apps sits at the top or the bottom. Pages are the window's, not a setup's: one page per app, shown
// in whichever setup's pane shows it. Every change makes new setups; what comes from the profile's file or the launcher
// is read only as it should be. No Electron import, so its tests run on plain Node.
import {
  dropPage,
  keep,
  NO_TILES,
  paneFor,
  panes,
  place,
  readTiles,
  showPage,
  split,
  type Place,
  type Side,
  type Tiles,
} from './tiles.js';

export type SetupKind = 'single' | 'multi';
export type Setup = { id: string; name: string; kind: SetupKind; tiles: Tiles };
export type BarAt = 'top' | 'bottom';
/** The setups, the one shown, the one shown at start (LAST: the one last shown), and where the bar sits. */
export type Setups = { list: Setup[]; current: string; start: string; bar: BarAt };
/** What the launcher (or a swipe, or the View menu) asks of the setups. */
export type SetupAction =
  | { do: 'show'; setup: string }
  | { do: 'step'; by: 1 | -1 }
  | { do: 'add'; kind: SetupKind }
  | { do: 'rename'; setup: string; name: string }
  | { do: 'move'; setup: string; to: number }
  | { do: 'remove'; setup: string }
  | { do: 'start'; start: string }
  | { do: 'bar'; at: BarAt };

/** How many setups there are at most: Cmd/Ctrl+1 to 9 reach each one, and nine are more than a swipe goes through. */
export const MAX_SETUPS = 9;
/** A setup's name, at most: the bar's dots and the View menu show it whole. */
export const NAME_CHARS = 32;
/** The start choice that shows the setup last shown. */
export const LAST = 'last';

const ID = /^w[1-9]\d{0,2}$/;
const KINDS: readonly SetupKind[] = ['single', 'multi'];
const NAMES: Record<SetupKind, string> = { single: 'Single', multi: 'Multi' };

const SINGLE: Setup = { id: 'w1', name: 'Single', kind: 'single', tiles: NO_TILES };

export const FIRST_SETUPS: Setups = {
  list: [SINGLE, { id: 'w2', name: 'Multi', kind: 'multi', tiles: NO_TILES }],
  current: 'w1',
  start: LAST,
  bar: 'top',
};

/** The setup shown. */
export function currentSetup(setups: Setups): Setup {
  return setups.list.find((setup) => setup.id === setups.current) ?? setups.list[0] ?? SINGLE;
}

/** The setup shown, its panes changed. */
export function withTiles(setups: Setups, tiles: Tiles): Setups {
  return {
    ...setups,
    list: setups.list.map((setup) => (setup.id === currentSetup(setups).id ? { ...setup, tiles } : setup)),
  };
}

export function switchTo(setups: Setups, id: string): Setups {
  return setups.list.some((setup) => setup.id === id) ? { ...setups, current: id } : setups;
}

/** The next setup, or the one before: none past either end. */
export function step(setups: Setups, by: 1 | -1): Setups {
  const at = setups.list.findIndex((setup) => setup.id === currentSetup(setups).id);
  const next = setups.list[at + by];
  return next ? { ...setups, current: next.id } : setups;
}

/** A name as a setup goes by: on one line, without control characters, trimmed, at most NAME_CHARS long (in UTF-16
 *  units, as the launcher counts), and never cut inside a character. */
export function cleanName(value: string): string {
  const flat = value
    .replace(/\p{Cc}/gu, ' ')
    .replace(/\s+/g, ' ')
    .trim();
  let name = '';
  for (const { segment } of new Intl.Segmenter('en', { granularity: 'grapheme' }).segment(flat)) {
    if (name.length + segment.length > NAME_CHARS) break;
    name += segment;
  }
  return name.trim();
}

/** A new setup of kind, shown, at the end; none past MAX_SETUPS. Named after its kind, numbered after the first. */
export function addSetup(setups: Setups, kind: SetupKind): Setups {
  if (setups.list.length >= MAX_SETUPS) return setups;
  const ids = setups.list.map((setup) => Number(setup.id.slice(1)));
  const id = 'w' + String(Math.max(0, ...ids) + 1);
  const names = new Set(setups.list.map((setup) => setup.name));
  let name = NAMES[kind];
  for (let n = 2; names.has(name); n++) name = `${NAMES[kind]} ${String(n)}`;
  return { ...setups, list: [...setups.list, { id, name, kind, tiles: NO_TILES }], current: id };
}

export function renameSetup(setups: Setups, id: string, name: string): Setups {
  const clean = cleanName(name);
  if (!clean) return setups;
  return { ...setups, list: setups.list.map((setup) => (setup.id === id ? { ...setup, name: clean } : setup)) };
}

/** A setup moved to place to among them, from 0. */
export function moveSetup(setups: Setups, id: string, to: number): Setups {
  const setup = setups.list.find((each) => each.id === id);
  if (!setup) return setups;
  const rest = setups.list.filter((each) => each.id !== id);
  const at = Math.min(rest.length, Math.max(0, Math.trunc(to)));
  return { ...setups, list: [...rest.slice(0, at), setup, ...rest.slice(at)] };
}

/** A setup removed, but the last: the one after it shows, else the one before; a start on it becomes LAST. */
export function removeSetup(setups: Setups, id: string): Setups {
  const at = setups.list.findIndex((setup) => setup.id === id);
  if (at < 0 || setups.list.length < 2) return setups;
  const list = setups.list.filter((setup) => setup.id !== id);
  const after = list[at] ?? list[at - 1] ?? SINGLE;
  const current = setups.current === id ? after.id : setups.current;
  return { ...setups, list, current, start: setups.start === id ? LAST : setups.start };
}

export function setStart(setups: Setups, start: string): Setups {
  return start === LAST || setups.list.some((setup) => setup.id === start) ? { ...setups, start } : setups;
}

/** The setups as they show at start: the start's setup, unless that is LAST. */
export function atStart(setups: Setups): Setups {
  return setups.start === LAST ? setups : switchTo(setups, setups.start);
}

/** Where an app's page is kept, if it is: the setup and the pane, the one shown first. */
export function placeOf(setups: Setups, origin: string): { setup: string; pane: string } | undefined {
  const place: Place = { kind: 'app', origin };
  const order = [currentSetup(setups), ...setups.list.filter((setup) => setup.id !== setups.current)];
  for (const setup of order) {
    const pane = setup.kind === 'multi' ? paneFor(setup.tiles, place) : undefined;
    if (pane) return { setup: setup.id, pane: pane.id };
  }
  return undefined;
}

/** Shows the page on origin: in its place, wherever that is, else in the setup shown. */
export function showIn(setups: Setups, origin: string): Setups {
  const kept = placeOf(setups, origin);
  if (kept) {
    const there = switchTo(setups, kept.setup);
    return withTiles(there, place(currentSetup(there).tiles, kept.pane, origin));
  }
  return withTiles(setups, showPage(currentSetup(setups).tiles, origin));
}

/** A page closed: out of every setup, its places kept with nothing in them. */
export function dropEverywhere(setups: Setups, origin: string): Setups {
  return { ...setups, list: setups.list.map((setup) => ({ ...setup, tiles: dropPage(setup.tiles, origin) })) };
}

/** A split, in the setup shown when it is multi; from a single one, in a multi one, which shows then: the one after
 *  it, else the first, else a new one. A multi setup with no panes yet first shows the single one's page, so the page
 *  split lands beside it. */
export function splitIn(setups: Setups, side: Side, origin: string | null, at?: string): Setups {
  const from = currentSetup(setups);
  if (from.kind === 'multi') return withTiles(setups, split(from.tiles, side, origin, at));
  const index = setups.list.indexOf(from);
  const multi =
    setups.list.slice(index + 1).find((setup) => setup.kind === 'multi') ??
    setups.list.find((setup) => setup.kind === 'multi');
  const there = multi ? switchTo(setups, multi.id) : addSetup(setups, 'multi');
  if (there === setups) return setups;
  let tiles = currentSetup(there).tiles;
  const page = panes(from.tiles.root).find((pane) => pane.origin !== null)?.origin ?? null;
  if (!tiles.root && page !== null && page !== origin) tiles = showPage(tiles, page);
  return withTiles(there, split(tiles, side, origin));
}

/** The page on origin shown in a pane of the setup shown, or beside it on side, and kept there when it is multi. */
export function keepIn(setups: Setups, origin: string, pane?: string, side?: Side): Setups {
  const setup = currentSetup(setups);
  if (setup.kind === 'single') return withTiles(setups, showPage(setup.tiles, origin));
  let tiles = setup.tiles;
  if (side !== undefined) tiles = split(tiles, side, origin, pane);
  else if (pane !== undefined) tiles = place(tiles, pane, origin);
  else tiles = showPage(tiles, origin);
  const shown = panes(tiles.root).find((each) => each.origin === origin);
  return withTiles(setups, shown ? keep(tiles, shown.id, { kind: 'app', origin }) : tiles);
}

const field = (value: unknown, name: string): unknown =>
  typeof value === 'object' && value !== null ? Reflect.get(value, name) : undefined;
const isSetupId = (value: unknown): value is string => typeof value === 'string' && ID.test(value);
const isKind = (value: unknown): value is SetupKind => typeof value === 'string' && KINDS.includes(value as SetupKind);
const isBar = (value: unknown): value is BarAt => value === 'top' || value === 'bottom';

/** Setups as the profile's file has them, taken only as they should be: one to MAX_SETUPS, ids once and of their kind,
 *  names as cleanName leaves them, each tree as readTiles takes it, a single setup at most one pane; else undefined. */
export function readSetups(value: unknown, origin: (value: unknown) => string | undefined): Setups | undefined {
  const list = field(value, 'list');
  if (!Array.isArray(list) || list.length === 0 || list.length > MAX_SETUPS) return undefined;
  const read: Setup[] = [];
  for (const each of list as unknown[]) {
    const id = field(each, 'id');
    const name = field(each, 'name');
    const kind = field(each, 'kind');
    const tiles = readTiles(field(each, 'tiles'), origin);
    if (!isSetupId(id) || read.some((setup) => setup.id === id) || typeof name !== 'string' || !isKind(kind) || !tiles)
      return undefined;
    if (kind === 'single' && panes(tiles.root).length > 1) return undefined;
    read.push({ id, name: cleanName(name) || NAMES[kind], kind, tiles });
  }
  const current = field(value, 'current');
  const start = field(value, 'start');
  const bar = field(value, 'bar');
  const known = (id: unknown): id is string => read.some((setup) => setup.id === id);
  const first = read[0];
  if (!first) return undefined;
  return {
    list: read,
    current: known(current) ? current : first.id,
    start: start === LAST || known(start) ? start : LAST,
    bar: isBar(bar) ? bar : 'top',
  };
}

/** What the launcher asks of the setups, taken only as it should be: setups' ids, kinds, names (cleanName), places
 *  from 0, the start (LAST or an id), the bar's side. */
export function readSetupAction(value: unknown): SetupAction | undefined {
  const setup = field(value, 'setup');
  switch (field(value, 'do')) {
    case 'show':
      return isSetupId(setup) ? { do: 'show', setup } : undefined;
    case 'step': {
      const by = field(value, 'by');
      return by === 1 || by === -1 ? { do: 'step', by } : undefined;
    }
    case 'add': {
      const kind = field(value, 'kind');
      return isKind(kind) ? { do: 'add', kind } : undefined;
    }
    case 'rename': {
      const name = field(value, 'name');
      if (!isSetupId(setup) || typeof name !== 'string' || name.length > 4 * NAME_CHARS) return undefined;
      return cleanName(name) ? { do: 'rename', setup, name: cleanName(name) } : undefined;
    }
    case 'move': {
      const to = field(value, 'to');
      return isSetupId(setup) && Number.isInteger(to) && (to as number) >= 0 && (to as number) < MAX_SETUPS
        ? { do: 'move', setup, to: to as number }
        : undefined;
    }
    case 'remove':
      return isSetupId(setup) ? { do: 'remove', setup } : undefined;
    case 'start': {
      const start = field(value, 'start');
      return start === LAST || isSetupId(start) ? { do: 'start', start } : undefined;
    }
    case 'bar': {
      const at = field(value, 'at');
      return isBar(at) ? { do: 'bar', at } : undefined;
    }
    default:
      return undefined;
  }
}

/** The setups after an action. */
export function applySetup(setups: Setups, action: SetupAction): Setups {
  switch (action.do) {
    case 'show':
      return switchTo(setups, action.setup);
    case 'step':
      return step(setups, action.by);
    case 'add':
      return addSetup(setups, action.kind);
    case 'rename':
      return renameSetup(setups, action.setup, action.name);
    case 'move':
      return moveSetup(setups, action.setup, action.to);
    case 'remove':
      return removeSetup(setups, action.setup);
    case 'start':
      return setStart(setups, action.start);
    case 'bar':
      return { ...setups, bar: action.at };
  }
}
