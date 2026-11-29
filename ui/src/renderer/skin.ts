// A host's look for what the UI draws: its tokens (the theme's CSS variables, tokens.ts) as values a host gives, each
// checked to be one CSS value and nothing more, and the CSS that sets them on one shell or one view.

/** The shell's look. Each is a CSS value for the variable of the same name (accent sets --v-accent, ink2 --v-ink-2),
 *  which the cards' own A2UI variables follow. A value given here holds in light and dark; dark sets other values for
 *  dark mode. A colour changed for light alone would stay in dark, so give it a dark value too, or pin a theme. */
export type ShellTokens = {
  desk: string;
  pane: string;
  head: string;
  line: string;
  hair: string;
  ink: string;
  ink2: string;
  muted: string;
  accent: string;
  wash: string;
  font: string;
  mono: string;
  radius: string;
  onAccent?: string;
  accentWash?: string;
  good?: string;
  bad?: string;
  mark?: string;
  inserted?: string;
  deleted?: string;
  levelNotice?: string;
  levelWarning?: string;
  levelCritical?: string;
  chartGrid?: string;
  chartAxis?: string;
  series1?: string;
  series2?: string;
  series3?: string;
  series4?: string;
  series5?: string;
  series6?: string;
  series7?: string;
  series8?: string;
  scrim?: string;
  onScrim?: string;
  paper?: string;
  narrow?: string;
};
export type ShellSkin = Partial<ShellTokens> & { dark?: Partial<ShellTokens> };
const TOKEN: Record<keyof ShellTokens, string> = {
  desk: '--v-desk',
  pane: '--v-pane',
  head: '--v-head',
  line: '--v-line',
  hair: '--v-hair',
  ink: '--v-ink',
  ink2: '--v-ink-2',
  muted: '--v-muted',
  accent: '--v-accent',
  wash: '--v-wash',
  font: '--v-font',
  mono: '--v-mono',
  radius: '--v-radius',
  onAccent: '--v-on-accent',
  accentWash: '--v-accent-wash',
  good: '--v-good',
  bad: '--v-bad',
  mark: '--v-mark',
  inserted: '--v-inserted',
  deleted: '--v-deleted',
  levelNotice: '--v-level-notice',
  levelWarning: '--v-level-warning',
  levelCritical: '--v-level-critical',
  chartGrid: '--v-chart-grid',
  chartAxis: '--v-chart-axis',
  series1: '--v-series-1',
  series2: '--v-series-2',
  series3: '--v-series-3',
  series4: '--v-series-4',
  series5: '--v-series-5',
  series6: '--v-series-6',
  series7: '--v-series-7',
  series8: '--v-series-8',
  scrim: '--v-scrim',
  onScrim: '--v-on-scrim',
  paper: '--v-paper',
  narrow: '--ui-narrow',
};

/** One CSS value and nothing more: no other declaration or rule (; { }), no markup, no comment or backslash escape that
 *  could hide one, no string left open, and nothing that loads (url(), image-set(), …): a skin draws, and fetches nothing. */
const fine = (v: unknown): v is string =>
  typeof v === 'string' &&
  v.trim() !== '' &&
  v.length <= 500 &&
  !/[;{}<>\\@]|\/\*|\*\/|\b(?:url|image|image-set|cross-fade|element|src|expression)\s*\(/i.test(v) &&
  (v.match(/"/g)?.length ?? 0) % 2 === 0 &&
  (v.match(/'/g)?.length ?? 0) % 2 === 0;
/** A selector the skin's rules may go on: one, with no rule or comment of its own. */
const fineSelector = (sel: string) => sel.trim() !== '' && !/[;{}<]|\/\*/.test(sel);
/** The CSS for a skin: its tokens on this shell, beating the theme's light and dark rules, and its dark values in dark mode. */
export function skinCss(sel: string, t: ShellSkin = {}): string {
  if (!fineSelector(sel)) return '';
  const decls = (x: Partial<ShellTokens>) =>
    (Object.keys(TOKEN) as (keyof ShellTokens)[])
      .filter((k) => fine(x[k]))
      .map((k) => `${TOKEN[k]}:${x[k]}`)
      .join(';');
  const all = decls(t),
    dark = t.dark ? decls(t.dark) : '';
  return (
    (all ? `${sel}{${all}}` : '') +
    (dark
      ? `${sel}[data-theme="dark"]{${dark}}@media (prefers-color-scheme: dark){${sel}:not([data-theme="light"]){${dark}}}`
      : '')
  );
}
