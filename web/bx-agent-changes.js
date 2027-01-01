/**
 * bx-agent-changes.js — <bx-agent-changes>, the dialog in which an admin
 * reviews a batch of admin changes their workspace agent proposed
 * (/vendor/bx-agent-changes.js, D232; docs/protocol/delegation.md §Change
 * sets). Trusted chrome, owned by the shell: a wide dialog over the
 * workspace (the whole screen when it is narrow), never inside the dock's
 * frame.
 *
 * Every line is drawn once, as elements (agent-plan-picture.js,
 * agent-plan-draw.js, D471), from what xbind applies; its sentences, effects,
 * warnings and notes are xbind's own, on the line or a hover away, and a
 * plan of some length begins with its contents by tile; the agent's title
 * and its reason for an item are quoted, labelled as unchecked. An item
 * with a warning starts unticked (a note leaves it ticked: D294); one xbind
 * blocked is shown with its reason and cannot be ticked. Nothing is
 * applied until the person presses Apply — their own click, on a button
 * armed like the approval sheet's — and xbind may first ask for a recent
 * sign-in (the password, or signing in again: the ticks are kept either
 * way).
 *
 *   properties  set      the change set, as GET /delegate/changesets/<id> answered
 *               person   who is asked
 * While the agent is stopped (off, paused, held, no agent: the state, or a
 * 409 {refusal} to an Apply from a dialog opened before) Apply is replaced
 * by why; Reject all stays.
 *
 * A PLAN (set.plan; docs/protocol/delegation.md §Plans) is reviewed here
 * too: its lines may create tiles and start a tile agent — drawn with the
 * coding agent, the mode and the brief "sent exactly like this", as the
 * single start's sheet draws them. A line says which lines it needs and
 * which need it; unticking one unticks the lines that need it, and a line
 * can be ticked only with the lines it needs. A start line that names the
 * person's saved sign-in carries its red warning and no tick of its own: it
 * starts ticked, and Apply — the footer saying how many of the ticked lines
 * run on the sign-in — accepts it for each (D268 as amended: "accepting 6
 * times is not great"); a quiet "Start without my sign-in" on the line opts
 * that one out, and Apply waits again whenever that count moves. A line
 * that asks for the tile's trust keeps its own trust tick and starts
 * unticked. A line that takes an admin's
 * rights is marked: for an admin it reads "applied as you", and Apply
 * is the consent for that line — an admin's binding
 * (binding.set, binding.remove) without a warning starts ticked like any
 * line, every other admin line unticked, their own tick (D279); for anyone
 * else it reads "needs an admin", can't be ticked,
 * and Ask an admin sends it to the workspace's admins as a request from
 * them (set.from on the admin's side: the same dialog, saying who asks). A
 * line of a kind this page doesn't know is shown and can't be ticked.
 * A binding of one provider tile to an http slot that xbind marks
 * pickable carries a quiet Change… at the end of its line (D280):
 * the tiles the slot could take instead (…/choices), the proposed one
 * marked; picking one draws xbind's description of that binding in the
 * line's place (…/describe), says "Changed by you — your agent proposed
 * …" with Use the proposed one, and makes Apply wait again. The tick
 * stays — a picked line with a warning is unticked, one xbind blocks can't
 * be ticked — and the pick goes with Apply (picks: {n: {provider, pin}});
 * nothing reaches the agent before. Never on a request from another person.
 * After Apply the results show in place; when every chosen line was
 * applied and nothing is left to do, the review closes itself (the plan's
 * card in the conversation keeps each line's outcome) — a failure stays
 * open until the person closes it.
 *
 *   events      bx-agent-done {id, verdict: 'applied' | 'rejected' | 'later', self?: true, created?: [path…], screens?: [{ref, tiles}]}
 *                 (created: the tiles an Apply made here created — the dock hands them to the shell, D281;
 *                 screens: [{ref, tiles}] the screens its lines made or arranged, D362)
 *               bx-agent-review {kind: 'changeset', id}   (Undo made a new set: review it)
 *               bx-agent-full {id}   (docked: the person wants the whole dialog — the same set, its ticks kept)
 *
 * A LINE THAT DISABLES OR DELETES A TILE (D353; agent-danger.js,
 * agent-danger-words.js) wraps the whole review in the danger frame — a red
 * border, hazard bands top and bottom saying DANGER — under a plain
 * headline. Such a line is never ticked by anything: it is chosen by its own
 * confirmation (the tile's path typed, or a tick naming the tile), and its
 * red button — on the line, at the left, disabled until it is confirmed,
 * armed a moment after — applies it with the other ticked lines. The foot's
 * end holds Decline, the default (Enter declines from anywhere but a field
 * or a control); its quiet Apply applies the other lines and never this
 * one. If what the line does changed since it was proposed, xbind refuses
 * the apply and the line shows as it is now, to confirm again.
 *
 * HELD (`hold`, D381; the foot's, while the agent's turn that proposed it
 * still runs): the same review, read whole — its lines, Show all — but
 * Apply, Reject, Ask for changes, Open full review, Ask an admin, a danger
 * line's confirmation and red button, the ticks, Change… and a start line's
 * sign-in control wait, disabled in their places under one line
 * (heldLine); when it lifts, Apply waits CHOICES.armMs from then.
 *
 * DOCKED (`docked`, D302): the same review, in the dock's foot where the
 * input is — a dialog that is not modal: no scrim, the dock's width (its lines'
 * before and after one above the other below 560 px), no focus of its own
 * when it appears (its host moves focus, never onto Apply), no trap; every
 * line, tick, warning, note, Change…, sign-in line, Reject, Ask for
 * changes… and Apply — armed and stepped up as in the dialog, the same
 * calls — and "Open full review", which asks its host for the dialog.
 *   methods     focusHeading()   focus on its heading — read, never acted on
 *               holding          Apply is under way, or its results show (its host keeps it shown)
 */
import { LitElement, html, css, unsafeCSS, nothing } from '/vendor/lit-all.min.js';
import { prettyLink } from '/vendor/agent-pretty.js'; // Show Pretty (D364)
import '/vendor/bx-icons.js';
import { chromeCss } from '/vendor/agent-chrome-css.js';
import { agentStore } from '/vendor/agent-chrome-store.js';
import { uncovered, onUnsettled, signinRow, WidenGuard, noteBox, standingEl, heldLine, described } from '/vendor/bx-agent-approve.js';
import { shown, hiddenLine } from '/vendor/agent-shown.js';
import { dangerCss, band, heading as dangerHeading, card as dangerCard } from '/vendor/agent-danger.js';
import { DANGER, isDanger, dangerOf, dangerChosen, dangerBody, dangerArmed, dangerText } from '/vendor/agent-danger-words.js';
import { picture, contents, tileEl, CONTENTS_FROM } from '/vendor/agent-plan-picture.js';
import { el, pictureLine, marksRow, contentsEl, drawCss } from '/vendor/agent-plan-draw.js'; // each line as elements, the contents at the top (D471)
import { NOTE } from '/vendor/agent-decide-words.js';
import { SET, isSet } from '/vendor/agent-several-words.js';
import { RowsSeen, planTiles, planKeys, severalCssText } from '/vendor/agent-several-rows.js';
import { CHOICES, warning, stateText, tickable, initialTicks, reviewWords, resultOf, resultsWords, stepUp, stopRefusal, stopWords, endedWords, knownState, UNKNOWN_STATE, lengthNote, briefShown } from '/vendor/agent-chrome-words.js';
import { lineState, canTick, planTicks, setTick, keepTicks, lineNotes, planWords, startReq, startRows, askedWords, waitingWords, closesItself, closingWords, PLAN_CLOSE_MS, signinLines, signinCount, SIGNIN_FOOT,
  PICK, pickable, proposedOf, withPicks, pickedTicks, pickBody, pickRow, createdTiles, appliedScreens } from '/vendor/agent-plan-words.js';

