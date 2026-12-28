/**
 * mobile-screen-css.js — the mobile screen editor's styles (D348), as text,
 * lit-free: `mobileCssText`, which <bx-mobile-screen> carries in its shadow
 * root, and `pageCssText`, the /xbin/mobile page's own frame (its screen
 * list). Every colour, size and font is a --bx-* token with Concrete
 * Night's value as its fallback (docs/theme-tokens.md); 4 px grid; square
 * corners. The device and its cards are drawn in the app's measures
 * (xb/card-grid.js), set from the element as CSS variables: --m-title
 * (the title bar), --m-inset (the body's padding).
 */

const F = {
  panel: 'var(--bx-panel, #1F2028)', panel2: 'var(--bx-panel-2, #262730)', bg: 'var(--bx-bg, #0B0C12)', side: 'var(--bx-sidebar, #111218)',
  text: 'var(--bx-text, #E9EAF0)', muted: 'var(--bx-muted, #A3A6B6)', subtle: 'var(--bx-subtle, #8E91A2)',
  border: 'var(--bx-border, #33353F)', strong: 'var(--bx-border-strong, #666A7E)', hover: 'var(--bx-hover, #2A2B34)',
  accent: 'var(--bx-accent, #8C9BFF)', accentHover: 'var(--bx-accent-hover, #A9B4FF)', ink: 'var(--bx-accent-ink, #0B0C12)',
  sel: 'var(--bx-selection, #262C5C)', danger: 'var(--bx-danger, #FF7A7A)', dangerBg: 'var(--bx-danger-bg, #3A2B32)',
  ok: 'var(--bx-ok, #A3CF5E)', warn: 'var(--bx-warn, #F2994A)', warnBg: 'var(--bx-warn-bg, #382F2C)', info: 'var(--bx-info, #A9B4C6)',
  r: 'var(--bx-radius, 2px)', ctl: 'var(--bx-control-h, 28px)', pop: 'var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6))',
  ui: 'font: var(--bx-font, 14.5px/18px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);',
  meta: 'font: var(--bx-font-meta, 450 14px/16px system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em);',
  micro: 'font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase;',
  title: 'font: var(--bx-font-title, 780 17.5px/22px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);',
  mono: 'font-family: var(--bx-mono, ui-monospace, monospace); font-size: var(--bx-mono-size, 13px); letter-spacing: var(--bx-tracking-code, -0.025em);',
  ring: 'outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); box-shadow: var(--bx-focus-halo, 0 0 0 2px #0B0C12);',
  ease: 'var(--bx-dur-ui, 120ms) var(--bx-ease-out, cubic-bezier(0.16, 1, 0.3, 1))',
};

// the controls the editor and the page share
const controls = `
:focus-visible { ${F.ring} }
::placeholder { color: ${F.subtle}; opacity: 1; }
[hidden] { display: none !important; }
button, input, select { font: inherit; letter-spacing: inherit; color: inherit; }
button { box-sizing: border-box; display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: ${F.ctl}; padding: 0 10px;
  font-weight: 600; white-space: nowrap; cursor: pointer; color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
button:hover:not(:disabled) { background: ${F.hover}; }
button:disabled { opacity: 0.5; cursor: default; }
button.primary { color: ${F.ink}; background: ${F.accent}; border-color: ${F.accent}; }
button.primary:hover:not(:disabled) { background: ${F.accentHover}; border-color: ${F.accentHover}; }
button.quiet { background: none; border-color: transparent; }
button.quiet:hover:not(:disabled) { background: ${F.hover}; }
button.danger { color: ${F.danger}; border-color: ${F.danger}; }
button.danger:hover:not(:disabled) { background: ${F.dangerBg}; }
button.quiet.danger { border-color: transparent; }
input:where(:not([type=checkbox])), select { box-sizing: border-box; min-height: ${F.ctl}; padding: 0 8px; min-width: 0;
  color: ${F.text}; background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
input[type=checkbox] { accent-color: ${F.accent}; margin: 0; }
bx-icon { flex: none; }
.mono { ${F.mono} }
.muted { color: ${F.muted}; }
`;

