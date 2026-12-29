/**
 * bx-agent-approve.js — <bx-agent-approve>, the sheet in which a person
 * approves or denies what their workspace agent asked for
 * (/vendor/bx-agent-approve.js, D232; docs/protocol/delegation.md §Approval
 * requests and tickets). Trusted chrome: it runs in a document that holds
 * the person's own session (the shell's dock, /xbin/agent) and is the only
 * thing on the web that sends an approval.
 *
 * It is drawn from xbind's own reading of the request and from nothing
 * else: its host gives it a request it fetched itself by id (`request`),
 * never text from the agent's page. The agent's own sentence (`summary`)
 * is shown once, in a quote block labelled as unchecked — plain text, like
 * everything here: no markdown, no links, no images.
 *
 *   properties  request   the request, as GET /delegate/requests/<id> answered
 *               person    who is asked ("asking Ana Ruiz")
 *               position  "1 of 3" when more wait ('' none)
 *               docked    drawn in the dock's foot, where the input is (D302):
 *                         a dialog that is not modal — no focus of its own when it
 *                         appears (its host moves focus, never onto Allow), no
 *                         trap; the same choices, picks, sign-in lines and
 *                         calls as the sheet, armed the same way
 *               hold      the agent's turn that filed it still runs (D381; the
 *                         foot's): shown, read whole — Show all, Details — but
 *                         Allow, Deny, Ask for changes and the grant's choices
 *                         wait, disabled in their places, each described by one
 *                         line (heldLine: HOLD's words); when it lifts Allow
 *                         waits CHOICES.armMs from then, as on appearing
 *   methods     focusHeading()   focus on its heading — read, never acted on
 *               holding          a decision is under way (its host keeps it shown)
 *   events      bx-agent-done {id, verdict: 'allow' | 'deny' | 'later' | 'gone'}
 *
 * While the agent is stopped — workspace agents off, paused, held, no agent
 * (GET /delegate/state, or a 409 {refusal} to an Allow sent from a sheet
 * that was open before) — the sheet says why in the place of Allow and
 * sends nothing more; Deny stays.
 *
 * Against a misclick and against a page that tries to make the click for
 * the person: Allow is not armed for 600 ms after the sheet (or its second
 * step) appears, and only while nothing covers it and the window has the
 * person's attention; a click must be the person's own (isTrusted); Enter
 * never allows — Deny and Escape ("not now") are always there. The wider
 * standing choice is held the same way (WidenGuard). Focus lands on the
 * heading and stays in the sheet.
 *
 * A tile agent's start is PICKED here (D250): the coding agent, its model
 * and its mode — preselected from the person's choice for the tile, their
 * preference, the agent's suggestion and the default, each said — and
 * "Remember for this tile"; the pick rides the approval and is what runs.
 * The mode is a fact the sheet states (D251) — a chip, "acts without
 * asking" or "asks before acting", and one plain line — never a warning:
 * a tile agent the workspace agent starts acts without asking by default.
 * Only a bypass mode the agent suggested is never preselected. Where the
 * start would continue the agent's own idle session there, that is the
 * first choice — one plain approval, Send (D251) — and "Start a new
 * session instead" the second.
 *
 * The buttons, on every kind (D250): Deny on the left, the quiet
 * secondary; Allow on the right, the primary — coloured as danger only
 * for the wider standing grant, never by promoting Deny. A warning (the
 * saved sign-in a new session runs on, the trust line, reading the web,
 * hidden text) is said in the body.
 */
import { LitElement, html, css, unsafeCSS, nothing, keyed } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js'; // the Tile row names the tile with its icon (D369)
import { chromeCss } from '/vendor/agent-chrome-css.js';
import { prettyLink } from '/vendor/agent-pretty.js'; // Show Pretty (D364)
import '/vendor/chat/tip.js'; // data-tip (D414): what a fact means, on demand
import { agentStore } from '/vendor/agent-chrome-store.js';
import '/vendor/agent-signin.js';
import { uncovered, onUnsettled } from '/vendor/agent-armed.js';
import { trustWords, offerWords, SHOW_FIRST } from '/vendor/agent-signins.js';
import { agentPrefs } from '/vendor/agent-prefs.js';
import { isHidden, onPrefsChanged, HIDDEN } from '/vendor/harness-hidden.js';
import { homeRow, homeBody, homeQuestion } from '/vendor/agent-home-line.js';
import { isSet, asksHome } from '/vendor/agent-several-words.js';
import { SeveralStart, tilesRow, severalCssText } from '/vendor/agent-several-rows.js';
import { NOTE, noteOf } from '/vendor/agent-decide-words.js';
import { HOLD } from '/vendor/agent-foot-words.js';
import { pickOf, repick, picked, startView, choose, contChoice, messageView, askedParts, sheetBody, sheetHeading, SHEET, signedOutStart, offerSaved, SIGNED_OUT, allowBase, signinWith } from '/vendor/agent-start-words.js';
import {
  CHOICES, DURATIONS, tile, levelWords, sends, undoWords, grantChoices, allowLabel, allowSpoken, approveBody, widerWords, sessionRows, settled,
  stopRefusal, stopWords, reveal, HIDDEN_NOTE, clipText, clipNote, ownerWords, webRows, mcpRows, READ_WEB, TRY_AGAIN, STANDING, standingLines, briefShown,
  endRows, endLabel, END, BACK_TIP,
} from '/vendor/agent-chrome-words.js';

/**
 * heldLine(): what an approval says while the agent's turn that filed it still runs (D381) — why everything on it that
 * opens or decides waits, and when; then, smaller, that the agent may still change it. One element, never aria-hidden:
 * each disabled control names it (aria-describedby HELD_ID). Shared by the sheet, a plan's review and the group.
 */
export const HELD_ID = 'held';
export const heldLine = () => html`<div class="banner held" id=${HELD_ID} role="status" data-held><bx-icon name="wait"></bx-icon><span class="hl"><b>${HOLD.line}</b> <span class="small muted">${HOLD.sub}</span></span></div>`;
/** described(hold): the aria-describedby of a control the hold disables. */
export const described = (hold) => (hold ? HELD_ID : nothing);

/** shown(text): the agent's text as parts — each hidden character (bidi, zero-width, control) a chip, ⟨U+202E⟩, never interpreted. */
export const shown = (text) => reveal(text).parts.map((p) => (p.hidden ? html`<span class="hid" data-tip=${`Hidden character ${p.hidden}`}>⟨${p.hidden}⟩</span>` : p.text));
/** hiddenLine(text): above text that holds a hidden character, the line that says so (nothing for text that holds none). */
export const hiddenLine = (text) => (reveal(text).hidden ? html`<div class="small hidnote" data-hidden><bx-icon name="warning"></bx-icon><span>${HIDDEN_NOTE}</span></div>` : nothing);

const TOLD = 'What it will be told';
export { uncovered, onUnsettled }; // (/vendor/agent-armed.js: shared with the sign-in card's trust button, the plan's review, the permission cards)

