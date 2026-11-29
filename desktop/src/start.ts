// Skalet's start-up line: the first JSON line `skalet serve` prints on stdout (schemas/start.schema.json). It is either
// the Skalet that started, with its launcher, door, process and data folder, or, with "existing": true, the Skalet that
// already owns the data folder. The shell takes it only as the schema has it: every field required and no other, each
// as the schema writes it, and the launcher only as plain http on 127.0.0.1 with a port (routes.ts).
// test/start.test.ts holds these fields and patterns to the schema's file.
import { launcherOrigin } from './routes.js';

/** The schema's patterns, as it writes them. */
export const PATTERNS = {
  version: String.raw`^\d{1,6}\.\d{1,6}\.\d{1,6}(?:-[0-9A-Za-z.-]{1,40})?$`,
  launcher: String.raw`^http://127\.0\.0\.1:\d{1,5}$`,
  door: String.raw`^http://[^/]+$`,
} as const;

/** The fields of each form: every one required, and no other allowed. */
export const FIELDS = {
  started: ['skalet', 'launcher', 'door', 'pid', 'data'],
  existing: ['existing', 'skalet', 'launcher', 'pid'],
} as const;

export type Start =
  | { existing: false; skalet: string; launcher: string; door: string | null; pid: number; data: string }
  | { existing: true; skalet: string; launcher: string; pid: number };

function matcher(pattern: string) {
  // nosemgrep: javascript.lang.security.audit.detect-non-literal-regexp.detect-non-literal-regexp -- PATTERNS only, the schema's own constants
  const expression = new RegExp(pattern, 'u');
  return (value: unknown): value is string => typeof value === 'string' && expression.test(value);
}
const isVersion = matcher(PATTERNS.version);
const isDoor = matcher(PATTERNS.door);
const launcherPattern = matcher(PATTERNS.launcher);
const isLauncher = (value: unknown): value is string => launcherPattern(value) && launcherOrigin(value) === value;
const isPid = (value: unknown): value is number => typeof value === 'number' && Number.isInteger(value) && value >= 1;

/** The start-up line a JSON object is, or an error saying what about it the schema refuses. */
export function readStart(line: object): Start {
  const value = line as Record<string, unknown>;
  const existing = Object.hasOwn(value, 'existing');
  if (existing && value.existing !== true) throw new Error('its "existing" is not true');
  const fields: readonly string[] = existing ? FIELDS.existing : FIELDS.started;
  const missing = fields.find((field) => !Object.hasOwn(value, field));
  if (missing) throw new Error(`it has no "${missing}"`);
  const other = Object.keys(value).find((field) => !fields.includes(field));
  if (other) throw new Error(`it has "${other}", which the schema does not`);
  const { skalet, launcher, pid } = value;
  if (!isVersion(skalet)) throw new Error('its "skalet" is not a version');
  if (!isLauncher(launcher)) throw new Error('its "launcher" is not plain http on 127.0.0.1 with a port');
  if (!isPid(pid)) throw new Error('its "pid" is not a process id');
  if (existing) return { existing: true, skalet, launcher, pid };
  const { door, data } = value;
  if (door !== null && !isDoor(door)) throw new Error('its "door" is neither null nor an http address');
  if (typeof data !== 'string' || data === '') throw new Error('its "data" is not a folder');
  return { existing: false, skalet, launcher, door, pid, data };
}
