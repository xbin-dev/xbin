/**
 * bx-agent-dock.js — <bx-agent-dock>, xbin's own chrome around a person's
 * workspace agent (/vendor/bx-agent-dock.js, D232): a side panel beside the
 * canvas (432–1200 px; to start, about a third of the window between 480
 * and 720; its width remembered per person; the
 * whole page when the window is narrow, and on /xbin/agent), with
 *
 *   - the agent's own page in a sandboxed frame, from the dock's top edge —
 *     or, in its place, the state that explains why there is none
 *     (bx-agent-setup);
 *   - over that edge, the chrome's parts of the one row they share
 *     (agent-dock-head.js, D412): Approvals with its count while something
 *     is pending (the one batch of what waits, D250), ⋯ (Notebook and What
 *     can it do?, asked of the page; Approvals, What my agent did,
 *     Preferences; Diagnose context), close. Any other view (Approvals,
 *     What my agent did, Preferences) covers the page, which stays loaded,
 *     hidden and out of reach under it, and the row is xbin's alone: back,
 *     its title, close;
 *   - below the frame, its foot (<bx-agent-foot>, D302): what waits for
 *     the person's approval in the conversation on screen, where the input
 *     is — a strip over a draft, or once set aside; else the approval
 *     itself, from the moment it is filed (D381): one the turn running now
 *     filed is held — everything on it that opens or decides waits under
 *     xbin's line why and when — and comes alive by itself when that turn
 *     ends, armed from then; one an earlier turn filed stays live whatever
 *     runs. While any turn runs the page keeps its composer (its Stop) and
 *     the approval sits under it; otherwise it takes the composer's place
 *     (the page hides its composer meanwhile): a region the frame cannot
 *     draw in, like the sheet's;
 *   - and every trusted overlay: the approval sheet (it hangs from the top
 *     of the dock, over the row: a region the frame cannot draw in), and
 *     the change-set dialog, which it puts over the whole workspace.
 *
 * THE RULE: a grant is drawn and sent only here, in a document that holds
 * the person's own session. The agent's page can say that something waits
 * and ask the dock to show it — a message carrying an id and nothing else,
 * taken only from this dock's own frame (agent-chrome-words.js pageMessage:
 * xbin:agent-open-request {id}, xbin:agent-open-changeset {id},
 * xbin:agent-waits {ids, busy, draft} — what waits in the conversation on
 * screen, which the dock shows in its foot only as xbind lists and reads it,
 * xbin:open-session {session, tile}, and {session: "new", tile, draft} for a
 * new session of a tile's own agent with a draft the page suggests — shown as the page's, for the person to read
 * and edit, never as their words — unsent; xbin:agent-open {view} for a view that changes nothing — Approvals (needs
 * | approvals: one panel since D412), What my agent did: Preferences opens from this dock's own menu only — and
 * xbin:open-docs {href}, as from any tile: docs-link.js). While one of the chrome's views covers the
 * page, what it asks is dropped: nothing it says changes what the person is looking at there. The dock then reads the request from
 * xbind itself and draws xbind's reading; what the page sent is never
 * shown, and nothing the page does reaches a button: it is another origin
 * (sandboxed, never chrome), it cannot draw outside its frame, and Allow
 * takes only the person's own click (bx-agent-approve.js).
 *
 *   properties  open      shown (reflected)
 *               full      fill the page: no resize, no close (/xbin/agent, a narrow window)
 *               context   {tile} | {screen}: what the person was looking at when they opened it — told to the page
 *                         (xbin:agent-context {tile | screen})
 *               page      the agent's page, when it is not the holder's from the state (a test's)
 *   methods     toggle(), show(view), back(), review(kind, id), focusComposer(), conversation(id)
 *               (review: an item of the conversation on screen is shown in the foot; anything else in the sheet or the dialog;
 *               conversation: open on one of the person's conversations — a notification's xbin/agent#c=<id>, D347 —
 *               told to the page once its frame has loaded: xbin:agent-conversation {id})
 *   events      bx-agent-dock {open, width}   the shell makes room
 *               bx-agent-open-session {tile, session, page?}   a waiting tile agent: the shell opens it (page: the agent's page asked)
 *               bx-agent-new-session {tile, draft}   (cancelable) a new session of the tile's own agent, the draft in its
 *                         composer, unsent: a shell that can opens the tile's window on it and takes the event
 *                         (preventDefault); untaken — an older shell, /xbin/agent — the dock shows a plain link to the tile
 *               bx-agent-created {tiles, screens?}   the tiles the person's own Apply in this page created — a plan's
 *                         tile.create lines, once its review has closed; a "Create the tile" they allowed here, once
 *                         the agent's call made it: a shell opens each on the screen in view (D281); screens: [{ref,
 *                         tiles}] the screens its screen lines made or arranged — a current shell shows one and doesn't
 *                         open a tile it places (D362); one that doesn't listen, or /xbin/agent, does nothing with it
 */
import { LitElement, html, css, nothing } from '/vendor/lit-all.min.js';
import { prettyLink } from '/vendor/agent-pretty.js'; // Show Pretty (D364)
import '/vendor/bx-icons.js';
import { chromeCss } from '/vendor/agent-chrome-css.js';
import { agentStore, call } from '/vendor/agent-chrome-store.js';
import { seenWhile } from '/vendor/inbox-seen.js';
import { infoFor, refreshFrameInfo, frameSource, SANDBOX } from '/vendor/frame-info.js';
import { CHOICES, DRAFT_FROM, SIGNINS_MESSAGE, clampDock, dockStart, contextMessage, dockState, handoffLink, pageMessage, dockedMessage, conversationMessage } from '/vendor/agent-chrome-words.js';
import { batch } from '/vendor/agent-start-words.js';
import { footItems, footState, restedNow, FOOT } from '/vendor/agent-foot-words.js';
import { unsettle } from '/vendor/agent-armed.js';
import { answerCopy } from '/vendor/copy-rich.js';
import { frameDocs } from '/vendor/docs-link.js';
import '/vendor/bx-agent-foot.js';
import '/vendor/agent-signin.js';
import '/vendor/bx-agent-approve.js';
import { groupOf } from '/vendor/agent-group-words.js';
import '/vendor/bx-agent-changes.js';
import '/vendor/bx-agent-panels.js';
import { dockTrace, traceOver, dockTraceKey, traceCss } from '/vendor/agent-dock-trace.js'; // Diagnose context (D355)
import { headView, menuView, HeadRoom, ClickAway, headCss, VIEWS } from '/vendor/agent-dock-head.js'; // the one row and its ⋯ (D412)
import { showMessage } from '/vendor/agent-page-words.js';

