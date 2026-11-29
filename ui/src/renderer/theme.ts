// ui's theme: tokens for light and dark, the shell's chrome, and A2UI's own variables mapped onto them, so a view's
// cards sit flat in their pane (hairlines, no shadows, tight spacing, aligned figures). Everything is scoped to
// .ui-theme; the shell has it, and mountView adds it with { theme: true }. data-theme="light" or "dark" pins a mode;
// without it the system's preference decides. Every token is a CSS variable (--v-accent, --v-font, …): a host changes
// them with mountShell's tokens, or with its own CSS.

import { captionSize, headingSize, rhythm, space, typeSize } from './metrics.js';
import { DARK, LIGHT } from './tokens.js';
import { PRIMITIVE_METRICS_CSS } from './primitive-metrics.js';
import { BLOCKS_CSS } from './blocks-css.js';
import { CARDS_CSS } from './shell-cards-css.js';
import { WEEK_CSS } from './blocks/week-css.js';
export const THEME_CSS = `
.ui-theme{${LIGHT}
  --a2ui-color-background:var(--v-pane);--a2ui-color-on-background:var(--v-ink);--a2ui-color-surface:var(--v-pane);--a2ui-color-on-surface:var(--v-ink);
  --a2ui-color-primary:var(--v-accent);--a2ui-color-border:var(--v-hair);--a2ui-text-caption-color:var(--v-muted);
  --a2ui-font-size:${typeSize(13)};--a2ui-font-scale:1.18;--a2ui-spacing-m:${space(8)};
  --a2ui-card-padding:${rhythm(10)} ${space(12)};--a2ui-card-margin:0;--a2ui-card-box-shadow:none;--a2ui-card-border-radius:var(--v-radius);--a2ui-card-border:1px solid var(--v-hair);--a2ui-card-background:var(--v-pane);
  --a2ui-list-padding:0;--a2ui-list-gap:0;--a2ui-column-gap:${rhythm(10)};--a2ui-row-gap:${space(10)};--a2ui-tabs-border:1px solid var(--v-hair);
  --v-font:system-ui,-apple-system,"Segoe UI",sans-serif;--v-mono:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;--v-radius:6px;
  --a2ui-font-family-title:var(--v-font);
  font:${typeSize(13)}/1.45 var(--v-font);color:var(--v-ink);
}
.ui-theme[data-theme="dark"]{${DARK}}
@media (prefers-color-scheme: dark){.ui-theme:not([data-theme="light"]){${DARK}}}
.ui-theme .a2ui-text-caption em{font-style:normal}
.ui-theme .a2ui-text h4{font-size:${headingSize(12)};font-weight:600;color:var(--v-ink-2);letter-spacing:.01em}
.ui-theme .a2ui-text h2{font-size:${headingSize(22)};font-weight:600;letter-spacing:-.01em}
.ui-theme .a2ui-text-body{max-width:75ch;white-space:pre-line}
.ui-theme a2ui-surface{font-variant-numeric:tabular-nums}
.ui-theme a2ui-list .a2ui-list{border-top:1px solid var(--v-hair)}
.ui-theme a2ui-list .a2ui-list-item-none{padding:${rhythm(5)} 0;border-bottom:1px solid var(--v-hair)}
.ui-theme a2ui-list .a2ui-list-item-none:last-child{border-bottom:0}
.ui-theme a2ui-basic-row>a2ui-basic-text>.a2ui-text{min-width:0;overflow-wrap:anywhere}
@supports (min-width:calc-size(min-content, size)){ /* a cell keeps its longest word whole, up to 12 characters; longer ones may break */
  .ui-theme a2ui-basic-row>a2ui-basic-text>.a2ui-text{overflow-wrap:break-word;min-width:calc-size(min-content, min(size, 12ch))}}
.ui-theme a2ui-image .a2ui-image{width:100%;max-width:760px}

.ui-shell{--ui-bar-height:max(${rhythm(24)},${typeSize(18)});position:relative;width:100%;height:100%;overflow:hidden;background:var(--v-pane)}
.ui-desk{position:absolute;inset:0 0 var(--ui-bar-height) 0;background:var(--v-line)}
.ui-shell[data-mode="single"] .ui-desk,.ui-shell[data-mode="empty"] .ui-desk{background:var(--v-desk)}
.ui-shell[data-mode="single"] .ui-desk{display:flex;align-items:center;justify-content:flex-start}
.ui-shell[data-mode="stacked"] .ui-desk{overflow-y:auto;background:var(--v-pane)}
.ui-pane{position:absolute;box-sizing:border-box;display:flex;flex-direction:column;background:var(--v-pane);overflow:clip;min-width:0}
.ui-pane[hidden]{display:none}
.ui-shell[data-mode="single"] .ui-pane{position:relative;border:1px solid var(--v-line);border-radius:calc(var(--v-radius) + 2px)}
.ui-shell[data-mode="stacked"] .ui-pane{position:relative;border-bottom:1px solid var(--v-line)}
.ui-pane-head{flex:none;height:max(${rhythm(28)},${typeSize(20)});box-sizing:border-box;display:flex;align-items:center;gap:${space(8)};padding:0 ${space(4)} 0 ${space(12)};background:var(--v-head);border-bottom:1px solid var(--v-hair);font-size:${typeSize(12)};user-select:none;-webkit-user-select:none}
.ui-shell[data-mode="stacked"] .ui-pane-head{position:sticky;top:0;z-index:1}
.ui-pane-title{flex:none;max-width:70%;font-weight:600;color:var(--v-ink-2);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.ui-pane[data-focus] .ui-pane-title{color:var(--v-ink)}
.ui-pane[data-focus] .ui-pane-head{box-shadow:inset 0 2px 0 var(--v-accent)}
.ui-pane-sub{flex:1;min-width:0;color:var(--v-muted);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.ui-pane-mark{display:inline-flex;align-items:center;gap:${space(4)};min-width:0;font-size:${captionSize(11.5)};color:var(--v-ink-2)}.ui-pane-mark[hidden]{display:none}
.ui-mark-text{white-space:nowrap;overflow:hidden;text-overflow:ellipsis;max-width:28ch}
.ui-pane-mark button.ui-act-text{all:unset;box-sizing:border-box;display:inline-flex;align-items:center;height:max(${rhythm(20)},${typeSize(16)});padding:0 ${space(7)};border-radius:4px;border:1px solid var(--v-line);color:var(--v-ink);cursor:pointer;white-space:nowrap}
.ui-pane-mark button.ui-act-text:hover{background:var(--v-wash)}
.ui-pane-mark button.ui-act-text:focus-visible{outline:2px solid var(--v-accent);outline-offset:-2px}
.ui-pane-tools{flex:none;display:flex;gap:${space(2)};opacity:0;transition:opacity .12s}
.ui-pane:hover .ui-pane-tools,.ui-pane:focus-within .ui-pane-tools{opacity:1}
@media (hover:none){.ui-pane-tools{opacity:1}}
.ui-pane-tools button{all:unset;box-sizing:border-box;width:max(${space(22)},${typeSize(17)});height:max(${rhythm(22)},${typeSize(17)});display:grid;place-items:center;border-radius:4px;color:var(--v-muted);cursor:pointer}
.ui-pane-tools button:hover{background:var(--v-wash);color:var(--v-ink)}
.ui-pane-tools button:focus-visible{outline:2px solid var(--v-accent);outline-offset:-2px}
.ui-pane-tools svg{width:14px;height:14px;stroke:currentColor;fill:none;stroke-width:1.5;stroke-linecap:round;stroke-linejoin:round}
.ui-pane-body{flex:1;min-height:0;overflow:auto;padding:${rhythm(12)} ${space(14)} ${rhythm(16)};scrollbar-width:thin;scrollbar-color:var(--v-line) transparent}
.ui-pane-body:focus{outline:none}
.ui-pane-body[data-fill]{padding:0;overflow:hidden}
.ui-pane-body[data-host]{display:flex;flex-direction:column}
.ui-shell[data-mode="stacked"] .ui-pane-body[data-host]{height:60vh}
.ui-viewbar{flex:none;display:flex;gap:${space(6)};align-items:center;flex-wrap:wrap;padding:${rhythm(4)} ${space(8)};border-bottom:1px solid var(--v-hair);font-size:${typeSize(12)};color:var(--v-ink-2)}
.ui-viewbar button{font:inherit;min-width:28px}
.ui-share{display:inline-flex;gap:${space(4)};align-items:center;white-space:nowrap}
.ui-address{flex:1;min-width:140px;font:inherit}
.ui-note{color:var(--v-muted)}
.ui-viewbar .ui-point{margin-left:auto}
.ui-viewbar .ui-point[aria-pressed="true"]{background:var(--v-accent);color:var(--v-pane);border-color:var(--v-accent)}
.ui-term,.ui-slot{flex:1;min-height:0;position:relative}
.ui-slot:focus{outline:none}.ui-slot:focus-visible{outline:2px solid var(--v-accent);outline-offset:-2px}
.ui-term{padding:${rhythm(4)} 0 0 ${space(6)}}
.ui-term .xterm{height:100%}
.ui-term .xterm .xterm-viewport{background-color:transparent;scrollbar-width:none}
.ui-pane-body[data-fill] .a2ui-card{border:0;border-radius:0;padding:0}
.ui-pane-body[data-fill] .a2ui-tab-bar{padding:0 ${space(12)}}
.ui-shell[data-mode="stacked"] .ui-pane-body{overflow:visible}
.ui-pane-wait{color:var(--v-muted)}
.ui-loading{display:flex;flex-direction:column;gap:${rhythm(12)};padding:${rhythm(9)} 0 ${rhythm(16)};color:var(--v-ink-2)}
.ui-loading p{margin:0;font-size:${typeSize(12)}}
.ui-skeleton{height:${typeSize(12)};width:min(38ch,90%);border-radius:4px;background:var(--v-wash)}
.ui-skeleton:nth-of-type(2){width:min(30ch,75%)}
.ui-skeleton:nth-of-type(3){width:min(22ch,60%)}
.ui-stack-tabs{flex:1;min-width:0;display:flex;align-items:stretch}
.ui-stack{position:absolute;box-sizing:border-box;display:flex;align-items:stretch;background:var(--v-head);border-bottom:1px solid var(--v-hair);font-size:${typeSize(12)};user-select:none;-webkit-user-select:none}
.ui-tab{all:unset;box-sizing:border-box;flex:1 1 0;min-width:0;display:flex;align-items:center;gap:${space(6)};padding:0 ${space(10)};white-space:nowrap;overflow:hidden;text-overflow:ellipsis;color:var(--v-muted);cursor:pointer;border-right:1px solid var(--v-hair)}
.ui-tab:hover{background:var(--v-wash);color:var(--v-ink)}
.ui-tab[aria-selected="true"]{background:var(--v-pane);color:var(--v-ink);font-weight:600;box-shadow:inset 0 2px 0 var(--v-accent)}
.ui-tab[data-changed]::after,.ui-tab[data-asks]::after{content:"";flex:none;width:6px;height:6px;border-radius:50%;background:var(--v-accent)}
.ui-tab[data-asks]{color:var(--v-ink)}
.ui-tab:focus-visible,.ui-spread:focus-visible{outline:2px solid var(--v-accent);outline-offset:-2px}
.ui-spread{all:unset;box-sizing:border-box;flex:none;padding:0 ${space(10)};display:flex;align-items:center;color:var(--v-muted);cursor:pointer}
.ui-spread:hover{background:var(--v-wash);color:var(--v-ink)}
.ui-pane-tools button[hidden]{display:none}
.ui-line{position:absolute;z-index:2;outline:none;touch-action:none;transition:background-color .1s}
.ui-line::before{content:"";position:absolute;inset:0 -3px}
.ui-line[data-dir="column"]::before{inset:-3px 0}
.ui-line[data-dir="row"]{cursor:col-resize}
.ui-line[data-dir="column"]{cursor:row-resize}
.ui-line:hover{background:var(--v-accent);transition-delay:.25s}
.ui-line:focus-visible,.ui-line.is-drag{background:var(--v-accent);transition-delay:0s}
.ui-shell.is-dragging{user-select:none;-webkit-user-select:none}
.ui-shell.is-dragging iframe{pointer-events:none}
.ui-empty{position:absolute;inset:0 0 var(--ui-bar-height) 0;display:grid;place-items:center;color:var(--v-muted)}
.ui-empty[hidden]{display:none}
.ui-bar{position:absolute;left:0;right:0;bottom:0;height:var(--ui-bar-height);box-sizing:border-box;display:flex;align-items:center;gap:${space(12)};padding:0 ${space(6)};background:var(--v-head);border-top:1px solid var(--v-line);font:${typeSize(11)}/1 var(--v-mono);color:var(--v-muted)}
.ui-bar-views{flex:0 1 auto;min-width:0;display:flex;gap:${space(2)};overflow-x:auto;scrollbar-width:none}
.ui-bar-space{flex:1}
.ui-bar-view{all:unset;box-sizing:border-box;display:inline-flex;align-items:center;gap:${space(6)};height:max(${rhythm(20)},${typeSize(16)});max-width:240px;padding:0 ${space(8)};border-radius:4px;white-space:nowrap;cursor:pointer;color:var(--v-ink-2)}
.ui-bar-view::before{content:"";flex:none;width:6px;height:6px;border-radius:1px;background:var(--v-muted)}
.ui-bar-view>span{overflow:hidden;text-overflow:ellipsis}
.ui-bar-view:hover{background:var(--v-wash)}
.ui-bar-view:focus-visible{outline:2px solid var(--v-accent);outline-offset:-2px}
.ui-bar-view.is-focus{background:var(--v-wash);color:var(--v-ink)}
.ui-bar-view.is-focus::before{background:var(--v-accent)}
.ui-bar-views:empty{display:none}
.ui-bar-shelf{flex:0 1 auto;min-width:0;display:flex;gap:${space(2)};overflow-x:auto;scrollbar-width:none;padding-left:${space(8)};border-left:1px solid var(--v-line)}
.ui-bar-views:empty+.ui-bar-shelf{padding-left:0;border-left:0}
.ui-bar-shelf:empty{display:none}
.ui-bar-view.is-collapsed::before{background:transparent;box-shadow:inset 0 0 0 1px var(--v-muted)}
.ui-bar-view.is-updated::after{content:"";flex:none;width:5px;height:5px;border-radius:50%;background:var(--v-accent)}
.ui-bar.is-drop{background:color-mix(in srgb,var(--v-accent) 12%,var(--v-head))}
.ui-bar-mode{flex:none;white-space:nowrap}
.ui-shell .ui-pane.is-peek{position:absolute;margin-left:0;z-index:5;border:1px solid color-mix(in srgb,var(--v-ink) 22%,var(--v-pane));border-radius:calc(var(--v-radius) + 2px);box-shadow:0 16px 40px rgba(0,0,0,.24),0 2px 6px rgba(0,0,0,.1)}
.ui-pane.is-peek .ui-pane-head{cursor:pointer}
.ui-pane.is-peek .ui-pane-tools{display:none}
.ui-pane.is-peek .ui-pane-open{all:unset;display:inline-flex;align-items:center;flex:none;height:max(${rhythm(20)},${typeSize(16)});padding:0 ${space(9)};border-radius:4px;color:var(--v-accent);font-weight:600;cursor:pointer}
.ui-pane.is-peek .ui-pane-open:hover{background:var(--v-wash)}
.ui-pane.is-peek .ui-pane-open:focus-visible{outline:2px solid var(--v-accent);outline-offset:-2px}
.ui-drop{position:absolute;z-index:4;box-sizing:border-box;pointer-events:none;background:color-mix(in srgb,var(--v-accent) 14%,transparent);border:1px solid var(--v-accent);border-radius:2px}
.ui-drop[hidden]{display:none}
.ui-ghost{position:absolute;left:0;top:0;z-index:6;pointer-events:none;max-width:240px;padding:${rhythm(3)} ${space(8)};border:1px solid var(--v-line);border-radius:4px;background:var(--v-head);color:var(--v-ink);font:${typeSize(11)}/1.4 var(--v-font);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;box-shadow:0 4px 14px rgba(0,0,0,.14)}
.ui-shell.is-docking{cursor:grabbing;user-select:none;-webkit-user-select:none}
.ui-shell.is-docking iframe{pointer-events:none}
.ui-bar-rem{all:unset;box-sizing:border-box;flex:none;display:inline-flex;align-items:center;gap:${space(6)};height:max(${rhythm(20)},${typeSize(16)});padding:0 ${space(8)};border-radius:4px;white-space:nowrap;cursor:pointer;color:var(--v-ink-2)}
.ui-bar-rem[hidden]{display:none}
.ui-bar-rem::before{content:"";flex:none;width:6px;height:6px;border-radius:50%;box-shadow:inset 0 0 0 1px var(--v-muted)}
.ui-bar-rem:hover{background:var(--v-wash);color:var(--v-ink)}
.ui-bar-rem:focus-visible{outline:2px solid var(--v-accent);outline-offset:-2px}
.ui-bar-rem.is-due{background:var(--v-accent);color:var(--v-pane)}
.ui-bar-rem.is-due::before{background:var(--v-pane);box-shadow:none}
.ui-bar-actions{flex:none;display:flex;gap:${space(2)}}
.ui-bar-actions button,.ui-pane-tools button.ui-act-text{all:unset;box-sizing:border-box;display:inline-flex;align-items:center;gap:${space(5)};height:max(${rhythm(20)},${typeSize(16)});padding:0 ${space(8)};border-radius:4px;color:var(--v-ink-2);cursor:pointer;white-space:nowrap}
.ui-pane-tools button.ui-act-text{height:max(${rhythm(22)},${typeSize(17)});font-size:${typeSize(11.5)}}
.ui-bar-actions button:hover,.ui-pane-tools button.ui-act-text:hover{background:var(--v-wash);color:var(--v-ink)}
.ui-bar-actions button:focus-visible{outline:2px solid var(--v-accent);outline-offset:-2px}
.ui-bar-actions svg{width:13px;height:13px;stroke:currentColor;fill:none;stroke-width:1.5;vertical-align:-2px}
`;

