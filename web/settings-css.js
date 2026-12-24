/**
 * settings-css.js — the settings window's styles (D341), as text, lit-free:
 *
 *   settingsCssText  what a section draws with: the rows of one aligned
 *                    grid (name and its one-line explanation left, the
 *                    control right; `bxs-about warn`, an explanation that is
 *                    a warning, its glyph first), a sub-heading, a note and a status
 *                    line, the segmented control, the switch (a real
 *                    checkbox), tables with aligned columns, chips, and
 *                    the controls themselves (buttons, fields) on the
 *                    theme's tokens. <bx-settings> carries it in its
 *                    shadow root, so a section whose markup is light DOM
 *                    (the shell's, a section element that renders into
 *                    itself) wears it as it is; a section element with a
 *                    shadow root of its own puts it in its styles
 *                    (`unsafeCSS(settingsCssText)`).
 *   frameCssText     the window's own frame: the scrim, the window, its
 *                    header, the navigation, the content pane, the whole
 *                    page under 720 px, the page variant (/xbin/settings).
 *
 * Every colour, size and font is a --bx-* token with Concrete Night's value
 * as its fallback (docs/theme-tokens.md); 4 px grid; square corners.
 *
 * The row grid (docs/design.md §Components, "Settings rows"):
 *
 *   <div class="bxs-rows">
 *     <div class="bxs-row">
 *       <div class="bxs-label"><span class="bxs-name" id="r-x">Theme</span>
 *         <span class="bxs-about">What it does, in one line.</span></div>
 *       <div class="bxs-ctl" role="group" aria-labelledby="r-x">…</div>
 *     </div>
 *     <div class="bxs-block">…a table, a form that needs the width…</div>
 *   </div>
 *
 * The control column is at least 360 px (45 % of a narrower pane), wider
 * only for a wider control, and starts at one edge for every row of the
 * section; a block spans both columns. Under a 560 px content pane a row
 * stacks: its label, then its control.
 */

const F = {
  panel: 'var(--bx-panel, #1F2028)', panel2: 'var(--bx-panel-2, #262730)', bg: 'var(--bx-bg, #0B0C12)',
  text: 'var(--bx-text, #E9EAF0)', muted: 'var(--bx-muted, #A3A6B6)', subtle: 'var(--bx-subtle, #8E91A2)',
  border: 'var(--bx-border, #33353F)', strong: 'var(--bx-border-strong, #666A7E)', hover: 'var(--bx-hover, #2A2B34)',
  accent: 'var(--bx-accent, #8C9BFF)', accentHover: 'var(--bx-accent-hover, #A9B4FF)', ink: 'var(--bx-accent-ink, #0B0C12)',
  sel: 'var(--bx-selection, #262C5C)', selText: 'var(--bx-selection-text, #E9EAF0)', link: 'var(--bx-link, #8C9BFF)',
  danger: 'var(--bx-danger, #FF7A7A)', dangerBg: 'var(--bx-danger-bg, #3A2B32)', ok: 'var(--bx-ok, #A3CF5E)', okBg: 'var(--bx-ok-bg, #2F352E)',
  warn: 'var(--bx-warn, #F2994A)', warnBg: 'var(--bx-warn-bg, #382F2C)', r: 'var(--bx-radius, 2px)',
  ctl: 'var(--bx-control-h, 28px)', row: 'var(--bx-row, 28px)',
  ui: 'font: var(--bx-font, 14.5px/18px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);',
  meta: 'font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em);',
  micro: 'font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase;',
  title: 'font: var(--bx-font-title, 780 17.5px/22px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);',
  mono: 'font-family: var(--bx-mono, ui-monospace, monospace); font-size: var(--bx-mono-size, 13px); letter-spacing: var(--bx-tracking-code, -0.025em);',
  ring: 'outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); box-shadow: var(--bx-focus-halo, 0 0 0 2px #0B0C12);',
};