/**
 * standingEl(standing): xbin's standing lines under a brief's text, where
 * xbind marked them (D270: sessionRows' standing) — ONE element, closed
 * until its person opens it, "+ xbin's standing lines"; open, the lines as
 * the brief carries them (hidden characters escaped, as everywhere); what
 * they are is its tip. A row, the sheet and a plan's line draw it; nothing for a
 * brief xbind marked none in.
 */
export const standingEl = (standing) => (standing ? html`<details class="standing small" data-brief-standing>
    <summary data-standing-label data-tip=${STANDING.tip}>${STANDING.label}</summary><pre class="body" data-standing-lines>${shown(standingLines(standing))}</pre></details>` : nothing);

/**
 * WidenGuard: a control that widens what the agent may do — start tile
 * agents without asking, a wider network, the admin opt-in, a standing
 * approval's wider scope — answers as Allow does, so a page that baits a
 * double-click or scripts a click can't land one on it: not for
 * CHOICES.armMs after it appears (or after rearm()), only the person's own
 * click (isTrusted) while nothing covers it and the window has their
 * attention, and never by Enter. Narrowing — back to asking, no internet,
 * the opt-in off — is never held up. A host marks each such control
 * data-widen ("on": checking it widens; "off": unchecking it does — a
 * radio or a checkbox) and binds @click=${guard.click} @keydown=${guard.key};
 * the control carries aria-disabled until it is armed.
 */
/**
 * signinRow(r, ticks): a start's "Sign-in" row (sessionRows' signin, D230),
 * drawn here — in the person's own document, never by the agent's page. A
 * session the workspace agent starts has the person's saved sign-in only
 * by their approval of this start: where its Start accepts the sign-in it
 * names (D268), signinWithRow. A start an older xbind filed: the row says
 * what the session runs on as it stands and, where xbind offers one,
 * carries the line "Use my … sign-in ‹label› for this session" — warned,
 * UNTICKED, in xbind's words (the label from their own list, by id). Where
 * the tile's source isn't
 * only theirs the trust line sits under it, tickable only with it, and —
 * when more than three people can change the tile — only once everyone
 * has been shown. ticks: {signin, trust, all, guard, set(patch)} — the
 * host's ticks, its WidenGuard and its setter; null draws the lines
 * read-only. A start that would begin signed out with nothing saved gets
 * the chrome's sign-in card. Nothing where neither is the case.
 */
/**
 * signinName(id): which saved sign-in a follow-up's session carries, as a
 * chip of its own — its label from the person's own list, by id (never a
 * name in the request); nothing when it carries none.
 */
export const signinName = (id) => (id ? html`<span class="chip" data-signin-name><bx-agent-signin view="name" sid=${id}></bx-agent-signin></span>` : nothing);

export const signinRow = (r, ticks = null) => {
  if (!r.signin) return nothing;
  if (!r.signin.offer) {
    return html`<dt>Sign-in</dt><dd data-row="signin"><div class="small">${r.signin.text}</div>
      <bx-agent-signin harness=${r.signin.harness} provider=${r.signin.name} component=${r.signin.tile || nothing}></bx-agent-signin></dd>`;
  }
  if (r.signin.withStart) return signinWithRow(r, ticks);
  const o = offerWords(r.signin), t = ticks || {};
  const w = r.signin.trust ? trustWords(r.signin.trust, r.signin.name, '', !!t.all) : null;
  return html`<dt>Sign-in</dt><dd data-row="signin" data-signin-id=${r.signin.id}><span data-runs>${o.runs}</span>
      <div class="trustline" data-signin-line>
        <div class="small"><span class="tag bad"><bx-icon name="warning"></bx-icon>YOUR SIGN-IN</span> <span data-warn>${o.warn}</span></div>
        ${ticks ? html`<label class="row"><input type="checkbox" data-signin data-widen="on" .checked=${!!t.signin} @click=${t.guard.click} @keydown=${t.guard.key}
          @change=${(e) => t.set({ signin: e.target.checked, trust: e.target.checked && !!t.trust })}><span><b>${o.line}</b> ${signinName(r.signin.id)}</span></label>` : nothing}
        ${w ? html`<div class="trustline" data-trust-line>
          <div class="small"><span class="tag bad"><bx-icon name="warning"></bx-icon>NOT ONLY YOURS</span> <b data-whose>${w.whose}</b>${w.more > 0 && ticks
            ? html` <button class="link" data-show-all-editors @click=${() => { t.guard.rearm(); t.set({ all: true }); }}>${w.showAll}</button>` : nothing}</div>
          <div class="small" data-risk>${w.risk}</div>
          ${ticks ? html`<label class="row"><input type="checkbox" data-trust data-widen="on" .checked=${!!t.trust} ?disabled=${!t.signin || w.more > 0} @click=${t.guard.click} @keydown=${t.guard.key}
            @change=${(e) => t.set({ trust: e.target.checked })}><span><b>${w.line}</b></span></label>` : nothing}
          <div class="small muted" data-unticked>${w.more > 0 ? `${SHOW_FIRST}. ` : ''}${w.unticked}</div>
        </div>` : nothing}
      </div></dd>`;
};

/**
 * signinWithRow(r, ticks): the Sign-in row of a start whose Start accepts
 * the sign-in it names (D268) — no tick: a red warning that states it (the
 * sign-in's name a chip of its own, from the person's own list), the trust
 * line where the tile asks for it (a separate, lasting answer, ticked as
 * ever), and one quiet control, "Start without my sign-in" — the sheet's
 * only (a row never offers it); taken, the row says what the session runs
 * on instead and offers the sign-in back. ticks: {without, trust, all,
 * guard, set, rearm} — rearm: what Start sends changed under it, so it
 * waits again. null draws it read-only (a decided plan's results).
 */
// a picker's options; the coding-agent picker's agents the person hid (D340) under "Hidden by you" — the one picked stays where it is
const pickOptions = (pk) => {
  const opt = (o) => html`<option value=${o.value} ?selected=${o.value === pk.value}>${o.label}</option>`;
  if (pk.id !== 'harness') return pk.options.map(opt);
  const hid = pk.options.filter((o) => o.value !== pk.value && isHidden({ id: o.value }));
  return html`${pk.options.filter((o) => !hid.includes(o)).map(opt)}${hid.length ? html`<optgroup label=${HIDDEN.fold} data-hidden-by-you>${hid.map(opt)}</optgroup>` : nothing}`;
};

