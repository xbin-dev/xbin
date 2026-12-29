/**
 * bx-agent-permits.js — <bx-agent-permits>: a tile agent's permission
 * requests, answered where the person already is (D243). A session the
 * person's workspace agent started asks before it edits or runs (its mode
 * asks); the dock's Needs you draws each request here — xbin's own chrome,
 * with the chat kit's permission card (/vendor/chat/asks.js: what the tile
 * window's Agent tab draws): the call, what exactly would run, and the
 * coding agent's own options ("Allow once", "Allow always" — offered
 * only where xbind can scope it to a session rule —, "Reject").
 *
 * The answer is the person's own: POST
 * /api/xbin/term/sessions/<id>/permissions/<pid> with this document's
 * session — the route the Agent tab uses. The workspace agent can't answer
 * (xbind refuses its credential and its page), and nothing here comes from
 * the agent's page: the element reads the session from xbind itself.
 *
 * Armed like every control of xbin's that allows something. The agent's
 * page may open the tray when it likes, and the coding agent it briefed
 * decides when a request appears — so a click on its way elsewhere must
 * not land on "Allow": a choice is taken only from the person's own click
 * (isTrusted), CHOICES.armMs after the card last changed (a new request, the
 * tray opened, a page's message: rearm()), with the document focused and
 * the button uncovered; Enter never chooses. Until then the buttons read
 * aria-disabled and the host has no [armed].
 *
 * Who may answer is xbind's rule (the session's own person, or an admin:
 * POST …/permissions/<pid> refuses anyone else, every option alike); the
 * card is drawn only where xbind hands this document the request — for
 * whoever may answer all of it.
 *
 *   properties  session (xbind's session id), agentName
 *   methods     rearm()
 *   events      bx-agent-permitted {session, pid}   (an answer went)
 */
