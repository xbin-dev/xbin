/**
 * trace/views/css.js — what the kit's views share: a view's shadow root
 * adopts it (`viewCss`) beside its own rules. Tokens only.
 */
import { unsafeCSS } from '/vendor/lit-all.min.js';
import { scrollCssText } from '/vendor/bx-scroll.js';
import { liveCssText } from '/vendor/bx-live.js';

export const viewCssText = `
:host { display: block; position: absolute; inset: 0; color: var(--bx-text); font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); }
* { box-sizing: border-box; }
button, input, select, textarea { font: inherit; letter-spacing: inherit; color: inherit; }
.v { position: absolute; inset: 0; display: flex; flex-direction: column; min-height: 0; }
.bar { flex: none; display: flex; align-items: center; gap: 8px; min-height: 34px; padding: 3px 10px; border-bottom: 1px solid var(--bx-border); flex-wrap: wrap; }
.bar .sp { flex: 1; }
.bar .lbl { color: var(--bx-subtle); font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
.seg { display: inline-flex; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); overflow: hidden; }
.seg button { height: 24px; padding: 0 8px; border: 0; background: var(--bx-panel-2); color: var(--bx-muted); cursor: pointer; }
.seg button + button { border-left: 1px solid var(--bx-border); }
.seg button[aria-pressed=true] { background: var(--bx-selection); color: var(--bx-selection-text); }
.ib { display: inline-flex; align-items: center; justify-content: center; gap: 6px; height: 24px; min-width: 24px; padding: 0 6px; border: 1px solid var(--bx-border);
  border-radius: var(--bx-radius); background: var(--bx-panel-2); color: var(--bx-muted); cursor: pointer; white-space: nowrap; }
.ib:hover { color: var(--bx-text); background: var(--bx-hover); }
.ib[disabled] { opacity: .5; cursor: default; }
.ib.primary { background: var(--bx-accent); color: var(--bx-accent-ink); border-color: transparent; }
button:focus-visible, select:focus-visible, input:focus-visible, textarea:focus-visible, [tabindex]:focus-visible { outline: var(--bx-focus-outline); outline-offset: -1px; }
select, input[type=number], input[type=text], textarea { height: 24px; padding: 0 6px; background: var(--bx-panel-2); border: 1px solid var(--bx-border); border-radius: var(--bx-radius); }
textarea { height: auto; padding: 6px; resize: vertical; width: 100%; }
.chip { display: inline-flex; align-items: center; gap: 4px; height: 20px; padding: 0 6px; border-radius: var(--bx-radius); white-space: nowrap; border: 1px solid var(--bx-border);
  background: var(--bx-panel-2); color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
button.chip { cursor: pointer; }
.chip.ok { color: var(--bx-ok); background: var(--bx-ok-bg); border-color: transparent; }
.chip.warn { color: var(--bx-warn); background: var(--bx-warn-bg); border-color: transparent; }
.chip.bad { color: var(--bx-danger); background: var(--bx-danger-bg); border-color: transparent; }
.chip.info { color: var(--bx-info); background: var(--bx-info-bg); border-color: transparent; }
.sw { display: inline-block; width: 10px; height: 10px; flex: none; border-radius: var(--bx-radius); }
.mono, code { font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); }
.m { color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.num { font-variant-numeric: tabular-nums; text-align: right; white-space: nowrap; }
.empty { padding: 24px 16px; color: var(--bx-muted); }
.empty b { display: block; color: var(--bx-text); margin-bottom: 4px; }
.scroll { flex: 1; min-height: 0; overflow: auto; position: relative; }
.sec { padding: 8px 12px; border-bottom: 1px solid var(--bx-border); }
.sec h4 { margin: 0 0 6px; color: var(--bx-subtle); font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
.kv { display: grid; grid-template-columns: max-content 1fr; gap: 2px 14px; margin: 0; }
.kv dt { color: var(--bx-muted); white-space: nowrap; }
.kv dd { margin: 0; min-width: 0; overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
table.t { width: 100%; border-collapse: collapse; }
table.t th { text-align: left; color: var(--bx-subtle); font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; padding: 4px 8px; border-bottom: 1px solid var(--bx-border); white-space: nowrap; }
table.t td { padding: 3px 8px; border-bottom: 1px solid var(--bx-border); vertical-align: top; }
pre.txt { margin: 0; padding: 8px 10px; white-space: pre-wrap; overflow-wrap: anywhere; font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code);
  background: var(--bx-code-bg); border: 1px solid var(--bx-border); border-radius: var(--bx-radius); }
mark { background: var(--bx-selection); color: var(--bx-selection-text); border-radius: var(--bx-radius); outline: 1px solid var(--bx-focus); }
mark.cite { background: var(--bx-ok-bg); color: var(--bx-text); outline-color: var(--bx-ok); }
mark.cite.no { background: var(--bx-danger-bg); outline-color: var(--bx-danger); }
mark.hit { background: var(--bx-warn-bg); color: var(--bx-text); outline-color: var(--bx-warn); }
.lnk { color: var(--bx-link); background: none; border: 0; padding: 0; cursor: pointer; text-decoration: underline; text-underline-offset: 2px; }
.bar2 { height: 8px; display: flex; background: var(--bx-panel-2); border-radius: var(--bx-radius); overflow: hidden; }
.bar2 > i { display: block; height: 100%; }
.err { margin: 10px 12px; padding: 8px 10px; border-left: 3px solid var(--bx-danger); background: var(--bx-danger-bg); }
.note { margin: 8px 12px; padding: 6px 10px; border-left: 3px solid var(--bx-info); background: var(--bx-info-bg); color: var(--bx-text); }
.skel { display: block; height: 12px; margin: 8px 12px; background: var(--bx-panel-2); }
@media (prefers-reduced-motion: reduce) { * { transition: none !important; } }
`;

export const viewCss = [unsafeCSS(viewCssText), unsafeCSS(scrollCssText), unsafeCSS(liveCssText)];

/** The colour of each group of the context stack: a theme token each (blue, magenta, cyan, green, yellow first). */
export const GROUP_TOKENS = Object.freeze({
  tools: '--bx-term-magenta', sys: '--bx-term-blue', instr: '--bx-term-bright-blue', summary: '--bx-syn-builtin', stub: '--bx-syn-comment',
  user: '--bx-term-green', asst: '--bx-term-cyan', result: '--bx-term-yellow', media: '--bx-syn-attr', other: '--bx-border-strong',
});

/** A root's styles as `<style>` text (for a shadow root a view makes itself). */
export const styleTag = (extra = '') => `<style>${viewCssText}${scrollCssText}${liveCssText}${extra}</style>`;
