// What a calendar carries besides its events (the events block, block-events.ts), as the host gives it: on each day
// its note (a label, a few lines, a level), and bands over the days they cover (a label and a level, from one day to
// another). Each comes as a result id or as rows, read by role names; the days are worked out by the system in the
// view's time zone, and the account says what it found.
import { dayOf } from './dates.js';
import { asText } from './format.js';
import { levelOf, type Level } from './levels.js';
import type { Entry } from './results.js';

/** What a day carries besides its events: the host's note for it, a label, a few lines and a level. */
type WeekDay = { label?: string; lines?: string[]; level?: Level };
/** A band over the days it covers (YYYY-MM-DD in the view's time zone), with its level and its label. */
type Band = { level: Level; title?: string; from?: string; to?: string; days: string[] };
/** What the calendar carries, for its component, and what its account says of it. */
export type Week = { days: Record<string, WeekDay>; bands: Band[]; account: Record<string, unknown> };

/** At most this many days a band is drawn over. */
const LONGEST = 31;
const DAY = /^(day|date)$/i,
  LABEL = /^(label|title|text|summary|name)$/i,
  LINES = /^(lines|notes|items|details)$/i;
const LEVEL = /^(level|severity|priority)$/i,
  FROM = /^(from|start|begins?)$/i,
  TO = /^(to|end|ends|until)$/i;

/** What a field of the panel holds: a result's value or rows, by its id, or the rows given. */
function given(v: unknown, field: string, read: (id: string) => Entry | undefined): unknown {
  if (v === undefined) return undefined;
  if (typeof v !== 'string') return v;
  const e = read(v);
  if (!e || e.kind !== 'result') throw new Error(`${field}: no result "${v}"`);
  return e.value ?? e.rows;
}
/** The rows in a value: the value itself when it is a list of objects, else the first such list inside it. */
function rowsIn(value: unknown, depth = 4): Record<string, unknown>[] {
  let level: unknown[] = [value];
  for (let d = 0; d < depth && level.length; d++) {
    const next: unknown[] = [];
    for (const v of level) {
      if (Array.isArray(v)) {
        if (v.every((x) => x && typeof x === 'object' && !Array.isArray(x))) return v as Record<string, unknown>[];
        continue;
      }
      if (v && typeof v === 'object') next.push(...Object.values(v));
    }
    level = next;
  }
  return [];
}
const fieldOf = (r: Record<string, unknown>, re: RegExp) => Object.keys(r).find((k) => re.test(k));
/** The days from one day to another, inclusive, at most LONGEST of them. */
function daysFrom(first: string, last: string): string[] {
  const out: string[] = [];
  for (
    let t = Date.parse(`${first}T00:00:00Z`), end = Date.parse(`${last}T00:00:00Z`);
    t <= end && out.length < LONGEST;
    t += 86_400_000
  )
    out.push(new Date(t).toISOString().slice(0, 10));
  return out;
}

/** What the host says each day carries (days): its label, its lines and its level, by its day. */
function notesByDay(value: unknown, timeZone: string): Map<string, WeekDay> {
  const out = new Map<string, WeekDay>();
  for (const r of rowsIn(value)) {
    const at = fieldOf(r, DAY),
      day = at ? dayOf(asText(r[at] ?? ''), timeZone) : null;
    if (!day) continue;
    const label = fieldOf(r, LABEL),
      lines = fieldOf(r, LINES),
      level = fieldOf(r, LEVEL);
    const said = lines
      ? [r[lines]]
          .flat()
          .map((x) => asText(x ?? ''))
          .filter(Boolean)
      : [];
    const lv = level ? levelOf(r[level]) : undefined;
    out.set(day, {
      ...(label ? { label: asText(r[label] ?? '') } : {}),
      ...(said.length ? { lines: said } : {}),
      ...(lv ? { level: lv } : {}),
    });
  }
  return out;
}
/** The spans the host says over days (bands): each its level, its label, and the days from its start to its end. */
function bandsIn(value: unknown, timeZone: string): Band[] {
  return rowsIn(value).flatMap((r) => {
    const from = fieldOf(r, FROM),
      to = fieldOf(r, TO),
      label = fieldOf(r, LABEL),
      level = fieldOf(r, LEVEL);
    const first = from ? dayOf(asText(r[from] ?? ''), timeZone) : null,
      last = to ? dayOf(asText(r[to] ?? ''), timeZone) : first;
    if (!first) return [];
    return [
      {
        level: (level ? levelOf(r[level]) : undefined) ?? 'notice',
        ...(label ? { title: asText(r[label] ?? '') } : {}),
        ...(from ? { from: asText(r[from]) } : {}),
        ...(to ? { to: asText(r[to]) } : {}),
        days: daysFrom(first, last ?? first),
      },
    ];
  });
}

/** What a calendar's panel carries (the host's notes on days and bands over them), worked out by day; undefined when
 *  it carries neither. */
export function weekOf(
  p: Record<string, unknown>,
  read: (id: string) => Entry | undefined,
  timeZone: string,
): Week | undefined {
  const notes = given(p.days, 'days', read),
    spans = given(p.bands, 'bands', read);
  if (notes === undefined && spans === undefined) return undefined;
  const days: Record<string, WeekDay> = {},
    account: Record<string, unknown> = {};
  let bands: Band[] = [];
  if (notes !== undefined) {
    const byDay = notesByDay(notes, timeZone);
    for (const [d, n] of byDay) days[d] = n;
    account.days = `${byDay.size} days carry what the host says of them, by day in ${timeZone}`;
  }
  if (spans !== undefined) {
    bands = bandsIn(spans, timeZone);
    account.bands = bands.map((b) =>
      [b.level, b.title, b.days.length ? `${b.days[0]} to ${b.days[b.days.length - 1]}` : 'no days']
        .filter(Boolean)
        .join(' · '),
    );
  }
  return { days, bands, account };
}