const PREF = '/prefs/agent-dock'; // {w}: the person's width for the dock

export class BxAgentDock extends LitElement {
  static properties = {
    open: { type: Boolean, reflect: true }, full: { type: Boolean, reflect: true }, context: { attribute: false }, page: { attribute: false },
    _note: { state: true }, _w: { state: true }, _view: { state: true }, _menu: { state: true }, _sheet: { state: true }, _frame: { state: true }, _narrow: { state: true },
    _handoff: { state: true }, // {tile, draft}: a new session the shell couldn't open — the plain link instead
    _signinFor: { state: true }, // a coding agent's id: the sign-in card the page asked for (D230)
    _waits: { state: true }, // the page's xbin:agent-waits {ids, busy, draft} — null: it never said (today's dock, D302)
    _asked: { state: true }, // the id the person asked to see in the foot (the marker, Review, the next after a decision)
    _foot: { state: true }, // what the foot read from xbind: {kind, id, title, key, data}
  };

  static styles = [chromeCss, traceCss, headCss, css`
    :host { display: none; position: relative; flex: none; height: 100%; min-height: 0; background: var(--bx-bg, #0B0C12); border-left: 1px solid var(--bx-border-strong, #666A7E); }
    :host([open]) { display: flex; flex-direction: column; }
    :host([full]) { border-left: 0; width: 100% !important; }
    .grip { position: absolute; left: -4px; top: 0; bottom: 0; width: 8px; cursor: col-resize; z-index: 4; touch-action: none; }
    :host([full]) .grip { display: none; }
    .body { position: relative; isolation: isolate; flex: 1; min-height: 0; display: flex; flex-direction: column; }
    iframe { flex: 1; min-height: 0; width: 100%; border: 0; background: var(--bx-bg, #0B0C12); }
    /* covered by a view of the chrome's: still loaded (a draft, a scroll), and neither seen nor reached */
    iframe.covered { position: absolute; inset: 0; height: 100%; visibility: hidden; }
    .pane { flex: 1; min-height: 0; display: flex; flex-direction: column; overflow: auto; background: var(--bx-panel, #1F2028); } /* the page's own ground */
    /* what the chrome says beside the page: under the row, over the page */
    .notes { flex: none; } header.atop ~ .notes { position: absolute; top: 36px; left: 0; right: 0; z-index: 2; max-height: 60%; overflow: auto; }
    .over { position: absolute; inset: 0; z-index: 5; display: flex; flex-direction: column; padding: 8px; }
    .over .scrim { position: absolute; inset: 0; background: var(--bx-scrim, rgba(0, 0, 0, 0.55)); }
    .over bx-agent-approve { position: relative; max-height: 100%; min-height: 0; display: flex; flex-direction: column; }
    /* the foot (D302): below the frame, never over it — the approval at most ~60 % of the dock, a plan's review more, scrolling inside */
    bx-agent-foot { flex: none; max-height: 60%; }
    bx-agent-foot[state="expanded"][data-kind="changeset"] { max-height: 78%; }
    /* held while the agent's turn runs (D381): the conversation it is still writing keeps half the dock */
    bx-agent-foot[state="expanded"][hold] { max-height: 50%; }
    .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  `];

  constructor() {
    super();
    this.open = false; this.full = false; this.context = null; this.page = '';
    this._w = dockStart(window.innerWidth); this._view = 'chat'; this._menu = false; this._sheet = null; this._frame = null; this._narrow = false; this._handoff = null; this._signinFor = '';
    this._framed = ''; this._dialog = null; this._said = '';
    this._queue = null; // Review all: [{kind, id}] still to show, and how many it began with (D250)
    this._creating = new Map(); // a "Create the tile" allowed here: request id → {path, until} until the agent's call made it (D281)
    this._waits = null; this._asked = ''; this._foot = null; // the foot (D302)
    this._traceOver = null; // the agent's own context debugger, framed over the window (agent-dock-trace.js, D355)
    this._aside = new Set(); // ids the person set aside: a strip, while the dock lives — nothing declined
    this._decided = new Set(); // ids decided here, kept out of the foot until xbind's lists say so too
    this._rested = new Set(); // ids shown alive (agent-foot-words.js restedNow): never held again (D381)
    this._epoch = 0; this._footWas = ''; this._told = undefined; this._footFocus = false; this._dockedWas = false;
    this.store = agentStore();
    this._room = new HeadRoom(this); new ClickAway(this);
    this._onMsg = (e) => this._message(e);
    this._onResize = () => { this._narrow = window.innerWidth < CHOICES.narrow; };
  }

  connectedCallback() {
    super.connectedCallback();
    this.setAttribute('role', 'complementary');
    this.setAttribute('aria-label', 'Workspace agent');
    this._off = this.store.subscribe(() => { this._resolveFrame(); this._checkCreating(); this.requestUpdate(); });
    window.addEventListener('message', this._onMsg);
    window.addEventListener('resize', this._onResize);
    this._onResize();
    call(PREF).then((r) => { if (r.ok && r.data && Number(r.data.w)) this._w = clampDock(r.data.w, window.innerWidth); });
    this._offSeen = seenWhile(this, () => this._places());
  }