const KEEP = 'xbin-agent-ticks:'; // sessionStorage: a set's ticks, kept across signing in again
const PICKS = 'xbin-agent-picks:'; // …and its picks of a provider (D280): {n: {provider, pin, item}}

// a set's picks as kept (signing in again leaves the page): only lines that still offer one
function keptPicks(cs) {
  let kept = null;
  try { kept = JSON.parse(sessionStorage.getItem(PICKS + cs.id) || 'null'); } catch { /* none kept */ }
  if (!kept || typeof kept !== 'object' || cs.state !== 'proposed') return {};
  return Object.fromEntries(Object.entries(kept).filter(([n, p]) => p && typeof p.provider === 'string' && p.item && pickable(cs, (cs.items || [])[Number(n) - 1])));
}

// a state xbind wrote as an outline (a screen's arrangement, D362: "Side by side:" and its 2-space indents): a line a
// block, its indent kept, and a line too long for a narrow review hangs under its own text, not under the margin
function outlined(t) {
  if (typeof t !== 'string' || !t.includes('\n')) return t;
  return t.split('\n').map((l) => html`<span class="ol" style=${`--i:${l.length - l.trimStart().length}`}>${l.trimStart() || '\u00a0'}</span>`);
}

// a note xbind wrote without a tag of its own (a screen line's "the screen is Canvas: its mode places the tiles…", D362):
// a note, never drawn as a warning
const noteOf = (w) => (/^[A-Z][A-Z ]{1,20}:/.test(String(w || '')) ? warning(w) : { tag: 'NOTE', icon: 'info', text: String(w || '') });

export class BxAgentChanges extends LitElement {
  static properties = {
    set: { attribute: false }, person: { type: String }, docked: { type: Boolean, reflect: true },
    hold: { type: Boolean, reflect: true }, // the agent's turn that proposed it still runs (D381): everything that decides waits
    _ticks: { state: true }, _signins: { state: true }, _view: { state: true }, _step: { state: true }, _busy: { state: true }, _err: { state: true }, _armed: { state: true },
    _stopped: { state: true }, _briefs: { state: true }, _closing: { state: true },
    _note: { state: true }, // "Ask for changes…": null closed, else the words so far (D269)
    _picks: { state: true }, // the person's picks of a provider (D280): {n: {provider, pin, item}}
    _pickOpen: { state: true }, // the list of tiles a line could take: {n, loading?, error?, proposed?, choices?, more?} | null
    _given: { state: true }, // a line that disables or deletes a tile: n → what its person typed, or the tile when they ticked it (D353)
    _goArmed: { state: true }, _stale: { state: true }, // …its red button armed; what it does changed since it was proposed
  };

  static styles = [chromeCss, dangerCss, unsafeCSS(severalCssText), drawCss, css`
    :host { position: fixed; inset: 0; z-index: 2147483000; display: flex; align-items: center; justify-content: center; }
    .scrim { position: absolute; inset: 0; background: var(--bx-scrim, rgba(0, 0, 0, 0.55)); }
    .dlg { position: relative; display: flex; flex-direction: column; width: min(860px, calc(100vw - 32px)); max-height: calc(100vh - 32px);
      background: var(--bx-panel-2, #262730); border: 2px solid var(--bx-text, #E9EAF0); box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6)); }
    @media (max-width: 640px) { .dlg { width: 100vw; height: 100vh; max-height: none; border-width: 0; } }
    .in { display: flex; flex-direction: column; gap: 12px; padding: 12px 16px; overflow: auto; min-height: 0; flex: 1; }
    h2[tabindex]:focus, h2[tabindex]:focus-visible { outline: none; } /* where focus lands: read, not acted on */
    .top { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 16px; } .top h2 { margin: 0; }
    .items { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
    .item { display: flex; gap: 12px; align-items: flex-start; padding: 8px 12px; border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028); }
    .item.blocked { opacity: .85; border-style: dashed; }
    .item .ix { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 6px; }
    .item .n { flex: none; min-width: 1.2em; text-align: right; line-height: 24px; color: var(--bx-muted, #A3A6B6); font-variant-numeric: tabular-nums; }
    .item > input { margin-top: 5px; }
    @media (max-width: 640px) { .item { gap: 6px; padding: 8px; } }
    .item.shown { outline: 2px solid var(--bx-accent, #8C9BFF); outline-offset: -1px; }
    .why { color: var(--bx-muted, #A3A6B6); } .why .qt { color: var(--bx-text, #E9EAF0); white-space: pre-wrap; overflow-wrap: anywhere; }
    .facts { margin: 0; padding: 0 0 0 16px; color: var(--bx-muted, #A3A6B6); } .facts li { padding: 1px 0; }
    .ba { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
    @media (max-width: 640px) { .ba { grid-template-columns: 1fr; } }
    .ba > div { min-width: 0; padding: 4px 8px; border-radius: var(--bx-radius, 2px); white-space: pre-wrap; }
    .ba .b { background: var(--bx-diff-del-bg, #342429); } .ba .a { background: var(--bx-diff-add-bg, #1D302D); }
    .ba .lb { display: block; font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em);
      text-transform: uppercase; color: var(--bx-muted, #A3A6B6); }
    .ba .ol { display: block; padding-left: calc((var(--i, 0) + 2) * 1ch); text-indent: -2ch; }
    .warning, .note { display: flex; gap: 8px; align-items: flex-start; }
    .warning .tag, .note .tag { flex: none; }
    .note > span:last-child { color: var(--bx-muted, #A3A6B6); }
    .res { display: inline-flex; gap: 6px; align-items: center; font-weight: 600; }
    .res.ok { color: var(--bx-ok, #A3CF5E); } .res.bad { color: var(--bx-danger, #FF7A7A); } .res.warn { color: var(--bx-warn, #F2994A); }
    .foot { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; padding: 8px 16px; border-top: 1px solid var(--bx-border, #33353F); }
    .foot .fw { flex: 1; min-width: 160px; }
    .foot .signin { flex: 1 1 100%; } /* the ticked lines on the person's sign-in, said once more above Apply (D268) */
    .step { display: flex; flex-direction: column; gap: 8px; max-width: 460px; }
    .item.off { border-style: dashed; }
    .item dl.rows { margin: 0; display: grid; grid-template-columns: max-content 1fr; gap: 4px 12px; }
    .item dl.rows dt { color: var(--bx-muted, #A3A6B6); } .item dl.rows dd { margin: 0; min-width: 0; }
    .item pre.brief { margin: 4px 0 0; padding: 6px 8px; max-height: 220px; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere;
      background: var(--bx-code-bg, #16171D); border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); }
    .ask { display: flex; gap: 8px; align-items: flex-start; padding: 8px 12px; border: 1px solid var(--bx-warn, #F2994A); border-radius: var(--bx-radius, 2px); }
    .ask { align-items: center; flex-wrap: wrap; border-color: var(--bx-border, #33353F); }
    .ask .fw { flex: 1; min-width: 200px; }
    .notebox { display: flex; flex-direction: column; gap: 4px; padding: 8px 16px; border-top: 1px solid var(--bx-border, #33353F); }
    .notebox textarea { width: 100%; box-sizing: border-box; resize: vertical; min-height: 3.5em; }
    /* the pick of a provider (D280): a quiet control at the end of the After row, the list under the line, the note */
    .pickbtn { padding: 0 6px; min-height: 0; font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); white-space: nowrap; }
    .picklist { display: flex; flex-direction: column; gap: 4px; padding: 6px 8px; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); }
    .picklist .pickrow { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; width: 100%; text-align: left; min-height: 0; padding: 6px 8px; font-weight: 400; }
    .picklist .pickrow.on { border-color: var(--bx-accent, #8C9BFF); }
    .picklist .pickrow .pk { display: flex; gap: 6px; align-items: baseline; flex-wrap: wrap; }
    .pickline { display: flex; gap: 8px; align-items: baseline; flex-wrap: wrap; }
    /* docked in the dock's foot (D302): the input's place, the dock's width — no scrim, no shadow, it scrolls inside */
    :host([docked]) { position: static; inset: auto; z-index: auto; display: flex; flex-direction: column; min-height: 0; }
    :host([docked]) .scrim { display: none; }
    :host([docked]) .dlg { width: 100%; height: auto; max-height: 100%; flex: 1 1 auto; min-height: 0; border-width: 2px 0 0; box-shadow: none; container-type: inline-size; }
    :host([docked]) .in { padding: 10px 12px; }
    :host([docked]) .foot { padding: 8px 12px; }
    :host([docked]) .item { padding: 8px; gap: 8px; }
    @container (max-width: 560px) { .ba { grid-template-columns: 1fr; } .item dl.rows { grid-template-columns: 1fr; gap: 0 12px; } .item dl.rows dd { margin-bottom: 4px; } .foot .fw { min-width: 100%; } }
    :host([docked]) .xbar { flex-wrap: wrap; row-gap: 2px; }
    .xbar .full { margin: -2px 0 -2px auto; min-height: 24px; padding: 0 6px; gap: 4px; border: 0; background: none; color: inherit; text-transform: none; letter-spacing: 0;
      font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); white-space: nowrap; }
    .xbar .full:hover:not(:disabled) { background: none; box-shadow: inset 0 0 0 1px currentColor; }
    .xbar .who ~ .full, .xbar .full ~ .xclose { margin-left: 4px; }
  `];

