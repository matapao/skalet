// The three levels a notice, a day or a band over days may have, from the least to the most severe; anything else is
// a plain note. The host's own words for what it is go in its label or its text; the window draws each level in its
// colour (the level tokens, renderer/tokens.ts) and says it in the view's words.
import { asText } from './format.js';

export const LEVELS = ['notice', 'warning', 'critical'] as const;
export type Level = (typeof LEVELS)[number];

/** How a level is written, in any case: its own name, a usual severity, or a traffic light's colour. */
const WRITTEN: Record<Level, RegExp> = {
  notice: /^(notice|info|low|minor|yellow)$/,
  warning: /^(warning|warn|moderate|medium|amber|orange)$/,
  critical: /^(critical|high|severe|extreme|red)$/,
};

/** A level as a host or a source writes it; none when it is not one. */
export function levelOf(v: unknown): Level | undefined {
  const s = asText(v ?? '')
    .trim()
    .toLowerCase();
  return LEVELS.find((l) => WRITTEN[l].test(s));
}
/** How severe a level is, for ordering: -1 for none, then 0 to 2. */
export const severity = (v: unknown): number => {
  const level = levelOf(v);
  return level ? LEVELS.indexOf(level) : -1;
};