  // while it is open: the agent's quiet notifications are read (D347), and the exact things before the person here (what
  // Approvals lists, the approvals in the foot, the sheet, a plan's review, the conversation) hold their pop-ups back (D438)
  _places() {
    if (!this.open) return null;
    const over = this._framing(), run = over && this._waits?.run, set = this._dialog?.set;
    const to = (kind, id) => (kind === 'session' ? `agent/${id}` : `xbin/agent#${kind === 'changeset' ? 'cs' : 'r'}=${id}`);
    const shown = (this._view === 'approvals' ? batch(this.store) : over ? this._items() : []).map((x) => to(x.kind, x.id));
    if (this._view === 'approvals') shown.push('xbin/agent#needs');
    if (this._sheet) shown.push(to('request', this._sheet.req.id));
    return [{ source: 'wsagent' }, ...shown.map((link) => ({ link })), ...(set ? [{ link: to('changeset', set.id), el: this._dialog }] : []),
      ...(run ? [{ link: `xbin/agent#c=${run}`, el: this.renderRoot.querySelector('iframe') }] : [])];
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    this._off?.(); this._offSeen?.();
    window.removeEventListener('message', this._onMsg);
    window.removeEventListener('resize', this._onResize);
    this._dialog?.remove(); this._dialog = null;
  }

  willUpdate() {
    this._now = this._footNow();
    // a new approval in the foot — an expand, another item, xbind's reading of it changed — is a new element, armed
    // from its appearance (D302 S3): the epoch keys it
    const now = this._now, f = this._foot;
    const shown = now.state === 'expanded' && f && f.data && f.id === now.item.id ? `${f.id}\n${f.key}` : '';
    this._fresh = !!shown && shown !== this._footWas;
    if (this._fresh) this._epoch++;
    this._footWas = shown;
  }

  updated(ch) {
    this._footSync();
    if (ch.has('open') || ch.has('_w') || ch.has('_narrow')) {
      this.style.width = this.full || this._narrow ? '' : `${this._w}px`;
      this.toggleAttribute('data-narrow', this._narrow);
      this.dispatchEvent(new CustomEvent('bx-agent-dock', { detail: { open: this.open, width: this.open ? this._w : 0 }, bubbles: true, composed: true }));
    }
    // closed: it opens on the conversation again, whatever covered it
    if (ch.has('open') && !this.open) { this._view = 'chat'; this._menu = false; }
    // opened — by the person, the shell, or the page's own message: whatever approval it holds (the sheet, the panel,
    // the foot, a sign-in card) is only now in front of the person, and waits from now (agent-armed.js)
    if (ch.has('open') && this.open) { unsettle(); this._resolveFrame(); this.store.refresh(); }
    if (ch.has('page')) this._resolveFrame();
    if (ch.has('context') || ch.has('_frame')) this._tell();
    if (ch.has('_view') && ch.get('_view') !== undefined) this._viewFocus();
  }

  // the view changed under the person's focus (the page it was in is hidden, the menu item gone): it goes to the row's
  // first control — back, or ⋯ on the conversation — never to one that decides, and never into the page's frame
  _viewFocus() {
    const at = this.shadowRoot.activeElement;
    if (at ? at.localName === 'iframe' : document.activeElement === document.body) this._focusRow();
  }
  // a review that began in Approvals ended: with nothing else pending there, back to the conversation — one click less;
  // what was set aside, or one more that waits, keeps the panel
  async _reviewEnded(id = '') {
    await this.updateComplete;
    if (this._view === 'approvals' && !batch(this.store).some((x) => x.id !== id)) { this.back(); await this.updateComplete; }
    this._focusRow();
  }
  _focusRow() { this.renderRoot.querySelector(this._view === 'chat' ? '[data-needs], [data-menu]' : '[data-back]')?.focus(); }

  toggle() { this.open = !this.open; }

  /**
   * focusComposer(): open, and give the agent's page the keys once it is
   * framed — the frame focused, and a cleared xbin:agent-context, which the
   * page answers by focusing its composer (the first-run sheet's hand-over,
   * D237). Nothing when no page is framed (setup, a state in its place).
   */
  focusComposer() {
    this.open = true;
    this._wantFocus = true;
    this._giveFocus();
  }

  _giveFocus() {
    const frame = this.renderRoot && this.renderRoot.querySelector('iframe');
    if (!this._wantFocus || !frame || !this._frameLoaded || !frame.contentWindow) return;
    this._wantFocus = false;
    frame.focus();
    frame.contentWindow.postMessage({ type: 'xbin:agent-context' }, '*');
  }

  /**
   * conversation(id): open on the chat, the page showing one of the person's
   * conversations (a notification's xbin/agent#c=<id>, D347) — at once when
   * its frame has loaded, else once it has (a closed dock opened, a page
   * still starting: its boot keeps the word, ws/dock.js). The page reads the
   * list again when it doesn't hold it, and says it when it is gone. false:
   * not a conversation's id.
   */
  conversation(id) {
    const m = conversationMessage(id);
    if (!m) return false;
    this.show('chat');
    this._sheet = null; this._queue = null; this._note = ''; // (nothing decided: the conversation, not what covered it)
    this._conv = m;
    this._sayConversation();
    return true;
  }

  _sayConversation() {
    const frame = this.renderRoot && this.renderRoot.querySelector('iframe');
    if (!this._conv || !this._frameLoaded || !frame || !frame.contentWindow) return;
    frame.contentWindow.postMessage(this._conv, '*');
    this._conv = null; // told once: a later reload of the frame keeps the conversation the person moved to
  }

  /** show(view): open on 'chat', 'approvals' ('needs' is the same panel, D412), 'activity' or 'prefs'. */
  show(view = 'chat') {
    this.open = true; this._menu = false;
    const v = view === 'needs' ? 'approvals' : view;
    this._view = VIEWS[v] ? v : 'chat';
  }

  /** back(): from a view of the chrome's to the conversation. */
  back() { this.show('chat'); }

  /** askPage(view): ⋯'s Notebook and What can it do? are the page's: it is asked to show them (the person's focus stays here). */
  askPage(view) {
    this.show('chat');
    const m = showMessage(view), frame = this.renderRoot.querySelector('iframe');
    if (m && frame && frame.contentWindow && this._frameLoaded) frame.contentWindow.postMessage(m, '*');
    this.updateComplete.then(() => this.renderRoot.querySelector('[data-menu]')?.focus());
  }

