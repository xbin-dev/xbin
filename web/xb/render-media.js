/**
 * xb/render-media.js — `files`, `player` and `map`
 * in the reference renderer (D419; docs/native-patterns.md).
 */
import { css } from '/vendor/lit-all.min.js';
import { html } from '/vendor/xb/render-base.js';

function files(n) {
  return html`<xb-files data-k=${n.k}></xb-files>`;
}

function player(n) {
  return html`<xb-player data-k=${n.k}></xb-player>`;
}

function mapPrim(n) {
  return html`<xb-map data-k=${n.k}></xb-map>`;
}

export const MEDIA = { files, player, map: mapPrim };

export const MEDIA_CSS = css``;