export const settingsCssText = `
:focus-visible { ${F.ring} }
::placeholder { color: ${F.subtle}; opacity: 1; }
[data-bxs-hide], [hidden] { display: none !important; }
button, input, select, textarea { font: inherit; letter-spacing: inherit; color: inherit; }
button { box-sizing: border-box; display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: ${F.ctl}; padding: 0 12px;
  font-weight: 600; white-space: nowrap; cursor: pointer; color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
button:hover:not(:disabled) { background: ${F.hover}; }
button:disabled { opacity: 0.5; cursor: default; }
button.primary { color: ${F.ink}; background: ${F.accent}; border-color: ${F.accent}; }
button.primary:hover:not(:disabled) { background: ${F.accentHover}; border-color: ${F.accentHover}; }
button.quiet { background: none; border-color: transparent; }
button.danger { color: ${F.danger}; border-color: ${F.danger}; }
button.danger:hover:not(:disabled) { background: ${F.dangerBg}; }
a.bxs-btn { box-sizing: border-box; display: inline-flex; align-items: center; gap: 6px; min-height: ${F.ctl}; padding: 0 12px; font-weight: 600; white-space: nowrap;
  color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; text-decoration: none; }
a.bxs-btn:hover { background: ${F.hover}; }
a.bxs-btn bx-icon { color: ${F.muted}; }
a { color: ${F.link}; }
input:where(:not([type=checkbox], [type=radio], [type=range])), select, textarea { box-sizing: border-box; min-height: ${F.ctl}; padding: 0 8px; min-width: 0;
  color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
textarea { padding: 4px 8px; }
input[type=checkbox], input[type=radio], input[type=range] { accent-color: ${F.accent}; margin: 0; }
.mono { ${F.mono} }
.bxs-num { font-variant-numeric: tabular-nums; }

.bxs-rows { display: grid; grid-template-columns: minmax(0, 1fr) minmax(min(360px, 45%), max-content); column-gap: 32px; align-items: start; }
.bxs-row { display: grid; grid-column: 1 / -1; grid-template-columns: subgrid; align-items: center; box-sizing: border-box;
  min-height: calc(${F.row} + 16px); padding: 8px 0; border-top: 1px solid ${F.border}; }
.bxs-group + .bxs-row { border-top: 0; }
.bxs-row.bxs-start { align-items: start; }
.bxs-label { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.bxs-name { font-weight: 600; color: ${F.text}; overflow-wrap: anywhere; }
.bxs-about { ${F.meta} color: ${F.muted}; overflow-wrap: anywhere; }
.bxs-about.warn { display: flex; align-items: flex-start; gap: 6px; color: ${F.warn}; }
.bxs-about.warn bx-icon { flex: none; }
.bxs-ctl { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; min-width: 0; justify-self: start; }
.bxs-ctl.col { flex-direction: column; align-items: stretch; flex-wrap: nowrap; }
.bxs-block { grid-column: 1 / -1; min-width: 0; padding: 8px 0; border-top: 1px solid ${F.border}; }
.bxs-group + .bxs-block { border-top: 0; }
/* a switch's row in a block (what it opens is under it): the switch beside its name, the block's own line and space */
.bxs-block > .bxs-row { grid-template-columns: minmax(0, 1fr) max-content; column-gap: 12px; min-height: ${F.row}; padding: 0; border-top: 0; }
.bxs-group { grid-column: 1 / -1; margin: 16px 0 0; padding: 0 0 6px; ${F.micro} color: ${F.muted}; border-bottom: 1px solid ${F.border}; }
.bxs-rows > .bxs-group:first-child { margin-top: 0; }
.bxs-note { ${F.meta} color: ${F.muted}; }
.bxs-note code, .bxs-about code { ${F.mono} }
.bxs-msg { grid-column: 1 / -1; display: flex; align-items: flex-start; gap: 6px; margin: 4px 0; ${F.meta} }
.bxs-msg.ok { color: ${F.ok}; }
.bxs-msg.bad { color: ${F.danger}; }
.bxs-value { min-width: 36px; text-align: center; font-weight: 600; font-variant-numeric: tabular-nums; }
.bxs-chip { box-sizing: border-box; display: inline-flex; align-items: center; gap: 4px; height: 20px; padding: 0 6px; white-space: nowrap;
  ${F.meta} color: ${F.muted}; border: 1px solid ${F.border}; border-radius: ${F.r}; font-variant-numeric: tabular-nums; }
.bxs-chip.warn { color: ${F.warn}; border-color: currentColor; background: ${F.warnBg}; }
.bxs-chip.ok { color: ${F.ok}; border-color: currentColor; background: ${F.okBg}; }
.bxs-step { box-sizing: border-box; min-width: ${F.ctl}; padding: 0 6px; }
.bxs-ctl input[type=range] { width: 160px; }
input.bxs-field, select.bxs-field { width: 280px; max-width: 100%; }
.bxs-check { display: inline-flex; align-items: center; gap: 8px; min-height: 24px; cursor: pointer; }
.bxs-ctl form { display: contents; }

.bxs-seg { display: inline-flex; }
.bxs-seg button { position: relative; margin-left: -1px; border-radius: 0; font-weight: 450; }
.bxs-seg button:first-child { margin-left: 0; border-radius: ${F.r} 0 0 ${F.r}; }
.bxs-seg button:last-child { border-radius: 0 ${F.r} ${F.r} 0; }
.bxs-seg button[aria-pressed="true"] { z-index: 1; font-weight: 600; color: ${F.selText}; background: ${F.sel}; border-color: ${F.accent}; }
.bxs-seg button:focus-visible { z-index: 2; }

.bxs-switch { display: inline-flex; align-items: center; gap: 8px; min-height: ${F.ctl}; cursor: pointer; }
.bxs-switch input { position: absolute; opacity: 0; width: 1px; height: 1px; margin: 0; pointer-events: none; }
.bxs-track { position: relative; flex: none; box-sizing: border-box; width: 32px; height: 18px;
  background: ${F.panel2}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
.bxs-track::before { content: ""; position: absolute; top: 2px; left: 2px; width: 12px; height: 12px; background: ${F.muted};
  transition: transform var(--bx-dur-ui, 120ms) var(--bx-ease-out, cubic-bezier(0.16, 1, 0.3, 1)); }
.bxs-switch input:checked + .bxs-track { background: ${F.accent}; border-color: ${F.accent}; }
.bxs-switch input:checked + .bxs-track::before { transform: translateX(14px); background: ${F.ink}; }
.bxs-switch input:focus-visible + .bxs-track { ${F.ring} }
.bxs-switch input:disabled + .bxs-track { opacity: 0.5; }
.bxs-switch:has(input:disabled) { cursor: default; }

.bxs-table { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; }
.bxs-table th { text-align: left; font-weight: 600; white-space: nowrap; padding: 0 16px 6px 0; border-bottom: 2px solid ${F.text}; }
.bxs-table td { height: ${F.row}; padding: 6px 16px 6px 0; border-top: 1px solid ${F.border}; vertical-align: middle; }
.bxs-table tr:first-child td { border-top: 0; }
.bxs-table th:last-child, .bxs-table td:last-child { padding-right: 0; }
.bxs-table td.act { width: 1%; white-space: nowrap; text-align: right; }
.bxs-table td.act > * + * { margin-left: 8px; }
.bxs-table .sub { display: block; ${F.meta} color: ${F.muted}; }
.bxs-table td.mono, .bxs-table .mono { ${F.mono} }

@container (max-width: 560px) {
  .bxs-rows { grid-template-columns: minmax(0, 1fr); }
  .bxs-row { grid-template-columns: minmax(0, 1fr); row-gap: 8px; }
  .bxs-ctl { justify-self: stretch; }
}
`;