  /**
   * review(kind, id): show the approval for a request, or the review of a
   * change set — read from xbind here, by id; one that is not the person's,
   * or is gone, shows nothing. One that waits in the conversation on screen
   * is shown in the foot, where the input is (D302); anything else — and a
   * Review all's walk, the panel's rows (sheet: true) — in the sheet or the
   * dialog.
   */
  async review(kind, id, position = '', sheet = false) {
    if (!position && !sheet && this._listed().some((x) => x.id === id)) { this._showInFoot(id); return; } // (it opens the dock: the approval is drawn, and armed, from then)
    this.open = true; this._menu = false;
    if (!position) { this._queue = null; this._note = ''; } // one item opened on its own ends a Review all
    if (kind === 'changeset') {
      const set = await this.store.changeset(id);
      if (set) this._openDialog(set);
      return;
    }
    const req = await this.store.request(id);
    if (position && (!req || req.state !== 'pending')) {
      // in a Review all: one that went meanwhile (withdrawn, decided elsewhere) is said, and the walk goes on (D250 review L3)
      this._gone = (this._gone || 0) + 1;
      this._note = `${this._gone} request${this._gone === 1 ? ' was' : 's were'} withdrawn or decided meanwhile`;
      if (!this._nextQueued()) this._reviewEnded(id);
      return;
    }
    if (!req) return; // (on its own: a failed start's Try again, or a decided one's settled sheet, opens as it is)
    const pending = this.store.requests.filter((r) => r.state === 'pending');
    const i = pending.findIndex((r) => r.id === req.id);
    this._sheet = { req, position: position || (pending.length > 1 && i >= 0 ? `${i + 1} of ${pending.length}` : '') };
  }

  /** reviewAll(items): the batch's Review all — each request's sheet and each plan's review in turn, oldest first; a plan stays one review. */
  reviewAll(items) {
    const list = (items || []).filter((x) => x && (x.kind === 'request' || x.kind === 'changeset') && x.id);
    if (!list.length) return;
    this._gone = 0; this._note = '';
    this._queue = { items: list.slice(1), total: list.length };
    this.review(list[0].kind, list[0].id, `1 of ${list.length}`);
  }

  // the next of a Review all, if one runs: true when it opened one
  _nextQueued() {
    const q = this._queue;
    if (!q || !q.items.length) { this._queue = null; return false; }
    const next = q.items.shift();
    this.review(next.kind, next.id, `${q.total - q.items.length} of ${q.total}`);
    return true;
  }

  _person() { const me = this.store.me || {}; return me.name || me.display || me.user || ''; }

  _openDialog(set) {
    // the shell's: over the whole workspace, not inside the dock
    if (!this._dialog) {
      this._dialog = document.createElement('bx-agent-changes');
      this._dialog.addEventListener('bx-agent-done', (e) => {
        const made = (e.detail && e.detail.created) || [], screens = (e.detail && e.detail.screens) || [];
        this._settled(e.detail); // (a plan of the conversation on screen: decided here, or set aside — D302)
        this._dialog?.remove(); this._dialog = null; this.requestUpdate();
        if (made.length || screens.length) this._opened(made, screens); // the review is closed: the tiles its Apply created open on the screen (D281), its screen shows (D362)
        if (!this._nextQueued()) this._reviewEnded(e.detail && e.detail.verdict !== 'later' ? e.detail.id : '');
      });
      this._dialog.addEventListener('bx-agent-review', (e) => { e.stopPropagation(); this.review(e.detail.kind, e.detail.id); });
      document.body.append(this._dialog);
    }
    this._dialog.person = this._person();
    this._dialog.set = set;
  }

  // the tiles the person's own Apply here created: the shell opens them (D281); the screens its lines made or arranged,
  // [{ref, tiles}]: the shell shows one, and leaves on it the tiles it places (D362) — a shell from before reads `tiles` only
  _opened(tiles, screens = []) {
    this.dispatchEvent(new CustomEvent('bx-agent-created', { detail: { tiles: [...tiles], ...(screens.length ? { screens } : {}) }, bubbles: true, composed: true }));
  }

  // a "Create the tile" the person allowed on this page's sheet: its ticket is the agent's to use, so the tile
  // exists once xbind says the request was used — then it opens as a plan's would; anything else ends the watch
  async _checkCreating() {
    for (const [id, w] of this._creating) {
      if (w.busy) continue;
      if (Date.now() > w.until) { this._creating.delete(id); continue; }
      w.busy = true;
      const req = await this.store.request(id);
      w.busy = false;
      if (!req || ['denied', 'expired', 'withdrawn', 'failed'].includes(req.state)) this._creating.delete(id);
      else if (req.state === 'used' && this._creating.delete(id)) this._opened([w.path]);
    }
  }

  _sheetDone(e) {
    const v = e.detail.verdict, req = this._sheet && this._sheet.req;
    this._sheet = null;
    this._settled(e.detail); // (one of the conversation on screen: decided here, or set aside — D302)
    if (v === 'allow') this._watchCreate(req);
    if (this._queue) { // Review all: the next in the batch, whatever was decided ("later" too: it stays in the batch)
      if (!this._nextQueued()) this._reviewEnded(v === 'later' ? '' : e.detail.id);
      return;
    }
    // one at a time: after a decision the next one that waits is shown
    const next = v === 'later' ? null : this.store.requests.find((r) => r.state === 'pending' && r.id !== e.detail.id);
    if (next) this.review('request', next.id); else this._reviewEnded(v === 'later' ? '' : e.detail.id);
  }

  // a "Create the tile" the person allowed here (the sheet, the foot): the tile opens once the agent's call made it (D281)
  _watchCreate(req) {
    const made = req && req.kind === 'template' && req.preview && req.preview.create && req.preview.create.path;
    if (made) { this._creating.set(req.id, { path: String(made), until: Date.now() + 15 * 60e3 }); this._checkCreating(); }
  }

