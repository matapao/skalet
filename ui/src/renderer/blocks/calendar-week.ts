// What a calendar carries besides its events, drawn (block-week.ts works it out): under each day's date the host's
// note for it (a label and a few lines, in its level's colour where it has one); and bands as a strip in their level's
// colour over the columns of the days they cover, or on each day they cover in an agenda.
import { html, nothing } from 'lit';
import { formatTime, type BlockProps } from './shared.js';

type WeekDay = { label?: string; lines?: string[]; level?: string };
type Band = { level: string; from?: string; to?: string; title?: string; days: string[] };

const daysOf = (props: BlockProps): Record<string, WeekDay> =>
  (props.days && typeof props.days === 'object' && !Array.isArray(props.days) ? props.days : {}) as Record<
    string,
    WeekDay
  >;
const bandsOf = (props: BlockProps): Band[] =>
  (Array.isArray(props.bands) ? props.bands : []).filter((b): b is Band => !!b && Array.isArray((b as Band).days));
/** A level as a class name: its letters alone. */
const levelClass = (level: string) => `vb-level-${level.replace(/[^a-z]/g, '')}`;
const DAY = 86_400_000;

/** Whether the calendar carries anything besides its events. */
export const carries = (props: BlockProps) => Object.keys(daysOf(props)).length > 0 || bandsOf(props).length > 0;

/** The days a week shows: those its events are on, or, where it carries notes on days or bands over them, seven days
 *  in a row from its first event's day (its first carried day, without events). */
export function weekDays(props: BlockProps, eventDays: string[]): string[] {
  const own = [...new Set(eventDays)].sort();
  if (!carries(props)) return own.slice(0, 7);
  const first = own[0] ?? [...Object.keys(daysOf(props)), ...bandsOf(props).flatMap((b) => b.days)].sort()[0];
  if (!first) return [];
  return Array.from({ length: 7 }, (_, i) =>
    new Date(Date.parse(`${first}T00:00:00Z`) + i * DAY).toISOString().slice(0, 10),
  );
}
/** The days an agenda shows: those its events are on, and those the host says something of. */
export const agendaDays = (props: BlockProps, eventDays: string[]): string[] =>
  [...new Set([...eventDays, ...Object.keys(daysOf(props))])].sort();

/** What the host says of a day, drawn under its date: its label and its lines, in its level's colour where it has one. */
export function dayCarries(props: BlockProps, day: string) {
  const carried = daysOf(props)[day];
  if (!carried || (!carried.label && !carried.lines?.length)) return nothing;
  return html`<div class=${carried.level ? `vb-daynote vb-banner ${levelClass(carried.level)}` : 'vb-daynote'}>${
    carried.label ? html`<span class="vb-daylabel">${carried.label}</span>` : nothing
  }${
    carried.lines?.length
      ? html`<ul class="vb-daylines">${carried.lines.map((l) => html`<li>${l}</li>`)}</ul>`
      : nothing
  }</div>`;
}

/** A band in words: its label, and from when to when. */
const bandText = (props: BlockProps, b: Band) =>
  [
    b.title,
    [b.from, b.to]
      .filter(Boolean)
      .map((t) => formatTime(props, t))
      .join(' – '),
  ]
    .filter(Boolean)
    .join(' · ');

/** The bands over a week's days: each a strip in its level's colour, over the columns of the days it covers. */
export function bandStrips(props: BlockProps, days: string[]) {
  const shown = bandsOf(props).filter((b) => b.days.some((d) => days.includes(d)));
  if (!shown.length) return nothing;
  return html`<div class="vb-bands" style=${`--days:${days.length}`}>${shown.map((b) => {
    const first = days.findIndex((d) => b.days.includes(d)),
      last = days.length - 1 - [...days].reverse().findIndex((d) => b.days.includes(d));
    const text = bandText(props, b);
    return html`<div class=${`vb-banner vb-band ${levelClass(b.level)}`} role="note" title=${text} style=${`grid-column:${first + 2} / ${last + 3}`}>${text}</div>`;
  })}</div>`;
}
/** The bands that cover a day, for an agenda: a strip each, under its date. */
export function dayBands(props: BlockProps, day: string) {
  const shown = bandsOf(props).filter((b) => b.days.includes(day));
  return shown.length
    ? shown.map(
        (b) => html`<div class=${`vb-banner vb-band ${levelClass(b.level)}`} role="note">${bandText(props, b)}</div>`,
      )
    : nothing;
}