const signinWithRow = (r, ticks) => {
  const o = offerWords(r.signin), t = ticks || {};
  const w = r.signin.trust && !t.without ? trustWords(r.signin.trust, r.signin.name, '', !!t.all) : null;
  const toggle = (e) => { if (!e.isTrusted) return; t.set({ without: !t.without, trust: false }); if (t.rearm) t.rearm(); };
  return html`<dt>Sign-in</dt><dd data-row="signin" data-signin-id=${r.signin.id} data-signin-with-start=${t.without ? 'without' : 'with'}>
      ${t.without ? html`<span data-runs data-opted-out>${o.optedOut}</span>` : html`<div class="trustline" data-signin-line>
        <div class="small parts"><span class="tag bad"><bx-icon name="warning"></bx-icon>YOUR SIGN-IN</span><b data-fact>${o.fact}</b>${signinName(r.signin.id)}</div>
        <div class="small" data-warn>${o.risk}</div></div>`}
      ${w ? html`<div class="trustline" data-trust-line>
        <div class="small"><span class="tag bad"><bx-icon name="warning"></bx-icon>NOT ONLY YOURS</span> <b data-whose>${w.whose}</b>${w.more > 0 && ticks
          ? html` <button class="link" data-show-all-editors @click=${() => { t.guard.rearm(); t.set({ all: true }); }}>${w.showAll}</button>` : nothing}</div>
        <div class="small" data-risk>${w.risk}</div>
        ${ticks ? html`<label class="row"><input type="checkbox" data-trust data-widen="on" .checked=${!!t.trust} ?disabled=${w.more > 0} @click=${t.guard.click} @keydown=${t.guard.key}
          @change=${(e) => { t.set({ trust: e.target.checked }); if (t.rearm) t.rearm(); }}><span><b>${w.line}</b></span></label>` : nothing}
        <div class="small muted" data-unticked>${w.more > 0 ? `${SHOW_FIRST}. ` : ''}${w.untrusted}</div>
      </div>` : nothing}
      ${ticks ? html`<div class="small"><button class="link" data-signin-without=${t.without ? 'back' : 'out'} @click=${toggle}>${t.without ? o.optIn : o.optOut}</button></div>` : nothing}</dd>`;
};

/**
 * noteBox(n): "Ask for changes…" opened — one field, "What should change?",
 * and the quiet "Deny and tell my agent" (D269): n {id, text, set(text),
 * send(e), close(), label (NOTE.deny or NOTE.reject), busy}. Drawn by xbin's
 * chrome only; the words are the person's own, sent only by their click on
 * the button — Enter in the field is a new line, Escape closes the field
 * (and keeps the sheet open), nothing is ever decided from the keyboard.
 */
export const noteBox = (n) => {
  const v = noteOf(n.text);
  const key = (e) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); n.close(); } };
  return html`<div class="notebox" data-note-box>
      <label class="small" for=${n.id} data-tip=${NOTE.tip} data-tip-doc="/docs/workspace-agent.md#approvals"><b>${NOTE.label}</b></label>
      <textarea id=${n.id} data-note rows="3" .value=${n.text || ''} @input=${(e) => n.set(e.target.value)} @keydown=${key}></textarea>
      ${v.too ? html`<div class="small err" data-note-hint>${NOTE.long(v.too)}</div>` : nothing}
      <div class="btns"><button data-deny-note ?disabled=${n.busy || !v.body} @click=${(e) => { if (v.body) n.send(e, v.body.note); }}>${n.label}</button></div></div>`;
};

export class WidenGuard {
  constructor(host) { this.host = host; this.seen = new WeakMap(); host.addController(this); }
  hostUpdated() {
    for (const el of this.host.renderRoot.querySelectorAll('[data-widen]')) {
      if (this.seen.has(el)) continue;
      this.seen.set(el, performance.now());
      el.setAttribute('aria-disabled', 'true');
      setTimeout(() => { if (this.seen.has(el) && this.armed(el)) el.setAttribute('aria-disabled', 'false'); }, CHOICES.armMs + 10);
    }
  }
  /** rearm(): every control waits again — the host shows something new (another request, another step). */
  rearm() { this.seen = new WeakMap(); this.host.requestUpdate(); }
  armed(el) { const t = this.seen.get(el); return t != null && performance.now() - t >= CHOICES.armMs; }
  click = (e) => {
    const el = e.currentTarget;
    if (!(el.dataset.widen === 'off' ? !el.checked : el.checked)) return; // (the click's toggle is applied already: this is where it would land)
    if (e.isTrusted && this.armed(el) && document.hasFocus() && uncovered(el)) return;
    e.preventDefault(); // the control stays as it was, and no change follows
    e.stopImmediatePropagation();
  };
  key = (e) => { if (e.key === 'Enter') e.preventDefault(); };
}

export class BxAgentApprove extends LitElement {
  static properties = {
    request: { attribute: false }, person: { type: String }, position: { type: String }, docked: { type: Boolean, reflect: true },
    hold: { type: Boolean, reflect: true }, // the agent's turn that filed it still runs (D381): everything that decides waits
    _choice: { state: true }, _duration: { state: true }, _step: { state: true }, _armed: { state: true }, _busy: { state: true }, _err: { state: true }, _all: { state: true },
    _stopped: { state: true }, _allBrief: { state: true }, _ticks: { state: true }, // _ticks: the start's own sign-in lines {signin, trust, all}
    _note: { state: true }, // "Ask for changes…": null closed, else the words so far (D269)
    _pick: { state: true }, // a start's coding agent, model and mode as the person picks them here (D250)
    _kept: { state: true }, // an end's sessions the person unticked, by id (D321): every one starts ticked
  };

  static styles = [chromeCss, unsafeCSS(severalCssText), css`
    :host { display: block; }
    .sheet { display: flex; flex-direction: column; max-height: 100%; background: var(--bx-panel-2, #262730); border: 2px solid var(--bx-text, #E9EAF0);
      box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6)); }
    .in { display: flex; flex-direction: column; gap: 12px; padding: 12px; overflow: auto; min-height: 0; }
    h2[tabindex]:focus, h2[tabindex]:focus-visible { outline: none; } /* where focus lands: read, not acted on */
    h2 b { font-weight: 700; }
    .choices { display: flex; flex-direction: column; gap: 4px; border: 0; margin: 0; padding: 0; min-width: 0; }
    .choices legend { padding: 0; margin-bottom: 4px; }
    .choice { display: flex; gap: 8px; align-items: flex-start; padding: 6px 8px; border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); cursor: pointer; }
    .choice.on { border-color: var(--bx-accent, #8C9BFF); background: var(--bx-selection, #262C5C); }
    .choice input { margin-top: 3px; }
    .choice .ct { flex: 1; min-width: 0; }
    .choice .ct b { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
    .dur { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
    .foot { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; padding: 8px 12px; border-top: 1px solid var(--bx-border, #33353F); }
    .foot .when { flex: 1; min-width: 11.5em; } /* "expires in 23 h 57 min" on one line (120px before D305's wider type) */
    .brief { max-height: 220px; }
    .pick { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
    .pick select { max-width: 100%; }
    .pick .from { color: var(--bx-muted, #A3A6B6); }
    .cont { display: flex; flex-direction: column; gap: 4px; }
    .cont label { display: flex; gap: 8px; align-items: flex-start; padding: 6px 8px; border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); cursor: pointer; }
    .cont label.on { border-color: var(--bx-accent, #8C9BFF); background: var(--bx-selection, #262C5C); }
    details.call summary { cursor: pointer; color: var(--bx-muted, #A3A6B6); }
    .foot .when { display: flex; flex-wrap: wrap; gap: 2px 12px; }
    .notebox { display: flex; flex-direction: column; gap: 4px; padding: 8px 12px; border-top: 1px solid var(--bx-border, #33353F); }
    .notebox textarea { width: 100%; box-sizing: border-box; resize: vertical; min-height: 3.5em; }
    @media (prefers-reduced-motion: no-preference) { button.arming { transition: opacity .15s; } }
    /* docked in the dock's foot (D302): the input's place — its top edge the sheet's, no shadow, it scrolls inside */
    :host([docked]) { display: flex; flex-direction: column; min-height: 0; }
    :host([docked]) .sheet { flex: 1 1 auto; min-height: 0; border-width: 2px 0 0; box-shadow: none; }
    :host([docked]) .in { padding: 10px 12px; }
  `];

