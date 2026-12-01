// The main window's panes as the shell's profile kept them before setups (setups-file.ts keeps them now, and takes
// this file's panes as a setup): the tree, the focus, and whether they showed or the launcher did. Read only as it
// should be, else none. No Electron import, so its tests run on plain Node.
import { readFileSync } from 'node:fs';
import { NO_TILES, panes, readTiles, type Tiles } from './tiles.js';

/** The file's name in the shell's profile. */
export const TILES_FILE = 'skalet-tiles.json';
/** The longest file read: sixteen panes and their splits take a few kilobytes. */
const FILE_BYTES = 64 << 10;

export type Saved = { tiles: Tiles; visible: boolean };

export const NOTHING_SAVED: Saved = { tiles: NO_TILES, visible: false };

/** The panes kept in file, their origins each a page's (origin()); none when there is no such file, or it isn't one. */
export function loadTiles(file: string, origin: (value: unknown) => string | undefined): Saved {
  let text: string;
  try {
    text = readFileSync(file, 'utf8');
  } catch {
    return NOTHING_SAVED;
  }
  if (text.length > FILE_BYTES) return NOTHING_SAVED;
  try {
    const value: unknown = JSON.parse(text);
    if (typeof value !== 'object' || value === null || Reflect.get(value, 'version') !== 1) return NOTHING_SAVED;
    const tiles = readTiles(Reflect.get(value, 'tiles'), origin);
    if (!tiles) return NOTHING_SAVED;
    const visible = Reflect.get(value, 'visible') === true && panes(tiles.root).length > 0;
    return { tiles, visible };
  } catch {
    return NOTHING_SAVED;
  }
}
