/**
 * chat/media-css.js — how the images an agent read look (D398): in a
 * transcript (mediaCssText: `bxc-` classes, part of chatCssText) and in the
 * pop-ups of /vendor/chat/media-view.js, which have shadow roots of their
 * own (mediaViewCssText). Pure text.
 */
import { factsCssText } from '../bx-facts.js';
import { liveCssText } from '../bx-live.js';

const ui = 'var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif)';
const meta = 'var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif)';
const code = 'var(--bx-font-code, 500 13px/18px "Atkinson Hyperlegible Mono", ui-monospace, monospace)';

// a picture drawn by <bx-chat-image>: its canvas scaled into the box it is given; until it is here, and where no copy of
// it can be had ("plate"), the box is a plate in the grey of what loads
const image = `
  bx-chat-image { display: block; position: relative; box-sizing: border-box; overflow: hidden; }
  bx-chat-image:not([data-state]), bx-chat-image[data-state="plate"] { background: var(--bx-panel-2, #262730); }
  bx-chat-image > canvas { display: block; position: absolute; inset: 0; margin: auto; max-width: 100%; max-height: 100%; }
  bx-chat-image[data-state="bad"]::after { content: attr(data-word); position: absolute; inset: 0; display: grid; place-content: center; text-align: center; padding: 4px;
    font: ${meta}; color: var(--bx-muted, #A3A6B6); }
`;

export const mediaCssText = `
  /* ---- the images a call showed the agent ---- */
  ${image.trim()}
  /* a call's line ends with the picture, small, and its size; the line is no taller for it */
  .bxc-tool > summary .bxc-thumb { flex: none; width: 36px; height: 20px; margin: -1px 0; border: 1px solid var(--bx-border-strong, #666A7E); }
  .bxc-tool > summary .bxc-thumb[data-state="ok"] { background: var(--bx-code-bg, #16171D); }
  .bxc-tool > summary .bxc-thumb[data-state="bad"]::after { content: ''; }
  .bxc-tool > summary .bxc-imsize { flex: none; font: ${code}; color: var(--bx-muted, #A3A6B6); font-variant-numeric: tabular-nums; white-space: nowrap; }
  /* the opened call: the picture, at most 260px tall, and its facts */
  .bxc-shot { display: flex; flex-direction: column; align-items: flex-start; gap: 6px; min-width: 0; }
  button.bxc-shotb { display: block; box-sizing: border-box; padding: 0; margin: 0; max-width: 100%; cursor: zoom-in; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: 0; background: var(--bx-code-bg, #16171D); }
  button.bxc-shotb:hover { border-color: var(--bx-accent, #8C9BFF); }
  button.bxc-shotb > bx-chat-image { width: 100%; height: 100%; }
  .bxc-imfacts { font: ${meta}; color: var(--bx-muted, #A3A6B6); }
  .bxc-imfacts bx-icon { margin-right: 4px; vertical-align: -3px; }
  .bxc-imfacts .bxc-seen { color: var(--bx-ok, #A3CF5E); }
  /* nothing was drawn: nothing is said of what it shows */
  .bxc-shotb:has(> bx-chat-image[data-state="bad"]) + .bxc-imfacts [data-standing] { display: none; }
`;