import { LitElement, html, css, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { permView } from '/vendor/chat/asks.js';
import { permGroup } from '/vendor/chat/permgroup.js';
import { uncovered, onUnsettled } from '/vendor/bx-agent-approve.js';
import { CHOICES } from '/vendor/agent-chrome-words.js';
import { chatCssText } from '/vendor/chat/css.js';
import { placeOf } from '/vendor/several-place.js';

const POLL_MS = 1500; // the next request of the same turn follows an answer; nothing pushes it here

export class BxAgentPermits extends LitElement {
  static properties = { session: { type: String }, agentName: { type: String, attribute: 'agent-name' }, armed: { type: Boolean, reflect: true }, _perms: { state: true }, _err: { state: true } };
  static styles = [unsafeCSS(chatCssText), css`:host { display: block; } .none { font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-muted, #A3A6B6); padding: 4px 0; }
    :host(:not([armed])) .bxc-btns button { opacity: 0.55; }
    .err { font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); color: var(--bx-danger, #FF7A7A); } .bxc-perm { margin-top: 6px; }`];

  constructor() {
    super();
    this.session = ''; this.agentName = ''; this.armed = false; this._perms = null; this._err = ''; this._timer = 0; this._armTimer = 0; this._bags = new Map(); this._open = new Map();
  }

  connectedCallback() {
    super.connectedCallback(); this.rearm(); this._read(); this._timer = setInterval(() => this._read(), POLL_MS);
    this._offSettle = onUnsettled(() => this.rearm()); // back in front of the person: the card waits again
  }
  disconnectedCallback() { super.disconnectedCallback(); clearInterval(this._timer); clearTimeout(this._armTimer); this._offSettle?.(); this._offSettle = null; }

  createRenderRoot() {
    const root = super.createRenderRoot();
    // before the kit's own handlers: a choice that isn't the person's armed click goes nowhere
    root.addEventListener('click', (e) => {
      const btn = e.composedPath().find((n) => n instanceof HTMLElement && n.localName === 'button' && n.closest && n.closest('.bxc-btns'));
      if (!btn) return;
      if (e.isTrusted && this.armed && document.hasFocus() && uncovered(btn)) return;
      e.preventDefault(); e.stopImmediatePropagation();
    }, true);
    root.addEventListener('keydown', (e) => {
      if (e.key !== 'Enter') return;
      if (e.composedPath().some((n) => n instanceof HTMLElement && n.localName === 'button' && n.closest && n.closest('.bxc-btns'))) { e.preventDefault(); e.stopImmediatePropagation(); }
    }, true);
    return root;
  }

  /** rearm(): the card waits again — it shows something new, or something else just brought it into view. */
  rearm() {
    this.armed = false; this._armedFrom = performance.now(); // (a group's controls wait from here too)
    clearTimeout(this._armTimer);
    this._armTimer = setTimeout(() => { this.armed = true; }, CHOICES.armMs);
  }
  updated(ch) {
    if (ch.has('session')) this._read();
    // (a group of requests arms its own Allow and "always", data-armed: what they stand for may change under the card)
    for (const b of this.renderRoot.querySelectorAll('.bxc-btns button')) if (!b.hasAttribute('data-armed')) b.setAttribute('aria-disabled', this.armed ? 'false' : 'true');
  }

  async _read() {
    if (!this.session) return;
    try {
      const r = await fetch(`/api/xbin/term/sessions/${encodeURIComponent(this.session)}`, { headers: { accept: 'application/json' } });
      if (!r.ok) { if (r.status === 404) this._perms = []; return; }
      const j = await r.json();
      this._row = j; // (its tiles, where it has several: which one a request is about)
      const next = Array.isArray(j.permissions) ? j.permissions : [];
      if (JSON.stringify(next.map((p) => p.pid)) !== JSON.stringify((this._perms || []).map((p) => p.pid))) { this._perms = next; this.rearm(); } // another request: the buttons wait again
      else if (this._perms === null) this._perms = next;
    } catch { /* offline: the next poll */ }
  }

  // the kit's ChatCtx: what its permission card asks of a host — one object for the element's life (a group of requests
  // keeps the person's ticks and what it armed by it)
  get _ctx() {
    if (this._ctxOnce) return this._ctxOnce;
    const self = this;
    return (this._ctxOnce = {
      // (xbind handed this document the request: its person may answer all of it — the route refuses anyone else, whatever is drawn)
      agentName: this.agentName || 'the tile agent', role: 'owner', sessionRules: true,
      repaint: () => self.requestUpdate(),
      // the card's folds ("show all N lines"), kept here
      isOpen: (b, slot, dflt) => (self._open.has(`${b.k}:${slot}`) ? self._open.get(`${b.k}:${slot}`) : !!dflt),
      setOpen: (b, slot, open) => { self._open.set(`${b.k}:${slot}`, !!open); self.requestUpdate(); },
      state: (b) => { let bag = self._bags.get(b.k); if (!bag) self._bags.set(b.k, (bag = {})); return bag; },
      note: () => self._err,
      placeOf: (b) => placeOf(self._row, b),
      // two or more waiting at once: one approval (/vendor/chat/permgroup.js), armed by the card and by the group alike
      permGroup: () => permGroup(self._blocks || []).lines,
      mayAllow: (e) => !!e && e.isTrusted && self.armed && document.hasFocus() && uncovered(e.currentTarget),
      settledAt: () => self._armedFrom || 0,
      async permit(b, answer) {
        self._err = '';
        const body = answer.optionId ? { optionId: answer.optionId } : { decision: answer.decision };
        const r = await fetch(`/api/xbin/term/sessions/${encodeURIComponent(self.session)}/permissions/${encodeURIComponent(b.pid)}`,
          { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body) }).catch(() => null);
        if (!r || !r.ok) { self._err = (r && (await r.json().catch(() => ({}))).error) || 'the answer could not be sent'; return false; }
        self.dispatchEvent(new CustomEvent('bx-agent-permitted', { detail: { session: self.session, pid: b.pid }, bubbles: true, composed: true }));
        await self._read();
        return true;
      },
    });
  }

  render() {
    const perms = this._perms;
    if (perms === null) return nothing;
    if (!perms.length) return html`<div class="none" data-none>Nothing waits for you in this session</div>`;
    const ctx = this._ctx;
    this._blocks = perms.map((p) => {
      const tool = p.toolCall || {}, meta = p.meta || {};
      return { k: `perm:${p.pid}`, kind: 'perm', pid: p.pid, callId: tool.id || '', title: tool.title || '', tool: { kind: tool.kind, title: tool.title, name: tool.name, rawInput: tool.rawInput, content: tool.content }, options: p.options || [],
        // xbind's "always" is its own session rule — later calls of this kind with this title —, offered only when the request can be scoped to one (sdk/acp ToolCallRef.Rule)
        rule: tool.kind !== 'switch_mode' && (tool.kind || tool.title) ? { kind: tool.kind || '', title: tool.title || '' } : null,
        // the adapter's hint (an xbind that lists it): a request to refuse by default starts unticked in a group, with its words
        description: typeof meta.description === 'string' ? meta.description : '', defaultToNo: !!meta.defaultToNo };
    });
    const inGroup = new Set(permGroup(this._blocks).lines.slice(1).map((b) => b.pid)); // drawn in the first one's approval: no line of their own here
    return html`${this._blocks.filter((b) => !inGroup.has(b.pid)).map((b) => {
      const tool = b.tool;
      try { return permView(b, ctx); } catch (e) { // a card the kit can't draw is still a request: its title, and the way to the tile's window
        return html`<div class="err" data-undrawn>${tool.title || 'A permission request'}: answer it in the tile's window</div>`;
      }
    })}${this._err ? html`<div class="err" role="alert">${this._err}</div>` : nothing}`;
  }
}
if (!customElements.get('bx-agent-permits')) customElements.define('bx-agent-permits', BxAgentPermits);
