// sheet-css.js — how a sheet looks (sheet-view.js, D442). Every name begins
// with sh: the page has a .run, an .open and an .err of its own, and a cell
// that took one of those would take its looks too.
//
// The grid's own layers, from below: the cells; a text that runs on over its
// neighbours and the cell you are on; the frozen columns, whose rows lie over
// each other from the top down where a merged cell reaches into the next ones
// (sheet-draw.js gives them their z-index); a row of headings that stays once it
// is reached (.shhead is as long as what it stays over); the letters and the
// frozen rows.
export const SHEET_CSS = `
.shv { flex: 1; min-height: 0; min-width: 0; position: relative; display: flex; flex-direction: column; background: var(--bx-panel); color: var(--bx-text); }
.shdig { position: absolute; visibility: hidden; font: var(--bx-font-meta); letter-spacing: 0; font-variant-numeric: tabular-nums; }

/* the line over the grid: the cell you are on, what it holds, and what goes on */
.shbar { flex: none; position: relative; z-index: 5; display: flex; align-items: flex-start; gap: 12px; height: 28px; box-sizing: border-box; padding: 5px 12px 0; border-top: 1px solid var(--bx-border); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.shbar b { flex: none; min-width: 2.4em; font-weight: 600; color: var(--bx-muted); font-variant-numeric: tabular-nums; }
.shval { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; user-select: text; }
.shval.shwait::before { content: ''; display: inline-block; height: 8px; width: 8em; background: var(--bx-hover); }
.shbar.shopen .shval { position: absolute; top: 0; left: 0; right: 0; max-height: 40vh; overflow: auto; padding: 5px 40px 8px 12px; background: var(--bx-panel); border-bottom: 1px solid var(--bx-border-strong); box-shadow: var(--bx-shadow-pop); white-space: pre-wrap; overflow-wrap: anywhere; }
.shval.shfx { font-family: var(--bx-mono); font-size: var(--bx-mono-size); letter-spacing: var(--bx-tracking-code); }
.shbar .shex { flex: 0 1 auto; min-width: 3em; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--bx-muted); font-variant-numeric: tabular-nums; }
.shval.shfig { flex: 1 0 auto; } .shbar .shex.shfig { flex: none; } /* (a number is whole here too: what is said beside it gives way) */
.shbar .shnote { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--bx-muted); font-variant-numeric: tabular-nums; }
.shbar .shnote.shbad { color: var(--bx-warn); }
.bx .shbar button { flex: none; box-sizing: border-box; height: 22px; min-height: 0; margin-top: -3px; }
.bx .shbar .shact { padding: 0 8px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.bx .shbar .shmore { position: relative; z-index: 1; width: 24px; margin-left: auto; margin-right: -6px; padding: 0; border: 0; background: none; color: var(--bx-muted); cursor: pointer; }
.bx .shbar .shmore:hover { color: var(--bx-text); background: var(--bx-hover); }

.shgrid { flex: 1; min-height: 0; overflow: auto; position: relative; isolation: isolate; border-top: 1px solid var(--bx-border); font: var(--bx-font-meta); letter-spacing: 0; font-variant-numeric: tabular-nums; cursor: cell; user-select: none; overscroll-behavior: contain; --shl: var(--bx-border); }
.shgrid.shplain { --shl: transparent; }
.bx .shgrid:focus-visible { outline: none; box-shadow: none; } /* (the cell you are on says it) */
.shall { position: relative; }
.shgrid.shghost .shall { animation: shlate 0.2s step-end; } /* (an answer that comes at once shows no grey first) */
@keyframes shlate { from { visibility: hidden; } }
.shtop { position: sticky; top: 0; z-index: 9999; background: var(--bx-panel); }
.shtop.shfz, .shrow.shfz { box-shadow: 0 1px 0 var(--bx-border-strong); }
.shrow { position: absolute; left: 0; right: 0; pointer-events: none; } .shrow > * { pointer-events: auto; } /* (it lies over a merged cell that reaches down into it) */
.shhead { position: absolute; left: 0; right: 0; bottom: 0; z-index: 9998; pointer-events: none; } .shhead > .shrow { position: sticky; left: auto; right: auto; background: var(--bx-panel); }
.shfix { position: sticky; left: 0; z-index: 2; height: 100%; background: var(--bx-panel); }
.shfix.shfz { box-shadow: 1px 0 0 var(--bx-border-strong); }
.shl, .shn { position: absolute; top: 0; box-sizing: border-box; height: 100%; display: flex; align-items: center; justify-content: center; background: var(--bx-panel-2); color: var(--bx-muted); border-right: 1px solid var(--bx-border); border-bottom: 1px solid var(--bx-border); overflow: hidden; }
.shn { left: 0; justify-content: flex-end; padding: 3px 6px 0 0; } /* (on a line with the texts of a row of the usual height) */
.shl.shon, .shn.shon { background: var(--bx-selection); color: var(--bx-selection-text); }
.shrest { position: absolute; background: var(--bx-panel-2); } .shrow.shrest { pointer-events: auto; } /* (what the file has more of) */

/* (all lines are shadows, the workbook's own over the grid's: a border takes room from the text, and where two of them meet both end in a slant) */
.shc { position: absolute; top: 0; box-sizing: border-box; height: 100%; padding: 1px 6px 2px 5px; display: flex; align-items: flex-end; overflow: hidden; box-shadow: inset -1px -1px 0 var(--shl); }
@media (forced-colors: active) { .shc { padding: 1px 5px; border: solid; border-width: 0 1px 1px 0; } } /* (there no shadow is drawn) */
.shc > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: pre; }
.shc.shwr > span { white-space: pre-wrap; overflow-wrap: anywhere; text-overflow: clip; max-height: 100%; }
.shc.shnum { justify-content: flex-end; } .shc.shmid { justify-content: center; text-align: center; }
.shc.shfig > span { flex: none; overflow: visible; } /* (a number is drawn whole, or as ####) */
.shc.shvt { align-items: flex-start; } .shc.shvm { align-items: center; }
.shc.shov { overflow: visible; z-index: 1; } .shc.shov > span { flex: none; }
.shc.shund { box-shadow: inset 0 -1px 0 var(--shl); }
.shc.shcut { padding-right: 0; } .shc.shcut > span { flex: none; text-overflow: clip; } /* (it goes on under the frozen columns' edge) */
.shc:is(.shov, .shcut):not(.shfl, .shth) > span { background: var(--bx-panel); }
.shc.shth { background: var(--bx-panel-2); font-weight: 600; }
.shc.shpp { background: var(--bx-panel); }
.shc.shpp, .shc.shfl { --shl: transparent; }
.shc.shno { color: var(--bx-muted); font-family: var(--bx-mono); font-size: var(--bx-mono-size); letter-spacing: var(--bx-tracking-code); }
.shc.shold { color: var(--bx-muted); } .shc.shpale > span { opacity: 0.7; }
.shc.shin::before { content: ''; position: absolute; inset: 0; background: color-mix(in srgb, var(--bx-accent) 14%, transparent); pointer-events: none; }
.shc.shat { z-index: 1; } .shc.shat::after { content: ''; position: absolute; inset: 0; border: 2px solid var(--bx-border-strong); pointer-events: none; }
.shgrid:focus .shc.shat::after { border-color: var(--bx-accent); }
.shrow.shwait .shc::before, .shc.shwait::before { content: ''; align-self: center; height: 8px; width: 60%; background: var(--bx-hover); }

/* under it: the sheets, and what is on this one and isn't drawn */
.shfoot { flex: none; container-type: inline-size; display: flex; align-items: stretch; min-height: 28px; border-top: 1px solid var(--bx-border); }
.shtabs { flex: 1 1 0; min-width: 0; display: flex; overflow-x: auto; scrollbar-width: none; } .shtabs::-webkit-scrollbar { display: none; } /* (never less than the open one's: sheet-view.js tabs) */
.bx .shtab, .bx .shlist { flex: none; display: inline-flex; align-items: center; gap: 6px; min-height: 28px; border: 0; border-right: 1px solid var(--bx-border); border-radius: 0; background: none; color: var(--bx-muted); cursor: pointer; }
.bx .shtab { max-width: min(220px, 45cqw); padding: 0 12px; border-bottom: 2px solid transparent; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.bx .shlist { padding: 0 8px; }
.shtab > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bx .shtab:hover, .bx .shlist:hover { background: var(--bx-hover); color: var(--bx-text); }
.bx .shtab[aria-selected=true] { color: var(--bx-text); font-weight: 600; border-bottom-color: var(--bx-accent); }
.bx .shfoot button:focus-visible, .bx .shbar button:focus-visible { outline: 2px solid var(--bx-focus); outline-offset: -2px; box-shadow: none; }
/* (one line of it, as many as have room: the last ones go first) */
.shleft { flex: 0 1 auto; min-width: 0; display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 0 12px; height: 28px; overflow: hidden; box-sizing: border-box; padding: 0 12px; color: var(--bx-muted); font: var(--bx-font-meta); line-height: 28px; letter-spacing: var(--bx-tracking-meta); font-variant-numeric: tabular-nums; }
.shleft > span { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.shleft bx-icon { margin-right: 4px; }
.shleft > :is([data-left=cut], [data-left=texts]) { color: var(--bx-warn); }
`;
