/**
 * agent-tip.js — tips in xbin's own agent chrome (/vendor/agent-tip.js,
 * D414): the kit's tip.js, with who opens a tip's page of the docs where
 * this document may, and one rule for how a word that has a tip looks.
 *
 * A control says what it does by its label; its tip goes on the row that
 * holds it, so that the control's own focus shows it too.
 */
import { css } from '/vendor/lit-all.min.js';
import '/vendor/chat/tip.js';

/** tipCss: a word (not a control) that has a tip, dotted under. */
export const tipCss = css`
  h4[data-tip], .bxs-row[data-tip] .bxs-name, .tipped { cursor: help; text-decoration: underline dotted var(--bx-border-strong, #666A7E); text-underline-offset: 3px; }
`;