export const mobileCssText = `
:host { display: flex; flex-direction: column; min-height: 0; min-width: 0; height: 100%; box-sizing: border-box;
  color: ${F.text}; background: ${F.side}; ${F.ui} }
* { box-sizing: border-box; }
${controls}

/* ---- the bar: the screen's emoji and name, the width, the screen's actions ---- */
.bar { flex: none; display: flex; align-items: center; gap: 8px; min-height: 44px; padding: 6px 12px; flex-wrap: wrap;
  background: ${F.panel}; border-bottom: 1px solid ${F.border}; }
.ident { display: flex; align-items: center; gap: 6px; min-width: 0; flex: 0 1 360px; }
.ident .emoji { flex: none; width: 36px; padding: 0; color: ${F.muted}; }
.ident .emoji .emo { font-size: 18px; }
.ident .emoji:disabled { opacity: 1; border-color: transparent; background: none; }
.ident .name { flex: 1 1 auto; min-width: 96px; ${F.title} }
.ident .name[readonly] { border-color: transparent; background: none; }
.kind { display: inline-flex; align-items: center; gap: 4px; padding: 2px 6px; color: ${F.muted}; ${F.meta} border: 1px solid ${F.border}; border-radius: ${F.r}; white-space: nowrap; }
.err-line { color: ${F.danger}; ${F.meta} }
.seg { display: inline-flex; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
.seg button { border: 0; border-radius: 0; min-height: calc(${F.ctl} - 2px); background: none; font-weight: 450; color: ${F.muted}; }
.seg button + button { border-left: 1px solid ${F.strong}; }
.seg button[aria-pressed=true] { background: ${F.panel2}; color: ${F.text}; font-weight: 780; }
.spacer { flex: 1 1 0; }
.confirm { display: inline-flex; align-items: center; gap: 6px; padding: 0 0 0 8px; color: ${F.text}; ${F.meta} }

/* ---- an org screen's strip: who shared it, or the draft's Save / Discard (D55) ---- */
.org { flex: none; display: flex; align-items: center; gap: 8px; min-height: 36px; padding: 4px 12px; flex-wrap: wrap;
  background: ${F.panel2}; border-bottom: 1px solid ${F.border}; ${F.meta} }
.org .who { color: ${F.muted}; }
.org b { color: ${F.text}; font-weight: 780; }
.org .newer { color: ${F.warn}; }

/* ---- the stage, the device, the inspector ---- */
.work { flex: 1 1 auto; min-height: 0; display: flex; position: relative; }
.main { flex: 1 1 0; min-width: 0; min-height: 0; overflow: auto; }
/* the selected card's tile, in its own window beside the phone (mobile-tile-dock.js) */
.dock { flex: none; width: 50%; min-width: 0; position: relative; overflow: hidden; background: ${F.panel}; }
.dockgrip { flex: none; width: 5px; cursor: col-resize; touch-action: none; background: ${F.border}; }
.dockgrip:hover { background: ${F.accent}; }
/* its controls: over the card's title bar, at its right */
.ctools { position: absolute; right: -1px; bottom: calc(100% + 3px); z-index: 6; display: flex; background: ${F.panel2}; border: 1px solid ${F.accent}; border-radius: ${F.r}; box-shadow: ${F.pop}; }
.ctools button { width: 28px; min-height: 26px; padding: 0; border: 0; border-radius: 0; background: none; color: ${F.muted}; }
.ctools button:hover { color: ${F.text}; }
/* the device and its inspector side by side, centred together: the selected card's details beside it on any width */
.stage { display: flex; justify-content: center; align-items: flex-start; gap: 16px; padding: 16px; }
.stage.stack { flex-direction: column; align-items: center; }
.stage.stack .insp { position: static; width: 100%; max-width: 480px; }
.devcol { flex: none; display: flex; flex-direction: column; align-items: center; gap: 8px; }
.scaled { flex: none; position: relative; }
.device { position: relative; transform-origin: 0 0; background: ${F.bg}; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
.nav { position: relative; height: 44px; display: flex; align-items: center; justify-content: center; gap: 6px; padding: 0 44px;
  border-bottom: 1px solid ${F.border}; color: ${F.text}; ${F.title} white-space: nowrap; overflow: hidden; }
.nav .back { position: absolute; left: 8px; top: 0; bottom: 0; display: flex; align-items: center; color: ${F.subtle}; }
.nav .nm { overflow: hidden; text-overflow: ellipsis; }
.grid { position: relative; }
.col { position: absolute; top: 0; bottom: 0; background: color-mix(in srgb, ${F.border} 30%, transparent); opacity: 0.5; pointer-events: none; }
.grid.busy .col { opacity: 1; }
.empty { position: absolute; left: 8px; right: 8px; top: 8px; display: flex; flex-direction: column; align-items: flex-start; gap: 8px; padding: 12px;
  color: ${F.muted}; ${F.meta} border: 1px dashed ${F.strong}; border-radius: ${F.r}; }
.empty b { color: ${F.text}; font-weight: 780; }
.caption { color: ${F.subtle}; ${F.meta} text-align: center; }

/* a card: the app's title bar over its body (xb/card-grid.js), the editor's handles over both */
.card { position: absolute; display: flex; flex-direction: column; background: ${F.panel}; border: 1px solid ${F.border}; border-radius: ${F.r};
  transition: left ${F.ease}, top ${F.ease}, width ${F.ease}, height ${F.ease}; }
.card:focus { outline: none; }
.card:focus-visible { ${F.ring} }
.card.sel { box-shadow: 0 0 0 2px ${F.accent}; z-index: 2; }
.card.sel:focus-visible { ${F.ring} }
.card.lift { z-index: 20; opacity: 0.92; box-shadow: ${F.pop}; transition: none; pointer-events: none; }
.card.sizing { z-index: 3; transition: none; }
.tb { flex: none; height: var(--m-title, 28px); display: flex; align-items: center; gap: 6px; padding: 0 6px 0 8px; overflow: hidden;
  background: ${F.panel2}; border-bottom: 1px solid ${F.border}; border-radius: ${F.r} ${F.r} 0 0;
  font: 780 13px/16px var(--bx-sans, system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
.edit .tb { cursor: grab; touch-action: none; }
.tb .tn { flex: 1 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tb .mk { display: inline-flex; color: ${F.muted}; }
.tb .mk.warn { color: ${F.warn}; } .tb .mk.error { color: ${F.danger}; } .tb .mk.ok { color: ${F.ok}; } .tb .mk.info { color: ${F.info}; }
.tb .chev { color: ${F.subtle}; }
.sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
.cb { position: relative; flex: 1 1 auto; min-height: 0; overflow: hidden; border-radius: 0 0 ${F.r} ${F.r}; }
.cb iframe { position: absolute; left: 0; top: 0; width: 100%; height: 100%; border: 0; display: block; background: ${F.panel}; }
.cb iframe.off { visibility: hidden; }
.dc { position: absolute; inset: 0; padding: var(--m-inset, 8px); display: flex; align-items: flex-start; gap: 6px; overflow: hidden; color: ${F.muted}; ${F.meta} }
.dc.st-warn { color: ${F.warn}; } .dc.st-error { color: ${F.danger}; }
.dc .t { overflow: hidden; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; }
.dc.wait { color: ${F.subtle}; }
.dc.loading { z-index: 1; background: ${F.panel}; }
/* a card that draws no tile (D351): switched off, or no longer in the workspace — static, its place kept */
.card.dead { border-style: dashed; border-color: ${F.strong}; background: ${F.side}; }
.card.dead .tb { background: ${F.side}; color: ${F.muted}; border-bottom-style: dashed; }
.card.dead .tb bx-tile-icon { opacity: 0.6; } /* switched off: the plate dimmed, never recoloured (D369) */
.dc.dead { color: ${F.muted}; }
.dc.dead b { color: ${F.text}; font-weight: 600; }
.dc.dead .t { -webkit-line-clamp: var(--m-lines, 3); }
.rm { position: absolute; left: -9px; top: -9px; z-index: 4; width: 20px; height: 20px; min-height: 20px; padding: 0; opacity: 0;
  background: ${F.panel}; border: 1px solid ${F.strong}; color: ${F.text}; }
.rs { position: absolute; right: 0; bottom: 0; z-index: 4; width: 16px; height: 16px; cursor: nwse-resize; opacity: 0; touch-action: none;
  background: linear-gradient(135deg, transparent 0 52%, ${F.strong} 52% 60%, transparent 60% 72%, ${F.strong} 72% 80%, transparent 80%); }
.edit .card:hover .rm, .edit .card.sel .rm, .edit .card:focus-within .rm, .edit .card:hover .rs, .edit .card.sel .rs, .edit .card:focus-within .rs { opacity: 1; }
.chip { position: absolute; right: 18px; bottom: 4px; z-index: 5; padding: 1px 6px; background: ${F.panel2}; border: 1px solid ${F.strong}; border-radius: ${F.r};
  ${F.meta} font-variant-numeric: tabular-nums; white-space: nowrap; pointer-events: none; }
.slot { position: absolute; z-index: 1; border: 1px dashed ${F.accent}; border-radius: ${F.r}; background: color-mix(in srgb, ${F.accent} 10%, transparent); pointer-events: none; }

/* ---- the inspector: the selected card, else the screen ---- */
.insp { flex: none; width: 296px; position: sticky; top: 0; box-sizing: border-box; border: 1px solid ${F.border}; border-radius: ${F.r}; background: ${F.panel};
  padding: 12px; display: flex; flex-direction: column; gap: 12px; }
button.on { border-color: ${F.accent}; }
.insp h3 { margin: 0; ${F.title} overflow-wrap: anywhere; }
.insp h3 bx-tile-icon { margin-right: 8px; }
.insp .path { color: ${F.muted}; overflow-wrap: anywhere; }
.lbl { ${F.micro} color: ${F.muted}; margin-bottom: 4px; }
.row { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.step { display: inline-flex; align-items: center; gap: 4px; }
.step button { width: ${F.ctl}; padding: 0; }
.step .v { min-width: 72px; text-align: center; font-variant-numeric: tabular-nums; }
.note { color: ${F.muted}; ${F.meta} }
.check { display: flex; align-items: flex-start; gap: 6px; margin-top: 4px; }
.check input { margin-top: 1px; }
.keys { margin: 0; display: grid; grid-template-columns: auto 1fr; gap: 4px 10px; color: ${F.muted}; ${F.meta} }
.keys dt, .keys dd { margin: 0; }
.keys kbd { ${F.mono} color: ${F.text}; white-space: nowrap; }
.metrics { display: grid; grid-template-columns: auto 1fr; gap: 2px 10px; ${F.meta} color: ${F.muted}; font-variant-numeric: tabular-nums; }
.metrics b { color: ${F.text}; font-weight: 450; }

/* ---- the tile picker (where the host has none of its own) ---- */
.pick { position: fixed; z-index: 30; width: min(360px, calc(100vw - 16px)); max-height: min(420px, calc(100vh - 16px)); display: flex; flex-direction: column;
  background: ${F.panel}; border: 1px solid ${F.strong}; border-radius: ${F.r}; box-shadow: ${F.pop}; }
.pick input { margin: 6px; }
.pick .list { overflow: auto; padding: 0 4px 4px; }
.pick .hd { ${F.micro} color: ${F.muted}; padding: 6px 8px 2px; }
.pick .it { display: flex; width: 100%; justify-content: flex-start; gap: 8px; border: 0; background: none; font-weight: 450; padding: 0 8px; min-height: 28px; }
.pick .it { align-items: center; }
.pick .it .h { margin-left: auto; color: ${F.subtle}; ${F.mono} overflow: hidden; text-overflow: ellipsis; }
.pick .it[aria-selected=true], .pick .it:hover { background: ${F.hover}; }
.pick .it:disabled { opacity: 0.55; }
.pick .none { padding: 8px; color: ${F.muted}; ${F.meta} }
.scrim { position: fixed; inset: 0; z-index: 29; }

@media (max-width: 760px) {
  .dock { position: absolute; inset: 0; width: auto !important; z-index: 20; }
  .dockgrip { display: none; }
}
@media (prefers-reduced-motion: reduce) { .card { transition: none; } }
`;

