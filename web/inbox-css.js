/**
 * inbox-css.js (/vendor/inbox-css.js) — the notification inbox's styles
 * (D347), as text, lit-free:
 *
 *   inboxCssText   the panel (<bx-inbox>): a window hung under the top
 *                  bar's chip — the whole page under the top bar on a
 *                  narrow screen, the page itself on /xbin/inbox — its
 *                  header, the filters, the list (sources, the places in
 *                  them, rows of one aligned grid), history, the states
 *   actsCssText    a tile's buttons on its notification (<bx-inbox-acts>,
 *                  D423): small buttons in one line, a reply's field in
 *                  their place, the last failure's words
 *   popupsCssText  the pop-ups (<bx-inbox-popups>, D438): one stack of lines,
 *                  what just came drawn whole
 *   chipCssText    the top bar's chip, for a shell to adopt into its own
 *                  shadow root: the bell, its count as an element of its
 *                  own, and the one needs-you mark (D313)
 *
 * Every colour, size and font is a --bx-* token with Concrete Night's value
 * as its fallback (docs/theme-tokens.md); 4 px grid; square corners.
 */
import { liveCssText } from '/vendor/bx-live.js';

const F = {
  panel: 'var(--bx-panel, #1F2028)', panel2: 'var(--bx-panel-2, #262730)', bg: 'var(--bx-bg, #0B0C12)',
  text: 'var(--bx-text, #E9EAF0)', muted: 'var(--bx-muted, #A3A6B6)', subtle: 'var(--bx-subtle, #8E91A2)',
  border: 'var(--bx-border, #33353F)', strong: 'var(--bx-border-strong, #666A7E)', hover: 'var(--bx-hover, #2A2B34)',
  accent: 'var(--bx-accent, #8C9BFF)', ink: 'var(--bx-accent-ink, #0B0C12)', sel: 'var(--bx-selection, #262C5C)', selText: 'var(--bx-selection-text, #E9EAF0)',
  warn: 'var(--bx-warn, #F2994A)', danger: 'var(--bx-danger, #FF7A7A)', ok: 'var(--bx-ok, #A3CF5E)', r: 'var(--bx-radius, 2px)',
  ctl: 'var(--bx-control-h, 28px)', row: 'var(--bx-row, 28px)', top: 'var(--bx-topbar-h, 40px)',
  shadow: 'var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6))',
  ui: 'font: var(--bx-font, 14.5px/18px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);',
  meta: 'font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em);',
  micro: 'font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase;',
  title: 'font: var(--bx-font-title, 780 17.5px/22px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);',
  mono: 'font-family: var(--bx-mono, ui-monospace, monospace); font-size: var(--bx-mono-size, 13px); letter-spacing: var(--bx-tracking-code, -0.025em);',
  ring: 'outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); box-shadow: var(--bx-focus-halo, 0 0 0 2px #0B0C12);',
};

// the level's glyph, filled until the row was opened
const glyphs = `
.g { flex: none; display: inline-flex; align-items: center; justify-content: center; width: 16px; height: 16px; color: ${F.subtle}; }
.g .dot { display: block; width: 8px; height: 8px; box-sizing: border-box; border: 1px solid ${F.strong}; }
.unread .g .dot { background: ${F.accent}; border-color: ${F.accent}; }
.important .g { color: ${F.warn}; }
.important:not(.unread) .g { color: ${F.subtle}; }
.quiet .g .dot { border-style: dashed; }
.quiet.unread .g .dot { background: none; border-color: ${F.accent}; }
`;

