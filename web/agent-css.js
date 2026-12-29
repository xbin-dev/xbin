/**
 * agent-css.js — <bx-agent>'s own styles (the Agent tab, D74; Base Two,
 * D184): the element's frame around the transcript — the scroller, the foot
 * with the session's status as a square with its word, the hints. What the
 * transcript and the message box draw is the chat kit's one stylesheet now
 * (/vendor/chat/css.js, D224: the classes that start with `bxc-`), which
 * bx-agent.js adopts beside this one.
 */
import { css } from '/vendor/lit-all.min.js';

export const agentCss = css`
  :host { display: flex; flex-direction: column; height: 100%; min-height: 0;
    background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0);
    font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
  button, select, textarea { font: inherit; letter-spacing: inherit; }
  :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px);
    box-shadow: var(--bx-focus-halo, 0 0 0 2px #0B0C12); }
  /* overflow-anchor: none — the element anchors itself, the same on every
     engine (Safari has no native scroll anchoring) */
  .scroll { flex: 1; box-sizing: border-box; min-height: min(72px, 38%); overflow-y: auto; padding: 12px; --bxc-top: -12px; overflow-anchor: none; }
  /* the foot is as tall as what is in it, as far as the pane has room beside the conversation's share: in a short one
     what stands over the message line scrolls, and the line stays whole at the bottom (agent-foot-room.js). The message
     box is no box of its own here, so that its line sticks to the foot, on the tab's own ground (whoever holds the tab
     may give it one), which starts a little over it: in the gap under what is above */
  .foot { flex: 0 1 auto; min-height: 0; overflow: hidden auto; border-top: 1px solid var(--bx-border, #33353F); padding: 8px 12px 0; background: inherit; }
  .foot bx-chat-composer { display: contents; background: inherit; }
  .foot .bxc-compose { position: sticky; bottom: 0; z-index: 1; margin-top: -4px; padding: 4px 0 8px; background: inherit; }
  .foot .bxc-compose textarea::placeholder { white-space: nowrap; } /* an empty box is one line high, however narrow: a second one made it two, or showed its upper edge */
  /* Jump to latest hangs over the conversation's end, outside the foot, which cuts off what leaves it */
  .over { flex: none; position: relative; height: 0; }
  /* the status line: a part that doesn't fit goes under the others whole, never squeezed into a column beside
     them; an error's long path breaks anywhere */
  .status { font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); font-variant-numeric: tabular-nums; color: var(--bx-muted, #A3A6B6);
    display: flex; flex-wrap: wrap; align-items: center; gap: 2px 8px; margin-bottom: 6px; min-height: 16px; }
  /* the session's state: an 8px square beside its word (R2, R6) */
  .status .dot { width: 8px; height: 8px; background: var(--bx-muted, #A3A6B6); flex: none; }
  .status .dot.running { background: var(--bx-part-tab-agent, #DB0072); }
  .status .dot.waiting_permission { background: var(--bx-warn, #F2994A); }
  .status .dot.idle, .status .dot.exited, .status .dot.restarting { background: none; box-shadow: inset 0 0 0 1px var(--bx-muted, #A3A6B6); }
  .status .dot.error { background: var(--bx-danger, #FF7A7A); }
  .status .err { color: var(--bx-danger, #FF7A7A); min-width: 0; overflow-wrap: anywhere; }
  .status .signin-chip.warn { color: var(--bx-warn, #F2994A); }
  .status bx-agent-signin.signins { margin-left: auto; }
  .status button.diagnose, .status button.media { margin-left: auto; display: inline-flex; align-items: center; gap: 4px; background: none; border: 0; padding: 0 2px; min-height: 0;
    color: var(--bx-muted, #A3A6B6); font: inherit; letter-spacing: inherit; cursor: pointer; border-radius: var(--bx-radius, 2px); }
  .status button.diagnose:hover, .status button.media:hover { color: var(--bx-text, #E9EAF0); }
  .status bx-agent-signin.signins ~ button, .status button.media ~ button.diagnose { margin-left: 0; }
  .status .flat { display: contents; }
  .status .tail { margin-left: auto; display: flex; flex-wrap: wrap; justify-content: flex-end; align-items: center; gap: 2px 8px; min-width: 0; } /* beside a session's tiles there is seldom room for both: they go under them together */
  .status button.media .n { padding: 0 5px; background: var(--bx-panel-2, #262730); color: var(--bx-text, #E9EAF0); }
  .status button.trust-again { background: none; border: 0; padding: 0; min-height: 0; color: var(--bx-accent, #8C9BFF); font: inherit; letter-spacing: inherit; text-decoration: underline; cursor: pointer; }
  .hint { color: var(--bx-muted, #A3A6B6); }
  /* signed out (the kit's card): Sign in the primary action */
  .bxc-signin button { box-sizing: border-box; min-height: var(--bx-control-h, 28px); padding: 0 11px; font-weight: 600; cursor: pointer; white-space: nowrap;
    border: 1px solid var(--bx-border-strong, #666A7E); background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); border-radius: var(--bx-radius, 2px); }
  .bxc-signin button.bxc-primary { border-color: var(--bx-accent, #8C9BFF); background: var(--bx-accent, #8C9BFF); color: var(--bx-accent-ink, #0B0C12); }
  .status.signed { color: var(--bx-ok, #A3CF5E); }
  /* why a session whose coding agent ended before it answered ended (D329): xbind's words in full, selectable */
  .status.ended .why { flex-basis: 100%; margin: 4px 0 0; color: var(--bx-text, #E9EAF0); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; -webkit-user-select: text; cursor: text; }
  .status.ended button { margin-left: auto; box-sizing: border-box; min-height: var(--bx-control-h, 28px); padding: 0 11px; cursor: pointer; font-weight: 600; white-space: nowrap;
    border: 1px solid var(--bx-accent, #8C9BFF); background: var(--bx-accent, #8C9BFF); color: var(--bx-accent-ink, #0B0C12); border-radius: var(--bx-radius, 2px); }
  .status.ended button:hover { background: var(--bx-accent-hover, #A9B4FF); border-color: var(--bx-accent-hover, #A9B4FF); }
`;
