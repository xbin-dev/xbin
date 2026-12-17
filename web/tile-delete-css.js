/**
 * tile-delete-css.js — the styles of deleting a tile's surfaces (D351), as
 * text, lit-free: the shell's Delete… dialog (/vendor/bx-tile-delete.js),
 * the sheets of the admin console's Deleted tiles tab and of a person's
 * partitions page (/vendor/bx-tiles-deleted.js), that tab's table, and the
 * page /xbin/deleted around it (/vendor/deleted-page.js).
 *
 * Every colour, size and font is a --bx-* token with Concrete Night's value
 * as its fallback (docs/theme-tokens.md); 4 px grid; square corners. A
 * destructive button is the danger outline, and a red FILL only inside the
 * confirmation that asks (`.danger.fill`: the dialog's Delete, the sheet's
 * Wipe now) — docs/design.md §Components.
 */

const F = {
  panel: 'var(--bx-panel, #1F2028)', panel2: 'var(--bx-panel-2, #262730)', bg: 'var(--bx-bg, #0B0C12)',
  text: 'var(--bx-text, #E9EAF0)', muted: 'var(--bx-muted, #A3A6B6)', subtle: 'var(--bx-subtle, #8E91A2)',
  border: 'var(--bx-border, #33353F)', strong: 'var(--bx-border-strong, #666A7E)', hover: 'var(--bx-hover, #2A2B34)',
  accent: 'var(--bx-accent, #8C9BFF)', accentHover: 'var(--bx-accent-hover, #A9B4FF)', ink: 'var(--bx-accent-ink, #0B0C12)',
  link: 'var(--bx-link, #8C9BFF)', code: 'var(--bx-code-bg, #16171D)',
  danger: 'var(--bx-danger, #FF7A7A)', dangerBg: 'var(--bx-danger-bg, #3A2B32)', dangerInk: 'var(--bx-close-hover-ink, #0B0C12)',
  ok: 'var(--bx-ok, #A3CF5E)', okBg: 'var(--bx-ok-bg, #2F352E)', warn: 'var(--bx-warn, #F2994A)', warnBg: 'var(--bx-warn-bg, #382F2C)',
  r: 'var(--bx-radius, 2px)', ctl: 'var(--bx-control-h, 28px)', scrim: 'var(--bx-scrim, rgba(0, 0, 0, 0.55))',
  pop: 'var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6))',
  ui: 'font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);',
  meta: 'font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em);',
  micro: 'font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase;',
  title: 'font: var(--bx-font-title, 780 17.5px/22px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);',
  mono: 'font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); font-size: var(--bx-mono-size, 13px); letter-spacing: var(--bx-tracking-code, -0.025em);',
  ring: 'outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); box-shadow: var(--bx-focus-halo, 0 0 0 2px #0B0C12);',
};

