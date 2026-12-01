// The main window's setups as the shell's profile keeps them (setups.ts), for the next start: each setup and its
// panes, the one shown, the one shown at start, where the bar sits, and whether the panes showed or the launcher did.
// Read only as it should be, else the first setups; written whole, beside the file and renamed over it, so a crash
// never leaves half of one. A profile from before setups, with the panes alone (tiles-file.ts), is taken as the multi
// setup when it splits, else as the single one. A window on another computer's Skalet has a profile of its own
// (main.ts), so its own file. No Electron import, so its tests run on plain Node.
import { readFileSync, renameSync, writeFileSync } from 'node:fs';
import { FIRST_SETUPS, readSetups, type Setups } from './setups.js';
import { loadTiles } from './tiles-file.js';
import { panes } from './tiles.js';

/** The file's name in the shell's profile. */
export const SETUPS_FILE = 'skalet-setups.json';
/** The longest file read: nine setups of sixteen panes each take a few tens of kilobytes. */
const FILE_BYTES = 256 << 10;

export type SavedSetups = { setups: Setups; visible: boolean };

export const FIRST_SAVED: SavedSetups = { setups: FIRST_SETUPS, visible: false };

/** The setups kept in file, their pages' origins each a page's (origin()); else those of the panes kept alone in
 *  before (the file from before setups); else the first setups. */
export function loadSetups(file: string, before: string, origin: (value: unknown) => string | undefined): SavedSetups {
  const read = readFile(file, origin);
  if (read) return read;
  const old = loadTiles(before, origin);
  if (!old.tiles.root) return FIRST_SAVED;
  const multi = panes(old.tiles.root).length > 1;
  const [single, other] = FIRST_SETUPS.list;
  if (!single || !other) return FIRST_SAVED;
  const list = multi ? [single, { ...other, tiles: old.tiles }] : [{ ...single, tiles: old.tiles }, other];
  return { setups: { ...FIRST_SETUPS, list, current: multi ? other.id : single.id }, visible: old.visible };
}

function readFile(file: string, origin: (value: unknown) => string | undefined): SavedSetups | undefined {
  let text: string;
  try {
    text = readFileSync(file, 'utf8');
  } catch {
    return undefined;
  }
  if (text.length > FILE_BYTES) return undefined;
  try {
    const value: unknown = JSON.parse(text);
    if (typeof value !== 'object' || value === null || Reflect.get(value, 'version') !== 1) return undefined;
    const setups = readSetups(Reflect.get(value, 'setups'), origin);
    if (!setups) return undefined;
    return { setups, visible: Reflect.get(value, 'visible') === true };
  } catch {
    return undefined;
  }
}

/** Keeps the setups in file, whole: written beside it, then renamed over it. */
export function saveSetups(file: string, saved: SavedSetups) {
  const next = file + '.next';
  writeFileSync(next, JSON.stringify({ version: 1, ...saved }) + '\n', { mode: 0o600 });
  renameSync(next, file);
}
