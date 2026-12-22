/**
 * chat/pretty-css.js — the look of a value laid out for reading (D364,
 * D399): in Show Pretty's pop-up (/vendor/chat/pretty.js, a shadow root of
 * its own) and in place, in an opened call's card (one more). Pure text.
 */
import { mdCssText } from './md.js';

/** prettyValueCss(pv): the rules for a value under the selector pv (pretty.js drawPretty's element is `.pv`). */
export const prettyValueCss = (pv = '.pv') => `/* the laid-out value */
${pv} { min-width: 0; }
${pv} .row { display: flex; gap: 10px; align-items: baseline; min-height: 22px; padding: 1px 0; }
${pv} .k { flex: none; max-width: 40%; color: var(--bx-muted, #A3A6B6); font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace);
  letter-spacing: var(--bx-tracking-code, -0.025em); overflow-wrap: anywhere; }
${pv} .v { min-width: 0; overflow-wrap: anywhere; white-space: pre-wrap; }
${pv} .num, ${pv} .lit { color: var(--bx-syn-number, #FFD54A); font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
${pv} .str { color: var(--bx-text, #E9EAF0); }
${pv} .op { color: var(--bx-muted, #A3A6B6); font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
${pv} details { margin: 2px 0; }
${pv} summary { display: flex; gap: 10px; align-items: baseline; min-height: 24px; padding: 1px 4px 1px 0; cursor: pointer; list-style: none; border-radius: var(--bx-radius, 2px); }
${pv} summary::-webkit-details-marker { display: none; }
${pv} summary::before { content: ""; flex: none; align-self: center; width: 5px; height: 5px; margin: 0 3px 0 2px; border: solid var(--bx-subtle, #8E91A2);
  border-width: 0 1.5px 1.5px 0; transform: rotate(-45deg); }
${pv} details[open] > summary::before { transform: translateY(-2px) rotate(45deg); }
${pv} summary:hover { background: var(--bx-hover, #2A2B34); }
${pv} .h { flex: none; font-weight: 700; color: var(--bx-syn-function, #96A6FF); }
${pv} .sec > summary .h, ${pv} .sec > summary .k { font: var(--bx-font-body, 450 15.5px/20px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-body, 0.005em); font-weight: 700; color: var(--bx-text, #E9EAF0); }
${pv} .ix { flex: none; min-width: 2ch; text-align: right; color: var(--bx-subtle, #8E91A2); font-variant-numeric: tabular-nums; }
${pv} .sub { flex: none; color: var(--bx-muted, #A3A6B6); }
${pv} .gist { flex: 1; min-width: 0; color: var(--bx-muted, #A3A6B6); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
${pv} details[open] > summary .gist { visibility: hidden; }
${pv} .z { flex: none; margin-left: auto; color: var(--bx-subtle, #8E91A2); font-variant-numeric: tabular-nums; }
${pv} .chip { flex: none; padding: 0 6px; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); color: var(--bx-muted, #A3A6B6);
  font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; }
${pv} .b { padding-left: 14px; margin-left: 5px; border-left: 1px solid var(--bx-border, #33353F); }
${pv} .md { min-width: 0; overflow-wrap: anywhere; font: var(--bx-font-body, 450 15.5px/20px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-body, 0.005em); }
${pv} .md > :first-child, ${pv} .md > .md-b:first-child > :first-child { margin-top: 0; }
${pv} .txt { margin: 4px 0; white-space: pre-wrap; word-break: break-word; font: var(--bx-font-code, 500 13px/18px "Atkinson Hyperlegible Mono", ui-monospace, monospace);
  letter-spacing: var(--bx-tracking-code, -0.025em); background: var(--bx-code-bg, #16171D); border: 1px solid var(--bx-border, #33353F); padding: 6px 10px; }
${pv} .more { margin: 4px 0; }
${pv} .note { color: var(--bx-muted, #A3A6B6); margin: 2px 0; }
${pv} table.sc { border-collapse: collapse; margin: 4px 0 6px; width: auto; max-width: 100%; font-variant-numeric: tabular-nums; }
${pv} .sc th, ${pv} .sc td { padding: 2px 8px; border: 1px solid var(--bx-border, #33353F); text-align: left; vertical-align: top; }
${pv} .sc th { background: var(--bx-panel-2, #262730); color: var(--bx-muted, #A3A6B6); font-weight: 600; }
${pv} .sc td.n { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); white-space: nowrap; }
${pv} .sc td.t { color: var(--bx-syn-type, #5CCBE3); font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
${pv} .sc td.d .md p { margin: 0; }`;

/** The same in place, in an opened call's card: a shadow root of its own (pretty.js inlinePretty), so a page's own `.row` or `.k` rules never reach it. */
export const prettyInlineCssText = `
:host { display: block; min-width: 0; color: var(--bx-text, #E9EAF0); font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
${prettyValueCss()}
.pv .k { min-width: 7ch; }
.pv .more { padding: 0; border: 0; background: none; cursor: pointer; color: var(--bx-link, #8C9BFF); font: inherit; letter-spacing: inherit; }
.pv .v.md, .pv .v.md p { display: inline; margin: 0; font: inherit; letter-spacing: inherit; }
.pv .v.md .md-b { display: contents; }
.pv summary:focus-visible, .pv button:focus-visible { outline: 2px solid var(--bx-focus, #3DD6F5); outline-offset: -2px; }
${mdCssText('.md')}
`;
