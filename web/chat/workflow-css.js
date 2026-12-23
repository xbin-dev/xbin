/**
 * chat/workflow-css.js — how the workflow card looks (D411): `bxc-` classes
 * under .bxc-wf, part of chatCssText (/vendor/chat/css.js). Pure text.
 *
 * One table: a phase and an agent are rows of the same columns — what it is
 * called, where it stands (a phase's agents as cells, an agent's last step),
 * a word where one is needed, steps, tokens, time — so a column reads down
 * the whole card. The card is a size container (bxc-wf): in a narrow pane
 * the same row is two lines, its figures with their units.
 *
 * An agent's mark says its state by shape as well as colour: a full square
 * answered, a ring at work, a cross failed, a triangle waits for you, an
 * outline queued, a bar stopped, a half square taken from an earlier run.
 */
const meta = 'var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif)';
const ui = 'var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif)';
const code = 'var(--bx-font-code, 500 13px/18px "Atkinson Hyperlegible Mono", ui-monospace, monospace)';
const muted = 'var(--bx-muted, #A3A6B6)';
const line = 'var(--bx-border, #33353F)';
const ok = 'var(--bx-ok, #A3CF5E)';
const bad = 'var(--bx-danger, #FF7A7A)';
const warn = 'var(--bx-warn, #F2994A)';
const accent = 'var(--bx-accent, #8C9BFF)';
const strong = 'var(--bx-border-strong, #666A7E)';

