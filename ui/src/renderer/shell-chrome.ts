// The parts of the shell a host may leave out, its breakpoints, and how tall it is. Each part left out is not drawn (a
// rule of this shell's own, beating the theme's), the window's breakpoints go to the session with its size (so what
// the model is told is what is drawn), and a shell as tall as its content has its panes one after another, each as
// tall as what it holds, and lets the page scroll.
import type { LayoutOptions } from '../layout.js';

/** The shell's parts, each drawn unless false: its bar (open views, the shelf, actions), each pane's head (title and
 *  buttons), the line between panes, a stack's tabs, the mark a change by the model leaves on a pane, and what an empty
 *  window says. */
export type ShellChrome = {
  bar?: boolean;
  paneHead?: boolean;
  dividers?: boolean;
  tabs?: boolean;
  marks?: boolean;
  empty?: boolean;
};
/** The window's breakpoints, in px of its own width: below phone its panes are one after another, below compact a pane
 *  draws its views' compact surfaces, and up to single a lone view is drawn as wide as it needs. */
export type ShellBreakpoints = Partial<Pick<LayoutOptions, 'phone' | 'compact' | 'single'>>;

const PARTS: Record<keyof ShellChrome, string> = {
  bar: '.ui-bar',
  paneHead: '.ui-pane-head',
  dividers: '.ui-line',
  tabs: '.ui-stack-tabs',
  marks: '.ui-pane-mark',
  empty: '.ui-empty',
};
/** A shell as tall as its content: its panes one after another, whatever its width. */
const CONTENT_WIDE = 99_999;

/** This shell's own rules: the parts it leaves out, and its height. sel: the shell itself. */
export function chromeCss(sel: string, chrome: ShellChrome = {}, height: 'fill' | 'content' = 'fill'): string {
  const off = (Object.keys(PARTS) as (keyof ShellChrome)[])
    .filter((k) => chrome[k] === false)
    .map((k) => `${sel} ${PARTS[k]}`);
  return [
    off.length ? `${off.join(',')}{display:none}` : '',
    chrome.bar === false ? `${sel}{--ui-bar-height:0px}` : '',
    height === 'content'
      ? `${sel}{height:auto;overflow:visible}${sel} .ui-desk{position:relative;inset:auto;overflow:visible}${sel} .ui-pane{position:relative}`
      : '',
  ].join('');
}

/** The breakpoints the window says, checked: whole px above 0, and a shell as tall as its content always stacked. */
export function breakpointsOf(
  given: ShellBreakpoints | undefined,
  height: 'fill' | 'content' = 'fill',
): ShellBreakpoints | undefined {
  const fine = (n: unknown): n is number => typeof n === 'number' && Number.isFinite(n) && n > 0 && n < 1e5;
  const out: ShellBreakpoints = {};
  for (const k of ['phone', 'compact', 'single'] as const) if (fine(given?.[k])) out[k] = Math.round(given[k]);
  if (height === 'content') out.phone = CONTENT_WIDE;
  return Object.keys(out).length ? out : undefined;
}
