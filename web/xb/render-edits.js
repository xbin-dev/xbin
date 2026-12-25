/**
 * xb/render-edits.js — `edits`
 * in the reference renderer (D419; docs/native-patterns.md).
 */
import { css } from '/vendor/lit-all.min.js';
import { html } from '/vendor/xb/render-base.js';

function edits(n) {
  return html`<xb-edits data-k=${n.k}></xb-edits>`;
}

export const EDITS = { edits };

export const EDITS_CSS = css``;
