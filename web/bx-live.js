/**
 * bx-live.js — the live marks (D313): one way, everywhere, to say "something
 * related to this is running in the background" and "this waits for you".
 *
 *   .bx-working    a 2px line that keeps moving along the element's top edge:
 *                  work goes on that this element stands for (a coding agent
 *                  in a tile, a backend that is starting, a page that loads).
 *                  In the accent; with `agent` beside it, in the agent field
 *                  (the work is a coding agent's). The one sanctioned loop
 *                  (docs/design.md rule 10); a still line under reduced motion.
 *   .bx-needs-you  a 2px rule on the left edge in the warning colour, on the
 *                  warning's tint: the element waits for the person. Drawn by
 *                  ::after under the content and over the element's own
 *                  background, so a card that sets `background` still shows it.
 *
 * Both go beside the words that name the state, never instead of them.
 *
 * Documents get the rules from /vendor/theme.css (between its bx-live
 * markers). A shadow root can't see a document's sheet, so the same rules are
 * here as a string — lit: `unsafeCSS(liveCssText)` in the component's styles
 * (hack/live-css.test.mjs keeps the two identical). Dependency-free.
 */

const LIVE = 'var(--bx-live, var(--bx-accent, #8C9BFF))';
const WARN = 'var(--bx-warn, #F2994A)';

export const liveCssText = `
.bx-working { position: relative; }
.bx-working::before {
  content: ""; position: absolute; z-index: 1; top: 0; left: 0; right: 0; height: 2px; pointer-events: none;
  background: linear-gradient(${LIVE}, ${LIVE}) no-repeat -43% 0 / 30% 100%;
  animation: bx-live-go 2.2s var(--bx-ease-in-out, cubic-bezier(0.65, 0, 0.35, 1)) infinite;
}
.bx-working.agent { --bx-live: var(--bx-part-tab-agent, #DB0072); }
@keyframes bx-live-go { from { background-position: -43% 0; } to { background-position: 143% 0; } }
.bx-needs-you { position: relative; isolation: isolate; }
.bx-needs-you::after {
  content: ""; position: absolute; z-index: -1; inset: 0; border-radius: inherit; pointer-events: none;
  background: linear-gradient(${WARN}, ${WARN}) no-repeat 0 0 / 2px 100%, var(--bx-warn-bg, #382F2C);
}
@media (prefers-reduced-motion: reduce) {
  .bx-working::before { animation: none; background-size: 100% 100%; background-position: 0 0; opacity: 0.6; }
}
`;
