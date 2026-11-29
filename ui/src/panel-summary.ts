// What a panel holds, in one line, for a window that shows views as cards (the shell's own, or a host's): a kpi's value,
// a table's rows and what they add up to (the totals the panel declares, else its amounts: a column it computes before
// one it was given, and never a rate or a price per unit), a record's name or number, a mail's To and subject, a calendar's
// next event and how many there are, a list of tasks' open ones and the next due, an invoice's total due, a chart's
// last value and its direction, a notice's most severe one, a PDF's pages once known, a map's place (or how many, and
// their labels), a document's first heading.
// Written in the view's words and its locale, as its cards are drawn; worked out by the system from what the panel shows.
import { wordWith } from './block-words.js';
import type { PanelSpec, Resolved } from './cards.js';
import { asText, cellIn, ellipsis, moneyIn } from './format.js';
import type { Row } from './results.js';
import { counted, firstLine, type Line, type SummaryKit } from './summary-kit.js';
export type { SummaryKit } from './summary-kit.js';

/** A panel as its card says it: what it is (its card), its title, one line of what it holds, and a picture where one
 *  says more (a media panel's, or a gallery's first), at the address the window loads it from. */
export type PanelSummary = { kind: string; title: string; line: string; thumbnail?: string };

/** A field of amounts, which add up: amount, total, sum, balance, cost, paid. */
const AMOUNT = /(amount|total|sum(?![a-z])|balance|cost|paid)/i;
/** A field of rates or prices per unit, which never add up (a price alone is not an amount either): rate, per_…, unit
 *  price. */
const RATE = /(rate|(^|_)per(_|$)|unit)/i;
const RATE_CAMEL = /Per([A-Z]|$)/;
const isAmount = (field: string) => AMOUNT.test(field) && !RATE.test(field) && !RATE_CAMEL.test(field);
const CURRENCY = /^(currency|ccy)$/i;
const SUFFIX = /_(nok|sek|dkk|eur|usd|gbp|chf|jpy|isk|pln|cad|aud)$/i;
const NAME = /(^|_)(name|title|subject|label)$/i;
const NUMBER = /(^|_)(no|nr|number|id|ref)$/i;

/** The currency of a money column: the rows' own (one for all), or the one its name ends in (amount_nok). */
function currencyOf(rows: Row[], field: string): string | undefined {
  const named = Object.keys(rows[0] ?? {}).find((k) => CURRENCY.test(k));
  const given = named ? new Set(rows.map((r) => asText(r[named] ?? ''))) : new Set<string>();
  if (given.size === 1) {
    const [c] = given;
    if (/^[A-Z]{3}$/.test(c)) return c;
  }
  return SUFFIX.exec(field)?.[1].toUpperCase();
}
/** A table's amounts added up, with their currency: the first field named as an amount whose values are numbers, one
 *  the panel computes before one it was given. */
function moneyTotal(rows: Row[], p: PanelSpec, kit: SummaryKit): string | undefined {
  const computed = Object.keys(p.compute ?? {});
  const fields = [...new Set([...computed, ...rows.flatMap((r) => Object.keys(r))])];
  const field = fields.find(
    (f) =>
      isAmount(f) &&
      rows.some((r) => typeof r[f] === 'number') &&
      rows.every((r) => r[f] === undefined || r[f] === null || typeof r[f] === 'number'),
  );
  if (!field) return undefined;
  const sum = Number(rows.reduce((a, r) => a + (typeof r[field] === 'number' ? r[field] : 0), 0).toPrecision(15));
  return wordWith(kit.words.summary.total, { amount: moneyIn(sum, currencyOf(rows, field), kit.locale) });
}
type DeclaredTotal = { label: string; values: { scenario: string | null; value: unknown }[] };
/** The first total a panel declares (a sheet's totals), as it labels it: its value, or each scenario's. */
function declaredTotal(d: Resolved, kit: SummaryKit): string | undefined {
  const totals = (d.shaped?.props?.sheet as { totals?: DeclaredTotal[] } | undefined)?.totals ?? [];
  const first = totals.find((t) => t.values.some((v) => typeof v.value === 'number'));
  if (!first) return undefined;
  const each = first.values
    .filter((v) => typeof v.value === 'number')
    .map((v) => [v.scenario, cellIn(v.value, first.label, kit.locale)].filter(Boolean).join(' '));
  return `${first.label} ${each.join(' / ')}`;
}
/** Rows: how many there are and what they add up to: the totals the panel declares, else its amounts. */
function rowsLine(rows: Row[], p: PanelSpec, d: Resolved, kit: SummaryKit): string {
  const w = kit.words.summary;
  return [counted(kit, rows.length, w.rows, w.row), declaredTotal(d, kit) ?? moneyTotal(rows, p, kit)]
    .filter(Boolean)
    .join(' · ');
}
/** A record's name, else its number, else its first value. */
function recordLine(record: Row, kit: SummaryKit): string {
  const fields = Object.keys(record).filter((k) => record[k] !== null && record[k] !== undefined && record[k] !== '');
  const field = fields.find((k) => NAME.test(k)) ?? fields.find((k) => NUMBER.test(k)) ?? fields[0];
  return field ? cellIn(record[field], field, kit.locale) : '';
}
/** Which way a line went at its end: up, down or level. */
function direction(kit: SummaryKit, last: number, before: number | undefined): string {
  const w = kit.words.summary;
  if (before === undefined || last === before) return w.level;
  return last > before ? w.up : w.down;
}