  constructor() {
    super();
    this.request = null; this.person = ''; this.position = ''; this.docked = false; this.hold = false;
    this._choice = 'once'; this._duration = ''; this._step = 'main'; this._armed = false; this._busy = false; this._err = ''; this._all = false;
    this._stopped = ''; // a 409's refusal: the agent stopped while the sheet was open
    this._allBrief = false;
    this._ticks = {};
    this._pick = null;
    this._note = null;
    this._kept = {};
    this._timer = 0;
    this.store = agentStore();
    this._widen = new WidenGuard(this); // the wider standing choices
    // a start on several tiles (D441): its ticks; drawn again, what the person picked stays where it can, and a trust
    // they gave for other tiles than are asked about now is asked again
    this._set = new SeveralStart(this, (drawn, asks) => {
      this._pick = repick(this._pick, drawn);
      if (asks) this._ticks = this._ticks.without ? { without: true } : {};
      this._arm();
    });
    this.addEventListener('bx-signin-done', (e) => this._signedHere(e)); // a sign-in made on this sheet's card (D267)
  }

  // the person saved a sign-in on this sheet: the start offers it as xbind would now — its line, unticked (the pick stays)
  async _signedHere(e) {
    const sg = e.detail && e.detail.saved;
    if (!sg || !this.request || this.request.kind !== 'session') return;
    const next = offerSaved(this.request, sg, e.detail.here), keep = this._pick, { off, drawn } = this._set, { keys } = this._set.seen;
    if (next === this.request) return;
    this.request = next;
    await this.updateComplete;
    this._pick = keep;
    Object.assign(this._set, { off, drawn: drawn && offerSaved(drawn, sg, e.detail.here) });
    this._set.seen.keys = keys; // (the rows were read)
    this.requestUpdate();
  }

  willUpdate(ch) {
    if (ch.has('request')) {
      this._choice = 'once'; this._duration = ''; this._step = 'main'; this._err = ''; this._all = false; this._allBrief = false; this._stopped = ''; this._ticks = {}; this._note = null; this._kept = {}; this._set.reset();
      this._pick = this.request && this.request.kind === 'session' ? pickOf(this.request) : null;
      this._arm();
    }
    // held, or alive again: Allow waits CHOICES.armMs from the moment it can be clicked (D381) — never live at once under the pointer
    if (ch.has('hold') && ch.get('hold') !== undefined && !ch.has('request')) this._arm();
  }

  updated(ch) {
    // docked, it never takes focus by appearing (its host decides, D302 S4): only its own second step, which the person opened
    if (this.docked ? ch.has('_step') && ch.get('_step') !== undefined && ch.get('_step') !== this._step : ch.has('request') || ch.has('_step')) this.renderRoot.querySelector('h2')?.focus();
  }

  /** focusHeading(): focus on the heading — where Enter and Space decide nothing (the dock's foot, D302). */
  focusHeading() { this.renderRoot.querySelector('h2')?.focus(); }

  /** rearm(): Allow (and every widening choice) waits again — what its host lists around it changed (D302). */
  rearm() { this._arm(); }

  /** holding: a decision is under way here — its host keeps it shown until it says it is done. */
  get holding() { return !!this._busy; }

  connectedCallback() {
    super.connectedCallback();
    this._unsub = this.store.subscribe(() => this.requestUpdate()); // the switches, as they turn
    this._offSettle = onUnsettled(() => this._arm()); // back in front of the person (their attention, the dock opening): Allow waits again
    // the coding agents the person hid (D340) go under "Hidden by you" in the start's picker: their preferences, read once a page
    agentPrefs().load().then(() => this.requestUpdate());
    this._offPrefs = onPrefsChanged(() => this.requestUpdate());
  }
  disconnectedCallback() { super.disconnectedCallback(); clearTimeout(this._timer); if (this._unsub) this._unsub(); this._offSettle?.(); this._offSettle = null; this._offPrefs?.(); }

  /** stopped: why nothing can be allowed now ('' when it can) — xbind's 409, else the state. */
  get stopped() { return this._stopped || stopRefusal(this.store.state); }

  // Allow answers only after the sheet has been in front of the person for a moment
  _arm() {
    this._armed = false;
    this._widen.rearm();
    clearTimeout(this._timer);
    this._timer = setTimeout(() => { this._armed = true; }, CHOICES.armMs);
  }

  get armed() { return this._armed; }

  _done(verdict) { this.dispatchEvent(new CustomEvent('bx-agent-done', { detail: { id: this.request && this.request.id, verdict }, bubbles: true, composed: true })); }

  // the person's own click on an armed, visible button — nothing else allows
  _may(e) {
    return !!e && e.isTrusted && this._armed && !this._busy && !this.hold && document.hasFocus() && uncovered(e.currentTarget);
  }

  // a text is allowed only once all of it was on screen (D251 review H1): whether this sheet still clips one
  _unread(req) {
    switch (req.kind) {
      case 'session': case 'message': return this._onScreen(req).clipped;
      case 'mcp': return clipText(mcpRows(req).arguments, this._all).clipped;
      case 'call': case 'template': return sends(req, this._all).clipped;
    }
    return false;
  }

  // the text an approval sends (a start's brief, a message) or binds (a body, an address, a tool's arguments: D266) as
  // this sheet shows it now: {text: the part on screen, clipped}
  _onScreen(req) {
    if (req.kind === 'call' || req.kind === 'template') return sends(req, this._all);
    if (req.kind === 'web') return clipText(webRows(req).url, true); // (shown whole, always)
    if (req.kind === 'mcp') return clipText(mcpRows(req).arguments, this._all);
    // (a brief: the text above xbin's standing lines where xbind marked them, all of it once that is shown whole — D270)
    return req.kind === 'message' ? clipText(messageView(req).text, this._all) : briefShown(sessionRows(this._pick ? picked(req, this._pick) : req), this._allBrief);
  }