  constructor() {
    super();
    this._rows = new RowsSeen(this); // the tiles of its starts on several (D441)
    this.set = null; this.person = ''; this.docked = false; this.hold = false;
    this._ticks = []; this._view = 'review'; this._step = null; this._busy = false; this._err = ''; this._armed = false;
    this._stopped = ''; this._briefs = []; this._closing = false; this._note = null; this._picks = {}; this._pickOpen = null; this._created = []; this._screens = [];
    this._given = {}; this._goArmed = false; this._stale = false; this._goTimer = 0;
    this._signins = {}; // n → {signin, trust, all}: a start line's own sign-in lines, ticked ("Use my … sign-in", "I trust this tile's source")
    this._widen = new WidenGuard(this); // …a tick held like Apply: the person's own click, a moment after it shows
    this._timer = 0; this._closeTimer = 0;
    this.store = agentStore();
  }

  /** asked: the set is a request from another person (this is an admin's review of it). */
  get asked() { return !!(this.set && this.set.from); }

  willUpdate(ch) {
    // held, or alive again (D381): Apply waits CHOICES.armMs from the moment it can be clicked; a list of picks closes
    if (ch.has('hold') && ch.get('hold') !== undefined && !ch.has('set')) { this._arm(); if (this.hold) this._pickOpen = null; }
    if (!ch.has('set') || !this.set) return;
    const cs = this.set;
    if ((ch.get('set') || {}).id !== cs.id) { // another set: nothing of the last one's closing, its words, its lines' sign-in answers, what an Apply created
      this._closing = false; clearTimeout(this._closeTimer); this._note = null; this._signins = {}; this._created = []; this._screens = []; this._applied = false;
      this._rows.reset();
      this._given = {}; this._stale = false; this._goArmed = false; // (a path typed for one set is never another's)
      this._picks = keptPicks(cs); this._pickOpen = null; // its own picks, as kept across signing in again (D280)
    }
    if (cs.state !== 'proposed') { this._picks = {}; this._pickOpen = null; }
    this._view = cs.state === 'proposed' ? 'review' : 'results';
    this._step = null; this._err = ''; this._stopped = '';
    let kept = null;
    try { kept = JSON.parse(sessionStorage.getItem(KEEP + cs.id) || 'null'); } catch { /* none kept */ }
    const ok = new Set((cs.items || []).filter(tickable).map((it) => it.n));
    const shown = withPicks(cs, this._picks); // (a picked line is judged as xbind described it with the picked tile)
    if (cs.plan) this._ticks = Array.isArray(kept) ? keepTicks(shown, kept) : planTicks(shown);
    else this._ticks = Array.isArray(kept) ? kept.filter((n) => ok.has(n)) : initialTicks(cs);
    this._briefs = [];
    this._arm();
  }

  updated(ch) {
    // docked, it never takes focus by appearing (its host decides, D302 S4): only a view the person's own click opened
    const moved = (k) => ch.has(k) && ch.get(k) !== undefined && ch.get(k) !== this[k];
    if (this.docked ? moved('_view') || moved('_step') : ch.has('set') || ch.has('_view') || ch.has('_step')) this.renderRoot.querySelector('h2')?.focus();
  }

  /** focusHeading(): focus on the heading — where Enter and Space decide nothing (the dock's foot, D302). */
  focusHeading() { this.renderRoot.querySelector('h2')?.focus(); }

  /** rearm(): Apply waits again — what its host lists around it changed (D302). */
  rearm() { this._arm(); }

  /** holding: Apply is under way, a recent sign-in is asked for, or its results show — its host keeps it shown until it is done. */
  get holding() { return !!(this._busy || this._step || (this.set && this._view === 'results' && this._applied)); }

