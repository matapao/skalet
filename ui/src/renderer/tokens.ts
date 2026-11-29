// The theme's tokens: each colour, size and font the window draws with is a CSS custom property a host may set (with
// mountShell's or mountView's tokens, or its own CSS on .ui-theme), each colour with a light and a dark value. And
// what else a host may rely on as it styles or replaces what the UI draws (STABLE): the rest (the UI's and A2UI's own
// classes) may change from one release to the next.
import { SERIES } from '../series.js';

/** Every token, and what it colours or sizes. */
export const THEME_TOKENS = {
  '--v-desk': 'behind the panes',
  '--v-pane': 'a pane, and the cards in it',
  '--v-head': "a pane's head",
  '--v-line': 'lines that divide',
  '--v-hair': 'hairlines: borders and grids',
  '--v-ink': 'text',
  '--v-ink-2': 'text that matters less',
  '--v-muted': 'captions and labels',
  '--v-accent': 'actions, focus and what is picked',
  '--v-on-accent': 'text on the accent',
  '--v-wash': 'a faint fill: a pill, a hovered row',
  '--v-accent-wash': "the accent as a fill: an event's slot, what is picked",
  '--v-good': 'what went well: free time, a mail sent, a device on',
  '--v-bad': 'what failed, or needs a change',
  '--v-mark': 'what is marked: a region of a picture, a cell with a note',
  '--v-inserted': 'text inserted, where a change is shown',
  '--v-deleted': 'text deleted, where a change is shown',
  '--v-level-notice': 'a notice or warning of the first level',
  '--v-level-warning': 'one of the second level',
  '--v-level-critical': 'one of the third level',
  '--v-series-1': "a chart's or a map's first series; --v-series-2 to --v-series-8 the next ones",
  '--v-chart-grid': "a chart's grid lines",
  '--v-chart-axis': "a chart's zero line",
  '--v-scrim': 'behind a picture or a video shown large',
  '--v-on-scrim': 'text on the scrim',
  '--v-paper': 'behind what is drawn as on paper (a signature)',
  '--v-font': 'the font of text',
  '--v-mono': 'the font of code',
  '--v-radius': 'the corners of cards and controls',
  '--v-font-size': 'the size of text (ViewMetrics)',
  '--v-heading-size': 'the size of headings',
  '--v-caption-size': 'the size of captions',
  '--v-spacing': 'the unit of space between things',
  '--v-density': 'how close lines of things are, as a factor of the spacing',
  '--ui-narrow': 'the width below which a card draws narrow (a table as a line per row)',
} as const;

const series = (mode: 'light' | 'dark') => Object.fromEntries(SERIES[mode].map((c, i) => [`--v-series-${i + 1}`, c]));
const LIGHT_VALUES = {
  '--v-desk': '#f1f0ec',
  '--v-pane': '#fcfcfb',
  '--v-head': '#f6f5f1',
  '--v-line': '#d6d5cf',
  '--v-hair': '#e7e6e0',
  '--v-ink': '#0b0b0b',
  '--v-ink-2': '#52514e',
  '--v-muted': '#898781',
  '--v-accent': '#2a78d6',
  '--v-on-accent': '#fff',
  '--v-wash': 'rgba(11,11,11,.055)',
  '--v-good': '#12805a',
  '--v-bad': '#b3261e',
  '--v-mark': '#eb6834',
  '--v-inserted': 'rgba(27,175,122,.16)',
  '--v-deleted': 'rgba(227,73,72,.13)',
  '--v-level-notice': '#d4a300',
  '--v-level-warning': '#d96c00',
  '--v-level-critical': '#c62828',
  ...series('light'),
  '--v-chart-grid': '#e1e0d9',
  '--v-chart-axis': '#c3c2b7',
  '--v-scrim': 'rgba(16,18,22,.96)',
  '--v-on-scrim': '#f4f4f4',
  '--v-paper': '#fff',
};
const DARK_VALUES = {
  '--v-desk': '#0d0d0d',
  '--v-pane': '#1a1a19',
  '--v-head': '#151514',
  '--v-line': '#353533',
  '--v-hair': '#2a2a28',
  '--v-ink': '#f0efec',
  '--v-ink-2': '#c3c2b7',
  '--v-muted': '#898781',
  '--v-accent': '#3987e5',
  '--v-on-accent': '#fff',
  '--v-wash': 'rgba(255,255,255,.07)',
  '--v-good': '#3ec48f',
  '--v-bad': '#f2756b',
  '--v-mark': '#f08a5d',
  '--v-inserted': 'rgba(27,175,122,.3)',
  '--v-deleted': 'rgba(227,73,72,.28)',
  '--v-level-notice': '#e0b000',
  '--v-level-warning': '#f08a24',
  '--v-level-critical': '#ef5350',
  ...series('dark'),
  '--v-chart-grid': '#2c2c2a',
  '--v-chart-axis': '#383835',
  '--v-scrim': 'rgba(16,18,22,.96)',
  '--v-on-scrim': '#f4f4f4',
  '--v-paper': '#fff',
};
const declarations = (values: Record<string, string>) =>
  Object.entries(values)
    .map(([k, v]) => `${k}:${v}`)
    .join(';');
/** The theme's colours, light and dark, as declarations for .ui-theme. The accent's wash follows the accent. */
export const LIGHT = `${declarations(LIGHT_VALUES)};--v-accent-wash:color-mix(in srgb,var(--v-accent) 13%,transparent);color-scheme:light;`;
export const DARK = `${declarations(DARK_VALUES)};--v-accent-wash:color-mix(in srgb,var(--v-accent) 22%,transparent);color-scheme:dark;`;

/** What a host may rely on as it styles what the UI draws, or draws it its own way: the tokens; the class that dresses an
 *  element in the theme and the attribute that pins its mode; the attributes the UI's elements say what they stand for
 *  with; and the ids of a view's parts in its surface (p_<panel> for each panel's card). The UI's elements' tags are
 *  theirs too (uiCatalog). Anything else (.vb-*, .ui-* other than these, A2UI's .a2ui-*) may change. */
export const STABLE = {
  tokens: Object.keys(THEME_TOKENS),
  classes: ['ui-theme'],
  attributes: [
    'data-theme',
    'data-view',
    'data-panel',
    'data-row',
    'data-node',
    'data-field',
    'data-ui-part',
    'data-ui-path',
  ],
  parts: ['root', 'title', 'subtitle', 'panels', 'tabs', 'suggestions', 'hooks', 'p_<panel>'],
} as const;