  // ---- the foot (D302): what waits in the conversation on screen, where the input is ----
  //
  // WHICH: the page's ids (xbin:agent-waits), kept only where xbind lists them as waiting for this person
  // (footItems), each read from xbind by id before it is shown. WHEN: expanded when the person asked for it, else
  // with no draft, not set aside, under no overlay (footState); a strip otherwise. What the turn running now filed is
  // HELD (D381; the page's `turn`): shown from the moment it is filed, everything on it that opens or decides waiting
  // — the page's word only ever delays, and only here: the tray, from xbind's lists alone, stays the way to it (its rows
  // say the agent may still change it). What an earlier turn filed is never held. While any turn runs the page keeps
  // its composer (its Stop) and the approval sits under it, without "Or tell your agent what to do instead…". Each
  // expand draws a new approval, armed from that moment — and coming alive at the turn's end arms it anew (the
  // components' own hold); it never takes focus by appearing, and the dock moves
  // focus only to its heading (never onto Allow / Apply). Setting it aside, sending a message, closing the
  // dock: none of them decides anything here — but a message the person sends after "Or tell your agent what to do
  // instead…" takes the place of what waited: the page sends its ids with it, and the agent withdraws them (D335).

  /** the page is framed — on screen, or loaded under a view of the chrome's */
  _hasPage() {
    const st = dockState(this.store);
    return !!this._frame && (st === 'page' || (!!this.page && st !== 'paused' && st !== 'hidden'));
  }

  /** …and on screen: only then has its conversation a foot */
  _framing() { return this._view === 'chat' && this._hasPage(); }

  // the frame (re)loaded: what its page said before is forgotten, and it hears the foot's state (it answers with what waits)
  _loaded() {
    this._frameLoaded = true; this._tell(); this._giveFocus(); this._sayConversation();
    this._waits = null; this._told = undefined; this._foot = null;
    this._room.tell(true);
    this._sayDocked(false);
  }

  // what waits in the conversation on screen, as xbind lists it — whether or not the dock is open
  _listed() { return this._waits && this._hasPage() ? footItems(this._waits.ids, this.store, this._decided) : []; }

  // what the foot may show: nothing while the dock is closed, or a view of the chrome's covers the page — an approval
  // drawn in it then would wait out its arming unseen, and be live the moment it is back (D302 S3)
  _items() { return this.open && this._view === 'chat' ? this._listed() : []; }

  /** what the dock shows asks for a decision, or widens what the agent may do: on a phone nothing stands over it (inbox-popups.js, D438) */
  get deciding() { return this._view === 'approvals' || this._view === 'prefs' || this._now?.state === 'expanded' || !!(this._sheet || this._dialog); }

  _overlay() { return !!(this._sheet || this._menu || this._dialog); }

  // what the conversation on screen has waiting while its turn runs (D381): the panel's rows of those ids say the agent
  // may still change them — and stay live: xbind keeps no record of the turn, so the page's word holds the foot only
  _heldHere() {
    const turn = this._turnNow();
    return turn.size ? new Set(this._listed().map((x) => x.id).filter((id) => turn.has(id))) : null;
  }

  // what the turn running now filed, as the page says it — less what was shown alive (D381: never held again)
  _turnNow() {
    const w = this._waits;
    return new Set(((w && w.busy && w.turn) || []).filter((id) => !this._rested.has(id)));
  }

  _footNow() {
    // ids decided here leave the set once xbind's lists no longer hold them as waiting
    for (const id of this._decided) if (!footItems([id], this.store).length) this._decided.delete(id);
    for (const id of this._rested) if (!footItems([id], this.store).length) this._rested.delete(id); // (gone from xbind's lists)
    const w = this._waits || { busy: false, draft: false, turn: null };
    const items = this._items(), f = this._foot;
    const el = this.renderRoot && this.renderRoot.querySelector && this.renderRoot.querySelector('bx-agent-foot');
    // a decision under way in the foot stays shown until it says it is done (its results, D281's hand-over)
    const held = f && f.data && el && el.state === 'expanded' && el.holding ? { kind: f.kind, id: f.id, title: f.title, parts: [] } : null;
    const now = { ...footState({ items, busy: w.busy, turn: w.turn, rested: this._rested, draft: w.draft, aside: this._aside, asked: this._asked, overlay: this._overlay(), held }), items, busy: !!w.busy, under: !!held };
    if (now.state === 'expanded' && !held && (!f || f.id !== now.item.id || f.key !== this._listKey(now.item))) this._read(now.item);
    return now;
  }

  // xbind's list entry of an item, as a key: when it changes, the foot reads the item again (and its approval is armed anew)
  _listKey(it) {
    const row = it.kind === 'changeset' ? (this.store.changesets || []).find((c) => c.id === it.id) : (this.store.requests || []).find((r) => r.id === it.id);
    return row ? JSON.stringify(row) : '';
  }

  // the foot's item, read from xbind by id — what is shown; one xbind no longer holds as waiting is left out
  async _read(it) {
    const key = this._listKey(it), want = `${it.id}\n${key}`;
    if (this._reading === want) return;
    this._reading = want;
    const data = it.kind === 'changeset' ? await this.store.changeset(it.id) : await this.store.request(it.id);
    if (this._reading !== want) return;
    this._reading = '';
    if (data && !(it.kind === 'changeset' ? data.state === 'proposed' : data.state === 'pending')) { this._decided.add(it.id); this._foot = null; return; }
    this._foot = { kind: it.kind, id: it.id, title: it.title, key, data: data || null };
  }

  // the marker, review() of an item in view, the strip's Review: show it here — the person asked
  _showInFoot(id) {
    this.show('chat'); this._queue = null; this._note = '';
    this._aside.delete(id); this._asked = id; this._footFocus = 'heading';
    if (this._foot && this._foot.id === id && !this._foot.data) this._foot = null; // (a read that failed: read it again)
    this.requestUpdate();
    this.updateComplete.then(() => this.renderRoot.querySelector('bx-agent-foot')?.scrollIntoView?.({ block: 'nearest' }));
  }

