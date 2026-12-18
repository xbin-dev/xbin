/**
 * /vendor/agent-armed.js — how xbin's own chrome holds a control that
 * widens what something may do until it is the person's deliberate click:
 * the approval sheet's Allow (bx-agent-approve.js), a preference that
 * widens (WidenGuard there), "Trust this tile" (agent-signin.js).
 *
 *   uncovered(el)        the person can see el, nothing is drawn over it, and
 *                        their attention has been on the page for ARM_MS
 *                        (settled()): every control that widens asks it at
 *                        the click
 *   settled()            the document has been visible and focused, and no
 *                        panel of approvals has opened, for ARM_MS
 *   unsettle()           a panel that holds approvals came into view (the
 *                        agent's dock opening): everything armed waits again
 *   onUnsettled(f)       f runs at each unsettle() and each return of the
 *                        person's attention — a component re-arms what it
 *                        draws, so a control never LOOKS ready while it isn't
 *   ArmedButtons(host)   a lit controller: every button the host marks
 *                        data-armed answers only ARM_MS after it appears,
 *                        to the person's own click (isTrusted) while the
 *                        window has their attention and nothing covers it —
 *                        never to Enter — and again after the button's
 *                        data-armed value changes (what it stands for
 *                        changed). Bind @click=${(e) => { if
 *                        (!armed.may(e)) return; … }} @keydown=${armed.key};
 *                        the button carries aria-disabled until it is armed.
 */

/** ARM_MS: how long after it appears a widening control answers nothing (the chrome's CHOICES.armMs). */
export const ARM_MS = 600;

// ---- the person's attention ----
// A control that widens answers only once it has been in front of the person for ARM_MS. "In front of" needs the
// document visible and focused, and the panel that holds the control shown: a clock that ran while the tab was
// hidden, the window was behind another, or the agent's dock was closed would arm the control unseen — and the
// click that brings it back (the one that focuses the window, the next one after the dock opens) would land on a
// live Allow that nobody has read. So each return of attention, and each opening of a panel of approvals
// (unsettle()), starts the wait again for EVERY armed control: they all ask uncovered() at the click (D302).
// (asked of a real page: a test's stand-in for document has no hasFocus — there the page is attended while visible)
const attending = () => typeof document !== 'undefined' && document.visibilityState === 'visible' && (typeof document.hasFocus !== 'function' || document.hasFocus());
let settledAt = performance.now(), wasAttending = attending();
const unsettled = new Set();

/** unsettle(): something just came into view that holds approvals — every armed control waits ARM_MS again. */
export function unsettle() {
  settledAt = performance.now();
  for (const f of [...unsettled]) { try { f(); } catch { /* a listener's own */ } }
}

/** settled(): the person's attention has been here, with nothing newly shown, for ARM_MS. */
export const settled = () => attending() && performance.now() - settledAt >= ARM_MS;

/** onUnsettled(f): f at each unsettle() and each return of attention; returns the way to stop. */
export function onUnsettled(f) { unsettled.add(f); return () => unsettled.delete(f); }

// (focus moving into a frame of this page blurs the window but the document still has focus: that is no leaving)
const attention = () => { const now = attending(); if (now && !wasAttending) unsettle(); wasAttending = now; };
if (typeof document !== 'undefined' && typeof document.addEventListener === 'function' && typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
  document.addEventListener('visibilitychange', attention);
  window.addEventListener('focus', attention);
  window.addEventListener('blur', attention);
  window.addEventListener('pageshow', attention);
}

/** uncovered(el): the person can see el, nothing is drawn over its middle — through every shadow root on the way — and their attention has been here for ARM_MS (settled()). */
export function uncovered(el) {
  if (!el || !el.isConnected || !settled()) return false;
  const r = el.getBoundingClientRect();
  if (r.width < 4 || r.height < 4) return false;
  const x = r.left + r.width / 2, y = r.top + r.height / 2;
  let at = document.elementFromPoint(x, y);
  for (let i = 0; at && at.shadowRoot && i < 16; i++) {
    const inner = at.shadowRoot.elementFromPoint(x, y);
    if (!inner || inner === at) break;
    at = inner;
  }
  return !!at && (at === el || el.contains(at));
}

/**
 * guardCtx(host): a chat kit host's guard for what the kit draws that allows something (ChatCtx.mayAllow, settledAt —
 * /vendor/chat/asks.js permGroupView): mayAllow(e) is the person's own click on a control nothing covers, the window
 * theirs for ARM_MS; settledAt() when their attention last came back — the host is drawn again then, so a control never
 * looks armed while it isn't.
 */
export function guardCtx(host) {
  let at = 0;
  const ref = new WeakRef(host);
  const off = onUnsettled(() => { at = performance.now(); const h = ref.deref(); if (h) h.requestUpdate(); else off(); });
  return { mayAllow: (e) => !!e && e.isTrusted && document.hasFocus() && uncovered(e.currentTarget), settledAt: () => at };
}

export class ArmedButtons {
  constructor(host) { this.host = host; this.seen = new WeakMap(); host.addController(this); }
  hostConnected() { this.off = onUnsettled(() => this.rearm()); }
  hostDisconnected() { this.off?.(); this.off = null; }
  /** rearm(): every button waits again (the person's attention came back, a panel of approvals opened). */
  rearm() { this.seen = new WeakMap(); this.host.requestUpdate(); }
  // a button is armed for what it stood for when it appeared: its data-armed value is a key of that (a card's basis, what it
  // lists). lit reuses the element when the card redraws, so a NEW key — the question changed under the person, more names
  // were shown — makes the same button wait again: what they click is never something that slid in under their pointer
  hostUpdated() {
    for (const el of this.host.renderRoot.querySelectorAll('[data-armed]')) {
      const key = el.getAttribute('data-armed') || '', was = this.seen.get(el);
      if (was && was.key === key) continue;
      this.seen.set(el, { at: performance.now(), key });
      el.setAttribute('aria-disabled', 'true');
      setTimeout(() => { if (el.isConnected && this.armed(el)) el.setAttribute('aria-disabled', 'false'); }, ARM_MS + 10);
    }
  }
  armed(el) { const s = this.seen.get(el); return !!s && s.key === (el.getAttribute('data-armed') || '') && performance.now() - s.at >= ARM_MS; }
  /** may(e): this click is the person's own, on an armed button nothing covers. */
  may(e) { return !!e && e.isTrusted && this.armed(e.currentTarget) && document.hasFocus() && uncovered(e.currentTarget); }
  key = (e) => { if (e.key === 'Enter') e.preventDefault(); };
}
