// What a panel's line is written with, and what the lines of cards of rows share: a count in the view's words, a
// field by its role, a time and a text's first line. Shared by the summaries of the built-in cards (panel-summary.ts)
// and the blocks' own (block-lines.ts).
import { wordWith } from './block-words.js';
import type { CardDef, PanelSpec, Resolved } from './cards.js';
import { asText, cellIn, ellipsis, type Vocabulary } from './format.js';
import type { ViewWords } from './view-words.js';

/** What a line is written with: the view's locale, time zone and words, the view's own title for a panel without one,
 *  and the time it is now (the next event is the first from then on). */
export type SummaryKit = {
  locale: string;
  timeZone: string;
  words: ViewWords;
  title: string;
  now?: number;
  cards?: ReadonlyMap<string, CardDef>;
  vocabulary?: Vocabulary; // the host's own words for its data: the names of numbers written as they are, a task's done states
};
export type Line = (p: PanelSpec, d: Resolved, kit: SummaryKit) => string | undefined;

/** "12 rows", or "1 row": a count in the view's words, its number as the locale writes it. */
export const counted = (kit: SummaryKit, n: number, many: string, one: string) =>
  n === 1 ? one : wordWith(many, { count: cellIn(n, undefined, kit.locale) });
export const roleOf = (d: Resolved, role: string): string | undefined =>
  ((d.shaped?.props?.map ?? {}) as Record<string, string>)[role];
export const timeOf = (v: unknown) => Date.parse(asText(v ?? ''));
export const firstLine = (text: string) => ellipsis(text.trim().split(/\n/)[0] ?? '', 100);