  connectedCallback() {
    super.connectedCallback();
    this._unsub = this.store.subscribe(() => this.requestUpdate());
    this._offSettle = onUnsettled(() => this._arm()); // back in front of the person (their attention, the dock opening): Apply waits again
  }
  disconnectedCallback() { super.disconnectedCallback(); clearTimeout(this._timer); clearTimeout(this._closeTimer); clearTimeout(this._goTimer); if (this._unsub) this._unsub(); this._offSettle?.(); this._offSettle = null; }

  /** the lines of the review that disable or delete a tile and wait for their confirmation (D353): what wears the frame. */
  _danger() { return this.set && !this.asked && this._view !== 'results' ? dangerOf(this.set) : []; }

  // a line's confirmation typed or ticked: the red button is ready once it matches, armed a moment after — again at every change
  _give(n, value) { this._given = { ...this._given, [n]: value }; this._rearmGo(); }
  _rearmGo() {
    this._goArmed = false; clearTimeout(this._goTimer);
    if (this.set && dangerArmed(this.set, this._given)) this._goTimer = setTimeout(() => { this._goArmed = true; }, CHOICES.armMs);
  }

  /** stopped: why nothing can be applied now ('' when it can) — xbind's 409, else the state (the asker's agent's, for a request from someone else: only xbind knows it). */
  get stopped() { return this._stopped || (this.asked ? '' : stopRefusal(this.store.state)); }

  _stop() {
    const w = stopWords(this.stopped, 'changeset');
    return html`<div class="banner warn stopped" role="status" data-stopped=${this.stopped}><bx-icon name="pause"></bx-icon>
      <span><b>${w.title}.</b> ${w.text} ${w.still}</span></div>`;
  }

  _arm() {
    this._armed = false; clearTimeout(this._timer); this._timer = setTimeout(() => { this._armed = true; }, CHOICES.armMs);
    this._rearmGo(); // (the red button waits again too, whenever Apply does)
  }

  _done(verdict, self = false) {
    // a review whose plan was applied here closes as applied, whatever closed it — Esc, its ✕, while it says it is
    // closing: never "later", which would set a decided plan aside (a foot held open on it, its tiles never handed
    // over: D281, D302)
    if (verdict === 'later' && this._applied && this._view === 'results') verdict = 'applied';
    clearTimeout(this._closeTimer);
    const created = this._created || [], screens = this._screens || [];
    this._created = []; this._screens = [];
    this.dispatchEvent(new CustomEvent('bx-agent-done', { detail: { id: this.set && this.set.id, verdict, ...(self ? { self: true } : {}), ...(created.length ? { created } : {}), ...(screens.length ? { screens } : {}) },
      bubbles: true, composed: true }));
  }

  _tick(n, on) {
    const was = this._onSignin(), cs = this._shown();
    if (cs.plan) this._ticks = on && !canTick(cs, this._ticks, cs.items[n - 1]) ? this._ticks : setTick(cs, this._ticks, n, on);
    else this._ticks = on ? [...new Set([...this._ticks, n])].sort((a, b) => a - b) : this._ticks.filter((x) => x !== n);
    this._keep();
    if (this._onSignin() !== was) this._arm(); // what Apply accepts of the person's sign-in moved: it waits again (D268)
  }

  // the ticks and the picks, kept across signing in again
  _keep() {
    try { sessionStorage.setItem(KEEP + this.set.id, JSON.stringify(this._ticks)); sessionStorage.setItem(PICKS + this.set.id, JSON.stringify(this._picks)); } catch { /* not kept */ }
  }

  /** the set as the review shows it: each picked line as xbind described it with the picked tile (D280). */
  _shown() { return this.set && this.set.plan && !this.asked && this._view === 'review' ? withPicks(this.set, this._picks) : this.set; }

  // ---- the pick of a provider (D280) ----

  // Change…: the tiles the line's slot could take instead, read from xbind (and closed again)
  async _togglePick(n) {
    if (this._pickOpen && this._pickOpen.n === n) { this._pickOpen = null; return; }
    this._pickOpen = { n, loading: true };
    const r = await this.store.choices(this.set.id, n);
    if (!this._pickOpen || this._pickOpen.n !== n) return; // closed, or another opened meanwhile
    this._pickOpen = r.ok ? { n, proposed: r.proposed, choices: r.choices, more: r.more } : { n, error: r.error };
    await this.updateComplete;
    this.renderRoot.querySelector(`[data-n="${n}"] .picklist button`)?.focus();
  }

  // a tile picked: xbind describes the line with it; that is what the review shows, and Apply waits again
  async _pick(n, provider) {
    const open = this._pickOpen;
    if (!open || this._busy) return;
    if (provider === open.proposed) { this._unpick(n); this._pickOpen = null; return; }
    this._busy = true;
    const d = await this.store.describe(this.set.id, n, provider);
    this._busy = false;
    if (!d.ok) { this._pickOpen = { ...open, error: d.error }; return; }
    this._picks = { ...this._picks, [n]: { provider, pin: d.pin, item: d.item } };
    this._pickOpen = null;
    this._ticks = pickedTicks(this._shown(), this._ticks, n);
    this._keep(); this._arm();
    await this.updateComplete;
    this.renderRoot.querySelector(`[data-n="${n}"] [data-pick-change]`)?.focus();
  }

  // Use the proposed one: the line as the agent proposed it again
  _unpick(n) {
    if (!this._picks[n]) return;
    const { [n]: _gone, ...rest } = this._picks;
    this._picks = rest;
    this._ticks = pickedTicks(this._shown(), this._ticks, n, false);
    this._keep(); this._arm();
  }

  // after a 409 {changed: [n]}: a picked line is described again as it is now — or put back, when it can't be
  async _redescribe(ns) {
    for (const n of ns) {
      const p = this._picks[n];
      if (!p) continue;
      const d = await this.store.describe(this.set.id, n, p.provider);
      if (d.ok) this._picks = { ...this._picks, [n]: { ...p, pin: d.pin, item: d.item } };
      else { const { [n]: _gone, ...rest } = this._picks; this._picks = rest; }
      this._ticks = pickedTicks(this._shown(), this._ticks, n);
    }
    this._keep();
  }

  _pickList(n) {
    const o = this._pickOpen;
    if (o.loading) return html`<div class="picklist small muted" data-picks=${n} role="status">…</div>`;
    if (o.error) return html`<div class="picklist" data-picks=${n}><div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${o.error}</span></div></div>`;
    const cur = (this._picks[n] && this._picks[n].provider) || o.proposed;
    return html`<div class="picklist" data-picks=${n} role="group" aria-label=${PICK.heading}><div class="small muted">${PICK.heading}</div>
      ${o.choices.map((c) => { const r = pickRow(c, o.proposed); return html`<button class="pickrow ${r.provider === cur ? 'on' : ''}" data-pick=${r.provider} aria-pressed=${r.provider === cur ? 'true' : 'false'} ?disabled=${this._busy}
          @click=${() => this._pick(n, r.provider)}><span class="pk" data-tip=${r.line || nothing}>${el(tileEl(r.provider, null))}${r.marks.map((m) => html`<span class="tag" data-mark=${m}>${m}</span>`)}</span>
          ${r.blocked ? html`<span class="small" data-pick-blocked>${r.blocked}</span>` : nothing}</button>`; })}
      ${o.choices.length < 2 ? html`<div class="small muted" data-picks-none>${PICK.none}</div>` : nothing}${o.more ? html`<div class="small muted" data-picks-more>${PICK.more}</div>` : nothing}</div>`;
  }

