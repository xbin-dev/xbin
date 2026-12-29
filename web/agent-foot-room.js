/**
 * agent-foot-room.js — the Agent tab's foot in a pane too short for all of it
 * (/vendor/agent-foot-room.js): the message line stands at the pane's bottom,
 * whole, the conversation keeps a share of its own, and what stands over the
 * line (the session's status, the pickers, held messages, a card to sign in)
 * scrolls in what is left between the two (agent-css.js).
 *
 *   footRoom(foot)   what comes up over the line is scrolled to as it comes, and
 *                    as the pane gets shorter: a message held, the command menu,
 *                    an answer, a card, an error; once all of it is gone the
 *                    status shows again
 */

const COMES = '.bxc-queued, .bxc-qchip, .bxc-staged, .bxc-slash, .bxc-slash-hint, .bxc-help, .bxc-notice, .bxc-signin, .err, .ended, bx-agent-signin:not(.signins)';
const known = new WeakSet();

export function footRoom(foot) {
  if (!foot || known.has(foot)) return;
  known.add(foot);
  const show = (el) => {
    foot.style.scrollPaddingBottom = `${foot.querySelector('.bxc-compose')?.offsetHeight || 0}px`; // the line lies over the scrolled part's end
    if (el?.isConnected && foot.scrollHeight > foot.clientHeight) el.scrollIntoView({ block: 'nearest' });
  };
  new ResizeObserver(() => show([...foot.querySelectorAll(COMES)].pop())).observe(foot);
  let next = null;
  new MutationObserver((list) => {
    const comes = (n) => n.nodeType === 1 && n.matches(COMES);
    let gone = false;
    for (const m of list) { next = [...m.addedNodes].findLast(comes) || next; gone ||= [...m.removedNodes].some(comes); }
    if (gone && !foot.querySelector(COMES)) foot.scrollTop = 0;
    if (next) requestAnimationFrame(() => { const el = next; next = null; show(el); }); // (a card draws itself first)
  }).observe(foot, { childList: true, subtree: true });
}
