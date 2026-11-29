import { captionSize, headingSize, rhythm, space, typeSize } from './metrics.js';

/** How the blocks look: the theme's own tokens, so they sit in a pane as the cards do (light DOM: the theme reaches in). */
export const BLOCKS_CSS = `
.ui-theme .vb-muted{color:var(--v-muted)} .ui-theme .vb-small{font-size:${captionSize(11)};margin-top:${rhythm(4)}}
.ui-theme .vb-bad{color:var(--v-bad)} .ui-theme .vb-title{font-weight:600;font-size:${headingSize(14)};margin:0 0 ${rhythm(2)}}
.ui-theme .vb-list{display:flex;flex-direction:column;border-top:1px solid var(--v-hair)}
.ui-theme .vb-item{display:flex;gap:${rhythm(10)} ${space(10)};align-items:baseline;padding:${rhythm(6)} 0;border-bottom:1px solid var(--v-hair)}
.ui-theme .vb-item:last-child{border-bottom:0}
.ui-theme .vb-inbox .vb-from{flex:0 0 28%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap} .ui-theme .vb-inbox .vb-subj{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.ui-theme .vb-unread .vb-from,.ui-theme .vb-unread .vb-subj{font-weight:600}
.ui-theme .vb-when{margin-left:auto;color:var(--v-muted);white-space:nowrap;padding-left:${space(8)};font-size:${captionSize(12)}}
.ui-theme .vb-meta{display:flex;gap:${rhythm(6)} ${space(6)};align-items:baseline;flex-wrap:wrap;margin-bottom:${rhythm(4)}}
.ui-theme .vb-msg{display:block}.ui-theme .vb-body{white-space:pre-line;max-width:75ch;overflow-wrap:anywhere}
.ui-theme .vb-chips{display:flex;flex-wrap:wrap;gap:${rhythm(4)} ${space(4)};margin-top:${rhythm(4)}}
.ui-theme .vb-chip{display:inline-block;border:1px solid var(--v-hair);border-radius:10px;padding:0 ${space(7)};font-size:${captionSize(11.5)};color:var(--v-ink-2);white-space:nowrap}
.ui-theme .vb-src{font-family:var(--v-mono);font-size:${captionSize(11)}}
.ui-theme .vb-doc .vb-sec{padding:${rhythm(6)} 0;border-bottom:1px solid var(--v-hair)} .ui-theme .vb-h{font-weight:600;display:flex;gap:${rhythm(8)} ${space(8)};align-items:baseline}
.ui-theme .vb-h1{font-size:${headingSize(15)}}.ui-theme .vb-h2{font-size:${headingSize(13.5)}}.ui-theme .vb-h3{font-size:${headingSize(13)};color:var(--v-ink-2)}
.ui-theme .vb-anchor{font-family:var(--v-mono);font-size:${captionSize(11.5)};color:var(--v-muted);white-space:nowrap}
.ui-theme ins{background:var(--v-inserted);text-decoration:none} .ui-theme del{background:var(--v-deleted);color:var(--v-ink-2)}
.ui-theme .vb-gone{opacity:.7}
.ui-theme .vb-md{container:vb-md/inline-size} .ui-theme .vb-mdbody{min-width:0;max-width:80ch;line-height:1.55;overflow-wrap:anywhere}
.ui-theme .vb-md .vb-toc{display:none} .ui-theme .vb-mdfile{font-family:var(--v-mono);font-size:${captionSize(11.5)};color:var(--v-muted);margin-bottom:${rhythm(4)}}
@container vb-md (min-width:720px){.ui-theme .vb-withtoc{display:grid;grid-template-columns:minmax(0,1fr) minmax(150px,220px);gap:0 ${space(24)}}
.ui-theme .vb-withtoc .vb-toc{display:block;grid-column:2;grid-row:1;position:sticky;top:0;align-self:start;max-height:80vh;overflow:auto;border-left:1px solid var(--v-hair);padding-left:${space(10)}}}
.ui-theme .vb-tochead{font-size:${captionSize(11.5)};color:var(--v-muted);margin-bottom:${rhythm(4)}} .ui-theme .vb-toc ol{list-style:none;margin:0;padding:0}
.ui-theme .vb-toc button{border:0;background:none;color:var(--v-ink-2);font:inherit;font-size:${captionSize(12)};text-align:left;padding:${rhythm(2)} 0;cursor:pointer} .ui-theme .vb-toc button:hover{color:var(--v-accent)}
.ui-theme .vb-toc2{padding-left:${space(10)}} .ui-theme .vb-toc3{padding-left:${space(20)}}
.ui-theme .vb-mdh{font-weight:600;margin:${rhythm(14)} 0 ${rhythm(4)};scroll-margin-top:${rhythm(8)}} .ui-theme .vb-mdbody>.vb-mdsec:first-child>.vb-mdh,.ui-theme .vb-mdfile+.vb-mdsec>.vb-mdh{margin-top:0}
.ui-theme .vb-mdh1{font-size:${headingSize(18)}}.ui-theme .vb-mdh2{font-size:${headingSize(15.5)}}.ui-theme .vb-mdh3{font-size:${headingSize(13.5)}}.ui-theme .vb-mdh4,.ui-theme .vb-mdh5,.ui-theme .vb-mdh6{font-size:${headingSize(13)};color:var(--v-ink-2)}
.ui-theme .vb-mdbody p{margin:${rhythm(6)} 0} .ui-theme .vb-mdbody li>p{margin:${rhythm(2)} 0} .ui-theme .vb-mdbody li>ul,.ui-theme .vb-mdbody li>ol{margin:${rhythm(2)} 0} .ui-theme .vb-mdbody ul,.ui-theme .vb-mdbody ol{margin:${rhythm(6)} 0;padding-left:${space(22)}}
.ui-theme .vb-mdbody li.vb-task{list-style:none;margin-left:${space(-20)}} .ui-theme .vb-task>input{margin:0 ${space(6)} 0 0;vertical-align:-1px} .ui-theme .vb-task>p:first-of-type{display:inline}
.ui-theme .vb-mdbody blockquote{margin:${rhythm(8)} 0;padding:${rhythm(1)} ${space(12)};border-left:3px solid var(--v-line);color:var(--v-ink-2)}
.ui-theme .vb-mdbody code{font-family:var(--v-mono);font-size:.9em;background:var(--v-wash);border-radius:3px;padding:0 ${space(3)}}
.ui-theme .vb-mdpre{margin:${rhythm(8)} 0} .ui-theme .vb-mdpre figcaption{font-family:var(--v-mono);font-size:${captionSize(10.5)};color:var(--v-muted);margin-bottom:${rhythm(2)}}
.ui-theme .vb-mdpre pre{margin:0;padding:${rhythm(8)} ${space(10)};background:var(--v-wash);border:1px solid var(--v-hair);border-radius:6px;overflow-x:auto;line-height:1.45}
.ui-theme .vb-mdpre pre code{background:none;padding:0;font-size:${captionSize(12)};overflow-wrap:normal;white-space:pre}
.ui-theme .vb-mdtable{overflow-x:auto;margin:${rhythm(8)} 0} .ui-theme .vb-mdtable table{width:auto;min-width:50%}
.ui-theme .vb-mdtable th{font-weight:600;text-align:left;border-bottom:1px solid var(--v-line);padding:${rhythm(3)} ${space(8)}} .ui-theme .vb-mdtable td{border-bottom:1px solid var(--v-hair);padding:${rhythm(3)} ${space(8)};vertical-align:top}
.ui-theme .vb-mdtable .vb-left{text-align:left} .ui-theme .vb-mdtable .vb-center{text-align:center} .ui-theme .vb-mdtable .vb-right{text-align:right;font-variant-numeric:tabular-nums}
.ui-theme .vb-mdbody hr{border:0;border-top:1px solid var(--v-line);margin:${rhythm(12)} 0} .ui-theme .vb-mdbody a{color:var(--v-accent)}
.ui-theme .vb-mdcut{margin-top:${rhythm(12)};padding-top:${rhythm(6)};border-top:1px dashed var(--v-line);color:var(--v-muted);font-size:${captionSize(12)}}
.ui-theme .vb-dayhead{font-weight:600;font-size:${headingSize(12)};color:var(--v-ink-2);padding:${rhythm(8)} 0 ${rhythm(3)}}
.ui-theme .vb-ev .vb-time{flex:0 0 auto;font-variant-numeric:tabular-nums;color:var(--v-ink-2);min-width:88px}
.ui-theme .vb-free{color:var(--v-good);font-weight:600}
.ui-theme .vb-week{--vb-hour:${rhythm(30)};display:grid;grid-template-columns:44px repeat(var(--days),1fr);gap:0 ${space(4)};font-size:${typeSize(12)}}
.ui-theme .vb-hours div{color:var(--v-muted);font-size:${captionSize(10.5)};border-top:1px solid var(--v-hair)} .ui-theme .vb-hours{padding-top:${rhythm(28)}}
.ui-theme[data-ui-metrics] .vb-week{grid-auto-flow:column;grid-template-rows:auto auto;row-gap:0;overflow-x:auto}
.ui-theme[data-ui-metrics] .vb-day{display:grid;grid-row:span 2;grid-template-rows:subgrid}
.ui-theme[data-ui-metrics] .vb-hours{grid-row:span 2;align-self:end;padding-top:0}
.ui-theme[data-ui-metrics] .vb-hours div{box-sizing:border-box}
.ui-theme .vb-daybody{position:relative;background:repeating-linear-gradient(var(--v-pane) 0 calc(var(--vb-hour) - 1px),var(--v-hair) calc(var(--vb-hour) - 1px) var(--vb-hour))}
.ui-theme .vb-slot{position:absolute;left:1px;right:1px;background:var(--v-accent-wash);border-left:3px solid var(--v-accent);border-radius:3px;padding:${rhythm(1)} ${space(4)};overflow:hidden;font-size:${typeSize(11.5)};cursor:grab}
.ui-theme .vb-slot.vb-moved{border-left-style:dashed;outline:1px dashed var(--v-accent)}
.ui-theme .vb-slot.vb-clash{border-left-color:var(--v-bad);outline:1px solid var(--v-bad)}
.ui-theme .vb-board{display:grid;grid-template-columns:repeat(var(--cols),minmax(140px,1fr));gap:${rhythm(8)} ${space(8)};overflow-x:auto}
.ui-theme .vb-col{background:var(--v-wash);border-radius:6px;padding:${rhythm(4)} ${space(6)}}
.ui-theme .vb-card{background:var(--v-pane);border:1px solid var(--v-hair);border-radius:6px;padding:${rhythm(6)} ${space(8)};margin:${rhythm(4)} 0}
.ui-theme .vb-mark{min-width:18px;color:var(--v-ink-2)} .ui-theme .vb-done{text-decoration:line-through;color:var(--v-muted)}
.ui-theme .vb-head{display:grid;grid-template-columns:repeat(auto-fill,minmax(180px,1fr));gap:${rhythm(2)} ${space(16)};margin-bottom:${rhythm(8)}}
.ui-theme .vb-kv{display:flex;justify-content:space-between;gap:${rhythm(8)} ${space(8)};border-bottom:1px dotted var(--v-hair);padding:${rhythm(2)} 0}.ui-theme .vb-kv span:first-child{color:var(--v-muted)}
.ui-theme table{border-collapse:collapse;width:100%} .ui-theme .vb-lines th,.ui-theme .vb-sheet th{font-weight:600;font-size:${captionSize(11.5)};color:var(--v-muted);text-align:left;border-bottom:1px solid var(--v-line);padding:${rhythm(3)} ${space(6)}}
.ui-theme .vb-lines td,.ui-theme .vb-sheet td{padding:${rhythm(4)} ${space(6)};border-bottom:1px solid var(--v-hair)} .ui-theme .vb-num{text-align:right;font-variant-numeric:tabular-nums}
.ui-theme .vb-total{font-weight:600;font-size:${headingSize(14)};border-bottom:0!important}
.ui-theme .vb-big{font-size:${headingSize(26)};font-weight:600;letter-spacing:-.01em;white-space:nowrap}
.ui-theme :is(.vb-money,.vb-pay,.vb-sheet,.vb-slot){overflow-wrap:normal;word-break:normal;line-break:auto;hyphens:manual}
.ui-theme :is(.vb-lines,.vb-sheet) .vb-num{white-space:nowrap} .ui-theme .vb-scroll{overflow-x:auto} .ui-theme .vb-sum{text-align:right}
.ui-theme .vb-money{container:vb-money/inline-size}
@container vb-money (max-width:480px){.ui-theme .vb-lines :is(th,td){padding-left:${space(3)};padding-right:${space(3)}}}
@property --vb-fade-start{syntax:'<length>';inherits:false;initial-value:0px}
@property --vb-fade-end{syntax:'<length>';inherits:false;initial-value:0px}
@keyframes vb-edges{0%{--vb-fade-start:0px;--vb-fade-end:${space(24)}}10%,90%{--vb-fade-start:${space(24)};--vb-fade-end:${space(24)}}100%{--vb-fade-start:${space(24)};--vb-fade-end:0px}}
.ui-theme :is(.vb-scroll,.vb-sheet){animation:vb-edges linear both;animation-timeline:scroll(self inline);mask-image:linear-gradient(to right,transparent,black var(--vb-fade-start),black calc(100% - var(--vb-fade-end)),transparent)}
.ui-theme .vb-file .vb-icon,.ui-theme .vb-sign .vb-icon{font:600 ${captionSize(9.5)} var(--v-mono);border:1px solid var(--v-line);border-radius:3px;padding:${rhythm(1)} ${space(3)};color:var(--v-ink-2);min-width:30px;text-align:center}
.ui-theme .vb-file .vb-name{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis}
.ui-theme .vb-map svg{width:100%;height:auto;display:block;border:1px solid var(--v-hair);border-radius:6px} .ui-theme .vb-sea{fill:var(--v-wash)}
.ui-theme[data-ui-metrics] .vb-map svg{box-sizing:border-box}
.ui-theme .vb-maplabel{font-size:${captionSize(11)};fill:var(--v-ink-2);paint-order:stroke;stroke:var(--v-pane);stroke-width:3px}
.ui-theme .vb-legend{display:flex;gap:${rhythm(12)} ${space(12)};flex-wrap:wrap;margin-top:${rhythm(4)};font-size:${captionSize(12)}}.ui-theme .vb-legend i{display:inline-block;width:10px;height:10px;border-radius:3px;margin-right:${space(4)}}
.ui-theme .vb-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(200px,1fr));gap:${rhythm(8)} ${space(8)}}
.ui-theme .vb-sheet{overflow-x:auto} .ui-theme .vb-f{color:var(--v-accent)} .ui-theme .vb-fx{font-style:italic;color:var(--v-accent)}
.ui-theme .vb-sheet td{white-space:pre-line} .ui-theme .vb-nobr{white-space:nowrap}
.ui-theme .vb-sheettabs{display:flex;flex-wrap:wrap;gap:${rhythm(2)} ${space(2)};margin-bottom:${rhythm(4)};border-bottom:1px solid var(--v-line)}
.ui-theme .vb-sheettab{border:0;border-bottom:2px solid transparent;background:none;color:var(--v-muted);font:inherit;font-size:${captionSize(12)};padding:${rhythm(3)} ${space(10)};cursor:pointer}
.ui-theme .vb-sheettab[aria-selected="true"]{color:var(--v-ink);font-weight:600;border-bottom-color:var(--v-accent)} .ui-theme .vb-sheettab:focus-visible{outline:2px solid var(--v-accent);outline-offset:-2px}
.ui-theme .vb-sheet :is(th,td)[colspan]{text-align:center}
.ui-theme .vb-sheet .vb-letter,.ui-theme .vb-sheet .vb-rownum{font-family:var(--v-mono);font-weight:400;font-size:${captionSize(10.5)};color:var(--v-muted);text-align:center;background:var(--v-wash)} .ui-theme .vb-sheet .vb-rownum{width:1%;white-space:nowrap}
.ui-theme .vb-sheet .vb-noted{background:color-mix(in srgb,var(--v-mark) 12%,transparent);box-shadow:inset 0 0 0 1px color-mix(in srgb,var(--v-mark) 60%,transparent)} .ui-theme .vb-noted:focus-visible{outline:2px solid var(--v-accent);outline-offset:-2px}
.ui-theme .vb-notemark{margin-left:${space(3)};font-size:${captionSize(9.5)};font-weight:600;color:var(--v-mark);line-height:0}
.ui-theme .vb-cellnotes{margin:${rhythm(6)} 0 0;padding-left:${space(22)};font-size:${captionSize(12)}} .ui-theme .vb-cellnotes li{padding:${rhythm(1)} 0} .ui-theme .vb-cellref{font-family:var(--v-mono);color:var(--v-muted);margin-right:${space(4)}}
.ui-theme .vb-sort{border:0;background:none;color:inherit;font:inherit;padding:0;cursor:pointer;text-align:inherit}
.ui-theme .vb-totals{margin-top:${rhythm(8)};width:auto;min-width:50%} .ui-theme .vb-totals td{font-weight:600}
.ui-theme .vb-slide{aspect-ratio:16/9;border:1px solid var(--v-line);border-radius:8px;padding:max(0px,calc(6% + ${rhythm(8)} - 8px)) max(0px,calc(7% + ${space(8)} - 8px));background:var(--v-pane);display:flex;flex-direction:column;gap:${rhythm(12)} ${space(12)};overflow:hidden}
.ui-theme .vb-slidetitle{font-size:${headingSize(22)};font-weight:600} .ui-theme .vb-slide ul{margin:0;padding-left:${space(20)};font-size:${typeSize(15)};line-height:1.5}
.ui-theme .vb-figure .vb-big{font-size:${headingSize(40)}}
.ui-theme .vb-nav{display:flex;align-items:center;gap:${rhythm(8)} ${space(8)};margin-top:${rhythm(6)}} .ui-theme .vb-nav button,.ui-theme .vb-btn{border:1px solid var(--v-line);background:var(--v-pane);color:var(--v-ink);border-radius:5px;padding:${rhythm(1)} ${space(9)};font:inherit;cursor:pointer}
.ui-theme .vb-notes{font-size:${captionSize(12)}} .ui-theme .vb-sigimg{height:40px;background:var(--v-paper);border:1px solid var(--v-hair);border-radius:4px}
.ui-theme .vb-diagram{overflow:auto} .ui-theme .vb-node{fill:var(--v-pane);stroke:var(--v-line)} .ui-theme .vb-nodelabel{font-size:${typeSize(12)};fill:var(--v-ink)}
.ui-theme .vb-edge{fill:none;stroke:var(--v-muted);stroke-width:1.4} .ui-theme .vb-arrowhead{fill:var(--v-muted)} .ui-theme .vb-edgelabel{font-size:${captionSize(10.5)};fill:var(--v-muted)}
.ui-theme .vb-device .vb-name{flex:1} .ui-theme .vb-pill{border-radius:10px;padding:0 ${space(8)};font-size:${captionSize(11.5)};background:var(--v-wash)} .ui-theme .vb-on{background:color-mix(in srgb,var(--v-good) 18%,transparent);color:var(--v-good)}
.ui-theme .vb-marked{position:relative;display:block} .ui-theme .vb-marked img{display:block;max-width:100%}
.ui-theme .vb-region{position:absolute;border:2px solid var(--v-mark);border-radius:3px;box-shadow:0 0 0 1px color-mix(in srgb,var(--v-paper) 70%,transparent)}
.ui-theme .vb-region span{position:absolute;left:-2px;top:${captionSize(-20)};background:var(--v-mark);color:var(--v-on-accent);font-size:${captionSize(11)};padding:0 ${space(5)};border-radius:3px;white-space:nowrap}
.ui-theme .vb-gallery{list-style:none;margin:0;padding:0;display:grid;grid-template-columns:repeat(auto-fill,minmax(min(100%,180px),1fr));gap:${rhythm(12)} ${space(10)}}
.ui-theme .vb-tile{display:flex;flex-direction:column;gap:${rhythm(4)};width:100%;padding:0;border:0;background:none;color:inherit;font:inherit;text-align:left;cursor:zoom-in}
.ui-theme .vb-thumb{position:relative;display:block;aspect-ratio:1/1;overflow:hidden;border:1px solid var(--v-hair);border-radius:6px;background:var(--v-wash)}
.ui-theme .vb-thumb img,.ui-theme .vb-thumb video{display:block;width:100%;height:100%;object-fit:cover}
.ui-theme .vb-play{position:absolute;right:${space(6)};bottom:${rhythm(6)};background:color-mix(in srgb,var(--v-scrim) 65%,transparent);color:var(--v-on-scrim);border-radius:10px;padding:0 ${space(7)};font-size:${captionSize(11)}}
.ui-theme .vb-tilename{font-size:${captionSize(12)};color:var(--v-ink-2);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.ui-theme .vb-tile:focus-visible{outline:none} .ui-theme .vb-tile:focus-visible .vb-thumb{outline:2px solid var(--v-accent);outline-offset:2px}
.ui-theme .vb-viewer{position:fixed;inset:auto;margin:0;padding:0;border:0;max-width:none;max-height:none;box-sizing:border-box;background:var(--v-scrim);color:var(--v-on-scrim)}
.ui-theme .vb-viewer[open]{display:flex;flex-direction:column} .ui-theme .vb-viewer::backdrop{background:color-mix(in srgb,var(--v-scrim) 18%,transparent)}
.ui-theme .vb-viewerbar{display:flex;align-items:center;gap:${rhythm(8)} ${space(10)};padding:${rhythm(8)} ${space(12)}}
.ui-theme .vb-viewerat{font-variant-numeric:tabular-nums;font-size:${captionSize(12)};white-space:nowrap} .ui-theme .vb-viewername{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.ui-theme .vb-stage{flex:1;min-height:0;display:flex;align-items:center;justify-content:center;padding:0 ${space(12)}}
.ui-theme .vb-stage img,.ui-theme .vb-stage video{display:block;max-width:100%;max-height:100%;object-fit:contain}
.ui-theme .vb-viewer .vb-nav{justify-content:center;margin:0;padding:${rhythm(8)} ${space(12)}}
.ui-theme .vb-chart{position:relative;display:block;width:100%;max-width:100%} .ui-theme .vb-chart img{display:block;max-width:100%;height:auto}
.ui-theme .vb-strips{position:absolute;top:0;bottom:0;display:flex} .ui-theme .vb-strip{flex:1 1 0} .ui-theme .vb-strip[data-opens]{cursor:pointer}
.ui-theme .vb-strip:hover{background:color-mix(in srgb,var(--v-accent) 7%,transparent)} .ui-theme .vb-strip:focus-visible{outline:2px solid var(--v-accent);outline-offset:-2px} .ui-theme .vb-strip.vb-picked{background:var(--v-accent-wash);outline:2px solid var(--v-accent)}
.ui-theme .vb-btn:disabled{opacity:.5;cursor:default}
.ui-band{position:fixed;z-index:50;border:1.5px dashed var(--v-accent,#2a78d6);background:color-mix(in srgb,var(--v-accent,#2a78d6) 8%,transparent);pointer-events:none}
.ui-theme .ui-pane-tools .ui-chat[aria-pressed="true"]{background:var(--v-accent);color:var(--v-pane)}
.ui-theme .ui-pane-tools .ui-chat[aria-pressed="true"]:hover{background:var(--v-accent);color:var(--v-pane)}
.ui-theme a2ui-list .vb-picked,.ui-theme [data-row].vb-picked,.ui-theme [data-node].vb-picked rect{outline:2px solid var(--v-accent);outline-offset:1px;background:color-mix(in srgb,var(--v-accent) 8%,transparent)}
`;