  // how many of the ticked lines run on the person's saved sign-in once applied (the footer's count; 0 for admin changes)
  _onSignin() { return this.set && this.set.plan ? signinCount(this.set, this._ticks, this._signins) : 0; }

  // the start lines whose sign-in goes in, among the lines to apply: {signin: [n…], trust: [n…], seen} — a line that
  // names its sign-in, by Apply (D268), unless started without it; an older xbind's by its own line (trust only with it)
  _signinTicks() {
    return signinLines(this.set, this._ticks, this._signins);
  }

  // danger: the red button's apply — the ticked lines and each line that disables or deletes a tile its person confirmed
  // (D353); otherwise never such a line, whatever was typed
  // whether a line of these starts an agent on several tiles that weren't all on screen yet (D441)
  _unseen(ns) {
    const items = this.set.items || [];
    return ns.some((n) => { const it = items[n - 1]; return !!it && it.kind === 'agent.start' && !this._rows.all(planKeys(startReq(it), n)); });
  }

  async _apply(e, password = '', danger = false) {
    if (!e || !e.isTrusted || !(danger ? this._goArmed : this._armed) || this._busy || this.hold || !document.hasFocus() || !uncovered(e.currentTarget)) return;
    if (danger && !dangerArmed(this.set, this._given)) return;
    const items = this.set.items || [];
    const chosen = danger ? dangerChosen(this.set, this._ticks, this._given) : this._ticks.filter((n) => !isDanger(items[n - 1]));
    if (this._unseen(chosen)) return; // (its button says so)
    const confirm = danger ? dangerBody(this.set, this._given) : {};
    if (!chosen.length) return this._reject(e);
    if (this.stopped) return; // "Apply none" ends the set rejected
    this._busy = true; this._err = '';
    const r = await this.store.apply(this.set.id, chosen, password, signinLines(this.set, chosen, this._signins), this.asked ? {} : pickBody(this._picks, chosen), confirm);
    this._busy = false;
    if (r.ok) {
      try { sessionStorage.removeItem(KEEP + this.set.id); sessionStorage.removeItem(PICKS + this.set.id); } catch { /* nothing kept */ }
      this._created = createdTiles(r.set, chosen); // opened on the screen once the review closes (D281)
      this._screens = appliedScreens(r.set, chosen); // …and the screen its lines made or arranged shown (D362)
      this._applied = true; // (its results are this review's own: a docked one stays until they are done, D302)
      this.set = r.set; this._view = 'results'; this._step = null;
      // every chosen line applied, nothing left to do here: the results show for a moment and the review closes
      // itself — the plan's card in the conversation keeps them. A failure stays open until the person closes it, and
      // so does a tile deleted or switched off: where it comes back is said here (D353)
      if (!danger && closesItself(r.set, chosen)) { this._closing = true; this._closeTimer = setTimeout(() => this._done('applied', true), PLAN_CLOSE_MS); }
      return;
    }
    if (r.stopped) { // never sent again: the reason shows where Apply was, and focus moves to Reject all
      this._stopped = r.stopped; this._step = null;
      await this.updateComplete;
      this.renderRoot.querySelector('button[data-reject]')?.focus();
      return;
    }
    if (r.stepUp) { this._step = { kind: r.stepUp, error: r.error || '', danger }; this._arm(); return; }
    if (r.changed) { // what a line showed changed since (its sign-in, a picked line): nothing was applied — read the set again, say why, wait again
      const fresh = await this.store.changeset(this.set.id);
      if (fresh) this.set = fresh;
      if (r.danger) { // a line that disables or deletes a tile, described as it is now (D353): read again, confirmed again
        this._stale = true; this._step = null;
        const gone = new Set(Array.isArray(r.changed) ? r.changed : []);
        this._given = Object.fromEntries(Object.entries(this._given).filter(([n]) => !gone.has(Number(n))));
        this._rearmGo();
      }
      if (Array.isArray(r.changed)) await this._redescribe(r.changed); // (D280: the picked lines xbind describes otherwise now)
      await this.updateComplete;
    }
    this._err = r.error; this._arm();
  }

  async _ask(e) {
    if (!e || !e.isTrusted || !this._armed || this._busy || this.hold || !document.hasFocus() || !uncovered(e.currentTarget)) return;
    this._busy = true; this._err = '';
    const r = await this.store.ask(this.set.id);
    this._busy = false;
    if (r.ok) { this.set = r.set; return; }
    if (r.stopped) this._stopped = r.stopped; else this._err = r.error;
  }

  async _reject(e, note = '') {
    if (!e || !e.isTrusted || this._busy || this.hold) return;
    this._busy = true;
    const r = await this.store.reject(this.set.id, note); // note: "Reject and tell my agent" (D269)
    this._busy = false;
    if (r.ok) { try { sessionStorage.removeItem(KEEP + this.set.id); } catch { /* nothing kept */ } this._done('rejected'); } else this._err = r.error;
  }

  // a decided plan's line that still waits for xbin: the person takes it back (POST …/reject on a set with a waiting line cancels it)
  async _cancelWaiting(e) {
    if (!e || !e.isTrusted || this._busy) return;
    this._busy = true; this._err = '';
    const r = await this.store.reject(this.set.id);
    this._busy = false;
    if (r.ok && r.set) this.set = r.set; else if (!r.ok) this._err = r.error;
  }

  async _undo(e) {
    if (!e || !e.isTrusted || this._busy) return;
    this._busy = true; this._err = '';
    const r = await this.store.undo(this.set.id);
    this._busy = false;
    if (!r.ok) { this._err = r.error; return; }
    // a new proposal: it opens for review like any other, and does nothing by itself
    this.dispatchEvent(new CustomEvent('bx-agent-review', { detail: { kind: 'changeset', id: r.set.id }, bubbles: true, composed: true }));
  }

  _signIn() {
    // the ticks are in sessionStorage: the page comes back to this set with them
    location.href = `/login?next=${encodeURIComponent(`/xbin/agent?changes=${encodeURIComponent(this.set.id)}`)}`;
  }

