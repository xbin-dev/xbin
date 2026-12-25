/**
 * xb/render-pager.js — `pager`
 * in the reference renderer (D419; docs/native-patterns.md).
 */
import { css } from '/vendor/lit-all.min.js';
import { html } from '/vendor/xb/render-base.js';

function pager(n) {
  return html`<xb-pager data-k=${n.k}></xb-pager>`;
}

export const PAGER = { pager };

export const PAGER_CSS = css``;
