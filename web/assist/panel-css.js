/**
 * assist/panel-css.js — <bx-assist>'s own styles (the Assistant tab, D287):
 * its bar (the model, New chat), the scroller around the transcript, the
 * files it proposed changes to, the parts added to the next message, the
 * foot. What the transcript and the message box draw is the chat kit's
 * stylesheet (/vendor/chat/css.js), adopted beside this one. Every value is
 * a theme token with Concrete Night's value as its fallback.
 */
import { css } from '/vendor/lit-all.min.js';

export const assistCss = css`
  :host { display: flex; flex-direction: column; height: 100%; min-height: 0; box-sizing: border-box;
    background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0);
    font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
  button, select, textarea { font: inherit; letter-spacing: inherit; }
  :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px);
    box-shadow: var(--bx-focus-halo, 0 0 0 2px #0B0C12); }
  .bar { flex: none; display: flex; align-items: center; gap: 8px; padding: 6px 12px; min-height: var(--bx-row, 28px);
    border-bottom: 1px solid var(--bx-border, #33353F); background: var(--bx-panel-2, #262730); }
  .bar label { display: flex; align-items: center; gap: 6px; min-width: 0; flex: 1; color: var(--bx-muted, #A3A6B6); }
  .bar select { min-width: 0; max-width: 100%; flex: 0 1 auto; box-sizing: border-box; min-height: var(--bx-control-h, 28px); padding: 0 6px;
    background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
  button.quiet { display: inline-flex; align-items: center; gap: 6px; box-sizing: border-box; min-height: var(--bx-control-h, 28px); padding: 0 10px;
    background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); border: 1px solid var(--bx-border-strong, #666A7E);
    border-radius: var(--bx-radius, 2px); cursor: pointer; font-weight: 600; white-space: nowrap; }
  button.quiet:hover { background: var(--bx-hover, #2A2B34); }
  button.quiet:disabled { opacity: 0.5; cursor: default; }
  .scroll { flex: 1; min-height: 0; overflow-y: auto; padding: 12px; overflow-anchor: none; }
  .empty { color: var(--bx-muted, #A3A6B6); max-width: 46ch; margin: 24px auto; display: grid; gap: 8px; }
  .empty .lead { font: var(--bx-font-title, 780 17.5px/22px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); color: var(--bx-text, #E9EAF0); }
  .empty code { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); font-size: var(--bx-mono-size, 13px); color: var(--bx-text, #E9EAF0); }
  .empty kbd { font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em);
    border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); padding: 0 4px; color: var(--bx-text, #E9EAF0); }
  .foot { flex: none; border-top: 1px solid var(--bx-border, #33353F); padding: 8px 12px; display: grid; gap: 8px; }
  .sec { font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em);
    text-transform: uppercase; color: var(--bx-muted, #A3A6B6); }
  .files { display: grid; gap: 2px; max-height: 30vh; overflow-y: auto; }
  /* a file's row: its name keeps 12 characters' room beside the counts and the state, or they go under it */
  .file { display: flex; flex-wrap: wrap; align-items: center; gap: 0 8px; min-height: var(--bx-row, 28px); padding: 0 6px; text-align: left; width: 100%; box-sizing: border-box;
    background: none; border: 0; border-radius: var(--bx-radius, 2px); color: var(--bx-text, #E9EAF0); cursor: pointer; }
  .file:hover { background: var(--bx-hover, #2A2B34); }
  .file .p { flex: 1 1 12ch; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); font-size: var(--bx-mono-size, 13px); }
  .file .n { flex: none; font-variant-numeric: tabular-nums; color: var(--bx-muted, #A3A6B6); }
  .file .n .a { color: var(--bx-diff-add, #5EDBA5); }
  .file .n .d { color: var(--bx-diff-del, #FF8F8F); }
  .file .st { flex: none; display: inline-flex; align-items: center; gap: 4px; color: var(--bx-muted, #A3A6B6); }
  .file .st.pending { color: var(--bx-warn, #F2994A); }
  .file .st.all { color: var(--bx-ok, #A3CF5E); }
  .file .st.failed { color: var(--bx-danger, #FF7A7A); }
  .blocked { display: grid; grid-template-columns: auto 1fr; gap: 4px 8px; padding: 8px; border: 1px solid var(--bx-border, #33353F);
    border-radius: var(--bx-radius, 2px); background: var(--bx-warn-bg, #382F2C); color: var(--bx-text, #E9EAF0); }
  .blocked bx-icon { color: var(--bx-warn, #F2994A); margin-top: 1px; }
  .blocked .admin { grid-column: 2; color: var(--bx-muted, #A3A6B6); }
  .blocked a { color: var(--bx-link, #8C9BFF); }
  .ro { display: flex; align-items: flex-start; gap: 8px; color: var(--bx-muted, #A3A6B6); }
  .ro bx-icon { flex: none; margin-top: 1px; }
  .parts { display: flex; flex-wrap: wrap; gap: 6px; }
  .part { display: inline-flex; align-items: center; gap: 4px; max-width: 100%; padding: 0 2px 0 8px; min-height: 24px; box-sizing: border-box;
    border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730);
    font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
  .part span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .part button { display: inline-flex; background: none; border: 0; padding: 2px; cursor: pointer; color: var(--bx-muted, #A3A6B6); border-radius: var(--bx-radius, 2px); }
  .part button:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-hover, #2A2B34); }
  .status { display: flex; align-items: center; gap: 8px; min-height: 16px; color: var(--bx-muted, #A3A6B6);
    font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); font-variant-numeric: tabular-nums; }
  .status .grow { flex: 1; }
`;