  _key(e) {
    if (e.key === 'Escape' && this._pickOpen) { // the list closes first, and the line's Change… has the keys again
      e.preventDefault(); const n = this._pickOpen.n; this._pickOpen = null;
      this.updateComplete.then(() => this.renderRoot.querySelector(`[data-n="${n}"] [data-pick-change]`)?.focus());
      return;
    }
    if (e.key === 'Escape') { e.preventDefault(); this._done('later'); return; }
    if (e.key === 'Enter' && e.target instanceof HTMLElement && e.target.matches('button[data-apply], button[data-danger-go]')) { e.preventDefault(); return; }
    if (e.key === 'Enter' && this._danger().length && !this._step && this._view === 'review' && e.target instanceof HTMLElement && !e.target.closest('button, input, textarea, select, a, summary, label')) {
      e.preventDefault(); this._reject(e); return; // a review that disables or deletes a tile: Enter declines (D353)
    }
    if (e.key !== 'Tab' || this.docked) return; // (docked: no trap — it is the input's place, not a modal)
    const f = [...this.renderRoot.querySelectorAll('button:not([disabled]), input:not([disabled]), textarea, [tabindex="0"]')].filter((x) => x.offsetParent !== null);
    if (!f.length) return;
    const at = this.renderRoot.activeElement, first = f[0], last = f[f.length - 1];
    if (e.shiftKey && (at === first || !f.includes(at))) { e.preventDefault(); last.focus(); } else if (!e.shiftKey && at === last) { e.preventDefault(); first.focus(); }
  }

  render() {
    const cs = this.set;
    if (!cs) return nothing;
    const danger = this._danger().length > 0;
    return html`<div class="scrim"></div>
      <div class="dlg ${danger ? 'danger' : ''}" role="dialog" aria-modal=${this.docked ? nothing : 'true'} aria-labelledby="h" data-view=${this._step ? 'stepup' : this._view} ?data-danger=${danger} @keydown=${this._key}>
        <div class="xbar"><bx-icon name="shield"></bx-icon><span data-bar>${cs.plan ? planWords(cs, this._ticks).bar : 'xbin: admin changes'}</span>${this.person ? html`<span class="who">asking ${this.person}</span>` : nothing}
          ${this.docked && this._view === 'review' && !this._step && !this._busy ? html`<button class="quiet full" data-full ?disabled=${this.hold} aria-describedby=${described(this.hold)} @click=${() => this.dispatchEvent(new CustomEvent('bx-agent-full', { detail: { id: cs.id }, bubbles: true, composed: true }))}><bx-icon name="expand"></bx-icon>Open full review</button>` : nothing}
          ${/* a way out that decides nothing — what Esc does: it waits in the list (D266) */ ''}<button class="xclose" data-close aria-label=${this._view === 'review' ? 'Close, decide later' : 'Close'}
            data-tip=${this._view === 'review' ? 'Close, decide later' : 'Close'} @click=${() => this._done('later')}><bx-icon name="xmark"></bx-icon></button></div>
        ${danger ? band('top') : nothing}
        ${this._step ? this._stepUp(cs) : this._view === 'results' ? this._results(cs) : this._review(this._shown())}
        ${danger ? band('bottom') : nothing}
      </div>`;
  }