export const workflowCssText = `
  /* ---- a workflow ---- */
  .bxc-tool.bxc-wf { container: bxc-wf / inline-size; border-left-width: 2px; overflow: clip; }
  /* one longer than the pane keeps its line in sight: how far it is, what it cost, Stop */
  .bxc-wf[open] > summary { position: sticky; top: var(--bxc-top, 0px); z-index: 2; background: var(--bx-panel, #1F2028); box-shadow: 0 1px 0 ${line}; }
  .bxc-wf[open] > summary:hover { background: var(--bx-hover, #2A2B34); }
  .bxc-tool.bxc-wf[data-state="done"] { border-left-color: ${ok}; }
  .bxc-tool.bxc-wf[data-state="failed"] { border-color: ${line}; border-left-color: ${bad}; }
  .bxc-tool.bxc-wf[data-state="canceled"] { border-left-color: ${strong}; }
  .bxc-wf > summary { font: ${ui}; flex-wrap: wrap; gap: 0 12px; }
  .bxc-wf > summary > .bxc-ic { margin-right: -4px; }
  .bxc-wf > summary > .bxc-title { flex: 1 1 0; min-width: 12ch; }
  .bxc-wf > summary > .bxc-title > b { font-weight: 600; }
  .bxc-wf > summary > .bxc-title > .bxc-muted { margin-right: 6px; }
  .bxc-wf-facts { display: flex; flex-wrap: wrap; gap: 0 12px; flex: none; max-width: 100%; font: ${meta}; line-height: 18px; color: ${muted}; font-variant-numeric: tabular-nums; }
  .bxc-wf-facts > span { white-space: nowrap; }
  .bxc-wf-facts > .bxc-wf-st { color: var(--bx-text, #E9EAF0); }
  .bxc-wf-facts .bxc-bad, .bxc-wf-cnt > .bxc-bad { color: ${bad}; }
  .bxc-wf-facts > .bxc-warn, .bxc-wf-cnt > .bxc-warn { color: ${warn}; }
  .bxc-wf-facts .bxc-ok { color: ${ok}; }
  .bxc-wf-facts bx-icon { --bx-icon-size: 12px; margin-right: 4px; vertical-align: -1px; }
  .bxc-wf > summary > .bxc-wf-stop { flex: none; }
  /* what it came to, under its line while the card is folded: two lines of it */
  .bxc-wf-gist { flex: 1 1 100%; box-sizing: border-box; padding: 0 28px 2px 24px; font: ${meta}; line-height: 18px; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; }
  .bxc-wf-gist > .bxc-k { margin-right: 6px; }
  .bxc-wf[open] > summary > .bxc-wf-gist { display: none; }
  .bxc-wf .bxc-body.bxc-wf-body { padding: 0; gap: 0; }
  .bxc-wf-sec { padding: 6px 8px 8px; border-top: 1px solid ${line}; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
  .bxc-wf-body > .bxc-wf-sec:first-child { border-top: 0; }
  .bxc-wf-sechd { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
  .bxc-wf-err { color: ${bad}; white-space: pre-wrap; overflow-wrap: anywhere; font: ${ui}; }

  /* the table: phases and agents in the same columns */
  .bxc-wf-grid { display: grid; grid-template-columns: fit-content(50%) minmax(0, 1fr) max-content max-content max-content max-content; column-gap: 12px; padding: 0 8px 4px; font: ${ui}; }
  .bxc-wf-row { display: grid; grid-column: 1 / -1; grid-template-columns: subgrid; align-items: center; min-height: 24px; min-width: 0; }
  .bxc-wf-hr { font: ${meta}; color: ${muted}; min-height: 20px; }
  .bxc-wf-hr > span { text-align: right; }
  .bxc-wf-hr > span:first-child { grid-column: 4; }
  .bxc-wf-ph { min-height: 26px; border-top: 1px solid ${line}; }
  .bxc-wf-hr + .bxc-wf-ph { border-top: 0; }
  .bxc-wf-row > .bxc-wf-n { text-align: right; color: ${muted}; font: ${meta}; line-height: 18px; font-variant-numeric: tabular-nums; white-space: nowrap; }
  .bxc-wf-row > .bxc-wf-cnt { text-align: right; font: ${meta}; line-height: 18px; font-variant-numeric: tabular-nums; white-space: nowrap; color: ${muted}; display: flex; gap: 8px; justify-content: flex-end; }
  .bxc-wf-ph > .bxc-wf-cnt { color: var(--bx-text, #E9EAF0); }
  .bxc-wf-ph[data-state="none"] > .bxc-wf-cnt { color: ${muted}; }
  /* its unit, said once in the table's head; a reader who hears it hears the unit */
  .bxc-wf-u { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  button.bxc-wf-b { display: flex; align-items: center; gap: 6px; min-width: 0; min-height: 0; box-sizing: border-box; padding: 0; margin: 0; border: 0; background: none; color: inherit; font: inherit; letter-spacing: inherit; text-align: left; cursor: pointer; }
  button.bxc-wf-b > bx-icon { flex: none; color: ${muted}; --bx-icon-size: 14px; }
  button.bxc-wf-b > .bxc-wf-l { min-width: 0; line-height: 22px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .bxc-wf-ag > button.bxc-wf-b[aria-expanded="true"] > .bxc-wf-l { line-height: 18px; white-space: normal; overflow-wrap: anywhere; }
  .bxc-wf-ph .bxc-wf-l { font-weight: 600; }
  .bxc-wf-ph[data-state="none"] .bxc-wf-l { font-weight: inherit; color: ${muted}; }
  span.bxc-wf-b { display: flex; align-items: center; gap: 6px; min-width: 0; padding-left: 20px; }
  .bxc-wf-fork { flex: none; font: ${meta}; color: ${muted}; }
  .bxc-wf-mid { min-width: 0; font: ${meta}; line-height: 18px; color: ${muted}; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .bxc-wf-ag { padding-left: 20px; cursor: pointer; }
  .bxc-wf-ag.bx-needs-you { cursor: pointer; }
  .bxc-wf-ag:hover { background: var(--bx-hover, #2A2B34); }
  .bxc-wf-ag[data-s="queued"] .bxc-wf-l, .bxc-wf-ag[data-s="canceled"] .bxc-wf-l { color: ${muted}; }
  .bxc-wf-ag[data-s="failed"] > .bxc-wf-cnt { color: ${bad}; }
  .bxc-wf-ag[data-s="waiting"] > .bxc-wf-cnt { color: ${warn}; }
  .bxc-wf-more { grid-column: 1 / -1; padding: 1px 0 3px 20px; display: flex; flex-wrap: wrap; gap: 0 16px; }

  /* an agent's mark: beside its name, and by itself in a phase's row of cells */
  .bxc-wf-m { flex: none; display: inline-block; position: relative; width: 10px; height: 10px; }
  .bxc-wf-m::before { content: ""; position: absolute; inset: 0; box-sizing: border-box; border: 1px solid ${strong}; }
  .bxc-wf-m[data-s="done"]::before { border: 0; background: ${ok}; }
  .bxc-wf-m[data-s="reused"]::before { border-color: ${ok}; border-bottom-width: 5px; }
  .bxc-wf-m[data-s="running"]::before { border: 3px solid ${accent}; }
  .bxc-wf-m[data-s="waiting"]::before { border: 0; background: ${warn}; clip-path: polygon(50% 0, 100% 100%, 0 100%); }
  .bxc-wf-m[data-s="failed"]::before { border: 0; background: ${bad}; clip-path: polygon(20% 0, 50% 30%, 80% 0, 100% 20%, 70% 50%, 100% 80%, 80% 100%, 50% 70%, 20% 100%, 0 80%, 30% 50%, 0 20%); }
  .bxc-wf-m[data-s="canceled"]::before { border: 0; background: ${strong}; clip-path: inset(35% 0); }
  .bxc-wf-cells { display: flex; flex-wrap: wrap; gap: 2px; padding: 3px 0; min-width: 0; }
  button.bxc-wf-m { box-sizing: content-box; min-height: 0; padding: 0; margin: 0; border: 0; border-radius: 0; background: none; cursor: pointer; font: inherit; letter-spacing: inherit; }
  button.bxc-wf-m::after { content: ""; position: absolute; inset: -1px; }
  button.bxc-wf-m:hover::after, button.bxc-wf-m[aria-expanded="true"]::after { outline: 1px solid var(--bx-text, #E9EAF0); }
  button.bxc-wf-m:focus-visible { outline: 2px solid ${accent}; outline-offset: 1px; z-index: 1; }

  /* an agent, opened: what it did and what it answered */
  .bxc-wf-ap { grid-column: 1 / -1; margin: 0 0 6px 20px; padding: 4px 0 2px 10px; border-left: 2px solid ${strong}; min-width: 0; display: flex; flex-direction: column; gap: 6px; }
  .bxc-wf-aph { display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: 2px 12px; font: ${meta}; color: ${muted}; }
  .bxc-wf-aph .bxc-wf-acts { display: flex; gap: 12px; }
  .bxc-wf-aph .bxc-more { display: inline-flex; align-items: center; gap: 4px; }
  .bxc-wf-ap .bxc-children { border-left: 0; padding-left: 0; }
  .bxc-wf-ap .bxc-md { font: ${ui}; }
  .bxc-wf-tail { grid-column: 1 / -1; padding-left: 20px; min-width: 0; }

  /* its log, and what it ran */
  .bxc-wf-log { font: ${code}; color: ${muted}; max-height: 260px; overflow: auto; display: grid; grid-template-columns: max-content minmax(0, 1fr); column-gap: 10px; }
  .bxc-wf-log > time { text-align: right; font-variant-numeric: tabular-nums; }
  .bxc-wf-log > span { color: var(--bx-text, #E9EAF0); overflow-wrap: anywhere; }
  .bxc-wf-early { display: none; }
  .bxc-wf .bxc-raw .bxc-k { display: block; margin-top: 6px; }
  .bxc-wf .bxc-md pre { max-height: 420px; overflow: auto; }
  .bxc-wf-vh { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }

  /* a wide pane: the log beside the table, so that neither runs across the whole screen */
  @container bxc-wf (min-width: 1200px) {
    .bxc-body.bxc-wf-body { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 33%); }
    .bxc-wf-body > .bxc-wf-sec { grid-column: 1 / -1; }
    .bxc-wf-body > .bxc-wf-tbl.bxc-wf-two { grid-column: 1; }
    .bxc-wf-body > .bxc-wf-tbl.bxc-wf-two + .bxc-wf-sec { grid-column: 2; border-left: 1px solid ${line}; }
    .bxc-wf-tbl.bxc-wf-two:first-child + .bxc-wf-sec { border-top: 0; }
    /* (there is room beside the table for more of it) */
    .bxc-wf-log > .bxc-wf-early { display: revert; }
    .bxc-wf-few { display: none; }
  }
  /* a tile's width: its figures get a line of their own, and what an agent does now keeps some room beside a long name */
  @container bxc-wf (max-width: 940px) {
    .bxc-wf-facts { order: 1; flex: 1 1 100%; box-sizing: border-box; padding: 0 0 2px 24px; }
    .bxc-wf-gist { order: 2; }
    .bxc-wf-grid { grid-template-columns: fit-content(42%) minmax(0, 1fr) max-content max-content max-content max-content; column-gap: 10px; }
  }
  /* a dock's or a phone's: a row is two lines, its figures with their units, nothing cut */
  @container bxc-wf (max-width: 560px) {
    .bxc-wf > summary > .bxc-title { min-width: 60%; white-space: normal; overflow: visible; overflow-wrap: anywhere; }
    .bxc-wf > summary > .bxc-title > .bxc-sub { display: block; margin-left: 0; font: ${meta}; }
    .bxc-wf-gist { padding-right: 0; }
    .bxc-wf-grid { grid-template-columns: minmax(0, 1fr); }
    .bxc-wf-row { display: flex; flex-wrap: wrap; gap: 0 10px; padding-top: 3px; padding-bottom: 3px; }
    .bxc-wf-row.bxc-wf-hr { display: none; }
    .bxc-wf-row::before { content: ""; order: 3; flex: 0 0 100%; height: 0; }
    .bxc-wf-row > .bxc-wf-b { flex: 1 1 0; align-items: flex-start; }
    button.bxc-wf-b > .bxc-wf-m { margin-top: 4px; }
    button.bxc-wf-b > .bxc-wf-l { line-height: 18px; white-space: normal; overflow: visible; overflow-wrap: anywhere; }
    .bxc-wf-row > .bxc-wf-cnt { order: 1; align-self: flex-start; } .bxc-wf-row > .bxc-wf-time { order: 2; align-self: flex-start; }
    .bxc-wf-row > .bxc-wf-mid { order: 5; flex: 1 1 0; } .bxc-wf-row > .bxc-wf-steps { order: 6; } .bxc-wf-row > .bxc-wf-tok { order: 7; }
    .bxc-wf-ag > .bxc-wf-cnt { order: 4; margin-left: 16px; } .bxc-wf-ag > .bxc-wf-cnt:empty { margin-left: 6px; }
    .bxc-wf-ph > .bxc-wf-mid { flex: 1 1 100%; overflow: visible; white-space: normal; padding-left: 20px; }
    .bxc-wf-ph > .bxc-wf-steps, .bxc-wf-ph > .bxc-wf-tok, .bxc-wf-ag[data-s="waiting"] > .bxc-wf-steps { display: none; }
    .bxc-wf-row .bxc-wf-u { position: static; width: auto; height: auto; overflow: visible; clip-path: none; }
    .bxc-wf-ag { padding-left: 12px; }
    .bxc-wf-ap { margin-left: 12px; }
  }
  /* a finger: the rows and the cells grow to be hit */
  @media (hover: none) {
    .bxc-wf-row { min-height: 34px; } .bxc-wf-hr { min-height: 20px; }
    button.bxc-wf-m { width: 16px; height: 16px; } .bxc-wf-cells { gap: 5px; }
    button.bxc-wf-m::after { inset: -3px; }
  }
`;