/** Styles belong to the document containing the mount (including a host iframe). */
const adopted = new WeakMap<ShadowRoot, Set<string>>();
/** A stylesheet in a document's head, or adopted by a shadow root, once each. */
function stylesheet(root: Document | ShadowRoot, name: string, css: string): void {
  if (!('head' in root)) {
    // a shadow root: the document's styles do not reach inside it
    const has = adopted.get(root) ?? new Set<string>();
    if (has.has(name)) return;
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(css);
    root.adoptedStyleSheets = [...root.adoptedStyleSheets, sheet];
    adopted.set(root, has.add(name));
    return;
  }
  if (root.head.querySelector(`style[data-ui="${name}"]`)) return;
  const style = root.createElement('style');
  style.dataset.ui = name;
  style.textContent = css;
  root.head.append(style);
}

/** The theme, in a document or in a shadow root where the UI draws (host.getRootNode()). */
export function useTheme(root: Document | ShadowRoot = document): void {
  stylesheet(root, 'theme', THEME_CSS + BLOCKS_CSS + WEEK_CSS + CARDS_CSS);
}

/** Standalone views can opt into sizing without loading the shell's theme. */
export function useMetricStyles(root: Document | ShadowRoot): void {
  stylesheet(root, 'metrics', PRIMITIVE_METRICS_CSS);
}
/** Where an element's styles come from: its shadow root, or its document. */
export const rootOf = (host: Element): Document | ShadowRoot => {
  const root = host.getRootNode();
  return root instanceof ShadowRoot ? root : host.ownerDocument;
};
