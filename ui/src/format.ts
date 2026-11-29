// How a value is written for the person, the same in every card and block, in Node and in the window (no imports).
// fields whose whole numbers are names, not amounts: a year, an id, a code; written as they are, never grouped. An
// English name ends in one as a word of its own (invoice_no); a host names the endings of its own language's (startUi's
// vocabulary: år, nr, as Norwegian compounds end in them, byggeår, varenr)
const AS_IS = /(^|_)(year|yr|id|no|nr|number|code|zip|postcode|phone|ext|version|port)$/i;
/** A host's own words for reading its data, in its language (startUi's vocabulary): the endings of the names of
 *  fields whose whole numbers are names written as they are (a year, a number), and the states of a task that say it is
 *  done. Each in lower case; a name or a state matches it in any case. */
export type Vocabulary = { asWritten?: readonly string[]; done?: readonly string[] };
/** Whether a field's whole numbers are written as they are: a year, an id, a code, by its name. */
const asIs = (field: string, vocabulary?: Vocabulary) => {
  const name = field.normalize('NFC');
  if (AS_IS.test(name)) return true;
  const lower = name.toLowerCase();
  return vocabulary?.asWritten?.some((end) => lower.endsWith(end)) ?? false;
};
/** A list of plain values: none of them an object or a list. */
export const plainList = (v: unknown): v is unknown[] =>
  Array.isArray(v) && v.every((x) => x === null || typeof x !== 'object');
/** A value as String writes it, but an object, or a list that holds one, as JSON: never "[object Object]". */
export const asText = (v: unknown): string => {
  if (typeof v !== 'object' || v === null) return String(v);
  return plainList(v) ? v.join(',') : JSON.stringify(v);
};
/** A cell as the person reads it: numbers grouped in the locale (not years, ids or codes), plain lists as words,
 *  nothing as raw JSON unless it is one. The rule the account states, so the model knows how each value went in. */
export const cellIn = (v: unknown, field?: string, locale = 'en-GB', vocabulary?: Vocabulary): string => {
  if (v === null || v === undefined) return '';
  if (typeof v === 'number')
    return field && Number.isInteger(v) && asIs(field, vocabulary)
      ? String(v)
      : v.toLocaleString(locale, { maximumFractionDigits: 2 });
  return plainList(v) ? v.map((x) => cellIn(x, field, locale, vocabulary)).join(', ') : asText(v);
};
/** The cell rule in en-GB, as it always was. */
export const cell = (v: unknown, field?: string): string => cellIn(v, field);
export const CELL_RULE =
  'numbers grouped as the locale writes them, at most 2 decimals; whole numbers in fields named year, id, no, number, code, zip, phone, version or port (or ending in _year, _no and the like), as written; empty for null; lists of plain values joined with ", "';
/** The cell rule the account states: with the endings the host names, where it names some. */
export const cellRule = (vocabulary?: Vocabulary): string => {
  const ends = vocabulary?.asWritten ?? [];
  if (!ends.length) return CELL_RULE;
  return CELL_RULE.replace(
    ' (or ending in _year, _no and the like), as written;',
    ` (or ending in _year, _no and the like), or whose names end in ${ends.join(', ')}, as written;`,
  );
};
const DONE = /^(done|completed?|closed|resolved|true|yes|✓|finished)$/i;
/** Whether a task's state says it is done: done, completed, closed and the like, true, or one of the host's own words. */
export const isDone = (state: unknown, vocabulary?: Vocabulary): boolean => {
  if (state === true) return true;
  const s = asText(state ?? '').trim();
  return DONE.test(s) || (vocabulary?.done?.includes(s.toLowerCase()) ?? false);
};

/** Whether YYYY-MM-DD is a day of the calendar: 2026-02-30 is not, and is never rolled over into March. */
export const isCalendarDay = (day: string): boolean => {
  const d = new Date(`${day}T00:00:00Z`);
  return !Number.isNaN(d.getTime()) && d.toISOString().slice(0, 10) === day;
};
/** A date or time as the person reads it, in the process's locale and time zone; as written when it is not one. */
export const whenIn = (v: unknown, locale = 'en-GB', timeZone = 'UTC', withTime = true): string => {
  if (v === null || v === undefined || v === '') return '';
  const s = asText(v);
  const d = new Date(s);
  const written = /\d{4}-\d{2}-\d{2}/.exec(s);
  if (Number.isNaN(d.getTime()) || !written || !isCalendarDay(written[0])) return s;
  const dateOnly = /^\d{4}-\d{2}-\d{2}$/.test(s);
  return new Intl.DateTimeFormat(
    locale,
    dateOnly || !withTime
      ? { dateStyle: 'medium', timeZone: dateOnly ? 'UTC' : timeZone }
      : { dateStyle: 'medium', timeStyle: 'short', timeZone },
  ).format(d);
};
/** An amount with its currency (ISO 4217), as the locale writes it. */
export const moneyIn = (v: unknown, currency?: string, locale = 'en-GB'): string => {
  const n = typeof v === 'number' ? v : Number(v);
  if (v === null || v === undefined || v === '' || !Number.isFinite(n))
    return v === null || v === undefined ? '' : asText(v);
  try {
    return currency
      ? new Intl.NumberFormat(locale, { style: 'currency', currency }).format(n)
      : n.toLocaleString(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  } catch {
    return `${n.toLocaleString(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 })} ${currency}`;
  }
};
/** A size in bytes, as people read it. */
export const bytesIn = (v: unknown, locale = 'en-GB'): string => {
  if (v === null || v === undefined || v === '') return ''; // no size, rather than 0 B
  const n = Number(v);
  if (!Number.isFinite(n)) return asText(v);
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  let x = n;
  while (x >= 1024 && i < u.length - 1) {
    x /= 1024;
    i++;
  }
  return `${x.toLocaleString(locale, { maximumFractionDigits: i ? 1 : 0 })} ${u[i]}`;
};
/** Text cut to at most max characters, saying how many more there were. */
export const cutText = (t: string, max: number): string =>
  t.length > max ? `${t.slice(0, max)}… (${t.length - max} more characters)` : t;
/** Text cut to at most n characters, its last an ellipsis when it was longer. */
export const ellipsis = (s: string, n: number): string => (s.length > n ? `${s.slice(0, n - 1)}…` : s);
/** A number as a person types it: spaces between groups of digits left out, a decimal comma read as a point. */
export const decimalNumber = (v: unknown): number => Number(String(v).replace(/\s/g, '').replace(',', '.'));
