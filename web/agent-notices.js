/**
 * agent-notices.js — the Agent tab's "Don't show this again" on xbin's own
 * lines (the chat kit's ChatCtx.noticeDismiss, /vendor/chat/views.js
 * noticeView).
 *
 * xbind marks a notice that is information alone — who serves the
 * session's model calls and why, what it signs in with, a base image that
 * moved — with `info` (docs/protocol/agents.md → notice). Such a line has a
 * small ×; pressing it hides the line in this session and in every session
 * that says the same words (agent-fold.js noticeOffer, bx-dismiss.js
 * noticeKey), sub-agents' and past sessions' included, on every device of
 * the person's: their `dismissed` pref, kind `notices`, through the page's
 * one store (/vendor/bx-requests.js dismissalStore), whose `prefs` event
 * tells their other pages. The same facts stay in the session's header
 * (who serves its model calls, its sign-in chip). The shell's settings
 * window, Notifications, counts them and brings them back.
 *
 * A line the tab hides keeps its row, keyed and empty, so the transcript's
 * window (/vendor/chat/window.js) and the reader's view don't move; the
 * tab's ChatCtx.rev moves for every notice when the dismissals change
 * (epoch), so their rows are drawn again.
 */
import { dismissalStore } from '/vendor/bx-requests.js';
import { dismissNotice, isDismissed, noticeStale } from '/vendor/bx-dismiss.js';
import { noticeOffer } from '/vendor/agent-fold.js';

export const NOTICE_WORDS = Object.freeze({
  label: "Don't show this again",
  title: "Don't show this again: hide this line here and in every session that says the same, on all your devices (Settings, Notifications brings it back)",
});

/**
 * agentNotices(changed, gone) → the tab's side: connect() follows the
 * person's dismissals (changed() when they change), disconnect() stops;
 * hook(b) is ChatCtx.noticeDismiss; epoch moves with every change.
 * gone(): a line was dismissed here (the tab puts the focus back in its
 * message box: the pressed button is gone with its line).
 */
export function agentNotices(changed, gone = () => {}) {
  let d = null, epoch = 0, off = null;
  const renewed = new Set(); // keys renewed from this page (noticeStale): once each
  const change = (fn) => dismissalStore().change(fn);
  return {
    get epoch() { return epoch; },
    connect() { off ??= dismissalStore().subscribe((v) => { d = v; epoch++; changed(); }); },
    disconnect() { off?.(); off = null; },
    hook(b) {
      const o = noticeOffer(b, d);
      if (!o) return null;
      if (o.hidden && !renewed.has(o.key) && noticeStale(d, o.key)) { // still said: kept hidden past the bound's age
        renewed.add(o.key);
        change((v) => (isDismissed(v, 'notices', o.key) ? dismissNotice(v, o.key) : v));
      }
      return { hidden: o.hidden, ...NOTICE_WORDS, dismiss: () => { change((v) => dismissNotice(v, o.key)); gone(); } };
    },
  };
}