export const inboxCssText = `
${liveCssText}
${glyphs}
:host { position: fixed; z-index: 3100; top: calc(${F.top} + 4px); right: 8px; display: none; color: ${F.text}; ${F.ui} }
:host([open]) { display: block; }
:host([full]) { inset: ${F.top} 0 0 0; }
:host([page]) { position: static; display: block; height: 100vh; }
:focus-visible { ${F.ring} }
[hidden] { display: none !important; }
button, select { font: inherit; letter-spacing: inherit; color: inherit; }
button { box-sizing: border-box; display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: ${F.ctl}; padding: 0 10px;
  font-weight: 600; white-space: nowrap; cursor: pointer; color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
button:hover:not(:disabled) { background: ${F.hover}; }
button:disabled { opacity: 0.5; cursor: default; }
button.quiet { background: none; border-color: transparent; }
button.icon { width: ${F.ctl}; min-width: ${F.ctl}; padding: 0; }
button bx-icon { color: ${F.muted}; }
select { box-sizing: border-box; min-height: ${F.ctl}; padding: 0 6px; min-width: 0; max-width: 240px; color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
a { color: inherit; }

.win { box-sizing: border-box; display: flex; flex-direction: column;
  width: min(max(680px, 38vw), 920px, calc(100vw - 16px)); max-height: min(860px, calc(100vh - ${F.top} - 12px));
  --inbox-hover: var(--bx-pane-menu-hover, #353740);
  background: linear-gradient(to bottom, var(--bx-pane-menu, #2B2C35), var(--bx-pane-menu-to, #25262E)); border: 1px solid ${F.strong}; border-radius: ${F.r}; box-shadow: ${F.shadow}; }
:host([full]) .win, :host([page]) .win { --inbox-hover: ${F.hover}; background: ${F.panel}; width: auto; height: 100%; max-height: none; border-width: 0; border-radius: 0; box-shadow: none; }
:host([page]) .win { max-width: 1120px; margin: 0 auto; border-width: 0 1px; }

header { flex: none; display: flex; align-items: center; gap: 8px; box-sizing: border-box; min-height: 44px; padding: 6px 8px 6px 12px; border-bottom: 1px solid ${F.border}; }
header h1 { margin: 0; ${F.title} white-space: nowrap; }
header .grow { flex: 1; }
header a.home { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; font-weight: 600; text-decoration: none;
  min-height: ${F.ctl}; padding: 0 10px; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
header a.home:hover { background: ${F.hover}; }
header button.x:hover:not(:disabled) { background: var(--bx-close-hover, #FF7A7A); color: var(--bx-close-hover-ink, #0B0C12); }
header button.x:hover bx-icon { color: inherit; }

.bar { flex: none; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; box-sizing: border-box; padding: 6px 8px 6px 12px; border-bottom: 1px solid ${F.border}; }
.seg { display: inline-flex; }
.seg button { position: relative; margin-left: -1px; border-radius: 0; font-weight: 450; padding: 0 8px; }
.seg button:first-child { margin-left: 0; border-radius: ${F.r} 0 0 ${F.r}; }
.seg button:last-child { border-radius: 0 ${F.r} ${F.r} 0; }
.seg button[aria-pressed="true"] { z-index: 1; font-weight: 600; color: ${F.selText}; background: ${F.sel}; border-color: ${F.accent}; }
.seg button:focus-visible { z-index: 2; }
.acts { display: inline-flex; gap: 2px; }
.bar .acts { margin-left: auto; }
.seg .k { ${F.meta} color: ${F.muted}; font-variant-numeric: tabular-nums; }
.seg button[aria-pressed="true"] .k { color: inherit; }

.msg { flex: none; display: flex; align-items: center; gap: 8px; padding: 6px 12px; ${F.meta} color: ${F.muted}; border-bottom: 1px solid ${F.border}; background: ${F.panel2}; }
.msg.bad { color: ${F.danger}; }
.msg button { min-height: 24px; }
.msg.note { color: ${F.text}; }
.msg.note bx-icon { color: ${F.muted}; }
.msg [data-note-close] { margin-left: auto; width: 24px; min-width: 24px; padding: 0; }

/* a tile switched off or no longer in the workspace (D351): a small mark beside the row's source;
   where its push went wrong (D393): "not sent to a phone", "not delivered" — the same mark */
.gone, .trail { display: inline-flex; align-items: center; box-sizing: border-box; height: 18px; padding: 0 5px; margin-right: 6px; vertical-align: 1px;
  ${F.meta} line-height: 16px; color: ${F.muted}; border: 1px solid ${F.strong}; border-radius: ${F.r}; white-space: nowrap; }
.trail[data-trail="failed"] { color: ${F.danger}; }
.sh .gone { flex: none; margin: 0; }

.list { flex: 1; min-height: 0; overflow: auto; overscroll-behavior: contain; container: inbox / inline-size; }
.list:focus { outline: none; }
/* the three parts: what waits wears the needs-you mark, what is quiet is drawn lighter */
.ph { position: sticky; top: 0; z-index: 3; display: flex; align-items: center; gap: 8px; box-sizing: border-box; height: 32px; padding: 0 4px 0 12px;
  background: var(--bx-titlebar-active, #2F3039); border-bottom: 1px solid ${F.border}; }
.ph.bx-needs-you { position: sticky; }
.ph .name { font-weight: 600; white-space: nowrap; }
.ph button { margin-left: auto; min-height: 24px; padding: 0 8px; font-weight: 450; }
.ph.bx-needs-you .cnt { color: var(--bx-elevated-ink, #0B0C12); background: ${F.warn}; border-color: ${F.warn}; }
.part.quiet .ph .name { color: ${F.muted}; }
.part + .part { border-top: 1px solid ${F.strong}; }
.sec + .sec { border-top: 1px solid ${F.border}; }
.sh { position: sticky; top: 32px; z-index: 2; display: flex; align-items: center; gap: 8px; box-sizing: border-box; min-height: ${F.row}; padding: 2px 4px 2px 12px;
  background: var(--bx-titlebar, #181921); }
.sh .name { font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
.sh .path { ${F.mono} color: ${F.muted}; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; flex: 0 1 auto; }
.sh .acts { margin-left: auto; display: flex; gap: 2px; flex: none; }
.sh .acts button { min-height: 24px; padding: 0 6px; font-weight: 450; }
.sh .acts button.icon { width: 24px; min-width: 24px; padding: 0; }
.cnt { flex: none; box-sizing: border-box; min-width: 20px; height: 20px; padding: 0 5px; display: inline-flex; align-items: center; justify-content: center;
  ${F.meta} font-variant-numeric: tabular-nums; color: ${F.muted}; border: 1px solid ${F.border}; border-radius: ${F.r}; }
.cnt.on { color: ${F.ink}; background: ${F.accent}; border-color: ${F.accent}; font-weight: 600; }
.gh { display: flex; align-items: center; gap: 6px; box-sizing: border-box; min-height: 24px; padding: 4px 4px 0 38px; color: ${F.muted}; }
.gh .name { font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
.gh button { margin-left: auto; min-height: 22px; width: 24px; min-width: 24px; padding: 0; }

.rows { list-style: none; margin: 0; padding: 0 0 4px; }
.row { display: grid; grid-template-columns: 16px minmax(96px, 1fr) minmax(0, 1fr) 28px 48px 28px; column-gap: 10px; align-items: center;
  box-sizing: border-box; min-height: ${F.row}; padding: 0 4px 0 12px; }
.row:hover { background: var(--inbox-hover); }
.row .open { grid-column: 1 / 6; display: grid; grid-template-columns: subgrid; align-items: center; min-width: 0; min-height: ${F.row};
  color: ${F.muted}; text-decoration: none; cursor: pointer; }
.row .open:focus-visible { outline-offset: -2px; box-shadow: none; }
.row .t { min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.row .b { min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; color: ${F.subtle}; }
.row .n { justify-self: end; box-sizing: border-box; min-width: 20px; height: 18px; padding: 0 4px; display: inline-flex; align-items: center; justify-content: center;
  ${F.meta} font-variant-numeric: tabular-nums; color: ${F.muted}; border: 1px solid ${F.border}; border-radius: ${F.r}; }
.row time { ${F.meta} text-align: right; color: ${F.subtle}; font-variant-numeric: tabular-nums; white-space: nowrap; }
.row .x { grid-column: 6; width: 24px; min-width: 24px; min-height: 24px; padding: 0; border-color: transparent; background: none; justify-self: end; }
.row .x:hover:not(:disabled) { border-color: ${F.strong}; }
.row:not(.quiet):not(.hist) .open { color: ${F.text}; }
.row.unread .t { font-weight: 600; }
.row.quiet .t { font-weight: 450; }
.row .t .pic { margin-right: 6px; vertical-align: middle; }
.row .t .by { margin-right: 6px; color: ${F.muted}; }
.row .st { display: inline-flex; align-items: center; gap: 6px; ${F.meta} color: ${F.muted}; white-space: nowrap; }
.row .st[data-ended="done"] bx-icon { color: ${F.ok}; }
.row .restore { grid-column: 6; min-height: 24px; padding: 0 8px; font-weight: 450; }
.row.hist { grid-template-columns: 116px minmax(96px, 1fr) minmax(0, 1fr) 28px 48px max-content; }
.row bx-inbox-acts { grid-column: 2 / -1; padding: 0 0 6px; }
.row .did { display: inline-flex; align-items: center; box-sizing: border-box; height: 18px; padding: 0 5px; margin-right: 6px; vertical-align: 1px;
  ${F.meta} line-height: 16px; color: ${F.text}; border: 1px solid ${F.border}; border-radius: ${F.r}; white-space: nowrap; }
.row .pl { display: inline-flex; align-items: center; gap: 6px; margin-right: 6px; vertical-align: top; color: ${F.muted}; }
.more { display: flex; padding: 2px 12px 6px 38px; }
.more button { min-height: 24px; font-weight: 450; color: ${F.muted}; }

.empty { padding: 32px 16px; text-align: center; color: ${F.muted}; }
.empty p { margin: 4px 0; }
.skel .row .open > span { height: 12px; background: ${F.border}; border-radius: ${F.r}; }
.skel .row .t { width: 60%; } .skel .row .b { width: 80%; }

@container inbox (max-width: 600px) {
  .row { grid-template-columns: 16px minmax(0, 1fr) 28px 40px 28px; row-gap: 0; padding: 4px 4px 4px 12px; }
  .row .open { grid-column: 1 / 5; grid-template-columns: subgrid; grid-template-areas: "g t n w" ". b b b"; }
  .row .open .g { grid-area: g; } .row .open .t { grid-area: t; } .row .open .n { grid-area: n; } .row .open time { grid-area: w; }
  .row .open .b { grid-area: b; white-space: normal; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; }
  .row .x, .row .restore { grid-column: 5; }
  .row.hist { grid-template-columns: minmax(0, 1fr) 28px 40px max-content; }
  .row.hist .open { grid-column: 1 / 4; grid-template-columns: max-content minmax(0, 1fr) 28px 40px; column-gap: 10px; grid-template-areas: "t t n w" "s b b b"; }
  .row.hist .open .st { grid-area: s; align-self: start; }
  .row.hist .restore { grid-column: 4; }
  .gh { padding-left: 38px; }
}
:host([full]) .row, :host([full]) .sh { min-height: 40px; }
:host([full]) .bar .lbl, :host([full]) header .lbl { display: none; }
:host([full]) header [data-history], :host([full]) header a.home { width: ${F.ctl}; min-width: ${F.ctl}; padding: 0; justify-content: center; }
:host([full]) .bar button.quiet { width: ${F.ctl}; min-width: ${F.ctl}; padding: 0; }
:host([full]) .row .x { width: 40px; min-width: 40px; min-height: 40px; }
`;

