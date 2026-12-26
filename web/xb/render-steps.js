/**
 * xb/render-steps.js — `steps` and `dock` in the reference renderer (D425;
 * docs/native-patterns.md "An agent's conversation"): the work behind an
 * answer folded to one line, and what waits for the person over the composer.
 */
import { css } from '/vendor/lit-all.min.js';
import { html, kids } from '/vendor/xb/render-base.js';

export const STEPS = {
  steps: (n, cx) => html`<xb-steps data-k=${n.k}>${kids(n).map((c) => cx.node(c))}</xb-steps>`,
  dock: (n, cx) => html`<xb-dock data-k=${n.k}>${kids(n).map((c) => cx.node(c))}</xb-dock>`,
};

export const STEPS_CSS = css`
  xb-steps, xb-dock { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
`;