  async _allow(e) {
    if (!this._may(e) || this.stopped) return;
    const req = this._set.req;
    if (this._unread(req) || this._set.waits()) return; // (its button says so, and isn't armed)
    if (req.kind === 'call' && this._choice === 'tile' && this._step === 'main') { this._step = 'wider'; this._arm(); return; }
    this._busy = true; this._err = '';
    // the pick, and how much of the text was on screen when the person clicked: xbind allows only all of it (D251 review
    // H1, D252) — a Try again only what a retry takes; the app's sheet sends the same (sheetBody, D253)
    const continuing = !!(req.kind === 'session' && this._pick && startView(req, this._pick).continuing); // (no Home line: no answer of it)
    const base = allowBase(req, this._pick, this._choice, this._duration || CHOICES.duration[this._choice], this._ticks); // (a row's Start builds on it too: D267)
    if (req.kind === 'end') { // the sessions left ticked, and nothing to end is no approval (D321)
      const ends = this._ended(req);
      if (!ends.length) { this._busy = false; this._err = END.none; return; }
      base.end = ends;
    }
    // the Home line's answer (D255), where it was asked
    const body = this._set.body(sheetBody(req, this._pick, this._onScreen(req).text, asksHome(req, continuing) ? homeBody(req, this._ticks, base) : base), continuing);
    const r = req.state === 'failed' ? await this.store.retry(req.id, body) : await this.store.approve(req.id, body);
    this._busy = false;
    // stopped meanwhile: say why where Allow was — never send it again
    if (r.ok) this._done('allow'); else if (r.stopped) this._stopAt(r.stopped); else if (r.changed) this._reload(r.error); else if (r.gone) this._done('gone'); else { this._err = r.error; this._arm(); }
  }

  // what the sheet showed changed since (D250 review L2): nothing was decided — read the request again, show it as it
  // is now (the picks, the ticks and the delay start over), and say why
  async _reload(why) {
    const fresh = await this.store.request(this.request.id);
    if (!fresh) { this._done('gone'); return; }
    this.request = fresh;
    await this.updateComplete;
    this._err = why;
  }

  async _deny(e, note = '') {
    if (!e || !e.isTrusted || this._busy || this.hold) return;
    this._busy = true; this._err = '';
    const r = await this.store.deny(this.request.id, note);
    this._busy = false;
    if (r.ok) this._done('deny'); else if (r.gone) this._done('gone'); else this._err = r.error;
  }

  _key(e) {
    if (e.key === 'Escape') { e.preventDefault(); this._done('later'); return; }
    // Enter never allows: on an Allow button it does nothing (Space, the person's deliberate press, does)
    if (e.key === 'Enter' && e.target instanceof HTMLElement && e.target.matches('button[data-allow]')) { e.preventDefault(); return; }
    if (e.key !== 'Tab' || this.docked) return; // (docked: no trap — it is the input's place, not a modal)
    const f = [...this.renderRoot.querySelectorAll('button:not([disabled]), input:not([disabled]), textarea, [tabindex="0"]')].filter((x) => x.offsetParent !== null);
    if (!f.length) return;
    const at = this.renderRoot.activeElement, first = f[0], last = f[f.length - 1];
    if (e.shiftKey && (at === first || !f.includes(at))) { e.preventDefault(); last.focus(); } else if (!e.shiftKey && at === last) { e.preventDefault(); first.focus(); }
  }

