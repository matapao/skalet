// What both runtimes' reports say the same way: the model's stretches at work, said once each; a file by its path in
// the run's folder; and a name as a host shows it, on one line, within its length.

import { realpathSync } from 'node:fs';
import path from 'node:path';
import { runtimeLimits as L } from '../limits.js';
import { outside } from './sandbox/places.js';
import type { AgentSetting, RunProgress } from './types.js';

/** Control and format characters, which a name shown on one line never holds. */
const UNSEEN = /[\p{Cc}\p{Cf}]/gu;

/** A tool's name, or an item's type, as a host shows it: on one line, within its length. */
export const shownName = (name: string) => name.replace(UNSEEN, '').slice(0, L.toolNameChars);

/**
 * A file's path as a host shows it while it is written: in the run's folder, from there (`game/index.html`); outside
 * it, by its name alone, never where it is. Its end within its length, which names the file.
 */
export function shownPath(file: string, cwd: string): string {
  const full = path.resolve(cwd, file);
  // From the folder as it was given, or its real path, as its agent may give a path (macOS's /var is /private/var).
  const from = outside(full, cwd) ? [] : [path.resolve(cwd), realFolder(cwd)];
  const inside = from
    .map((folder) => path.relative(folder, full))
    .find((rel) => rel !== '' && !rel.startsWith('..') && !path.isAbsolute(rel));
  return (inside ?? path.basename(full)).replace(UNSEEN, '').slice(-L.shownPathChars);
}

/** A folder's real path, or the folder itself where it has none. */
function realFolder(folder: string): string {
  try {
    return realpathSync(folder);
  } catch {
    return path.resolve(folder);
  }
}

/** Only the settings with a value: one an agent leaves to its default, and doesn't name, isn't one to show. */
export const withValues = (settings: AgentSetting[]) => settings.filter((s) => s.value !== '');

/**
 * A run's progress as its report says it: the model at work said once for each stretch of it, which any other event
 * ends, so a host shows "Thinking…" until the next thing happens.
 */
export function stretches(send: (p: RunProgress) => void): { say: (p: RunProgress) => void; think: () => void } {
  let thinking = false;
  return {
    say(p) {
      thinking = false;
      send(p);
    },
    think() {
      if (thinking) return;
      thinking = true;
      send({ type: 'thinking' });
    },
  };
}
