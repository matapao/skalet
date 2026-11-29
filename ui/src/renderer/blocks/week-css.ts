// How a calendar that carries notes on its days and bands over them is drawn (calendar-week.ts), and a notice
// (notice.ts): the host's note under each day's date, the hours lined up with the days below the heads however tall
// they are, and the bands and notices as strips in their level's colour, in light and dark.
import { captionSize, rhythm, space, typeSize } from '../metrics.js';

export const WEEK_CSS = `
.ui-theme .vb-week.vb-carries{grid-template-columns:44px repeat(var(--days),minmax(0,1fr));grid-auto-flow:column;grid-template-rows:auto auto;row-gap:0;overflow-x:auto}
.ui-theme .vb-week.vb-carries .vb-day{display:grid;grid-row:span 2;grid-template-rows:subgrid;min-width:0}
.ui-theme .vb-week.vb-carries .vb-hours{grid-row:span 2;align-self:end;padding-top:0}
.ui-theme .vb-week.vb-carries .vb-hours div{box-sizing:border-box}
.ui-theme .vb-daynote{margin-top:${rhythm(3)};font-weight:400;font-size:${captionSize(11.5)};color:var(--v-ink);overflow-wrap:break-word}
.ui-theme .vb-daylabel{font-weight:600}
.ui-theme .vb-daylines{list-style:none;margin:0;padding:0}
.ui-theme .vb-bands{display:grid;grid-template-columns:44px repeat(var(--days),minmax(0,1fr));gap:${rhythm(2)} ${space(4)};margin-bottom:${rhythm(4)}}
.ui-theme .vb-banner{box-sizing:border-box;min-width:0;padding:${rhythm(3)} ${space(8)};border-left:4px solid var(--v-line);border-radius:3px;background:var(--v-wash);color:var(--v-ink);font-size:${captionSize(11.5)};overflow-wrap:break-word}
.ui-theme .vb-band{white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.ui-theme .vb-agenda .vb-band{white-space:normal;margin:${rhythm(2)} 0}
.ui-theme .vb-notices{display:flex;flex-direction:column;gap:${rhythm(4)}}
.ui-theme .vb-notice{font-size:${typeSize(13)};padding:${rhythm(6)} ${space(12)}}
.ui-theme .vb-level-notice{border-left-color:var(--v-level-notice);background:color-mix(in srgb,var(--v-level-notice) 20%,var(--v-pane))}
.ui-theme .vb-level-warning{border-left-color:var(--v-level-warning);background:color-mix(in srgb,var(--v-level-warning) 20%,var(--v-pane))}
.ui-theme .vb-level-critical{border-left-color:var(--v-level-critical);background:color-mix(in srgb,var(--v-level-critical) 18%,var(--v-pane))}
`;