export const actsCssText = `
${liveCssText}
:host { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; min-width: 0; ${F.ui} color: ${F.text}; }
:focus-visible { ${F.ring} }
.btns { display: flex; flex-wrap: wrap; gap: 4px; min-width: 0; }
button, a { box-sizing: border-box; display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: 24px; max-width: 100%; padding: 0 8px; overflow: hidden;
  font: inherit; font-weight: 450; letter-spacing: inherit; white-space: nowrap; text-overflow: ellipsis; text-decoration: none; cursor: pointer;
  color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
button:hover:not(:disabled), a:hover { background: ${F.hover}; }
button:disabled { opacity: 0.5; cursor: default; }
button.bx-working:disabled { opacity: 1; }
bx-icon { color: ${F.muted}; }
.danger, .danger bx-icon { color: ${F.danger}; }
form { display: flex; align-items: flex-end; gap: 4px; flex: 1 1 100%; min-width: 0; }
textarea { box-sizing: border-box; flex: 1; min-width: 0; min-height: 28px; max-height: 118px; padding: 4px 8px; resize: none; field-sizing: content;
  font: inherit; letter-spacing: inherit; color: ${F.text}; background: ${F.bg}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
textarea:focus-visible { outline-offset: -2px; box-shadow: none; }
textarea::placeholder { color: ${F.subtle}; opacity: 1; }
form button { min-height: 28px; }
form [data-send] { font-weight: 600; }
form button.icon { width: 28px; min-width: 28px; padding: 0; background: none; border-color: transparent; }
.why { ${F.meta} color: ${F.danger}; min-width: 0; overflow-wrap: anywhere; }
@media (pointer: coarse) { button, a { min-height: 36px; } textarea, form button { min-height: 36px; } textarea { padding: 8px; } form button.icon { width: 36px; } }
`;

