// How the shell draws the views as cards (shell-cards.ts): the panes drawn whole one after another, full width, above a
// grid of cards (a list when the window is narrow), the card opened alone as tall as the window, and the shelf's switch
// between cards and content. And a notice: a strip, its title bar left out but for its buttons.
import { captionSize, rhythm, space, typeSize } from './metrics.js';

export const CARDS_CSS = `
.ui-shell[data-mode="cards"] .ui-desk{overflow-y:auto;background:var(--v-desk)}
.ui-shell[data-mode="cards"] .ui-pane{position:relative;border-bottom:1px solid var(--v-line)}
.ui-shell[data-mode="cards"] .ui-pane-head{position:sticky;top:0;z-index:1}
.ui-shell[data-mode="cards"] .ui-pane.is-alone{min-height:100%}
.ui-cards{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(100%,${space(240)}),1fr));gap:${space(12)};padding:${space(16)};align-content:start}
.ui-cards[hidden]{display:none}
.ui-cards.is-list{grid-template-columns:1fr;gap:0;padding:0}
.ui-card-item{display:flex;min-width:0}
.ui-card{all:unset;box-sizing:border-box;display:flex;flex-direction:column;gap:${rhythm(4)};width:100%;min-width:0;padding:${rhythm(12)} ${space(14)};background:var(--v-pane);border:1px solid var(--v-line);border-radius:calc(var(--v-radius) + 2px);color:var(--v-ink);font-size:${typeSize(13)};cursor:pointer}
.ui-card:hover{background:var(--v-wash)}
.ui-card:focus-visible{outline:2px solid var(--v-accent);outline-offset:2px}
.ui-cards.is-list .ui-card{border-width:0 0 1px;border-radius:0}
.ui-card-kind{font-size:${captionSize(11)};color:var(--v-muted);letter-spacing:.03em}
.ui-card-title{font-weight:600;overflow-wrap:break-word}
.ui-card-lines{display:flex;flex-direction:column;gap:${rhythm(2)};color:var(--v-ink-2)}
.ui-card-line{overflow-wrap:break-word}
.ui-card-pictures{display:flex;gap:${space(4)};margin-top:${rhythm(4)}}
.ui-card-pictures img{width:${space(56)};height:${space(56)};object-fit:cover;border-radius:4px;background:var(--v-wash)}
.ui-card-back{margin-right:${space(4)}}
.ui-bar-present{display:inline-flex;gap:${space(2)};margin-right:${space(8)}}
.ui-bar-present[hidden]{display:none}
.ui-bar-present button[aria-pressed="true"]{background:var(--v-wash);font-weight:600}
.ui-pane.is-strip{background:var(--v-pane)}
.ui-pane.is-strip>.ui-pane-head{position:absolute;top:0;right:0;z-index:2;height:auto;padding:${space(2)};background:none;border:0;box-shadow:none}
.ui-pane.is-strip>.ui-pane-head>:not(.ui-pane-tools){display:none}
`;
