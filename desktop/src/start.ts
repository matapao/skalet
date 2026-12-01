// Skalet's start-up line: the first JSON line `skalet serve` prints on stdout (schemas/start.schema.json). It is either
// the Skalet that started, with its launcher, process and data folder, or, with "existing": true, the Skalet that
// already owns the data folder. The shell takes it as the schema has it: Skalet's own fields, every one required and
// each as the schema writes it, and the launcher only as plain http on 127.0.0.1 with a port (routes.ts). A started
// Skalet's line may also carry the fields the parts of its build add (schemas/<part>/start.part.json), which the shell
// doesn't read; the other form has none. test/start.test.ts holds these fields and patterns to the schema's file.
import { launcherOrigin } from './routes.js';

/** The schema's patterns, as it writes them. */
export const PATTERNS = {
  version: String.raw`^\d{1,6}\.\d{1,6}\.\d{1,6}(?:-[0-9A-Za-z.-]{1,40})?$`,
  launcher: String.raw`^http://127\.0\.0\.1:\d{1,5}$`,
} as const;

/** Skalet's own fields of each form, every one required: the started form's line may carry its parts' fields beside
 *  them, the other's no other. */
export const FIELDS = {
  started: ['skalet', 'launcher', 'pid', 'data'],
  existing: ['existing', 'skalet', 'launcher', 'pid'],
} as const;

export type Start =
  | { existing: false; skalet: string; launcher: string; pid: number; data: string }
  | { existing: true; skalet: string; launcher: string; pid: number };

function matcher(pattern: string) {
  // nosemgrep: javascript.lang.security.audit.detect-non-literal-regexp.detect-non-literal-regexp -- PATTERNS only, the schema's own constants
  const expression = new RegExp(pattern, 'u');
  return (value: unknown): value is string => typeof value === 'string' && expression.test(value);
}
const isVersion = matcher(PATTERNS.version);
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
  const other = existing ? Object.keys(value).find((field) => !fields.includes(field)) : undefined;
  if (other) throw new Error(`it has "${other}", which the schema does not`);
  const { skalet, launcher, pid } = value;
  if (!isVersion(skalet)) throw new Error('its "skalet" is not a version');
  if (!isLauncher(launcher)) throw new Error('its "launcher" is not plain http on 127.0.0.1 with a port');
  if (!isPid(pid)) throw new Error('its "pid" is not a process id');
  if (existing) return { existing: true, skalet, launcher, pid };
  const { data } = value;
  if (typeof data !== 'string' || data === '') throw new Error('its "data" is not a folder');
  return { existing: false, skalet, launcher, pid, data };
}