const LINES: Record<string, Line> = {
  kpi: (p, d, kit) => cellIn(d.value, (p.value ?? '').replace(/[()]/g, ' ').trim().replace(/\s+/g, '_'), kit.locale),
  'line-chart': (p, d, kit) => {
    const rows = d.rows ?? [],
      y = [p.y ?? ''].flat()[0];
    const values = rows.map((r) => r[y]).filter((v): v is number => typeof v === 'number');
    if (!values.length) return undefined;
    const last = values[values.length - 1];
    return `${wordWith(kit.words.summary.last, { value: cellIn(last, y, kit.locale) })} · ${direction(kit, last, values.at(-2))}`;
  },
  'bar-chart': (p, d, kit) => {
    const x = p.x ?? '',
      y = [p.y ?? ''].flat()[0];
    const top = [...(d.rows ?? [])]
      .filter((r) => typeof r[y] === 'number')
      .sort((a, b) => (b[y] as number) - (a[y] as number))[0];
    return top
      ? wordWith(kit.words.summary.highest, { what: `${asText(top[x])} ${cellIn(top[y], y, kit.locale)}` })
      : undefined;
  },
};

/** The picture a panel's card shows: a media panel's own, or a gallery's first picture. */
function thumbnailOf(d: Resolved): string | undefined {
  if (d.media && d.media.mime.startsWith('image/')) return d.media.url;
  return d.gallery?.find((item) => item.mime.startsWith('image/'))?.url;
}
/** One line of what a panel's data says, as its kind says it, or as any card of rows, a record, text or a file does. */
function lineOf(p: PanelSpec, d: Resolved, kit: SummaryKit): string {
  const w = kit.words.summary;
  if (d.failed !== undefined) return wordWith(w.failed, { why: ellipsis(d.failed, 80) });
  if (d.waiting) return w.waiting;
  // a card's own line (each of the UI's blocks says its own), else a built-in card's
  const line = kit.cards?.get(p.card)?.summary ?? (Object.hasOwn(LINES, p.card) ? LINES[p.card] : undefined);
  const own = line?.(p, d, kit);
  if (own !== undefined) return own;
  if (d.rows?.length === 0 || ('record' in d && d.record === undefined)) return kit.words.noResults; // as its card says
  if (d.rows) return rowsLine(d.rows, p, d, kit);
  if (d.record) return recordLine(d.record, kit);
  if (d.text !== undefined) return firstLine(d.text);
  if (d.value !== undefined) return cellIn(d.value, undefined, kit.locale);
  if (d.gallery) return counted(kit, d.gallery.length, w.items, w.item);
  if (d.pdf) return d.pdf.pages ? counted(kit, d.pdf.pages, w.pages, w.page) : d.pdf.name;
  if (d.media) return d.media.name;
  if (d.code) return d.code.path;
  if (d.app) return d.app.tool;
  return d.page?.label ?? '';
}

/** A panel as its card says it, in a line. */
export function panelSummaryOf(p: PanelSpec, d: Resolved, kit: SummaryKit): PanelSummary {
  const thumbnail = d.failed === undefined && !d.waiting ? thumbnailOf(d) : undefined;
  return {
    kind: d.waiting?.card ?? p.card,
    title: p.title ?? kit.title,
    line: lineOf(p, d, kit),
    ...(thumbnail ? { thumbnail } : {}),
  };
}