export const frameCssText = `
:host { position: fixed; inset: 0; z-index: 3700; display: none; color: ${F.text}; ${F.ui} }
:host([open]), :host([page]) { display: block; }
:host([page]) { position: static; }
.scrim { position: absolute; inset: 0; background: var(--bx-scrim, rgba(0, 0, 0, 0.55)); }
.win { position: absolute; inset: 0; margin: auto; box-sizing: border-box; display: grid;
  width: min(1120px, calc(100vw / var(--bxs-zoom, 1) - 48px)); height: min(780px, calc(100vh / var(--bxs-zoom, 1) - 48px));
  grid-template-columns: 208px minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr);
  background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6)); }
.win:focus { outline: none; }
:host([page]) .win { position: relative; inset: auto; margin: 0 auto; width: min(1120px, 100%); height: 100vh; border-top: 0; border-bottom: 0; box-shadow: none; }
.trap { position: absolute; width: 1px; height: 1px; overflow: hidden; }
header { grid-column: 1 / -1; display: flex; align-items: center; gap: 12px; box-sizing: border-box; height: 48px; padding: 0 10px 0 16px;
  background: linear-gradient(to bottom, var(--bx-pane-bar, #1F2028), var(--bx-pane-bar-to, #26272F)); border-bottom: 1px solid var(--bx-pane-edge, #41434E); }
header h1 { margin: 0; ${F.title} white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
header .find { position: relative; display: flex; align-items: center; flex: 0 1 360px; min-width: 0; margin-left: 12px; }
header .find bx-icon { position: absolute; left: 8px; color: ${F.muted}; pointer-events: none; }
header .find input { flex: 1; width: 100%; padding-left: 30px; }
header .find input::-webkit-search-cancel-button { cursor: pointer; }
header .grow { flex: 1; }
header .hits { ${F.meta} color: ${F.muted}; white-space: nowrap; font-variant-numeric: tabular-nums; }
header button.x { width: ${F.ctl}; min-width: ${F.ctl}; padding: 0; border: 0; background: none; color: ${F.muted}; }
header button.x:hover:not(:disabled) { background: var(--bx-close-hover, #FF7A7A); color: var(--bx-close-hover-ink, #0B0C12); }
header button.back { padding: 0 8px 0 4px; border-color: transparent; background: none; }
header a.home { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; font-weight: 600; text-decoration: none; color: ${F.text};
  min-height: ${F.ctl}; padding: 0 10px; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
header a.home:hover { background: ${F.hover}; }

nav { overflow: auto; overscroll-behavior: contain; padding: 8px 0 12px; border-right: 1px solid var(--bx-pane-edge, #41434E);
  background: linear-gradient(to bottom, var(--bx-pane-nav, #15161D), var(--bx-pane-nav-to, #1A1B23) var(--bx-pane-run, 240px)); }
nav h2 { margin: 12px 16px 4px; ${F.micro} color: ${F.muted}; }
nav h2:first-child { margin-top: 4px; }
nav ul { list-style: none; margin: 0; padding: 0; }
nav button.item { display: flex; align-items: center; justify-content: flex-start; gap: 8px; width: 100%; min-height: ${F.row}; padding: 0 12px 0 16px;
  font-weight: 450; text-align: left; color: ${F.text}; background: none; border: 0; border-radius: 0; }
nav button.item:hover:not(:disabled) { background: ${F.hover}; }
nav button.item[aria-current="page"] { color: ${F.selText}; background: ${F.sel}; box-shadow: inset 2px 0 0 ${F.accent}; font-weight: 600; }
nav button.item:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width, 3px)); box-shadow: none; }
nav button.item .t { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
nav button.item.dim { color: ${F.subtle}; }
nav button.item .cnt { flex: none; box-sizing: border-box; min-width: 20px; height: 20px; padding: 0 5px; display: inline-flex; align-items: center; justify-content: center;
  ${F.meta} font-variant-numeric: tabular-nums; color: ${F.muted}; border: 1px solid ${F.border}; border-radius: ${F.r}; }
nav button.item.bx-needs-you .cnt { color: ${F.warn}; border-color: currentColor; }

main { position: relative; overflow: auto; overscroll-behavior: contain; padding: 20px 28px 32px; container: bxs / inline-size; }
main:focus { outline: none; }
.sec + .sec { margin-top: 28px; padding-top: 20px; border-top: 2px solid ${F.border}; }
.sec > h2 { margin: 0; ${F.title} }
.sec > .about { margin: 4px 0 12px; color: ${F.muted}; }
.sec > .filtered { margin: 2px 0 8px; }
main > .empty { padding: 24px 0; color: ${F.muted}; }
main > .loading, .sec > .loading { padding: 12px 0; color: ${F.muted}; }

.narrow .win, :host([page]) .narrow .win { inset: 0; margin: 0; width: auto; height: auto; border: 0; box-shadow: none; grid-template-columns: minmax(0, 1fr); }
:host([page]) .narrow .win { position: fixed; height: auto; }
.narrow header { padding: 0 6px 0 12px; gap: 8px; }
.narrow header .find { margin-left: 0; flex: 1 1 auto; }
.narrow nav { border-right: 0; }
.narrow nav button.item { min-height: 44px; }
.narrow main { padding: 16px 16px 24px; }
`;