  // the sheet or the dialog ended on an item of the foot's: decided there, or set aside ("later") — but a plan whose full
  // review the person opened from the foot ("Open full review") is back in the foot
  _settled(d) {
    const from = this._fullFrom;
    this._fullFrom = '';
    if (!d || !d.id || !this._listed().some((x) => x.id === d.id)) return;
    if (d.verdict !== 'later') this._decided.add(d.id);
    else if (from === d.id) { this._asked = d.id; this._footFocus = 'heading'; } else { this._aside.add(d.id); if (this._asked === d.id) this._asked = ''; }
  }

  // the foot's approval is done: decided (the next that waits here is shown), gone, or set aside ("later": Esc, its ✕)
  // two or more requests that wait here which one approval decides as their sheets would (agent-group-words.js): the
  // foot shows them as ONE, from xbind's rows of them (the store's list), while the one to show is among them
  _groupNow(now) {
    if (now.state !== 'expanded' || now.item.kind !== 'request') return null;
    // (D381: this turn's filings, held, are one group of their own; an earlier turn's never take one in while it runs —
    // it joins, marked new, once that turn ended)
    const turn = this._turnNow();
    const here = new Set(now.items.filter((x) => x.kind === 'request' && !this._aside.has(x.id) && !this._decided.has(x.id) && turn.has(x.id) === !!now.hold).map((x) => x.id));
    const g = groupOf((this.store.requests || []).filter((r) => here.has(r.id)));
    return g.some((r) => r.id === now.item.id) ? g : null;
  }

  // the group decided some (they leave, as one decided alone does) or was set aside (all of it: a strip)
  _groupDone = (e) => {
    e.stopPropagation();
    const d = e.detail || {}, ids = d.ids || [];
    for (const id of ids) (d.verdict === 'later' ? this._aside : this._decided).add(id);
    if (d.verdict === 'later') { this._asked = ''; this._footFocus = 'review'; this.requestUpdate(); return; }
    this._foot = null;
    const next = this._items().find((x) => !this._aside.has(x.id) && !this._decided.has(x.id));
    this._asked = next ? next.id : '';
    this._footFocus = next ? 'heading' : 'composer';
    this.store.refresh();
    this.requestUpdate();
  };

  _footDone(e) {
    e.stopPropagation();
    const d = e.detail || {}, f = this._foot;
    if (!f || d.id !== f.id) return;
    if (d.verdict === 'later') { this._aside.add(f.id); this._asked = ''; this._footFocus = 'review'; this.requestUpdate(); return; }
    this._decided.add(f.id);
    if (d.verdict === 'allow') this._watchCreate(f.data);
    if ((d.created && d.created.length) || (d.screens && d.screens.length)) this._opened(d.created || [], d.screens || []); // a plan's Apply here created tiles: they open (D281); its screen shows (D362)
    this._foot = null;
    const next = this._items().find((x) => !this._aside.has(x.id));
    this._asked = next ? next.id : '';
    this._footFocus = next ? 'heading' : 'composer';
  }

  // "Or tell your agent what to do instead…": what waits here is set aside — a strip; nothing declined yet — and the caret
  // is in the page's composer (the next that waits doesn't take its place: the person chose to write). The page hears
  // `instead`: the message they send next takes what waits' place, and the agent withdraws it before that turn (D335)
  _footAside(e) {
    const id = e.detail && e.detail.id;
    if (!id) return;
    for (const x of this._items()) this._aside.add(x.id);
    this._aside.add(id); this._asked = ''; this._footFocus = 'instead';
    this.requestUpdate();
  }

  // the person works in the expanded approval: it stays while they do (a turn that starts meanwhile doesn't fold it)
  _footEngaged(e) {
    const f = this._foot;
    if (!f || (e.type === 'keydown' && e.key === 'Escape') || this._aside.has(f.id) || this._asked === f.id) return;
    if (this._now && this._now.state === 'expanded' && this._now.item.id === f.id) this._asked = f.id;
  }

  _sayDocked(expanded, focus = false, instead = false) {
    const frame = this.renderRoot.querySelector('iframe');
    if (!frame || !frame.contentWindow) return;
    this._told = expanded;
    frame.contentWindow.postMessage(dockedMessage(expanded, focus, instead), '*');
  }

  // after a draw: a new approval is armed from its appearance (a new element: keyed by the epoch); the page hears
  // whether its composer's place is taken; focus moves — to the heading, never onto Allow — only from the composer the
  // foot replaced, or where the person asked
  _footSync() {
    const now = this._now || { state: 'none' };
    const el = this.renderRoot.querySelector('bx-agent-foot');
    const expanded = !!this._footWas, fresh = this._fresh;
    this._fresh = false;
    const pos = expanded && now.items.length > 1 ? FOOT.of(now.index + 1, now.items.length) : '';
    if (expanded && !fresh && pos !== this._footPos) el?.rearm?.(); // (what it lists changed under it: Allow waits again)
    this._footPos = pos;
    const want = this._footFocus;
    const active = this.shadowRoot && this.shadowRoot.activeElement;
    const fromComposer = !!active && (active.localName === 'iframe' || active === el);
    // while a turn runs the page keeps its composer (D381) — an approval appearing then takes no focus from it; when it
    // takes the composer's place (the turn ended, or it expanded after), focus there goes to its heading (S4)
    const docked = expanded && !now.busy, took = docked && (fresh || !this._dockedWas);
    this._dockedWas = docked;
    // (set aside with Esc: the strip's Review — or, where the next that waits took its place, that one's heading)
    if (expanded && el && (want === 'heading' || want === 'review' || (took && fromComposer))) { this._footFocus = ''; el.focusHeading(); } else if (!expanded && want === 'review') { this._footFocus = ''; el?.focusReview(); }
    if (now.state === 'none' && want === 'heading') this._footFocus = ''; // (nothing came to be shown)
    const toComposer = !expanded && (want === 'composer' || want === 'instead');
    if (toComposer) { this._footFocus = ''; this.renderRoot.querySelector('iframe')?.focus(); }
    if (this._frameLoaded && (docked !== this._told || toComposer)) this._sayDocked(docked, toComposer, toComposer && want === 'instead');
  }

