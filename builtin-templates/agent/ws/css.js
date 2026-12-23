// ws/css.js — the workspace agent's page's own stylesheet, as text (ws/page.js
// puts it in the document beside the chat kit's): theme.css's tokens only
// (D184), both themes, usable from the dock's narrowest (360 px) to a whole
// page. Classes start with `wsp-` (the page) and `wsc-` (its cards).
export const WS_CSS = `
html, body { height: 100%; }
body.bx { margin: 0; overflow: hidden; background: var(--bx-panel); color: var(--bx-text); }
.wsp { display: flex; flex-direction: column; height: 100vh; min-width: 0; position: relative; }
.wsp .grow { flex: 1; }
.wsp-vh { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
.wsp bx-icon { flex: none; }

/* the strip: the session, the scope chip, the page's menu */
.wsp-strip { position: relative; display: flex; align-items: center; gap: 8px; padding: 4px 8px 4px 12px; min-height: var(--bx-topbar-h);
  box-sizing: border-box; border-bottom: 1px solid var(--bx-border); background: var(--bx-panel); }
.bx .wsp-sess { display: inline-flex; align-items: center; gap: 4px; border-color: transparent; background: transparent; font-weight: 600; max-width: 40%; }
.wsp-sess .nm { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bx .wsp-chip { display: flex; align-items: stretch; padding: 0; min-width: 0; flex: 0 1 auto; margin-left: auto; overflow: hidden; }
.wsp-chip .seg { display: inline-flex; align-items: center; gap: 4px; padding: 0 8px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.wsp-chip .seg + .seg { border-left: 1px solid var(--bx-border); }
.wsp-chip .seg.model { color: var(--bx-muted); }
/* the context beside the model (D332): tokens in use of the budget, in figures */
.wsp-chip .seg.ctx { color: var(--bx-muted); font-variant-numeric: tabular-nums; flex-shrink: 0; }
.wsp-chip .seg.model { flex-shrink: 4; min-width: 6ch; } /* where room is short, the model's name gives way first (title, label, panel say it) */
.wsp-chip .seg.ctx.unknown, .wsp-chip .seg.ctx.assumed { color: var(--bx-warn); }
.wsp-chip.on { background: var(--bx-selection); color: var(--bx-selection-text); box-shadow: inset 0 -2px 0 var(--bx-accent); }
.bx .wsp-menu-b { border-color: transparent; background: transparent; padding: 4px 6px; }
/* the session's tile agents at work or waiting for the person, whatever the scroll (D313): one control, a segment a
   state — what waits first, on the warning's tint; what works under the live line — counts and words, the glyph and
   the count alone in a narrow strip */
.bx .wsp-agents-b { display: flex; align-items: stretch; padding: 0; flex: none; overflow: hidden; font-variant-numeric: tabular-nums; }
.wsp-agents-b .seg { display: inline-flex; align-items: center; gap: 4px; padding: 0 8px; white-space: nowrap; }
.wsp-agents-b .seg + .seg { border-left: 1px solid var(--bx-border); }
.wsp-agents-b .seg b { font-weight: 600; }
.wsp-agents-b .wsp-ag-needs bx-icon { color: var(--bx-warn); }
.wsp-agents-b .wsp-ag-work bx-icon { color: var(--bx-muted); }
.wsp-agents-b.on { background: var(--bx-selection); color: var(--bx-selection-text); box-shadow: inset 0 -2px 0 var(--bx-accent); }
.wsp-agents-b.narrow .w { display: none; }
@media (max-width: 600px) { .wsp-agents-b .w { display: none; } }

/* pop-overs inside the page (the scope panel, the sessions, the menu) */
.wsp-pop { position: absolute; z-index: 20; left: 8px; right: 8px; top: calc(100% + 4px); background: var(--bx-panel); border: 1px solid var(--bx-border-strong);
  border-radius: var(--bx-radius); box-shadow: var(--bx-shadow-pop); max-height: calc(100vh - 96px); overflow: auto; }
.wsp-menu { left: auto; right: 8px; min-width: 200px; padding: 4px 0; }
.bx .wsp-menu button { display: flex; width: 100%; gap: 8px; align-items: center; border: 0; background: transparent; text-align: left; padding: 4px 12px; }
.bx .wsp-menu button:hover { background: var(--bx-hover); }
.wsp-pop-h { display: flex; align-items: center; gap: 8px; padding: 8px 12px; border-bottom: 1px solid var(--bx-border); }
.wsp-pop-h b { flex: 1; }
.wsp-pop-f { position: sticky; bottom: 0; display: flex; gap: 8px; align-items: center; padding: 8px 12px; border-top: 1px solid var(--bx-border); background: var(--bx-panel); }
.wsp-pop-f p { flex: 1; margin: 0; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.wsp-pop-f.col { flex-direction: column; align-items: stretch; }
.wsp-pad { padding: 8px 12px; }
.wsp-foot { margin: 8px 12px; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }

/* the scope panel */
.wsp-totals { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; padding: 8px 12px; }
.wsp-total { border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: 6px 8px; display: flex; flex-direction: column; min-width: 0; }
.wsp-total b { font: var(--bx-font-heading); letter-spacing: var(--bx-tracking-heading); font-variant-numeric: tabular-nums; }
.wsp-total span { display: inline-flex; gap: 4px; align-items: center; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.wsp-modelrow, .wsp-filter { display: flex; align-items: center; gap: 6px; padding: 4px 12px; flex-wrap: wrap; }
.bx .wsp-filter button { padding: 2px 8px; }
.bx .wsp-filter button.on { background: var(--bx-selection); color: var(--bx-selection-text); border-color: var(--bx-accent); }
.wsp-tree { padding: 4px 0; border-top: 1px solid var(--bx-border); }
.wsp-ti { display: flex; align-items: center; gap: 6px; min-height: var(--bx-row); padding: 2px 12px; cursor: pointer; flex-wrap: wrap; }
.wsp-ti:hover { background: var(--bx-hover); }
.wsp-ti.tile { padding-left: 40px; }
.wsp-ti.dim .wsp-tname { color: var(--bx-muted); }
.wsp-ti.dim bx-tile-icon { opacity: 0.6; } /* a tile it can't tick: the plate dimmed, never recoloured (D369) */
.wsp bx-tile-icon:not(:defined) { display: contents; } /* an older xbind: the glyph as before */
.wsc-ptile bx-tile-icon { margin-right: 6px; }
.wsp-ti:focus-visible { outline: var(--bx-focus-width) solid var(--bx-focus); outline-offset: calc(-1 * var(--bx-focus-width)); }
.wsp-box { width: 14px; height: 14px; box-sizing: border-box; border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); display: inline-flex;
  align-items: center; justify-content: center; flex: none; --bx-icon-size: 12px; }
.wsp-box.on, .wsp-box.mixed { background: var(--bx-accent); border-color: var(--bx-accent); color: var(--bx-accent-ink); }
.wsp-box.disabled { opacity: .4; }
.wsp-tick { display: inline-flex; }
.wsp-state { display: inline-flex; align-items: center; gap: 4px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); }
.wsp-state.ok { color: var(--bx-ok); } .wsp-state.warn { color: var(--bx-warn); }
.wsp-via { flex-basis: 100%; padding-left: 20px; }
.wsp-reason { display: flex; gap: 8px; padding: 8px 12px 8px 40px; background: var(--bx-warn-bg); color: var(--bx-text); }
.wsp-reason bx-icon { color: var(--bx-warn); margin-top: 2px; }
.wsp-reason button { margin-top: 4px; }
.wsp-mlist { display: flex; flex-direction: column; gap: 6px; padding: 8px 12px; }
.wsp-model { display: flex; gap: 8px; align-items: flex-start; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: 6px 8px; cursor: pointer; }
.wsp-model.on { border-color: var(--bx-accent); background: var(--bx-selection); color: var(--bx-selection-text); }
.wsp-where { display: block; }
.wsp-model > span:first-of-type { flex: 1; min-width: 0; }
.wsp-win { margin-left: auto; white-space: nowrap; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); font-variant-numeric: tabular-nums; }
.wsp-win.assumed, .wsp-win.unknown { color: var(--bx-warn); }
.wsp-ctxrow b { font-variant-numeric: tabular-nums; }
.wsp-budget { padding: 2px 12px 6px; }
.wsp-tag { display: inline-flex; align-items: center; gap: 4px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: 0 6px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta);
  color: var(--bx-muted); white-space: nowrap; }
.wsp-tag.ok { color: var(--bx-ok); } .wsp-tag.warn { color: var(--bx-warn); }
.wsp-whatif { margin: 0 12px 8px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: 8px; display: flex; flex-direction: column; gap: 4px; }
.wsp-wh, .wsp-conn, .wsp-disc { display: flex; gap: 6px; align-items: center; }
.wsp-conn { color: var(--bx-ok); }
.wsp-names { display: flex; flex-wrap: wrap; gap: 4px; }
.wsp-name { display: inline-flex; gap: 4px; align-items: center; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: 0 6px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.wsp-dlist { margin: 0; padding-left: 20px; }

/* sessions */
.wsp-sessions { right: auto; width: min(360px, calc(100% - 16px)); }
.wsp-slist { list-style: none; margin: 0; padding: 4px 0; }
.wsp-srow.on { background: var(--bx-selection); color: var(--bx-selection-text); box-shadow: inset 2px 0 0 var(--bx-accent); }
.bx .wsp-sbtn { display: flex; flex-direction: column; align-items: stretch; width: 100%; border: 0; background: transparent; text-align: left; padding: 6px 12px; gap: 2px; color: inherit; }
.bx .wsp-sbtn:hover { background: var(--bx-hover); }
.wsp-sname { display: flex; gap: 8px; align-items: baseline; }
.wsp-sname b { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.wsp-sst { display: inline-flex; align-items: center; gap: 4px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); white-space: nowrap; }
.wsp-sst.warn { color: var(--bx-warn); }
.wsp-rename { margin: 4px 12px; width: calc(100% - 24px); }
.wsp-older summary { list-style: none; cursor: pointer; padding: 4px 12px; color: var(--bx-muted); display: flex; gap: 4px; align-items: center; }
.wsp-sacts { display: flex; gap: 8px; padding: 8px 12px; border-top: 1px solid var(--bx-border); flex-wrap: wrap; }

/* the tile agents at work: a row each, the card's words and its two ways to it */
.wsp-agents { right: auto; width: min(480px, calc(100% - 16px)); }
.wsp-alist { list-style: none; margin: 0; padding: 0; }
.wsp-arow { display: flex; flex-direction: column; gap: 4px; padding: 8px 12px; }
.wsp-arow + .wsp-arow { border-top: 1px solid var(--bx-border); }
.wsp-arow .wsc-row { flex-wrap: nowrap; }
.wsp-arow .wsc-name { flex: 1 1 auto; flex-wrap: nowrap; overflow: hidden; }
.wsp-arow .wsc-name b { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.wsp-arow .wsc-line { white-space: nowrap; }
.wsp-abtns { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.bx .wsp-abtns button { display: inline-flex; gap: 4px; align-items: center; }

/* banners: a state of the page, what still works, who fixes it */
.wsp-banner { display: flex; gap: 8px; align-items: flex-start; padding: 8px 12px; border-bottom: 1px solid var(--bx-border); background: var(--bx-panel-2); }
.wsp-banner.warn { background: var(--bx-warn-bg); } .wsp-banner.info { background: var(--bx-info-bg); } .wsp-banner.bad { background: var(--bx-danger-bg); }
.wsp-banner > bx-icon { margin-top: 2px; }
.wsp-banner .wsp-bt { flex: 1; min-width: 0; }

/* the conversation */
.wsp-main { flex: 1; min-height: 0; overflow: auto; padding: 12px; overflow-anchor: none; box-sizing: border-box; --bxc-gap: 10px; --bxc-top: -12px; }
.wsp-earlier { text-align: center; margin: 0 0 8px; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.wsp-activity { color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); margin: 4px 0 8px; display: flex; gap: 6px; align-items: center; }
.wsp-activity .sq { width: 8px; height: 8px; background: var(--bx-accent); flex: none; }
.wsp-activity .wsc-parts { font: inherit; letter-spacing: inherit; color: inherit; }
/* (over a card's live line as the cards scroll under it) */
.wsp-jump { position: sticky; bottom: 0; z-index: 2; display: flex; justify-content: center; }
.wsp-about { display: inline-flex; align-items: center; gap: 4px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: 0 6px;
  font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); background: var(--bx-panel); color: var(--bx-text); margin-bottom: 4px; max-width: 100%; }
.wsp-about b { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.wsp-about.not { border-color: var(--bx-warn); }
/* the turns a compaction summarised (D322): the row dimmed as a whole — its text in the muted colour, what was muted in
   the subtle one (both 4.5:1 or more on the panels, in both themes), bubbles and cards without their fill — while what
   still works keeps its look: a button, a card that waits or is at work (the page's own tokens, read before the row
   redefines them) */
.wsp { --wsp-text: var(--bx-text); --wsp-muted: var(--bx-muted); }
.bxc-row.wsp-sum { --bx-text: var(--bx-muted); color: var(--bx-muted); }
.bxc-row.wsp-sum > * { --bx-muted: var(--bx-subtle); }
.bxc-row.wsp-sum .bxc-user .bxc-bubble, .bxc-row.wsp-sum .bxc-tool, .bxc-row.wsp-sum .bxc-host:not([data-live]) { background: transparent; }
.bxc-row.wsp-sum :is(button, .bxc-host[data-live]) { --bx-text: var(--wsp-text); --bx-muted: var(--wsp-muted); }
.bxc-row.wsp-sum .bxc-host[data-live] { color: var(--wsp-text); }
/* the line where it happened, and the summary the agent works from folded behind it */
.wsp-compacted .wsp-cl { flex: 1; min-width: 0; white-space: normal; }
.wsp-compacted > .bxc-ng { align-self: flex-start; margin-top: 2px; }
.bx .wsp-compacted .wsp-sumb { padding: 0 2px; min-height: 0; border: 0; font: inherit; letter-spacing: inherit; color: var(--bx-accent); }
/* the budget's figures (D332), each its own element */
.wsp-fig { display: inline-block; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: 0 6px; white-space: nowrap;
  font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); font-variant-numeric: tabular-nums; }
.wsp-from { margin: 0 0 4px; color: var(--bx-muted); }
.wsp-summary { white-space: normal; color: var(--bx-text); font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui);
  border-left: 2px solid var(--bx-border); padding: 2px 0 2px 12px; margin: 4px 0 0; }

/* the composer */
.wsp-compose { border-top: 1px solid var(--bx-border); padding: 8px 12px; display: flex; flex-direction: column; gap: 4px; background: var(--bx-panel); }
.wsp-compose[hidden] { display: none; } /* xbin's chrome shows an approval in its place (D302) */
.wsp-ctx { display: flex; gap: 6px; align-items: center; }
.bx .wsp-ctx .wsp-about { margin: 0; }
.bx .wsp-ctx button.wsp-about { cursor: pointer; }
.bx .wsp-ctx .x { border: 0; background: transparent; padding: 0 2px; min-height: 0; }
.wsp-hint { color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); margin: 0; }

/* the empty state */
.wsp-empty { max-width: 720px; }
.wsp-empty h2 { font: var(--bx-font-heading); letter-spacing: var(--bx-tracking-heading); margin: 8px 0 4px; }
.wsp-empty h3 { font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; color: var(--bx-muted); margin: 12px 0 4px; }
.wsp-empty p { margin: 0; }
.wsp-cols { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 8px 16px; }
.wsp-cols ul, .wsp-starters { list-style: none; margin: 0; padding: 0; }
.wsp-cols li { display: flex; gap: 6px; align-items: baseline; margin: 2px 0; }
.wsp-cols .can bx-icon { color: var(--bx-ok); } .wsp-cols .cant bx-icon { color: var(--bx-muted); }
.wsp-starters { display: flex; flex-direction: column; gap: 6px; }
.bx .wsp-starter { display: flex; gap: 8px; align-items: baseline; width: 100%; text-align: left; padding: 6px 8px; }
.wsp-kind { font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; color: var(--bx-muted); min-width: 52px; flex: none; }

/* the notebook */
.wsp-nb-h { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-bottom: 8px; }
.wsp-nb-h h2 { font: var(--bx-font-heading); letter-spacing: var(--bx-tracking-heading); margin: 0; }
.wsp-pages { list-style: none; margin: 0; padding: 0; border-top: 1px solid var(--bx-border); }
.wsp-pg { border-bottom: 1px solid var(--bx-border); }
.bx .wsp-pg > button { display: flex; gap: 8px; align-items: flex-start; width: 100%; border: 0; background: transparent; text-align: left; padding: 8px 4px; color: inherit; }
.bx .wsp-pg > button:hover:not(:disabled) { background: var(--bx-hover); }
.bx .wsp-pg.closed > button:disabled { opacity: 1; }
.wsp-pg.closed b { color: var(--bx-muted); }
.wsp-pgt { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.wsp-pmeta { margin-bottom: 8px; }
.wsp-marks { margin: 0 0 8px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.wsp-edit { display: flex; flex-direction: column; gap: 8px; }
.wsp-edit label { display: flex; flex-direction: column; gap: 4px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); }
.wsp-edit input, .wsp-edit textarea { width: 100%; box-sizing: border-box; color: var(--bx-text); font: var(--bx-font-body); letter-spacing: var(--bx-tracking-body); }
.wsp-confirm { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; padding: 8px; margin-bottom: 8px; background: var(--bx-danger-bg); }
.wsp-confirm span { flex: 1; }

/* the agent's own cards (inside the kit's .bxc-host frame) */
.wsc { display: flex; flex-direction: column; gap: 4px; }
.wsc-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.wsc-name { display: inline-flex; align-items: center; gap: 6px; min-width: 0; flex: 1 1 150px; flex-wrap: wrap; }
.wsc-name b { overflow-wrap: break-word; }
.wsc-muted { color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.wsc-mono { font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); overflow-wrap: anywhere; }
.wsc-st { display: inline-flex; align-items: center; gap: 4px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); white-space: nowrap; }
.wsc-st.wsc-ok { color: var(--bx-ok); } .wsc-st.wsc-warn { color: var(--bx-warn); } .wsc-st.wsc-bad { color: var(--bx-danger); }
.wsc-line { font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); overflow: hidden; text-overflow: ellipsis; }
.wsc-line b { color: var(--bx-text); font-weight: 600; }
.wsc-last { white-space: nowrap; }
.wsc-fails { list-style: none; margin: 2px 0 0; padding: 0; display: flex; flex-direction: column; gap: 2px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.wsc-fails li { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 8px; min-width: 0; }
.wsc-fails .wsc-when { flex: none; color: var(--bx-muted); font-variant-numeric: tabular-nums; }
.wsc-fails .wsc-ferr { flex: 1 1 160px; min-width: 0; color: var(--bx-text); overflow-wrap: anywhere; }
.wsc-mark { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 2px 8px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); }
.wsc-mark > bx-icon { flex: none; } .wsc-mark > b { font-weight: 600; } .wsc-mark > span { white-space: nowrap; }
.wsc-mark.wsc-ok > b, .wsc-mark.wsc-ok > bx-icon { color: var(--bx-ok); } .wsc-mark.wsc-bad > b, .wsc-mark.wsc-bad > bx-icon { color: var(--bx-danger); }
.wsp-upd > summary { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; white-space: normal; } .wsp-upd > summary .wsc-mark { margin-left: 8px; }
.wsp-uline { white-space: pre-wrap; overflow-wrap: anywhere; } .wsp-uline .wsc-mark { margin-left: 8px; }
/* a decided plan's lines (D337): one grid for the list — number, action, tile, details, status — each line a row of it
   (a subgrid), so the details and every status sit at one x however a row wraps; xbind's sentence, for a line without
   parts, across the tile's and the details' columns; what a status means beyond its word, a line under them */
.wsc-ptabw { container: wsc-ptab / inline-size; margin-top: 2px; }
.wsc-ptab { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: max-content max-content minmax(0, 1fr) max-content;
  column-gap: 8px; row-gap: 4px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.wsc-ptab > li { display: grid; grid-template-columns: subgrid; grid-column: 1 / -1; align-items: baseline; row-gap: 2px; min-width: 0; }
.wsc-pn { color: var(--bx-muted); font-variant-numeric: tabular-nums; text-align: right; }
.wsc-pact { display: inline-flex; color: var(--bx-muted); }
/* narrow (the dock): the tile and its details flow in one cell; wide: each in a column of its own, the tile's at most
   30 % of the table */
.wsc-pmain { grid-column: 3 / -2; display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 6px; min-width: 0; }
.wsc-pwhat { display: contents; }
@container wsc-ptab (min-width: 520px) {
  .wsc-ptab { grid-template-columns: max-content max-content max-content minmax(0, 1fr) max-content; }
  .wsc-pmain { display: contents; }
  .wsc-pwhat { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 6px; min-width: 0; }
  .wsc-ptile { max-width: 30cqw; }
}
.wsc-ptile { font-weight: 600; overflow-wrap: anywhere; min-width: 0; }
.wsc-ptpl { display: inline-flex; align-items: baseline; gap: 4px; }
.wsc-ptpl > bx-icon, .wsc-pst > bx-icon, .wsc-parrow > bx-icon { align-self: center; color: var(--bx-muted); }
.wsc-pslot { font-family: var(--bx-mono); letter-spacing: var(--bx-tracking-code); overflow-wrap: anywhere; min-width: 0; }
.wsc-parrow { display: inline-flex; }
.wsc-pprov { overflow-wrap: anywhere; min-width: 0; }
.wsc-ptext { grid-column: 3 / -2; overflow-wrap: anywhere; min-width: 0; }
.wsc-ptab .wsc-chip { min-height: 0; padding: 0 5px; white-space: normal; overflow-wrap: anywhere; }
.wsc-pst { display: inline-flex; align-items: baseline; gap: 4px; white-space: nowrap; color: var(--bx-muted); font-weight: 600; }
.wsc-pst.wsc-ok, .wsc-pst.wsc-ok > bx-icon { color: var(--bx-ok); } .wsc-pst.wsc-warn, .wsc-pst.wsc-warn > bx-icon { color: var(--bx-warn); }
.wsc-pst.wsc-bad, .wsc-pst.wsc-bad > bx-icon { color: var(--bx-danger); }
.wsc-psub { grid-column: 3 / -2; color: var(--bx-muted); overflow-wrap: anywhere; min-width: 0; }
.wsc-psub.wsc-bad { color: var(--bx-danger); } .wsc-psub.wsc-warn { color: var(--bx-warn); }
.bxc-host:has(.wsc-open-fail) { box-shadow: inset 2px 0 0 var(--bx-danger); }
.wsc-btns { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-top: 4px; }
.bx .wsc-open { display: inline-flex; gap: 4px; align-items: center; }
.wsc-err { color: var(--bx-danger); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.wsc-p { margin: 0; }
.wsc-quote { font-style: italic; }
.wsc-wrap { white-space: normal; }
.wsc-pick { display: inline-flex; gap: 6px; align-items: center; }
/* facts, each an element of its own (D250: never a line joined with "·") */
.wsc-parts, .wsc-chips { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 2px 12px; font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); }
.wsc-chips { gap: 4px 6px; }
.wsc-chip { display: inline-flex; align-items: center; padding: 0 6px; min-height: 18px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); color: var(--bx-text); white-space: nowrap; }
.wsc-chip.wsc-ok { color: var(--bx-ok); border-color: currentColor; } .wsc-chip.wsc-bad { color: var(--bx-danger); border-color: currentColor; } .wsc-chip.wsc-warn { color: var(--bx-warn); border-color: currentColor; }
/* the coding agent beside a tile's name: a small chip of its own */
.wsc-chip.wsc-harness { font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); }
/* the marker: what waits, opened in xbin's chrome — a link, never a filled button (D250) */
.bx .wsc-marker { display: inline-flex; gap: 4px; align-items: center; font-weight: 600; color: var(--bx-warn); }
.bx .wsc-marker[data-marker="retry"] { color: var(--bx-danger); }
/* …what waits, said quietly at the end of its turn (D302): its words, and Show it */
.wsc-waiting { color: var(--bx-warn); }
.bx .wsc-marker[data-marker="approval"] { color: var(--bx-accent); flex: none; }
.wsc-call { color: var(--bx-muted); }
/* (what waits for the person, and a tile agent at work: the kit's frame wears the live mark the host block says — D313) */
.bxc-host:has(.wsc-policy) { box-shadow: inset 2px 0 0 var(--bx-warn); }
.wsc-fields { margin: 0; display: flex; flex-direction: column; gap: 6px; }
.wsc-field { border: 1px solid var(--bx-border); border-radius: var(--bx-radius); padding: 4px 8px; }
.wsc-field dt { font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; color: var(--bx-muted); }
.wsc-field dd { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.wsc-field textarea { width: 100%; box-sizing: border-box; font: var(--bx-font-body); letter-spacing: var(--bx-tracking-body); color: var(--bx-text); }
.bx .wsc-edit, .bx .wsc-start { display: inline-flex; gap: 4px; align-items: center; }
.wsc-quiet { flex-direction: row; align-items: center; gap: 6px; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.bxc-host:has(.wsc-quiet), .bxc-host:has(.wsc-replies) { border: 0; padding: 0 0 0 0; background: transparent; }
.wsc-replies { flex-direction: row; flex-wrap: wrap; gap: 8px; }
.wsc-ways { display: flex; flex-direction: column; gap: 6px; margin-top: 4px; }
.bx .wsc-way { display: flex; gap: 8px; align-items: flex-start; width: 100%; text-align: left; padding: 6px 8px; }
.wsc-way > span { display: flex; flex-direction: column; min-width: 0; }

/* narrow: the dock at its narrowest, a phone */
@media (max-width: 480px) {
  .wsp-main { padding: 8px; --bxc-top: -8px; }
  .wsp-totals { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .wsp-strip { gap: 4px; padding: 4px; }
  .wsp-chip .seg { padding: 0 6px; }
}
`;