export const popupsCssText = `
${liveCssText}
:host { position: fixed; z-index: 2900; top: calc(${F.top} + var(--bx-titlebar-h, 28px) + 16px); right: calc(12px + var(--beside, 0px)); display: block;
  width: min(380px, calc(100vw - 24px)); pointer-events: none; translate: 0 var(--down, 0px); transition: right var(--bx-dur-ui, 120ms) var(--bx-ease-out, cubic-bezier(0.16, 1, 0.3, 1)); ${F.ui} }
:host([anchored]) { position: absolute; top: calc(100% + var(--bx-titlebar-h, 28px) + 16px); }
:host([full]) { left: 8px; right: 8px; width: auto; }
:host([hidden]) { display: none; }
:focus-visible { ${F.ring} }
.sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
.stack { position: relative; pointer-events: auto; touch-action: none; user-select: none; color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; box-shadow: ${F.shadow};
  animation: bx-pop-in var(--bx-dur-panel, 200ms) var(--bx-ease-out, cubic-bezier(0.16, 1, 0.3, 1)); }
.pop { display: grid; grid-template-columns: minmax(0, 1fr) 28px; align-items: start; border-bottom: 1px solid ${F.border}; }
.pop:last-of-type { border-bottom: 0; }
.pop:hover { background: ${F.hover}; }
.pop .open { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; column-gap: 8px; align-items: start; box-sizing: border-box; min-width: 0; min-height: 30px; padding: 6px 0 6px 10px;
  color: inherit; text-decoration: none; cursor: pointer; }
.pop .open:focus-visible, .pop .x:focus-visible, .more:focus-visible { outline-offset: -3px; box-shadow: none; }
.m { display: inline-flex; align-items: center; gap: 6px; min-height: 18px; grid-row: 1 / span 3; }
.pop:not(.whole) .pic { margin: -1px 0; }
/* a line: the title, whole over two lines if it must be, and what the rest says where the title leaves room (past two lines: cut) */
.t { min-width: 0; max-height: 36px; overflow: hidden; display: flex; flex-wrap: wrap; column-gap: 8px; }
.tt { flex: 0 1 auto; max-width: 100%; overflow: hidden; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow-wrap: anywhere; font-weight: 600; }
.opened .tt { font-weight: 450; }
.rest { flex: 1 1 48px; min-width: 0; height: 18px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: ${F.muted}; }
.t bx-icon { margin-right: 4px; vertical-align: -2px; color: ${F.warn}; }
.by { margin-right: 6px; color: ${F.muted}; }
.pop time { ${F.meta} line-height: 18px; color: ${F.subtle}; font-variant-numeric: tabular-nums; white-space: nowrap; }
.src { grid-column: 2 / -1; display: flex; align-items: center; gap: 6px; min-width: 0; margin-top: 2px; ${F.meta} color: ${F.muted}; white-space: nowrap; }
.src b { font-weight: 600; flex: 0 1 auto; } .src b, .src span { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.b { grid-column: 2 / -1; margin-top: 2px; color: ${F.muted}; overflow: hidden; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow-wrap: anywhere; }
.whole .m .pic { --pic: 40px; }
.pop bx-inbox-acts { grid-column: 1 / -1; padding: 0 8px 6px 34px; }
.whole.pictured bx-inbox-acts { padding-left: 58px; }
.x { box-sizing: border-box; display: inline-flex; align-items: center; justify-content: center; width: 28px; height: 30px; padding: 0; cursor: pointer;
  color: ${F.muted}; background: none; border: 0; border-radius: ${F.r}; }
.x:hover { color: var(--bx-close-hover-ink, #0B0C12); background: var(--bx-close-hover, #FF7A7A); }
.more { display: block; box-sizing: border-box; width: 100%; min-height: 26px; padding: 0 10px 0 34px; text-align: left; cursor: pointer; font: inherit; letter-spacing: inherit; font-weight: 600;
  color: ${F.muted}; background: ${F.panel2}; border: 0; border-top: 1px solid ${F.border}; }
.more:hover { color: ${F.text}; background: ${F.hover}; }
/* over them for a moment after a line came or went: a press meant for what was there lands on nothing */
.still { position: absolute; inset: 0; z-index: 2; animation: bx-still 350ms step-end forwards; }
@keyframes bx-still { from { visibility: visible; } to { visibility: hidden; } }
@keyframes bx-pop-in { from { opacity: 0; transform: translateY(-6px); } to { opacity: 1; transform: none; } }
@media (prefers-reduced-motion: reduce) { .stack { animation: none; } }
/* a phone: a line is one line */
:host([full]) .pop:not(.whole) .t { max-height: 18px; }
:host([full]) .pop:not(.whole) .tt { -webkit-line-clamp: 1; word-break: break-all; }
@media (pointer: coarse) { .pop { grid-template-columns: minmax(0, 1fr) 40px; } .pop .open { min-height: 36px; padding-top: 9px; padding-bottom: 9px; } .x { width: 40px; height: 36px; } .more { min-height: 32px; } }
`;

export const chipCssText = `
${liveCssText}
.top button.chip.inbox { gap: 4px; padding: 0 6px; }
.top button.chip.inbox .inbox-count { box-sizing: border-box; display: inline-flex; align-items: center; justify-content: center; min-width: 18px; height: 18px; padding: 0 4px;
  ${F.micro} text-transform: none; font-variant-numeric: tabular-nums; color: ${F.ink}; background: ${F.accent}; border-radius: ${F.r}; }
.top button.chip.inbox.bx-needs-you .inbox-count { color: var(--bx-elevated-ink, #0B0C12); background: ${F.warn}; }
@media (max-width: 480px) { .top button.chip.inbox { gap: 2px; padding: 0 4px; } }
`;