  _footView() {
    const now = this._now;
    // (a decision under way stays until it says it is done, whatever view was opened over the page meanwhile)
    if (!now || now.state === 'none' || !(now.under ? this._hasPage() : this._framing())) return nothing;
    const f = this._foot && this._foot.id === now.item.id ? this._foot : null;
    const state = now.state === 'expanded' && f && !f.data ? 'strip' : now.state; // (a read that failed: the strip, Review reads it again)
    return html`<bx-agent-foot state=${state} data-kind=${now.item.kind} .item=${now.item} .data=${f ? f.data : null} .person=${this._person()} .epoch=${this._epoch} .group=${this._groupNow(now)}
      .hold=${state === 'expanded' && !!now.hold} .inPlace=${!now.busy}
      @bx-agent-group-done=${this._groupDone}
      .position=${now.items.length > 1 ? FOOT.of(now.index + 1, now.items.length) : ''} .count=${now.items.length}
      @bx-agent-done=${this._footDone} @bx-foot-aside=${this._footAside} @bx-foot-review=${(e) => this._showInFoot(e.detail.id)}
      @bx-agent-full=${(e) => { e.stopPropagation(); if (f && f.data && f.kind === 'changeset') { this._fullFrom = f.id; this._openDialog(f.data); this.requestUpdate(); } }}
      @pointerdown=${this._footEngaged} @keydown=${this._footEngaged}></bx-agent-foot>`;
  }

  // ---- the agent's page ----

  // where the page comes from: a test's, else the person's holder as the state names it; never a chrome component
  async _resolveFrame() {
    const st = dockState(this.store);
    const src = this.page || (st === 'page' ? this.store.state.agent : '');
    if (src === this._framed) return;
    this._framed = src;
    this._frameLoaded = false;
    if (!src) { this._frame = null; return; }
    if (this.page) { this._frame = { url: this.page, sandbox: SANDBOX, credentialless: false }; return; }
    let info = await infoFor(src);
    // a sealed component is left out of the plain listing (docs/protocol/sealed.md §Listings): its one row is asked by name
    if (!info) { await refreshFrameInfo(src); info = await infoFor(src); }
    if (!info || info.chrome) { this._frame = null; return; } // a holder's page holds a frame token, never the person's session
    const f = await frameSource(src, info);
    if (this._framed === src) this._frame = f.sandboxed ? f : null;
  }

  // what the page may ask: to open a request or a change set by id, one of
  // the person's sessions, a view that changes nothing (pageMessage: never
  // Preferences), a copy (xbin:copy). Only from this dock's own frame.
  _message(e) {
    const frame = this.renderRoot.querySelector('iframe');
    if (!frame || e.source !== frame.contentWindow) return;
    // xbin.copy from the page's click (a message's Copy as Markdown): this page writes the clipboard, as a tile's frame does (D199)
    if (e.data && e.data.type === 'xbin:copy') { answerCopy(e.data, frame.contentWindow, (this._frame && this._frame.origin) || '*', this, this._framed || 'agent'); return; }
    if (e.data && e.data.type === 'xbin:open-docs') { frameDocs(this, frame, e.data); return; } // a tip's Learn more, as from a tile's frame (D414)
    const m = pageMessage(e.data);
    if (!m) return;
    // what waits in the conversation on screen (D302): the foot shows it as xbind lists and reads it — it shows nothing in the tray
    // (the first since the frame loaded: the page hears the foot's state again — it may have missed the word sent at load)
    if (m.type === 'waits') {
      if (!this._waits) this._told = undefined;
      this._waits = { ids: m.ids, busy: m.busy, draft: m.draft, turn: m.turn || null, run: m.run || null };
      this._rested = restedNow(this._rested, this._waits); // (what it shows alive now is never held again, D381)
      return;
    }
    if (this._view !== 'chat' && this.open) return; // covered: it has nothing on screen to ask from
    if (m.type === 'trace') { dockTrace(this, m); return; } // the context debugger: it only shows
    if (m.type === 'review') this.review(m.kind, m.id);
    else if (m.type === 'session') {
      // a session that waits on a permission is answered here, in Approvals (bx-agent-permits.js); a question, or one that waits on nothing, opens its tile
      const s = (this.store.sessions || []).find((x) => x.id === m.session);
      if (s && !(s.questions > 0) && (s.pending > 0 || s.status === 'waiting_permission')) { this.show('approvals'); this.store.readSessions(); } else this.dispatchEvent(new CustomEvent('bx-agent-open-session', { detail: { tile: m.tile, session: m.session, page: true }, bubbles: true, composed: true }));
    }
    else if (m.type === 'new-session') this._newSession(m.tile, m.draft);
    else if (m.type === 'signin') this._signinFor = m.harness; // the card is the chrome's: the page only named the coding agent (D230)
    else this.show(m.view);
    // whatever the page just had the dock show — Approvals, another view, a sheet, the sign-in card: no permission card is armed at that moment
    this._rearmTray();
  }

  _rearmTray() { this.renderRoot.querySelector('bx-agent-needs')?.rearm?.(); this.updateComplete.then(() => this.renderRoot.querySelector('bx-agent-needs')?.rearm?.()); }

  // the person's sign-ins changed here: the page reads what a start would run on again
  _signinsChanged() {
    this.renderRoot.querySelector('iframe')?.contentWindow?.postMessage(SIGNINS_MESSAGE, '*');
  }

  // a new session of a tile's own agent, the person's words in its composer:
  // the shell's to open; one that doesn't take it gets the plain link here
  _newSession(tile, draft) {
    this._handoff = null;
    const ev = new CustomEvent('bx-agent-new-session', { detail: { tile, draft }, bubbles: true, composed: true, cancelable: true });
    if (this.dispatchEvent(ev)) this._handoff = { tile, draft };
  }