// the controls, the lists and the tones every surface shares
export const tdBaseCssText = `
:focus-visible { ${F.ring} }
::placeholder { color: ${F.subtle}; opacity: 1; }
[hidden] { display: none !important; }
button, input, select, textarea { font: inherit; letter-spacing: inherit; color: inherit; }
button { box-sizing: border-box; display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: ${F.ctl}; padding: 0 11px;
  font-weight: 600; white-space: nowrap; cursor: pointer; color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
button:hover:not(:disabled) { background: ${F.hover}; }
button:disabled, button[aria-disabled="true"] { opacity: 0.5; cursor: default; }
button.primary { color: ${F.ink}; background: ${F.accent}; border-color: ${F.accent}; }
button.primary:hover:not(:disabled) { background: ${F.accentHover}; border-color: ${F.accentHover}; }
button.quiet { background: none; border-color: transparent; }
button.quiet:hover:not(:disabled) { background: ${F.hover}; }
button.danger { color: ${F.danger}; border-color: ${F.danger}; }
button.danger:hover:not(:disabled) { background: ${F.dangerBg}; }
button.danger.fill { color: ${F.dangerInk}; background: ${F.danger}; }
button.danger.fill:hover:not(:disabled) { color: ${F.dangerInk}; background: ${F.danger}; filter: brightness(1.08); }
input:where(:not([type=checkbox], [type=radio])), textarea, select { box-sizing: border-box; width: 100%; min-height: ${F.ctl}; padding: 0 8px;
  color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
textarea { padding: 4px 8px; resize: vertical; }
input[type=checkbox] { accent-color: ${F.accent}; margin: 0; }
.mono, code { ${F.mono} }
code { background: ${F.code}; padding: 0 3px; border-radius: ${F.r}; }
a { color: ${F.link}; }
.muted { color: ${F.muted}; }
.ok { color: ${F.ok}; }
.warn { color: ${F.warn}; }
.danger-t { color: ${F.danger}; }
.err { display: flex; gap: 8px; align-items: flex-start; margin: 8px 0; padding: 8px 12px; color: ${F.danger}; background: ${F.dangerBg};
  border: 1px solid ${F.danger}; border-radius: ${F.r}; white-space: pre-wrap; }
.note { display: flex; gap: 8px; align-items: flex-start; margin: 8px 0; padding: 8px 12px; background: ${F.panel2}; border-radius: ${F.r}; }
.note.warn { color: ${F.text}; background: ${F.warnBg}; }
.note.warn > bx-icon { color: ${F.warn}; }
.note.ok > bx-icon { color: ${F.ok}; }
.note.error { background: ${F.dangerBg}; }
.note.error > bx-icon { color: ${F.danger}; }
h4 { margin: 12px 0 4px; color: ${F.muted}; ${F.micro} }
h4 .n { margin-left: 6px; color: ${F.text}; }
ul.lines { margin: 0; padding: 0; list-style: none; }
ul.lines > li { display: flex; gap: 6px; align-items: baseline; padding: 2px 0; }
ul.lines > li > bx-icon { flex: none; color: ${F.muted}; transform: translateY(2px); }
.bind { display: flex; flex-wrap: wrap; gap: 4px 6px; align-items: baseline; min-width: 0; }
.bind .mono { overflow-wrap: anywhere; }
.pill { display: inline-block; padding: 0 5px; border: 1px solid ${F.border}; border-radius: ${F.r}; color: ${F.muted}; ${F.meta} }
.pill.warn { display: inline-flex; gap: 3px; align-items: center; color: ${F.text}; background: ${F.warnBg}; border-color: ${F.warn}; }
.pill.warn > bx-icon { color: ${F.warn}; }
.arrow { color: ${F.subtle}; }
.skel { display: grid; gap: 8px; margin: 8px 0; }
.skel i { display: block; height: 14px; background: ${F.panel2}; border-radius: ${F.r}; }
.skel i:nth-child(2n) { width: 72%; } .skel i:nth-child(3n) { width: 54%; }
.btns { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px; margin-top: 16px; }
label.typed { display: block; margin: 12px 0 4px; }
label.chk { display: flex; gap: 8px; align-items: center; margin: 12px 0 4px; cursor: pointer; }
.when { display: inline-flex; flex-wrap: wrap; gap: 2px 6px; align-items: baseline; }
.when .rel { color: ${F.muted}; }
.when.soon .rel { color: ${F.warn}; }
`;

// the page /xbin/deleted (deleted-page.js): a header, a lead line, the list — dense, the phone's gutter under 600 px
export const tdPageCssText = `
:host { display: block; box-sizing: border-box; max-width: 1280px; margin: 0 auto; padding: 16px 24px; color: ${F.text}; ${F.ui} }
header { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; margin-bottom: 4px; }
header h1 { display: inline-flex; align-items: center; gap: 8px; margin: 0; ${F.title} }
header .grow { flex: 1; }
header a { display: inline-flex; align-items: center; gap: 4px; ${F.meta} }
.lead { margin: 0 0 12px; color: ${F.muted}; max-width: 90ch; }
.skel { display: grid; gap: 8px; margin: 8px 0; }
.skel i { display: block; height: 14px; background: ${F.panel2}; border-radius: ${F.r}; }
@media (max-width: 600px) { :host { padding: 12px 16px; } }
`;

