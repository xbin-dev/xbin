/**
 * xb/render-lists.js — `separator`
 * in the reference renderer (D419; docs/native-patterns.md).
 */
import { css } from '/vendor/lit-all.min.js';
import { html } from '/vendor/xb/render-base.js';

function separator(n) {
  return html`<xb-separator data-k=${n.k}></xb-separator>`;
}

export const LISTS = { separator };

export const LISTS_CSS = css``;