  _handoffView() {
    const h = this._handoff;
    if (!h) return nothing;
    const copy = (e) => { navigator.clipboard?.writeText(h.draft).then(() => { e.target.textContent = 'Copied'; }, () => { }); };
    return html`<div class="banner" role="status" data-handoff><bx-icon name="info"></bx-icon><span>
      <b>Start a session in ${h.tile}</b> <a href=${handoffLink(h.tile)} target="_top">Open ${h.tile}</a>
      ${h.draft ? html`<div class="small" style="margin-top:4px" data-draft-from>${DRAFT_FROM.label}</div>
        <div class="small muted mono" style="white-space:pre-wrap;overflow-wrap:anywhere;max-height:120px;overflow:auto" data-draft>${h.draft}</div>` : nothing}
      <div class="btns" style="justify-content:flex-start;margin-top:4px">${h.draft ? html`<button data-copy @click=${copy}>${DRAFT_FROM.copy}</button>${prettyLink(() => h.draft, DRAFT_FROM.label, '')}` : nothing}<button class="quiet" @click=${() => { this._handoff = null; }}>Dismiss</button></div></span></div>`;
  }

  // what the person was looking at, for the page ("about <tile>")
  _tell() {
    const frame = this.renderRoot.querySelector('iframe');
    const m = contextMessage(this.context);
    if (frame && frame.contentWindow && m) frame.contentWindow.postMessage(m, '*');
  }

  /** testApi(): what the browser tests read and set, never private state: the view shown, the width (width(px)). */
  testApi() { return { view: this._view, width: (w) => { this._w = w; } }; }

  // ---- the person ----

  _grip(e) {
    if (this.full || this._narrow) return;
    e.preventDefault();
    const grip = e.currentTarget, right = this.getBoundingClientRect().right;
    grip.setPointerCapture(e.pointerId);
    const move = (ev) => { this._w = clampDock(right - ev.clientX, window.innerWidth); };
    const up = () => {
      grip.removeEventListener('pointermove', move); grip.removeEventListener('pointerup', up); grip.removeEventListener('pointercancel', up);
      call(PREF, { method: 'PUT', body: { w: this._w } });
    };
    grip.addEventListener('pointermove', move); grip.addEventListener('pointerup', up); grip.addEventListener('pointercancel', up);
  }

  _gripKey(e) {
    const d = e.key === 'ArrowLeft' ? 16 : e.key === 'ArrowRight' ? -16 : 0;
    if (!d) return;
    e.preventDefault();
    this._w = clampDock(this._w + d, window.innerWidth);
    call(PREF, { method: 'PUT', body: { w: this._w } });
  }

  _key(e) {
    if (dockTraceKey(this, e)) return; // Ctrl/⌘+Shift+D
    if (e.key !== 'Escape') return;
    if (this._menu) { this._menu = false; this.renderRoot.querySelector('[data-menu]')?.focus(); e.stopPropagation(); return; }
    // a view of the chrome's closes on it, but not from a field, where it is the field's
    if (this._view !== 'chat' && !e.composedPath().some((n) => n.matches && n.matches('input, select, textarea'))) { this.back(); e.stopPropagation(); }
  }

  render() {
    const s = this.store, st = dockState(s);
    const waiting = batch(s).length; // the one batch's count (D250): every pending act once, a start to try again among them
    const said = waiting ? `${waiting} waiting in Approvals` : '';
    const live = said !== this._said ? (this._said = said) : this._said;
    const usable = st !== 'hidden' && st !== 'setup' && st !== 'offline';
    const framed = this._hasPage(), over = this._framing(), v = this._view;
    const head = { over, named: !over && st !== 'page', usable, waiting };
    return html`
      <div class="grip" role="separator" aria-orientation="vertical" aria-label="Resize the workspace agent" tabindex="0" aria-valuemin=${CHOICES.dockMin} aria-valuemax=${CHOICES.dockMax} aria-valuenow=${this._w}
        @pointerdown=${this._grip} @keydown=${this._gripKey}></div>
      <div class="body" @bx-agent-review=${(e) => { e.stopPropagation(); this.review(e.detail.kind, e.detail.id, '', true); }} @bx-agent-review-all=${(e) => { e.stopPropagation(); this.reviewAll(e.detail.items); }}>
        ${headView(this, head)}
        ${this._menu && usable && v === 'chat' ? menuView(this, head) : nothing}
        <div class="notes">${this._note ? html`<div class="banner" role="status" data-walk-note><bx-icon name="info"></bx-icon><span>${this._note}</span></div>` : nothing}
        ${this._handoffView()}
        ${this._signinFor ? html`<div class="banner" data-signin role="group" aria-label="Sign in to a coding agent"><span>
          <bx-agent-signin harness=${this._signinFor} @bx-signins-changed=${() => this._signinsChanged()}></bx-agent-signin>
          <button class="quiet" data-signin-close @click=${() => { this._signinFor = ''; }}>Close</button></span></div>` : nothing}</div>
        ${framed ? html`<iframe src=${this._frame.url} title="Your workspace agent" sandbox=${this._frame.sandbox} class=${over ? '' : 'covered'} aria-hidden=${over ? nothing : 'true'} tabindex=${over ? nothing : '-1'}
                credentialless=${this._frame.credentialless ? '' : nothing} @load=${() => this._loaded()}></iframe>` : nothing}
        ${v === 'chat' ? (over ? nothing : html`<bx-agent-setup></bx-agent-setup>`) : html`<div class="pane" data-pane=${v} @keydown=${(e) => this._key(e)}>${v === 'approvals'
          ? html`<bx-agent-needs .held=${this._heldHere()}></bx-agent-needs><bx-agent-approvals></bx-agent-approvals>`
          : v === 'activity' ? html`<bx-agent-activity></bx-agent-activity>` : html`<bx-agent-prefs></bx-agent-prefs>`}</div>`}
      </div>
      ${this._footView()}
      ${this._sheet ? html`<div class="over"><div class="scrim"></div>
        <bx-agent-approve .request=${this._sheet.req} .person=${this._person()} .position=${this._sheet.position} @bx-agent-done=${this._sheetDone}></bx-agent-approve></div>` : nothing}
      ${traceOver(this)}
      <div class="sr" aria-live="polite">${live}</div>`;
  }
}
if (!customElements.get('bx-agent-dock')) customElements.define('bx-agent-dock', BxAgentDock);