  render() {
    const req = this._set.req;
    if (!req) return nothing;
    // a start that failed for a reason not the agent's: its person's Try again is decided here, like an approval —
    // its earlier picks preselected, the sign-in unticked, Allow armed late (D250 review L3)
    const retrying = req.state === 'failed' && !!(req.failure && req.failure.retry);
    const pending = req.state === 'pending' || retrying;
    const v = req.kind === 'session' && this._pick ? startView(req, this._pick) : null;
    const set = this._set.on && pending;
    const h = sheetHeading(set ? this.request : req, v, set ? this._set.count(!!(v && v.continuing)) : undefined); // (the app's sheet says the same: agent-start-words.js)
    return html`<div class="sheet" role="dialog" aria-modal=${this.docked ? nothing : 'true'} aria-labelledby="h" aria-roledescription="xbin approval" data-kind=${req.kind} data-step=${this._step} @keydown=${this._key}>
      <div class="xbar"><bx-icon name="shield"></bx-icon><span>xbin</span><span>approval</span>${this.position ? html`<span data-position>${this.position}</span>` : nothing}
        ${this.person ? html`<span class="who">asking ${this.person}</span>` : nothing}
        ${/* a way out that decides nothing — what Esc does: it waits in the list (D266) */ ''}<button class="xclose" data-close aria-label=${pending ? 'Close, decide later' : 'Close'} data-tip=${pending ? 'Close, decide later' : 'Close'}
          @click=${() => this._done('later')}><bx-icon name="xmark"></bx-icon></button></div>
      ${!pending ? html`<div class="in"><h2 id="h" tabindex="-1">${shown(h.before)}<b>${shown(h.strong)}</b>${shown(h.after)}</h2><p>${settled(req)}</p></div>
          <div class="foot"><span class="when"></span><button class="primary" @click=${() => this._done('gone')}>Close</button></div>`
        : this._step === 'wider' ? this._wider(req) : html`<div class="in">
          <h2 id="h" tabindex="-1">${shown(h.before)}<b>${shown(h.strong)}</b>${shown(h.after)}</h2>
          ${req.preview && req.preview.readWeb ? html`<div class="banner warn" data-read-web><bx-icon name="globe"></bx-icon><span>${READ_WEB}</span></div>` : nothing}
          ${req.replaces && req.replaces.line ? html`<div class="banner" data-replaces><bx-icon name="info"></bx-icon><span>${shown(req.replaces.line)}</span></div>` : nothing}
          ${req.kind === 'session' ? this._session(req, v) : req.kind === 'message' ? this._message(req) : req.kind === 'template' ? this._template(req) : req.kind === 'web' ? this._web(req) : req.kind === 'mcp' ? this._mcp(req) : req.kind === 'end' ? this._end(req) : this._call(req)}
          ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}
        </div>${this._foot(req, v)}`}
    </div>`;
  }

  _quote(text, label = "The agent's own words, not checked by xbin") {
    return text ? html`<div class="quote"><span class="ql">${label}</span>${hiddenLine(text)}<span class="qt">${shown(text)}</span></div>` : nothing;
  }

  _tileRow(req) {
    if (isSet(req)) return tilesRow(req);
    const t = tile(req), p = req.preview || {};
    return html`<dt>Tile</dt><dd><span class="parts">${t.path ? html`<bx-tile-icon tile=${t.path} size="16"></bx-tile-icon>` : nothing}<b>${shown(t.name)}</b><span class="mono muted">${shown(t.path)}</span>${t.org ? html`<span class="muted" data-org>${shown(t.org)}</span>` : nothing}</span>
      ${levelWords(p.level) ? html`<div class="small muted">${levelWords(p.level)}</div>` : nothing}</dd>`;
  }

  _call(req) {
    const s = sends(req, this._all); // its first CLIP characters until Show all; the note says which
    const choices = grantChoices(req);
    return html`<dl class="rows">
        ${this._tileRow(req)}
        <dt>Action</dt><dd class="mono" data-row="action">${req.method} ${req.target}</dd>
        <dt>Sends</dt><dd data-row="sends">${s.text ? html`${hiddenLine(req.body)}<pre class="body" tabindex="-1">${shown(s.text)}${s.clipped ? '…' : ''}</pre>` : nothing}
          <div class="small muted" data-note>${s.note}${s.clipped ? html` <button class="link" data-show-all @click=${() => this._showAll('_all')}>Show all</button>` : nothing}${s.text && !s.binary ? html` ${prettyLink(() => req.body, 'What it sends')}` : nothing}</div>
          ${s.binary ? html`<div class="small err">Not readable: allowing it approves bytes you have not seen</div>` : nothing}</dd>
        <dt>Undo</dt><dd>${shown(undoWords(req))}</dd>
      </dl>
      ${this._quote(req.summary)}
      <fieldset class="choices" role="radiogroup" aria-label="Allow">
        <legend><h3>Allow</h3></legend>
        ${choices.map((c) => html`<label class="choice ${this._choice === c.id ? 'on' : ''}" data-choice=${c.id}>
          <input type="radio" name="grant" .checked=${this._choice === c.id} ?disabled=${this.hold} aria-describedby=${described(this.hold)} data-widen=${c.wider ? 'on' : nothing} @click=${c.wider ? this._widen.click : nothing}
            @keydown=${c.wider ? this._widen.key : nothing} @change=${() => { this._choice = c.id; this._duration = ''; }}
            aria-label=${`${c.label}${c.wider ? ', wider' : ''}. ${c.text}`}>
          <span class="ct"><b>${shown(c.label)}${c.wider ? html`<span class="tag warn"><bx-icon name="warning"></bx-icon>wider</span>` : nothing}</b><span class="small muted">${shown(c.text)}</span></span></label>`)}
      </fieldset>
      ${this._choice !== 'once' ? this._durations() : nothing}`;
  }

  _durations() {
    const cur = this._duration || CHOICES.duration[this._choice];
    return html`<div class="dur" role="radiogroup" aria-label="For how long" data-tip=${BACK_TIP} data-tip-doc="/docs/workspace-agent.md#approvals">${DURATIONS.map((d) => html`<label><input type="radio" name="dur" .checked=${cur === d.id}
      @change=${() => { this._duration = d.id; }}> ${d.label}</label>`)}</div>`;
  }

  _wider(req) {
    const w = widerWords(req);
    return html`<div class="in">
        <h2 id="h" tabindex="-1">${shown(w.heading)}</h2>
        <div class="banner warn"><bx-icon name="warning"></bx-icon><span>${shown(w.means)}</span></div>
        <p class="mono small" data-row="standing">${(req.preview && req.preview.standing && req.preview.standing.tile) || ''}</p>
        ${this._durations()}
        ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}
      </div>
      <div class="foot"><span class="when small muted">${askedParts(req).map((x) => html`<span>${x}</span>`)}</span>
        <button data-back @click=${() => { this._step = 'main'; this._arm(); }}>${w.back}</button>
        ${this.stopped ? this._stop() : html`<button class="primary danger arming" data-allow="tile" aria-disabled=${this._armed && !this._busy ? 'false' : 'true'} @click=${this._allow}>${w.allow}</button>`}</div>`;
  }

  _session(req, v) {
    const eff = this._pick ? picked(req, this._pick) : req;
    const r = sessionRows(eff);
    const brief = briefShown(r, this._allBrief); // (the box: the text above xbin's standing lines where xbind marked them, D270)
    const set = (field, value) => {
      this._pick = choose(this._pick, req, field, value);
      if (field === 'harness') this._ticks = {}; // the sign-in offered is that coding agent's
    };
    // what it is to do: under the tile on one, first on several (its tiles, a row each, come next)
    const told = html`${r.briefBy ? html`<div class="small" data-row="brief-by">${r.briefBy}</div>` : nothing}${hiddenLine(r.brief)}<pre class="body brief" tabindex="-1" data-row="brief">${r.brief ? html`${shown(brief.box)}${brief.clipped ? '…' : ''}` : '(nothing: it starts without a message)'}</pre>
          ${standingEl(brief.standing)}${this._set.told()}
          <div class="small muted">${brief.clipped ? html`${clipNote(brief)} <button class="link" data-show-all @click=${() => this._showAll('_allBrief')}>Show all</button> ` : nothing}${SHEET.sent}${r.brief ? html` ${prettyLink(() => r.brief, 'What it will be told')}` : nothing}</div>`;
    const several = this._set.on, keeps = !asksHome(req, !!(v && v.continuing)) || (!!(v && v.continuing) && !homeQuestion(req)); // (keeps: the session's home, nothing to ask)
    return html`${v && v.cont ? html`<div class="cont" role="radiogroup" aria-label=${SHEET.whereItGoes} data-continue>
        ${/* a switch drops a tick that was the other choice's (D250 review L1); continuing is one plain approval (D251) */ ''}<label class=${v.continuing ? 'on' : ''}><input type="radio" name="cont" data-cont="continue" .checked=${v.continuing} @change=${() => { this._pick = contChoice(this._pick, req, true); this._ticks = {}; }}>
          <span><b>${v.cont.label}</b><span class="chips" data-cont-chips>${v.cont.chips.map((c) => html`<span class="chip">${c}</span>`)}${signinName(v.cont.signInId)}</span></span></label>
        <label class=${v.continuing ? '' : 'on'}><input type="radio" name="cont" data-cont="new" .checked=${!v.continuing} @change=${() => { this._pick = contChoice(this._pick, req, false); this._ticks = {}; }}>
          <span>${v.cont.sub}</span></label></div>` : nothing}
      ${several ? html`<div class="sv"><div class="svg"><section class="told"><h3>${TOLD}</h3>${told}</section><section>${this._set.rows(!!(v && v.continuing))}</section></div></div>` : nothing}
      <dl class="rows">
        ${v && v.pickers.length ? v.pickers.map((pk) => html`<dt data-tip=${pk.id === 'harness' ? r.tip : nothing}><label for=${`pick-${pk.id}`}>${pk.label}</label></dt><dd class="pick" data-pick=${pk.id}>
            ${/* a new select for new options: one whose options are swapped under it keeps the old (dirty) selection, and
                 showed a blank mode after the coding agent changed (the approvalsUx pass) */ ''}${keyed(`${pk.id}:${pk.options.map((o) => o.value).join('\n')}`, html`<select id=${`pick-${pk.id}`} data-select=${pk.id} .value=${pk.value} @change=${(e) => set(pk.id, e.target.value)}>
              ${pickOptions(pk)}</select>`)}
            ${pk.from ? html`<span class="small from" data-from=${pk.id}>${pk.from}</span>` : nothing}
            ${pk.id === 'mode' ? html`<span class="chips"><span class="chip" data-mode-chip>${v.modeChip}</span></span>${v.fact ? html`<span class="small" data-mode-fact>${v.fact}</span>` : nothing}` : nothing}
            ${pk.note ? html`<span class="small muted" ?data-mode-held=${!!pk.held}>${pk.note}</span>` : nothing}
            ${pk.warn ? html`<span class="small err" data-not-taken>${pk.warn}</span>` : nothing}</dd>`)
          : v && v.continuing ? nothing : html`<dt data-tip=${r.tip}>Coding agent</dt><dd>${r.agent}</dd>`}
        ${v && v.remember.shown ? html`<dt></dt><dd><label class="small" data-tip=${v.remember.tip}><input type="checkbox" data-remember .checked=${!!this._pick.remember}
            @change=${(e) => { this._pick = { ...this._pick, remember: e.target.checked }; }}> ${v.remember.label}</label>
          </dd>` : nothing}
        ${v && (v.pickers.length || v.continuing) ? nothing /* the Mode picker says it (and a continued session's chips): not a second Mode row */
          : html`<dt>Mode</dt><dd data-row="mode"><span class="chip" data-mode-chip>${r.mode.tag}</span>${r.mode.name ? html` <span class="mono muted">${r.mode.name}</span>` : nothing}<div class="small" data-mode-fact>${r.mode.text}</div>
            ${r.resumed ? html`<div class="small err" data-resumed>${r.resumed}</div>` : nothing}</dd>`}
        ${several ? nothing : this._tileRow(req)}
        ${keeps ? nothing : homeRow(req, { ...this._ticks, guard: this._widen, set: (patch) => { this._ticks = { ...this._ticks, ...patch }; } })}
        ${/* with a Home line, trusting the tile is its question: the sign-in's own trust line is not drawn beside it (D255) */
          v && v.continuing ? nothing : signinRow(homeQuestion(req) && r.signin ? { ...r, signin: { ...r.signin, trust: null } } : r.signin && !r.signin.offer ? { ...r, signin: { ...r.signin, tile: req.tile || '' } } : r,
            { ...this._ticks, guard: this._widen, set: (patch) => { this._ticks = { ...this._ticks, ...patch }; }, rearm: () => this._arm() })}
        ${/* a new start's network and tile APIs: a continued session keeps its own, which its chips say (D253) */
          v && v.continuing ? nothing : html`<dt>Network</dt><dd>${r.network}</dd>
        <dt>Other tiles</dt><dd>${r.others}</dd>`}
        ${several ? nothing : html`<dt>${TOLD}</dt><dd>${told}</dd>`}
      </dl>
      <details class="call small" data-details><summary>${SHEET.details}</summary><div class="mono" data-call>${v ? v.details : `${req.method} ${req.target}`}</div></details>
      ${this._quote(req.summary)}`;
  }

  // a message to a tile agent that acts without asking (D250): the whole text, sent exactly so, once — one plain
  // approval, the session's facts as chips (D251)
  _message(req) {
    const m = messageView(req);
    const t = clipText(m.text, this._all);
    return html`<dl class="rows">
        ${this._tileRow(req)}
        <dt>${SHEET.agentRow}</dt><dd><span class="chips">${m.agent.map((c) => html`<span class="chip">${c}</span>`)}${signinName(m.signInId)}</span></dd>
        <dt data-tip=${m.tip}>${SHEET.messageRow}</dt><dd>${hiddenLine(m.text)}<pre class="body" tabindex="-1" data-row="message">${shown(t.text)}${t.clipped ? '…' : ''}</pre>
          <div class="small muted">${t.clipped ? html`${clipNote(t)} <button class="link" data-show-all @click=${() => this._showAll('_all')}>Show all</button> ` : nothing}${SHEET.sentOnce} ${prettyLink(() => m.text, 'The message')}</div></dd>
      </dl>
      <details class="call small" data-details><summary>${SHEET.details}</summary><div class="mono" data-call>${req.method} ${req.target}</div></details>
      ${this._quote(req.summary)}`;
  }

  // a web page the conversation would read (D239): the whole address, why xbin asks, once only
  _web(req) {
    const w = webRows(req);
    return html`<dl class="rows">
        <dt>Address</dt><dd data-row="url">${hiddenLine(w.url)}<pre class="body mono" tabindex="-1">${shown(w.url)}</pre>
          <div class="small muted">a GET, exactly like this: nothing else sent, no sign-in</div></dd>
        <dt>Site</dt><dd class="mono">${shown(w.host)}</dd>
        <dt>Why xbin asks</dt><dd data-row="why">${shown(w.why)}</dd>
      </dl>
      ${this._quote(req.summary)}`;
  }

  // one tool of an MCP tile (D239) or of an outside server (D240): the server — outside: its host, said plainly —, the tool, its mark, the
  // arguments as sent; once or always for this tool (once only while each call asks)
  _mcp(req) {
    const m = mcpRows(req);
    const args = clipText(m.arguments, this._all);
    const choices = grantChoices(req);
    return html`${m.outside ? html`<div class="banner warn" data-outside><bx-icon name="globe"></bx-icon><span><b>${shown(m.outsideLine)}</b>
        <span class="small">What is sent leaves the workspace</span></span></div>` : nothing}
      ${m.eachLine ? html`<div class="banner warn" data-each><bx-icon name="warning"></bx-icon><span>${shown(m.eachLine)}</span></div>` : nothing}
      <dl class="rows">
        <dt>Server</dt><dd><b>${shown(m.server)}</b> <span class="mono muted">${shown(m.outside ? m.host : m.path)}</span></dd>
        <dt>Tool</dt><dd data-row="tool"><b class="mono">${shown(m.tool)}</b>${m.title ? html` <span class="muted">${shown(m.title)}</span>` : nothing}
          <div class="small ${m.readOnly ? 'muted' : ''}" data-row="marked">${m.marked}</div>
          ${m.changedLine ? html`<div class="small err" data-row="changed">${m.changedLine}</div>` : nothing}</dd>
        ${m.description ? html`<dt>It says</dt><dd>${this._quote(m.description, 'The server’s own words, not checked by xbin')}</dd>` : nothing}
        <dt>Arguments</dt><dd data-row="arguments">${hiddenLine(m.arguments)}<pre class="body" tabindex="-1">${shown(args.text)}${args.clipped ? '…' : ''}</pre>
          <div class="small muted"><span class="bx-facts wrap">${args.clipped ? html`<span>${clipNote(args)}</span><button class="link" data-show-all @click=${() => this._showAll('_all')}>Show all</button>` : nothing}<span>sent exactly like this</span>${prettyLink(() => ({ tool: m.tool, ...(m.description ? { description: m.description } : {}), arguments: m.arguments }), `MCP call: ${m.tool}`)}</span></div></dd>
        <dt>Undo</dt><dd>${shown(m.undo)}</dd>
      </dl>
      ${this._quote(req.summary)}
      <fieldset class="choices" role="radiogroup" aria-label="Allow">
        <legend><h3>Allow</h3></legend>
        ${choices.map((c) => html`<label class="choice ${this._choice === c.id ? 'on' : ''}" data-choice=${c.id}>
          <input type="radio" name="grant" .checked=${this._choice === c.id} ?disabled=${this.hold} aria-describedby=${described(this.hold)} @change=${() => { this._choice = c.id; this._duration = ''; }} aria-label=${`${c.label}. ${c.text}`}>
          <span class="ct"><b>${shown(c.label)}</b><span class="small muted">${shown(c.text)}</span></span></label>`)}
      </fieldset>
      ${this._choice !== 'once' ? this._durations() : nothing}`;
  }

  /** _ended(req): an end's sessions still ticked, by id (D321). */
  _ended(req) { return endRows(req).filter((r) => !this._kept[r.id]).map((r) => r.id); }

  // the person's sessions their agent asks to end (D321): each a line of its own, every one ticked — unticking keeps
  // it; what Allow sends changes with the ticks, so it waits again after each
  _end(req) {
    const rows = endRows(req);
    const toggle = (id, on) => { this._kept = { ...this._kept, [id]: !on }; this._arm(); };
    return html`<fieldset class="choices" data-ends aria-label=${END.group}>
        <legend><h3>${END.group}</h3></legend>
        ${rows.map((r) => html`<label class="choice ${this._kept[r.id] ? '' : 'on'}" data-end=${r.id}>
          <input type="checkbox" .checked=${!this._kept[r.id]} @change=${(e) => toggle(r.id, e.target.checked)}>
          <span class="ct"><b><span>${shown(r.kind)}</span>${r.name ? html`<span data-end-name>“${shown(r.name)}”</span>` : nothing}</b>
            <span class="small parts"><span class="mono">${shown(r.tile)}</span>${r.parts.map((x) => html`<span>${x}</span>`)}${r.by ? html`<span>${r.by}</span>` : nothing}</span></span></label>`)}
      </fieldset>
      <p class="small muted" data-end-fact>${END.fact}</p>
      ${this._quote(req.summary)}`;
  }

  _template(req) {
    // what is created is xbind's reading of the body (preview.create), never this sheet's own (D252)
    const c = (req.preview && req.preview.create) || {};
    const s = sends(req, this._all);
    return html`<dl class="rows">
        <dt>Template</dt><dd class="mono" data-row="template">${c.template ? shown(String(c.template)) : '(the default)'}</dd>
        <dt>Name and place</dt><dd class="mono" data-row="path">${c.path ? shown(String(c.path)) : '(xbin picks it)'}</dd>
        <dt>Owner</dt><dd data-row="owner">${ownerWords(req)}</dd>
        <dt>Sends</dt><dd>${hiddenLine(req.body)}<pre class="body" tabindex="-1">${shown(s.text)}${s.clipped ? '…' : ''}</pre>
          <div class="small muted" data-note>${s.note}${s.clipped ? html` <button class="link" data-show-all @click=${() => this._showAll('_all')}>Show all</button>` : nothing}${s.text ? html` ${prettyLink(() => req.body, 'What it sends')}` : nothing}</div></dd>
      </dl>
      ${this._quote(req.summary)}`;
  }

  // Deny on the left, the quiet secondary; Allow on the right, the ordinary primary — a mode is a fact, not a danger
  // (D251); never by promoting Deny (D250). The when: each fact an element of its own.
  _foot(req, v) {
    const unread = this._unread(req) ? SHEET.unread : this._set.waits(); // (on several tiles: every row on screen, D441)
    const none = req.kind === 'end' && !this._ended(req).length; // (D321: nothing ticked, nothing to allow)
    const on = this._armed && !this._busy && !unread && !none;
    const when = req.kind === 'call' || req.kind === 'mcp' ? askedParts(req) : ['asked every time'];
    // a start that would begin signed out (D267): said above the buttons, and starting so is the secondary choice, in its own words
    const out = this.stopped ? '' : signedOutStart(req, this._pick, this._ticks);
    const label = out ? SIGNED_OUT.start : req.state === 'failed' ? TRY_AGAIN : v ? v.label : req.kind === 'message' ? messageView(req).label
      : req.kind === 'end' ? endLabel(this._ended(req).length) : allowLabel(req, this._choice);
    // (opted out of the sign-in its Start would accept, D268: said so — the sign-in can be taken back above)
    const outLine = out && this._ticks.without && signinWith(req, this._pick) ? SIGNED_OUT.without(out) : SIGNED_OUT.line(out);
    // "Ask for changes…": a denial with the person's words for their agent (D269) — a request's, never a Try again's
    const asks = req.state === 'pending';
    const hold = this.hold; // (D381: in their places, labels kept, the line naming why)
    return html`${out ? html`<div class="banner warn" role="status" data-signed-out><bx-icon name="warning"></bx-icon><span>${outLine}</span></div>` : nothing}
      ${hold ? heldLine() : nothing}
      ${asks && this._note !== null && !hold ? noteBox({ id: 'note', text: this._note, set: (t) => { this._note = t; }, close: () => { this._note = null; this.renderRoot.querySelector('button[data-ask-changes]')?.focus(); },
        send: (e, note) => this._deny(e, note), label: NOTE.deny, busy: this._busy }) : nothing}<div class="foot">
      <span class="when small muted">${unread ? html`<span data-unread>${unread}</span>` : when.map((x) => html`<span>${x}</span>`)}</span>
      ${/* the quiet one — filled only where nothing can be allowed and it is the sheet's one button (as the app's) */ ''}<button data-deny class=${this.stopped ? 'primary' : ''} ?disabled=${this._busy || hold} aria-describedby=${described(hold)} @click=${this._deny}>Deny</button>
      ${asks ? html`<button data-ask-changes aria-expanded=${this._note !== null ? 'true' : 'false'} ?disabled=${this._busy || hold} aria-describedby=${described(hold)} @click=${() => this._askChanges()}>${NOTE.ask}</button>` : nothing}
      ${this.stopped ? this._stop() : html`<button class=${out ? 'arming' : 'primary arming'} data-allow=${this._choice} data-signed-out=${out ? 'true' : nothing} ?disabled=${hold} aria-describedby=${described(hold)} aria-disabled=${on && !hold ? 'false' : 'true'} aria-label=${v || req.kind === 'message' || req.kind === 'end' || out ? label : allowSpoken(req, this._choice)}
        @click=${this._allow}>${shown(label)}</button>`}
    </div>`;
  }

  // "Ask for changes…": the field opens (focus in it) or closes; what is typed stays until the sheet shows another request
  async _askChanges() {
    this._note = this._note === null ? '' : null;
    await this.updateComplete;
    if (this._note !== null) this.renderRoot.querySelector('textarea[data-note]')?.focus();
  }

  // Show all: the rest of the text, and focus — which was on the button that goes — on the text itself (Escape still closes)
  async _showAll(which) {
    const at = this.renderRoot.activeElement && this.renderRoot.activeElement.closest('dd, section');
    this[which] = true;
    await this.updateComplete;
    (at && at.querySelector('pre') || this.renderRoot.querySelector('h2'))?.focus();
  }

  // a 409 {refusal}: the reason replaces Allow, and focus — which was on Allow — moves to Deny (Escape still closes)
  async _stopAt(refusal) {
    this._stopped = refusal;
    await this.updateComplete;
    this.renderRoot.querySelector('button[data-deny]')?.focus();
  }

  // in the place of Allow while the agent is stopped: why, and that Deny still works
  _stop() {
    const w = stopWords(this.stopped, 'request');
    return html`<div class="banner warn stopped" role="status" data-stopped=${this.stopped}><bx-icon name="pause"></bx-icon>
      <span><b>${w.title}.</b> ${w.text} ${w.still}</span></div>`;
  }
}
if (!customElements.get('bx-agent-approve')) customElements.define('bx-agent-approve', BxAgentApprove);
