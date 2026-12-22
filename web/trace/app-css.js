/**
 * trace/app-css.js — the `<bx-trace>` app's own stylesheet (the frame: top
 * bar, panes, tree, status line, menus). Every colour and size is a theme
 * token; the views carry their own (views/css.js).
 */
export const appCssText = `
:host { display: block; position: relative; width: 100%; height: 100%; color: var(--bx-text); background: var(--bx-bg);
  font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); overflow: hidden; contain: strict; }
* { box-sizing: border-box; }
button { font: inherit; letter-spacing: inherit; color: inherit; }
.app { position: absolute; inset: 0; display: flex; flex-direction: column; outline: none; }
.top { flex: none; height: var(--bx-topbar-h); display: flex; align-items: center; gap: 14px; padding: 0 8px 0 12px;
  background: var(--bx-panel); border-bottom: 1px solid var(--bx-border); min-width: 0; }
.ttl { display: flex; flex-direction: column; min-width: 0; max-width: 34%; }
.ttl b { font: var(--bx-font-title); letter-spacing: var(--bx-tracking-ui); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.ttl .who { display: flex; gap: 8px; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); white-space: nowrap; overflow: hidden; }
.facts { display: flex; align-items: center; gap: 16px; min-width: 0; overflow: hidden; flex: 1; }
.fact { display: flex; flex-direction: column; white-space: nowrap; }
.fact .k { color: var(--bx-subtle); font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
.fact .v { font: var(--bx-font-number); letter-spacing: var(--bx-tracking-ui); font-variant-numeric: tabular-nums; }
.fact .v small { color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); margin-left: 4px; }
.fact .v small.warn { color: var(--bx-warn); }
.find { display: flex; align-items: center; gap: 6px; height: var(--bx-control-h); padding: 0 8px; min-width: 200px; width: 22%; max-width: 360px;
  background: var(--bx-panel-2); border: 1px solid var(--bx-border); border-radius: var(--bx-radius); color: var(--bx-muted); }
.find input { flex: 1; min-width: 0; border: 0; background: transparent; color: var(--bx-text); font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); outline: none; }
.find .n { font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); white-space: nowrap; }
.find:focus-within { outline: var(--bx-focus-outline); outline-offset: -1px; }
.ib { display: inline-flex; align-items: center; justify-content: center; gap: 6px; height: var(--bx-control-h); min-width: var(--bx-control-h); padding: 0 6px;
  border: 1px solid transparent; border-radius: var(--bx-radius); background: transparent; color: var(--bx-muted); cursor: pointer; }
.ib:hover { background: var(--bx-hover); color: var(--bx-text); }
.ib:focus-visible, .tab:focus-visible, .row:focus-visible, .mi:focus-visible { outline: var(--bx-focus-outline); outline-offset: -2px; }
.ib.close:hover { background: var(--bx-close-hover); color: var(--bx-close-hover-ink); }
.chip { display: inline-flex; align-items: center; gap: 5px; height: 22px; padding: 0 8px; border-radius: var(--bx-radius); white-space: nowrap;
  font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); border: 1px solid var(--bx-border); background: var(--bx-panel-2); color: var(--bx-muted); cursor: default; }
button.chip { cursor: pointer; }
.chip.ok { color: var(--bx-ok); background: var(--bx-ok-bg); border-color: transparent; }
.chip.warn { color: var(--bx-warn); background: var(--bx-warn-bg); border-color: transparent; }
.chip.bad { color: var(--bx-danger); background: var(--bx-danger-bg); border-color: transparent; }
.chip.info { color: var(--bx-info); background: var(--bx-info-bg); border-color: transparent; }
.body { flex: 1; display: flex; min-height: 0; position: relative; }
.tree { flex: none; display: flex; flex-direction: column; min-height: 0; background: var(--bx-sidebar); border-right: 1px solid var(--bx-border); overflow: auto; }
.tree > * { flex: none; }
.tree h3 { margin: 0; padding: 10px 12px 4px; color: var(--bx-subtle); font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
.row { display: flex; align-items: center; gap: 6px; min-height: var(--bx-row); padding: 2px 10px; cursor: pointer; border: 0; background: none; width: 100%; text-align: left; color: var(--bx-text); }
.row:hover { background: var(--bx-hover); }
.row.on { background: var(--bx-selection); color: var(--bx-selection-text); }
.row .t { flex: 1; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.row .m { color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); white-space: nowrap; font-variant-numeric: tabular-nums; }
.row .sub { display: block; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.dot { width: 8px; height: 8px; flex: none; border-radius: var(--bx-radius); background: var(--bx-subtle); }
.dot.done { background: var(--bx-ok); } .dot.error { background: var(--bx-danger); } .dot.running, .dot.waiting { background: var(--bx-accent); }
.dot.stopped { background: none; box-shadow: inset 0 0 0 1px var(--bx-muted); }
.pane { display: flex; flex-direction: column; min-width: 0; min-height: 0; position: relative; }
.pane.main { flex: 1; }
.pane.side { flex: none; border-left: 1px solid var(--bx-border); background: var(--bx-panel); }
.tabs { flex: none; height: 30px; display: flex; align-items: stretch; gap: 2px; padding: 0 6px; border-bottom: 1px solid var(--bx-border); overflow-x: auto; scrollbar-width: none; }
.tab { display: inline-flex; align-items: center; gap: 6px; padding: 0 10px; border: 0; background: none; color: var(--bx-muted); cursor: pointer; white-space: nowrap;
  border-bottom: 2px solid transparent; }
.tab:hover { color: var(--bx-text); }
.tab[aria-selected=true] { color: var(--bx-text); border-bottom-color: var(--bx-accent); }
.tab .n { font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted); }
.tab .n.bad { color: var(--bx-danger); } .tab .n.warn { color: var(--bx-warn); }
.tabs .sp { flex: 1; }
.slot { flex: 1; min-height: 0; position: relative; }
.slot > .vw { position: absolute; inset: 0; }
.slot > .vw[hidden] { display: none; }
.split { flex: none; width: 5px; margin: 0 -2px; cursor: col-resize; z-index: 2; position: relative; }
.split:hover, .split:focus-visible { background: var(--bx-accent); outline: none; }
.status { flex: none; height: var(--bx-statusbar-h); display: flex; align-items: center; gap: 14px; padding: 0 12px; border-top: 1px solid var(--bx-border);
  background: var(--bx-panel); color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); white-space: nowrap; overflow: hidden; }
.status .sp { flex: 1; }
.status kbd, .keys kbd { font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); padding: 0 4px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); color: var(--bx-text); }
.banner { flex: none; display: flex; gap: 10px; align-items: center; padding: 6px 12px; background: var(--bx-warn-bg); color: var(--bx-text); border-bottom: 1px solid var(--bx-border); }
.banner b { color: var(--bx-warn); }
.err { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; padding: 24px; }
.err .box { max-width: 640px; display: flex; flex-direction: column; gap: 10px; padding: 20px; background: var(--bx-panel); border: 1px solid var(--bx-border); border-radius: var(--bx-radius); }
.err h2 { margin: 0; font: var(--bx-font-heading); letter-spacing: var(--bx-tracking-heading); }
.err p { margin: 0; color: var(--bx-muted); }
.err code { font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); color: var(--bx-text); }
.btn { display: inline-flex; align-items: center; gap: 6px; height: var(--bx-control-h); padding: 0 12px; border-radius: var(--bx-radius); border: 1px solid var(--bx-border-strong);
  background: var(--bx-panel-2); color: var(--bx-text); cursor: pointer; }
.btn.primary { background: var(--bx-accent); color: var(--bx-accent-ink); border-color: transparent; }
.btn:focus-visible { outline: var(--bx-focus-outline); outline-offset: 2px; }
.skel i { display: block; background: var(--bx-panel-2); }
.menu { position: fixed; z-index: 30; min-width: 220px; max-width: 360px; padding: 4px 0; background: var(--bx-panel); border: 1px solid var(--bx-border-strong);
  border-radius: var(--bx-radius); box-shadow: var(--bx-shadow-pop); }
.menu .hd { padding: 4px 12px; color: var(--bx-subtle); font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.mi { display: flex; align-items: center; gap: 8px; width: 100%; min-height: var(--bx-row); padding: 0 12px; border: 0; background: none; color: var(--bx-text); text-align: left; cursor: pointer; }
.mi:hover, .mi:focus { background: var(--bx-hover); outline: none; }
.mi .h { margin-left: auto; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.sep { height: 1px; margin: 4px 0; background: var(--bx-border); }
.pop { position: fixed; z-index: 30; max-width: 480px; padding: 10px 12px; background: var(--bx-panel); border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); box-shadow: var(--bx-shadow-pop); }
.pop h4 { margin: 0 0 6px; font: var(--bx-font-title); letter-spacing: var(--bx-tracking-ui); }
.pop ul { margin: 0; padding-left: 18px; color: var(--bx-muted); }
.pop li code { font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); color: var(--bx-text); }
.keys { position: absolute; z-index: 25; right: 12px; top: 48px; width: 420px; max-height: calc(100% - 80px); overflow: auto; padding: 12px 14px; background: var(--bx-panel);
  border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); box-shadow: var(--bx-shadow-pop); }
.keys h4 { margin: 0 0 8px; font: var(--bx-font-title); letter-spacing: var(--bx-tracking-ui); }
.keys dl { display: grid; grid-template-columns: max-content 1fr; gap: 4px 12px; margin: 0; }
.keys dd { margin: 0; color: var(--bx-muted); }
@media (max-width: 1000px) {
  .body { flex-direction: column; }
  .tree { display: none; }
  .pane.side { border-left: 0; border-top: 1px solid var(--bx-border); width: auto !important; height: var(--side-h, 46%); }
  .split { width: auto; height: 12px; margin: -6px 0; cursor: row-resize; touch-action: none; }
  .split::after { content: ''; position: absolute; left: 50%; top: 4px; width: 36px; height: 4px; margin-left: -18px; border-radius: var(--bx-radius); background: var(--bx-border-strong); }
  .facts .fact.x { display: none; }
}
@media (prefers-reduced-motion: reduce) { * { transition: none !important; animation: none !important; scroll-behavior: auto !important; } }
`;
