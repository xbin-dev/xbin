/**
 * xb/render-fields.js — `tokenfield`
 * in the reference renderer (D419; docs/native-patterns.md).
 */
import { css } from '/vendor/lit-all.min.js';
import { html } from '/vendor/xb/render-base.js';

function tokenfield(n) {
  return html`<xb-tokenfield data-k=${n.k}></xb-tokenfield>`;
}

export const FIELDS = { tokenfield };

export const FIELDS_CSS = css``;