  _item(it, i, total, review) {
    const cs = review ? this._shown() : this.set, plan = !!cs.plan;
    const orig = ((this.set.items || [])[it.n - 1]) || it; // (the line as the agent proposed it: what a pick is offered on)
    const pick = review && !this.asked && pickable(this.set, orig), picked = review ? this._picks[it.n] : null;
    const change = pick ? html`<button class="quiet pickbtn" data-pick-change aria-expanded=${this._pickOpen && this._pickOpen.n === it.n ? 'true' : 'false'} ?disabled=${this._busy || this.hold} aria-describedby=${described(this.hold)}
      @click=${() => this._togglePick(it.n)}>${PICK.change}</button>` : nothing;
    const mode = it.kind === 'agent.start' && it.start ? startRows(it).mode.text : '', effects = [].concat(it.effects || []).filter((x) => x !== mode); // (its Mode row says that one)
    const on = this._ticks.includes(it.n);
    const res = review ? null : resultOf(it);
    const st = plan ? lineState(it) : (it.blocked ? 'blocked' : 'ok');
    const notes = plan ? lineNotes(cs, it) : { tag: '', needs: '', neededBy: '', why: '' };
    const can = plan ? canTick(cs, this._ticks, it) : tickable(it);
    const p = picture(mode ? { ...it, effects } : it, cs), told = !review && ['applied', 'waiting'].includes(it.result); // (done as approved: what it is and what came of it)
    const end = html`${change}${res && res.word ? html`<span class="res ${res.tone}" data-result=${it.result || ''}>${res.icon ? html`<bx-icon name=${res.icon}></bx-icon>` : nothing}${res.word}</span>` : nothing}`;
    return html`<li class="item ${it.blocked ? 'blocked' : ''} ${st !== 'ok' && st !== 'blocked' ? 'off' : ''}" data-n=${it.n} data-kind=${it.kind} data-line=${st} role="group"
        aria-label=${`Change ${i + 1} of ${total}${review ? (on ? ', selected' : ', not selected') : ''}`}>
      ${review ? html`<input type="checkbox" aria-label=${[`Apply: ${it.line || it.kind}`, ...(it.warnings || [])].join('. ')} .checked=${on} ?disabled=${(!can && !on) || this.hold} aria-describedby=${described(this.hold)}
        @change=${(e) => { this._tick(it.n, e.target.checked); e.target.checked = this._ticks.includes(it.n); }}>` : nothing}
      <span class="n" aria-hidden="true">${it.n}</span>
      <div class="ix">
        <div class="head">${pictureLine(p, end)}
        ${told ? nothing : marksRow(p, { admin: notes.tag ? { tag: notes.tag, full: st === 'ok' || st === 'needs-admin' ? notes.why || notes.tag : 'Takes an admin’s rights' } : null, needs: review && plan ? it.needs : [], later: it.deferred, go: (n) => this._show(n) })}</div>
        ${/* xbind's notes (D294): a warning's place, a note's quiet look — they leave the line ticked */ ''}${(told ? [] : it.notes || []).map((w) => { const x = noteOf(w); return html`<div class="note small" data-note=${x.tag}><bx-icon name=${x.icon}></bx-icon><span>${x.text}</span></div>`; })}
        ${it.blocked && review ? html`<div class="banner warn" data-blocked><bx-icon name="lock"></bx-icon><span><b>Can't be applied.</b> ${it.blocked}</span></div>` : nothing}
        ${review && st === 'unknown' ? html`<div class="small muted" data-why>${notes.why}</div>` : nothing}
        ${res && res.text ? html`<div class="small ${res.tone === 'bad' ? 'err' : 'muted'}">${res.text}</div>` : nothing}
        ${it.kind === 'agent.start' && it.start && !told ? this._start(it) : nothing}
        ${p.states && !told ? html`<div class="ba mono small"><div class="b" data-before><span class="lb">Before</span>${outlined(stateText(it, 'before')) ?? '—'}</div><div class="a" data-after><span class="lb">After</span>${outlined(stateText(it, 'after')) ?? '—'}</div></div>` : nothing}
        ${pick && this._pickOpen && this._pickOpen.n === it.n ? this._pickList(it.n) : nothing}
        ${picked || (!review && it.picked) ? html`<div class="small pickline" data-picked><span>${PICK.changed(proposedOf(review ? orig : it))}</span>${picked ? html`<button class="link" data-pick-undo ?disabled=${this._busy || this.hold} @click=${() => this._unpick(it.n)}>${PICK.use}</button>` : nothing}</div>` : nothing}
        ${p.facts.length && !told ? html`<ul class="facts small" data-effects>${p.facts.map((x) => html`<li>${x}</li>`)}</ul>` : nothing}
        ${!review && dangerText(it) ? html`<div class="small" data-danger-done>${dangerText(it)}</div>` : !review && it.result === 'applied' && it.undoByHand ? html`<div class="small muted" data-byhand>${it.undoByHand}.</div>` : nothing}
        ${it.why && !told ? html`<div class="why small" data-reason>${hiddenLine(it.why)}<span>Agent’s reason, unchecked: </span><span class="qt">${shown(it.why)}</span></div>` : nothing}
      </div></li>`;
  }

  /** _show(n): line n in view, marked for a moment (its contents entry, or a line that hangs on it). */
  _show(n) {
    const at = this.renderRoot.querySelector(`.item[data-n="${n}"], [data-danger="${n}"]`);
    if (!at) return;
    at.scrollIntoView({ block: 'center', behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' });
    (at.querySelector('input:not([disabled])') || at.querySelector('.vb'))?.focus({ preventScroll: true });
    at.classList.add('shown'); setTimeout(() => at.classList.remove('shown'), 1200);
  }

  // the contents: the plan by tile, where it has enough lines to lose one's way in
  _contents(cs) { return cs.plan && (cs.items || []).length >= CONTENTS_FROM ? contentsEl(contents(cs, this._ticks), (n) => this._show(n)) : nothing; }

  // an agent.start line: the coding agent, the mode and the brief, as the single start's sheet draws them
  _start(it) {
    const r = startRows(it), req = startReq(it);
    const all = this._briefs.includes(it.n);
    const brief = briefShown(r, all); // (the box: the text above xbin's standing lines where xbind marked them, D270)
    return html`<dl class="rows small" data-start>
        <dt>Mode</dt><dd data-row="mode"><span class="tag ${r.mode.tone}" tabindex="0" data-tip=${r.mode.text}>${r.mode.tag}</span>${r.mode.name ? html` <span class="mono muted">${r.mode.name}</span>` : nothing}</dd>
        <dt>Coding agent</dt><dd data-row="agent">${r.agent}</dd>
        ${isSet(req) ? planTiles(req, it.n) : nothing}
        ${signinRow(r, this._view === 'review' && !this._busy && !this.hold ? { ...(this._signins[it.n] || {}), guard: this._widen,
    set: (patch) => { const was = this._onSignin(); this._signins = { ...this._signins, [it.n]: { ...(this._signins[it.n] || {}), ...patch } }; if (this._onSignin() !== was) this._arm(); },
    rearm: () => this._arm() } : null)}
        <dt>Network</dt><dd>${r.network}</dd>
        <dt>What it will be told</dt><dd>${r.briefBy ? html`<div class="small" data-row="brief-by">${r.briefBy}</div>` : nothing}${hiddenLine(r.brief)}<pre class="brief mono" tabindex="-1" data-row="brief">${shown(brief.box)}${brief.clipped ? '…' : ''}</pre>
          ${standingEl(brief.standing)}<div class="small muted"><span class="bx-facts wrap">${lengthNote(brief) ? html`<span>${lengthNote(brief)}</span>` : nothing}${brief.clipped ? html`<button class="link" data-show-all @click=${() => { this._briefs = [...this._briefs, it.n]; }}>Show all</button>` : nothing}<span>sent exactly like this</span>${r.brief ? prettyLink(() => r.brief, 'What it will be told') : nothing}</span></div></dd>
      </dl>`;
  }

  _review(cs) {
    const w = cs.plan ? planWords(cs, this._ticks) : { ...reviewWords(cs, this._ticks), reject: 'Reject all', ask: null, byHand: [] };
    if (this._danger().length) return this._dangerReview(cs, w);
    const items = cs.items || [], unseen = this._unseen(this._ticks);
    return html`<div class="in">
        <div class="top"><h2 id="h" tabindex="-1">${w.heading}</h2><span class="muted tipped" data-tip=${w.tip} data-tip-doc="/docs/workspace-agent.md#approvals" data-intro>${w.intro}</span></div>
        ${cs.replaces && cs.replaces.line ? html`<div class="banner" data-replaces><bx-icon name="info"></bx-icon><span>${shown(cs.replaces.line)}</span></div>` : nothing}
        ${cs.title ? html`<div class="quote"><span class="ql">${this.asked ? `Their agent's title, not checked by xbin` : `The agent's title, not checked by xbin`}</span>${hiddenLine(cs.title)}<span class="qt">${shown(cs.title)}</span></div>` : nothing}
        ${this._contents(cs)}
        <ul class="items">${items.map((it, i) => this._item(it, i, items.length, true))}</ul>
        ${w.byHand.length ? html`<div class="banner" data-byhand><bx-icon name="info"></bx-icon><span><b>Not undone by this.</b> ${w.byHand.join('. ')}.</span></div>` : nothing}
        ${w.ask ? this._askRow(w.ask) : nothing}
        ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}
      </div>
      ${/* the person's own proposal: rejected with words for their agent (D269) — another person's request takes none */ ''}${!this.asked && this._note !== null && !this.hold
        ? noteBox({ id: 'note', text: this._note, set: (t) => { this._note = t; }, close: () => { this._note = null; }, send: (e, note) => this._reject(e, note), label: NOTE.reject, busy: this._busy }) : nothing}
      ${this.hold ? heldLine() : nothing}
      <div class="foot">${cs.plan && this._onSignin() ? html`<span class="small parts signin" data-plan-signin=${this._onSignin()}><span class="tag bad"><bx-icon name="warning"></bx-icon>YOUR SIGN-IN</span><b>${SIGNIN_FOOT(this._onSignin())}</b></span>` : nothing}
        <span class="fw small muted" aria-live="polite">${unseen ? html`<span data-unread>${SET.unseenPlan}</span>` : html`<span class="tipped" data-tip=${w.footTip}>${w.footer}</span>`}</span>
        <button data-reject ?disabled=${this._busy || this.hold} aria-describedby=${described(this.hold)} @click=${this._reject}>${w.reject}</button>
        ${this.asked ? nothing : html`<button data-ask-changes aria-expanded=${this._note !== null ? 'true' : 'false'} ?disabled=${this._busy || this.hold} aria-describedby=${described(this.hold)}
          @click=${async () => { this._note = this._note === null ? '' : null; await this.updateComplete; if (this._note !== null) this.renderRoot.querySelector('textarea[data-note]')?.focus(); }}>${NOTE.ask}</button>`}
        ${this.stopped ? this._stop() : html`<button class="primary" data-apply ?disabled=${this.hold} aria-describedby=${described(this.hold)} aria-disabled=${this._armed && !this._busy && !this.hold && !unseen ? 'false' : 'true'} @click=${this._apply}>${w.apply}</button>`}</div>`;
  }

  // the review of a plan that disables or deletes a tile (D353): the danger lines first, each with its confirmation; the red
  // button on the last of them; the plan's other lines after; Decline at the foot's end, the default
  _dangerReview(cs, w) {
    const lines = this._danger(), items = cs.items || [];
    const others = items.filter((it) => !lines.includes(it) && !isDanger(it));
    const ticked = this._ticks.filter((n) => !isDanger(items[n - 1]));
    const ready = dangerArmed(cs, this._given), last = lines.filter((it) => !it.blocked).pop();
    const button = { label: DANGER.button(cs, this._given, ticked.length), ready, armed: this._goArmed, go: (e) => this._apply(e, '', true) };
    return html`<div class="in">
        ${dangerHeading(cs, lines)}
        ${cs.replaces && cs.replaces.line ? html`<div class="banner" data-replaces><bx-icon name="info"></bx-icon><span>${shown(cs.replaces.line)}</span></div>` : nothing}
        ${cs.title ? html`<div class="quote"><span class="ql">The agent's title, not checked by xbin</span>${hiddenLine(cs.title)}<span class="qt">${shown(cs.title)}</span></div>` : nothing}
        ${this._contents(cs)}
        ${this._stale ? html`<div class="banner bad" role="alert" data-danger-stale><bx-icon name="refresh"></bx-icon><span>${DANGER.stale}</span></div>` : nothing}
        ${lines.map((it) => dangerCard(it, { given: this._given, set: (n, v) => this._give(n, v), review: true, busy: this._busy || this.hold, by: this.hold ? 'held' : '', adminTag: lineNotes(cs, it).tag,
    button: it === last ? button : null }))}
        <p class="small muted" data-danger-enter>${DANGER.enter}</p>
        ${others.length ? html`<h3 class="others-h">The other lines of this plan</h3><ul class="items">${others.map((it, i) => this._item(it, i, others.length, true))}</ul>` : nothing}
        ${w.ask ? this._askRow(w.ask) : nothing}
        ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}
      </div>
      ${this._note !== null && !this.hold ? noteBox({ id: 'note', text: this._note, set: (t) => { this._note = t; }, close: () => { this._note = null; }, send: (e, note) => this._reject(e, note), label: NOTE.reject, busy: this._busy }) : nothing}
      ${this.hold ? heldLine() : nothing}
      <div class="foot"><span class="fw"></span>
        <button data-ask-changes aria-expanded=${this._note !== null ? 'true' : 'false'} ?disabled=${this._busy || this.hold} aria-describedby=${described(this.hold)}
          @click=${async () => { this._note = this._note === null ? '' : null; await this.updateComplete; if (this._note !== null) this.renderRoot.querySelector('textarea[data-note]')?.focus(); }}>${NOTE.ask}</button>
        ${ticked.length && !this.stopped ? html`<button data-apply data-apply-others ?disabled=${this.hold} aria-describedby=${described(this.hold)} aria-disabled=${this._armed && !this._busy && !this.hold && !this._unseen(ticked) ? 'false' : 'true'} @click=${(e) => this._apply(e)}>${DANGER.others(ticked.length)}</button>` : nothing}
        ${this.stopped ? this._stop() : nothing}
        <button class="primary decline" data-reject data-decline ?disabled=${this._busy || this.hold} aria-describedby=${described(this.hold)} @click=${this._reject}>${DANGER.decline}</button></div>`;
  }

  _askRow(a) {
    return html`<div class="ask" data-ask><span class="fw"><b data-tip=${a.tip}>${a.text}</b>${a.why ? html` <span class="small muted">${a.why}</span>` : nothing}</span>
      ${a.can && !this.stopped ? html`<button data-ask-admin ?disabled=${this.hold} aria-describedby=${described(this.hold)} aria-disabled=${this._armed && !this._busy && !this.hold ? 'false' : 'true'} @click=${this._ask}>${a.button}</button>` : nothing}</div>`;
  }

  _stepUp(cs) {
    const s = stepUp(this._step.kind);
    return html`<div class="in"><div class="step" data-stepup=${this._step.kind}>
        <h2 id="h" tabindex="-1">${s.heading}</h2>
        <p>${s.text}</p>
        ${s.password ? html`<label>Password <input type="password" autocomplete="current-password" id="pw" @keydown=${(e) => { if (e.key === 'Enter') e.preventDefault(); }}></label>
          <p class="small muted">${s.sso} <button class="link" @click=${() => this._signIn()}>Sign in again</button></p>` : nothing}
        ${this._step.error ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._step.error}</span></div>` : nothing}
        <p class="small muted">${reviewWords(cs, this._ticks).footer}</p>
      </div></div>
      <div class="foot"><span class="fw"></span>
        <button data-notnow @click=${() => { this._step = null; this._arm(); }}>Not now</button>
        ${this.stopped ? this._stop() : s.password ? html`<button class="primary ${this._step.danger ? 'danger' : ''}" data-apply aria-disabled=${this._armed && !this._busy ? 'false' : 'true'}
            @click=${(e) => this._apply(e, this.renderRoot.getElementById('pw').value, !!this._step.danger)}>${s.action}</button>`
          : html`<button class="primary" data-signin @click=${() => this._signIn()}>${s.action}</button>`}</div>`;
  }

  _results(cs) {
    const w = resultsWords(cs);
    const items = cs.items || [];
    const state = endedWords(cs);
    return html`<div class="in">
        <h2 id="h" tabindex="-1">${!knownState(cs, 'changeset') ? UNKNOWN_STATE.pageTitle : state ? 'Nothing was applied' : w.title}</h2>
        ${state ? html`<p class="muted">${state}</p>` : nothing}
        ${w.banner ? html`<div class="banner warn" role="status"><bx-icon name="warning"></bx-icon><span>${w.banner}</span></div>` : nothing}
        ${cs.plan && askedWords(cs) ? html`<p class="muted" data-asked>${askedWords(cs)}</p>` : nothing}
        ${cs.plan && waitingWords(cs) ? html`<p class="muted" data-waiting>${waitingWords(cs)}</p>` : nothing}
        <ul class="items">${items.map((it, i) => this._item(it, i, items.length, false))}</ul>
        ${cs.plan && !state && planWords(cs, []).ask ? this._askRow(planWords(cs, []).ask) : nothing}
        ${this._err ? html`<div class="banner bad" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}
      </div>
      ${this._closing ? html`<div class="foot" data-closing><span class="fw small muted" role="status">${closingWords}</span></div>`
        : html`<div class="foot"><span class="fw"></span>
        ${cs.plan && waitingWords(cs) ? html`<button data-cancel-waiting ?disabled=${this._busy} @click=${this._cancelWaiting}>Cancel what waits</button>` : nothing}
        ${w.undo && !state ? html`<button data-undo ?disabled=${this._busy} @click=${this._undo}>${w.undo}</button>` : nothing}
        <button class="primary" data-done @click=${() => this._done(cs.state === 'rejected' ? 'rejected' : 'applied')}>${cs.plan && w.banner ? 'Close' : 'Done'}</button></div>`}`;
  }
}
if (!customElements.get('bx-agent-changes')) customElements.define('bx-agent-changes', BxAgentChanges);
