// web/tile-runtime-css.js — <bx-tile-runtime>'s styles (D388): dense, theme
// tokens only (Night's values as fallbacks), the row of facts and the live
// marks from the kit. The element sizes itself by its own width (a container
// query), not the screen's: a pane of the tile window is as wide as it is.
import { css, unsafeCSS } from '/vendor/lit-all.min.js';
import { factsCssText } from '/vendor/bx-facts.js';
import { liveCssText } from '/vendor/bx-live.js';
import { scrollCssText } from '/vendor/bx-scroll.js';

export const runtimeCss = css`
  ${unsafeCSS(factsCssText)}
  ${unsafeCSS(liveCssText)}
  ${unsafeCSS(scrollCssText)}
  :host { display: block; overflow: auto; min-height: 0; box-sizing: border-box; background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0);
    font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
  :host([hidden]) { display: none; }
  * { box-sizing: border-box; }
  button { font: inherit; letter-spacing: inherit; }
  :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); box-shadow: var(--bx-focus-halo, 0 0 0 2px #0B0C12); }
  .root { container: rt / inline-size; min-width: 0; padding-bottom: 12px; }
  .muted { color: var(--bx-muted, #A3A6B6); }
  .meta { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .mono { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); font-size: var(--bx-mono-size, 13px); letter-spacing: var(--bx-tracking-code, -0.025em); }
  .bad { color: var(--bx-danger, #FF7A7A); }
  .ok { color: var(--bx-ok, #A3CF5E); }
  .denied { padding: 16px 12px; color: var(--bx-muted, #A3A6B6); }

  /* the bar: the range, the state now, the requests unit; it stays on top */
  .bar { position: sticky; top: 0; z-index: 3; display: flex; flex-wrap: wrap; align-items: center; gap: 6px 14px; min-height: 36px; padding: 5px 12px;
    background: var(--bx-panel-2, #262730); border-bottom: 1px solid var(--bx-border, #33353F); }
  .bar .bx-facts { flex: 1 1 260px; min-width: 0; }
  .bar .st.ok::before { content: ""; display: inline-block; width: 8px; height: 8px; margin-right: 6px; background: currentColor; }
  .seg { display: inline-flex; flex: none; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); overflow: hidden; }
  .seg button { height: 24px; padding: 0 9px; border: 0; border-left: 1px solid var(--bx-border, #33353F); background: transparent; color: var(--bx-muted, #A3A6B6); cursor: pointer; white-space: nowrap;
    font-variant-numeric: tabular-nums; }
  .seg button:first-child { border-left: 0; }
  .seg button:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-control-hover, #33353F); }
  .seg button[aria-pressed="true"] { color: var(--bx-selection-text, #E9EAF0); background: var(--bx-selection, #262C5C); box-shadow: inset 0 -2px 0 var(--bx-accent, #8C9BFF); }
  .seg button:focus-visible { outline-offset: -3px; box-shadow: none; }

  /* a section: its heading line, then its body */
  section { position: relative; min-width: 0; border-bottom: 1px solid var(--bx-border, #33353F); }
  .sh { display: flex; align-items: baseline; gap: 10px; min-height: 30px; padding: 8px 12px 2px; }
  .sh h2 { margin: 0; font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em);
    text-transform: uppercase; color: var(--bx-muted, #A3A6B6); }
  .sh .bx-facts { min-width: 0; }
  .fail { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px 10px; padding: 6px 12px 10px; color: var(--bx-danger, #FF7A7A); }
  .fail button, .act, .ask button { height: 22px; padding: 0 8px; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px);
    background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); cursor: pointer; font-weight: 600; white-space: nowrap; }
  .fail button:hover, .act:hover, .ask button:hover { background: var(--bx-control-hover, #33353F); }

  /* the charts: one column, two on a wide tab; 96 px high on a narrow one */
  .charts { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px 24px; padding: 6px 12px 12px; }
  @container rt (min-width: 900px) { .charts { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @container rt (max-width: 640px) { .charts { --bx-chart-height: 96px; } }
  .charts bx-chart { min-width: 0; }
  .ghost { border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); }
  .gchart { display: flex; flex-direction: column; gap: 4px; }
  .gchart .gh { width: 40%; height: 16px; }
  .gchart .gp { height: calc(var(--bx-chart-height, 120px) + 21px); }

  /* the processes: a table, sandboxes and their processes under them */
  .wrapx { position: relative; overflow-x: auto; } /* positioned: what is absolute inside it (the hidden "Actions" heading) scrolls with it, never past the tab */
  table { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; }
  th { padding: 3px 8px; text-align: right; white-space: nowrap; color: var(--bx-muted, #A3A6B6); border-bottom: 1px solid var(--bx-border, #33353F);
    font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  th.l, td.l { text-align: left; }
  td { height: 26px; padding: 2px 8px; text-align: right; white-space: nowrap; border-bottom: 1px solid var(--bx-border, #33353F); vertical-align: middle; }
  td.nm { width: 100%; max-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .nmw { display: flex; align-items: center; gap: 6px; min-width: 0; padding-left: calc(var(--d, 0) * 16px); }
  .in { padding-left: calc(36px + var(--d, 0) * 14px); }
  .nmw > * { flex: none; }
  .nmw .nt { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .nmw .bx-facts { flex: 0 1 auto; min-width: 0; }
  tr.sb > td, tr.sbh > td { background: var(--bx-panel-2, #262730); }
  tr.sbh { display: none; }
  tr.sb .nt { font-weight: 600; }
  .fold { display: inline-flex; align-items: center; justify-content: center; width: 20px; height: 20px; padding: 0; border: 0; background: transparent; color: var(--bx-muted, #A3A6B6); cursor: pointer; }
  .fold:hover { color: var(--bx-text, #E9EAF0); }
  .lead { display: inline-block; width: 20px; }
  .mem { display: inline-flex; flex-direction: column; align-items: flex-end; gap: 1px; min-width: 64px; }
  .mb { display: block; width: 100%; height: 2px; background: var(--bx-border, #33353F); }
  .mb > i { display: block; height: 100%; background: var(--bx-muted, #A3A6B6); }
  .mb.high > i { background: var(--bx-warn, #F2994A); }
  td.acts { width: 1%; text-align: right; }
  .acts .sent { margin-right: 6px; }
  .act + .act { margin-left: 4px; }
  .act bx-icon { display: none; }
  .act.danger { color: var(--bx-danger, #FF7A7A); }
  tr.ask > td { height: auto; padding: 6px 12px; text-align: left; white-space: normal; }
  .askw { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; }
  .ask button.go { border-color: var(--bx-danger, #FF7A7A); color: var(--bx-danger, #FF7A7A); }
  tr.others > td { color: var(--bx-muted, #A3A6B6); text-align: left; }
  tr.note > td { color: var(--bx-muted, #A3A6B6); text-align: left; white-space: normal; height: auto; padding: 4px 8px 6px; }
  .grow { height: 26px; margin: 0 12px; border-bottom: 1px solid var(--bx-border, #33353F); display: flex; align-items: center; }
  .grow .ghost { height: 12px; width: 60%; }
  @container rt (max-width: 640px) {
    .wide { display: none; }
    td, th { padding-left: 3px; padding-right: 3px; }
    /* the name keeps room: a sandbox's facts under its name, the glyph for a backend's acts */
    td.nm { min-width: 88px; }
    .mem { min-width: 48px; }
    .nmw { padding-left: calc(var(--d, 0) * 8px); }
    /* a sandbox: its name, then its facts wrapping whole, on a line of its own; its numbers on the next */
    tr.sbh { display: table-row; }
    tr.sbh > td { height: auto; padding: 4px 5px 0; border-bottom: 0; white-space: normal; }
    tr.sbh .nmw { flex-wrap: wrap; row-gap: 0; }
    tr.sbh .nt { flex: 0 1 auto; white-space: normal; overflow-wrap: anywhere; }
    tr.sbh .bx-facts { flex: 0 1 auto; }
    tr.sb > td.nm > .nmw { display: none; }
    tr.sb > td.nm { min-width: 0; }
    .nmw.in > .meta { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    tr.sb > td.nm { padding-top: 3px; padding-bottom: 3px; }
    .in { padding-left: calc(14px + var(--d, 0) * 8px); }
    .act { padding: 0 3px; }
    .act + .act { margin-left: 2px; }
    .act bx-icon { display: inline-block; }
    .act .al { display: none; }
    .peers td.nm { min-width: 116px; }
  }

  /* the peers: two lists side by side, stacked on a narrow tab */
  .peers { display: grid; grid-template-columns: minmax(0, 1fr); gap: 0 24px; padding: 0 12px 8px; }
  @container rt (min-width: 760px) { .peers { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  .peers h3 { margin: 8px 0 2px; font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em);
    color: var(--bx-muted, #A3A6B6); }
  .peers td { padding-left: 4px; padding-right: 4px; }
  .peers td.nm { position: relative; padding-left: 0; }
  .pbar { position: absolute; left: 0; right: 4px; bottom: 2px; height: 2px; }
  .pbar > i { display: block; height: 100%; background: var(--bx-term-blue, #6F86FF); opacity: 0.7; }
  .tag { display: inline-block; padding: 0 4px; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); color: var(--bx-muted, #A3A6B6);
    font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .empty { padding: 4px 0 8px; color: var(--bx-muted, #A3A6B6); }
  bx-tile-icon:not(:defined) { display: contents; }

  /* the limits: <bx-limits view="section">, as the tile's settings have it */
  .limits { padding: 0 12px 4px; }
  section.last { border-bottom: 0; }
`;