// the modal: the shell's Delete… dialog and every sheet
export const tdModalCssText = `
:host { position: fixed; inset: 0; z-index: 4000; }
.scrim { position: absolute; inset: 0; background: ${F.scrim}; }
.box { position: absolute; left: 50%; top: 50%; transform: translate(-50%, -50%); box-sizing: border-box; width: min(600px, calc(100vw - 32px));
  max-height: calc(100vh - 48px); overflow: auto; padding: 16px; color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong};
  border-radius: ${F.r}; box-shadow: ${F.pop}; ${F.ui} }
.box.danger { border-color: ${F.danger}; border-top-width: 4px; }
h3 { display: flex; gap: 8px; align-items: center; margin: 0 0 8px; ${F.title} }
h3 .mono { font-size: inherit; overflow-wrap: anywhere; }
.box.danger h3 > bx-icon { color: ${F.danger}; }
p { margin: 4px 0 8px; }
.lead { margin: 0 0 4px; }
.cols { display: grid; grid-template-columns: 1fr 1fr; gap: 0 16px; }
.cols > section { min-width: 0; }
.wipe-now { margin: 4px 0 0; padding: 8px 12px; background: ${F.dangerBg}; border: 1px solid ${F.danger}; border-radius: ${F.r}; }
.wipe-now ul.lines > li > bx-icon { color: ${F.danger}; }
.pw { display: flex; gap: 8px; }
.pw input { flex: 1; }
@media (max-width: 560px) {
  .box { top: 16px; transform: translateX(-50%); max-height: calc(100vh - 32px); }
  .cols { grid-template-columns: 1fr; }
  .btns > button { flex: 1 1 auto; }
}
`;

// the admin console's Deleted tiles table
export const tdTableCssText = `
:host { display: block; ${F.ui} color: ${F.text}; }
table { width: 100%; border-collapse: collapse; }
th { text-align: left; padding: 4px 8px; color: ${F.muted}; border-bottom: 1px solid ${F.strong}; ${F.micro} }
td { padding: 4px 8px; vertical-align: top; border-bottom: 1px solid ${F.border}; }
tr.rec.hit > td { background: ${F.hover}; }
tr.rec > td.tile { overflow-wrap: break-word; } /* (break-word, never anywhere: a path keeps its column's width) */
.state { display: inline-flex; gap: 4px; align-items: center; white-space: nowrap; }
.state.danger { color: ${F.danger}; }
.state.warn { color: ${F.warn}; }
.detail { color: ${F.muted}; ${F.meta} }
td.acts { white-space: nowrap; text-align: right; }
td.acts > button + button { margin-left: 4px; }
.caret { display: inline-flex; cursor: pointer; color: ${F.muted}; background: none; border: 0; min-height: 0; padding: 0 2px; }
tr.more > td { padding: 8px 8px 12px 32px; background: ${F.panel2}; }
.facts { display: flex; flex-wrap: wrap; gap: 4px 16px; margin: 0 0 4px; }
.facts .k { color: ${F.muted}; margin-right: 4px; }
.empty { padding: 16px 8px; color: ${F.muted}; }
.unread { margin-top: 12px; color: ${F.muted}; }
@media (max-width: 760px) {
  .wide { display: none; }
  td.acts { white-space: normal; text-align: left; }
  td.acts > button { margin: 2px 4px 2px 0; }
}
/* a phone (/xbin/deleted at 390 px): a record's cells flow, its acts on a line of their own — nothing scrolls sideways */
@media (max-width: 600px) {
  table, tbody { display: block; }
  tr:has(> th) { display: none; }
  tr.rec { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 4px; border-bottom: 1px solid ${F.border}; }
  tr.rec > td { box-sizing: border-box; border-bottom: 0; padding: 4px; }
  tr.rec.hit { background: ${F.hover}; }
  tr.rec > td.tile { flex: 1 1 auto; min-width: 0; overflow-wrap: anywhere; }
  tr.rec > td.acts { flex: 1 0 100%; padding: 0 4px 4px 28px; }
  tr.more, tr.more > td, tr:has(> td.empty), tr > td.empty { display: block; }
  tr.more > td { padding: 8px 8px 12px 12px; }
}
`;