export const pageCssText = `
:host { display: flex; flex-direction: column; height: 100vh; color: ${F.text}; background: ${F.side}; ${F.ui} }
* { box-sizing: border-box; }
${controls}
.top { flex: none; display: flex; align-items: center; gap: 10px; height: 40px; padding: 0 12px; background: ${F.panel}; border-bottom: 1px solid ${F.border}; }
.top img { width: 20px; height: 20px; flex: none; }
.top .t { ${F.title} }
.top a { color: ${F.text}; ${F.meta} text-decoration: none; padding: 4px 8px; border: 1px solid ${F.strong}; border-radius: ${F.r}; }
.top a:hover { background: ${F.hover}; }
.cols { flex: 1 1 auto; display: flex; min-height: 0; }
.list { flex: none; width: 232px; overflow: auto; background: ${F.side}; border-right: 1px solid ${F.border}; padding: 8px 0; }
.list .hd { ${F.micro} color: ${F.muted}; padding: 8px 12px 4px; display: flex; align-items: center; gap: 6px; }
.list .it { display: flex; width: 100%; align-items: center; justify-content: flex-start; gap: 8px; min-height: 28px; padding: 0 12px; border: 0; border-radius: 0;
  background: none; font-weight: 450; text-align: left; }
.list .it.on { background: ${F.sel}; }
.list .it .ic { width: 20px; display: inline-flex; justify-content: center; }
.list .it .nm { flex: 1 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.list .it .ob { color: ${F.subtle}; ${F.meta} }
.list .new { margin: 8px 12px; }
.pick-row { display: none; }
.list .from { display: flex; flex-direction: column; gap: 4px; margin: 4px 12px; }
.ed { flex: 1 1 auto; min-width: 0; display: flex; }
.ed > bx-mobile-screen { flex: 1 1 auto; }
.nothing { margin: 48px auto; max-width: 440px; display: flex; flex-direction: column; gap: 12px; align-items: flex-start; color: ${F.muted}; }
.nothing b { color: ${F.text}; ${F.title} }
.msg { padding: 8px 12px; color: ${F.danger}; ${F.meta} }
@media (max-width: 720px) {
  .cols { flex-direction: column; }
  .list { display: none; }
  .pick-row { display: flex; gap: 8px; align-items: center; padding: 8px; border-bottom: 1px solid ${F.border}; background: ${F.side}; }
  .pick-row select { flex: 1 1 auto; font-family: var(--bx-sans, system-ui, sans-serif), var(--bx-emoji-font, "Apple Color Emoji", "Segoe UI Emoji", "Noto Color Emoji", sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); } /* (its options are words with a person's emoji: no element for .emo) */
}
`;