export const mediaViewCssText = `
:host { all: initial; }
dialog { box-sizing: border-box; width: min(1680px, calc(100vw - 32px)); max-width: none; height: fit-content; max-height: calc(100vh - 32px); max-height: calc(100dvh - 32px);
  margin: auto; padding: 0; display: flex; flex-direction: column; overflow: hidden;
  background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px);
  box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6)); font: ${ui}; letter-spacing: var(--bx-tracking-ui, 0.04em); }
dialog:not([open]) { display: none; }
dialog::backdrop { background: var(--bx-scrim, rgba(0, 0, 0, 0.55)); }
dialog.large { height: calc(100vh - 32px); height: calc(100dvh - 32px); }
.hd { flex: none; display: flex; align-items: center; flex-wrap: wrap; gap: 6px 12px; min-height: 40px; box-sizing: border-box; padding: 5px 6px 5px 12px;
  background: var(--bx-panel-2, #262730); border-bottom: 1px solid var(--bx-border, #33353F); }
.ti { font: var(--bx-font-title, 780 17.5px/22px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em);
  min-width: 0; flex: 0 1 auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.meta { font: ${meta}; letter-spacing: var(--bx-tracking-meta, 0.03em); color: var(--bx-muted, #A3A6B6); font-variant-numeric: tabular-nums; white-space: nowrap; }
.sp { flex: 1; }
button { box-sizing: border-box; font: inherit; letter-spacing: inherit; min-height: var(--bx-control-h, 28px); padding: 0 10px; cursor: pointer; color: var(--bx-text, #E9EAF0);
  background: var(--bx-panel-2, #262730); border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px);
  display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }
button:hover { background: var(--bx-hover, #2A2B34); }
button:disabled { color: var(--bx-subtle, #8E91A2); border-color: var(--bx-border, #33353F); cursor: default; background: none; }
button:focus-visible { outline: 2px solid var(--bx-focus, #3DD6F5); outline-offset: -2px; }
button.x { border-color: transparent; background: none; padding: 0 6px; }
button.link { border: 0; background: none; padding: 0; min-height: 0; color: var(--bx-link, #8C9BFF); white-space: normal; }
button.link:hover { text-decoration: underline; background: none; }
.seg { display: inline-flex; }
.seg button + button { margin-left: -1px; }
.seg button[aria-pressed=true] { background: var(--bx-selection, #262C5C); color: var(--bx-selection-text, #E9EAF0); border-color: var(--bx-accent, #8C9BFF); position: relative; }
.bd { flex: 1; min-height: 0; overflow: auto; outline: none; }
.ft { flex: none; display: flex; align-items: center; flex-wrap: wrap; gap: 6px 12px; padding: 6px 12px; border-top: 1px solid var(--bx-border, #33353F); background: var(--bx-panel-2, #262730); }
.ft:empty { display: none; }
${factsCssText.trim()}
.facts { font: ${meta}; letter-spacing: var(--bx-tracking-meta, 0.03em); color: var(--bx-muted, #A3A6B6); font-variant-numeric: tabular-nums; }
.facts bx-icon { margin-right: 4px; vertical-align: -3px; }
.bxc-seen { color: var(--bx-ok, #A3CF5E); }
/* the gallery: it hangs from the top, so what is read back while it is up makes it longer and moves nothing in it */
dialog.gallery { margin-top: 16px; }
.grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 1fr)); gap: 14px 12px; padding: 12px; }
.it { min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.pic { display: block; width: 100%; height: auto; aspect-ratio: 16 / 9; padding: 0; cursor: zoom-in; background: var(--bx-code-bg, #16171D); border: 1px solid var(--bx-border, #33353F); border-radius: 0; }
.pic:hover { border-color: var(--bx-accent, #8C9BFF); background: var(--bx-code-bg, #16171D); }
.pic > bx-chat-image { width: 100%; height: 100%; }
.none { display: grid; place-content: center; justify-items: center; gap: 4px; text-align: center; cursor: default; padding: 8px; box-sizing: border-box; color: var(--bx-muted, #A3A6B6); font: ${meta}; }
.none:hover { border-color: var(--bx-border, #33353F); }
.nm { font: ${code}; letter-spacing: var(--bx-tracking-code, -0.025em); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-top: 2px; }
.empty { padding: 24px 12px; color: var(--bx-muted, #A3A6B6); }
/* one image, large: its box is made from its size (--iw, --ih) before a byte of it is here, and what is drawn in it — a copy enlarged, then the picture — fills that box */
.vw { flex: 1; min-height: 0; display: flex; }
.vw > .bd { min-width: 0; }
.stage { display: grid; place-items: center; min-width: 100%; min-height: 100%; box-sizing: border-box; padding: 12px; }
.large .bd { background: var(--bx-code-bg, #16171D); }
.large .bd:not(.act) { overflow: hidden; }
.large .bd:not(.act) .stage { height: 100%; container-type: size; }
.stage img { display: block; box-sizing: border-box; outline: 1px solid var(--bx-border-strong, #666A7E); background: var(--bx-panel-2, #262730); object-fit: contain;
  width: min(var(--iw) * 1px, 100cqw, 100cqh * var(--iw) / var(--ih)); height: auto; aspect-ratio: var(--iw) / var(--ih); }
.act .stage img { width: calc(var(--iw) * 1px); }
.stage img.any { width: 100%; height: 100%; aspect-ratio: auto; } /* its size not known: the view's, and it stays that */
.wait { color: var(--bx-muted, #A3A6B6); }
.err { color: var(--bx-danger, #FF7A7A); }
${liveCssText.trim()}
@media (max-width: 600px) {
  dialog, dialog.large { width: calc(100vw - 16px); height: calc(100vh - 16px); height: calc(100dvh - 16px); max-height: none; }
  dialog.gallery { margin-top: 8px; }
  .grid { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px 8px; padding: 8px; }
}
${image.trim()}
`;
