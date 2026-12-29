/**
 * bx-agent.js — the Agent tab in the terminal window (<bx-agent
 * session=<id> component=<cwd>>). An agent session is a terminal session
 * whose sandbox runs a coding agent over the Agent Client Protocol (D74,
 * docs/overview/09-terminals.md §Agent sessions); this element drives it
 * through the agent API and renders its typed event log.
 *
 * Source of truth is the session's event log: on mount the element reads its
 * tail page (`GET …/events?limit=&bytes=`, small, its pictures by reference;
 * the whole log from an xbind that does not page) before anything else it
 * asks for, a hidden tab after the one in view (agent-first.js), then applies
 * live `session` events for its topic. Because the events
 * hub drops a slow subscriber and reconnects silently, the element never
 * trusts the live stream alone — it re-fetches `?since=<last>` whenever a
 * live seq skips, when the tab becomes visible, and every 2 s while a turn
 * runs; a `replayed` event (a resume's replay is in the log) re-reads the
 * tail. Any attached client (this tab, another browser, `bx agent`) sees the
 * same stream, and the first to answer a permission request wins.
 *
 * A long transcript is windowed twice (D124, D130). The element holds only
 * some pages of the log (agent-pages.js: segments folded on their own, block
 * keys from seqs), loading older ones as the reader nears the top and
 * dropping whole pages about three views beyond the rendered rows in either
 * direction — the live tail too while the reader is far up, when a "↓ N new"
 * pill brings the latest back. Of those it renders a window of rows, grown
 * and trimmed around the view (scroll-window.js), at most once per frame,
 * and not at all while the tab is hidden. Nothing jumps: every update keeps
 * the first visible row where it was (or follows the bottom), measured before
 * lit commits and corrected in updated(), before the frame paints. A
 * streaming message re-parses only its last paragraph (mdLive).
 *
 * What it draws is the chat kit's (D224, docs/frontend-kit.md → the chat
 * kit): the fold's blocks said in the kit's block model (agent-fold.js
 * blockOf), its views for the rows (/vendor/chat/views.js: messages, tool
 * cards, what the agent asks), <bx-chat-composer> for the message box, and
 * ChatWindow for the window of rows. This element is the host: it owns the
 * session, the pages of its log and the actions, and the views reach it
 * only through the ChatCtx it hands them (chatCtx).
 *
 * Events: 'bx-session' (detail {id, kind:'agent', provider, name, net,
 * scopes, label, gpu, api}) when it creates the
 * session, so the frame records the id; 'bx-exit' when the session ends.
 */
import { LitElement, html, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import { scrollCssText } from '/vendor/bx-scroll.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-md.js'; // the markdown highlighter up front: the kit's renderer colours code from its first paint here
import { diffHTML, langFor } from '/vendor/bx-code.js';
import { onEvent } from '/vendor/events-socket.js';
import { Transcript, PAGE_LIMIT, REFS } from '/vendor/agent-pages.js'; import { readFirst, shownNow, leaveFirst, catalog, savable } from '/vendor/agent-first.js';
import { blockOf, llmHint, llmLabel, messageText, waitingGroup } from '/vendor/agent-fold.js';
import { block } from '/vendor/chat/blocks.js';
import { rowsView, activityView } from '/vendor/chat/views.js'; import { contextView } from '/vendor/agent-context.js';
import { signinView } from '/vendor/chat/asks.js';
import { useDiffHighlighter } from '/vendor/chat/cards.js';
import { chatCssText } from '/vendor/chat/css.js';
import { ChatWindow } from '/vendor/chat/window.js';
import '/vendor/chat/composer.js';
import { xbinOffer, runXbin } from '/vendor/agent-commands.js';
import { agentCss } from '/vendor/agent-css.js';
import { footRoom } from '/vendor/agent-foot-room.js'; // the foot in a pane too short for all of it
import { FileDiffs } from '/vendor/agent-diffs.js';
import { agentTestApi } from '/vendor/agent-testapi.js';
import { seenWhile } from '/vendor/inbox-seen.js';
import { queueURL, stop, takeBack } from '/vendor/agent-queue.js';
import { agentPrefs } from '/vendor/agent-prefs.js';
import '/vendor/agent-signin.js';
import '/vendor/agent-switch.js';
import '/vendor/agent-usage.js'; // <bx-agent-usage face="header">: the plan and its binding meter, or its limit reached — the person's alone (D360)
import { signinChip, savedHint, homeLoginNote } from '/vendor/agent-signins.js';
import { splitHidden, onPrefsChanged } from '/vendor/harness-hidden.js';
import { hiddenLine } from '/vendor/harness-hidden-line.js';
import { jobOther } from '/vendor/agent-job-card.js'; // a proposed scheduled job's card under its tool call (D346)
import { draftKey, loadDraft, saveDraft } from '/vendor/agent-draft.js'; // the unsent words, kept per session in this browser
import { agentNotices } from '/vendor/agent-notices.js'; /* "Don't show this again" on xbin's informational lines */ import { heard, gone, goesOn, between, keyboard, takeBackRestart } from '/vendor/agent-goes-on.js'; // it is opened again as another session
import { agentDiagnose, agentKey, diagnoseButton } from '/vendor/agent-trace.js'; // the context debugger (D355): the status row's Diagnose, the kit's Diagnose, Inspect request, Why?; Ctrl/⌘+Shift+D
import { topRows, readingRows, topCss } from '/vendor/agent-top.js'; // the transcript's top: the kept log's line, the earlier entries, loading
import { AgentMedia } from '/vendor/agent-media.js'; // the images it read (D398): Recent media, a picture large, the file as it is now
import { guardCtx } from '/vendor/agent-armed.js'; // the misclick guard of what allows (several requests as one approval)
import { tilesChip, whereWords, wentOn } from '/vendor/agent-tiles.js'; import { placeOf } from '/vendor/several-place.js'; // a session on several tiles

// localStorage: the trust question a person answered "Start without my sign-in" on a tile — kept so the card
// doesn't ask at every start; a question that changed (another owner, someone new) is asked again
const DECLINED = 'xbin-signin-declined:';
const trustPrint = (t) => JSON.stringify([t.tile, t.ownerKind, t.owner || '', t.editors || [], t.more || 0, !!t.allowed]);

useDiffHighlighter(diffHTML, langFor); // the code panels' highlighter is here already: diffs are coloured at once

export class BxAgent extends LitElement {
  static properties = {
    session: { type: String },
    component: { type: String },
    tiles: { attribute: false }, // a session on several tiles: all of them, component first (else null)
    provider: { type: String }, // set by the launcher: create eagerly so the model picker loads before the first prompt
    mode: { type: String },
    history: { type: String }, // a PAST session id (GET /agent/history): its persisted transcript, read-only
    resume: { type: String }, // a past session id to reopen when creating (POST /term/sessions {resume})
    ask: { attribute: false, hasChanged: () => false }, // (spec) → Promise: the window's themed dialog (bx-frame's), for a confirmation; absent, the browser's
    ended: { type: Boolean }, // the session is gone (the frame keeps the tab): no polling, the transcript stays
    restarting: { type: Boolean }, // the frame is restarting this tab's agent with other sandbox pickers (frame-launcher.js restartAgent)
    vm: { type: Boolean }, // set by the launcher: create the session in a VM sandbox (the tile's choice, frame-launcher.js wantVM)
    homeAsk: { type: Boolean, attribute: 'home-ask' }, // the window asked its person which home first (D255): the start says so (home: "ask")
    home: { attribute: false }, // the session's home, as its row has it ({mode, …}: a sign-in offer on a fresh home says where the login goes)
    byAgent: { type: Boolean, attribute: 'by-agent' }, // the person's workspace agent started this session (its row's origin): a sign-in goes in by their act on its card (D267)
    draft: { attribute: false, noAccessor: true }, // set by the launcher (open({session: "new", draft})): the composer's first words — plain text, never sent by itself (the setter below)
    _historyMeta: { state: true },
    _providers: { state: true },
    _provider: { state: true },
    _mode: { state: true },
    _draft: { state: true },
    _error: { state: true },
    _authErr: { state: true }, // the last create/turn failed auth (show the sign-in banner)
    _signinTerm: { state: true }, // the person chose a terminal over the guided sign-in
    _signedNote: { state: true }, // a guided sign-in just worked: what to do now
    _followUp: { state: true }, // {text, after}: plan feedback to send once the rejected turn settles
    _notOffered: { state: true }, // the harnesses this tile's rules keep out, each with why (D229)
    _afterStart: { state: true }, // {text, interrupt, files, sent}: pressed before the session existed — it goes once it does (_create)
  };

  // product-ui §8 (D184): the chat kit's one stylesheet for what it draws
  // (css.js), agent-css.js for this element's own chrome around it
  static styles = [unsafeCSS(scrollCssText), unsafeCSS(chatCssText), agentCss, topCss];

  constructor() {
    super();
    const tx = this._tx = new Transcript((q) => this._get(q)); // the pages of the log held (agent-pages.js)
    tx.onLoading = () => this.requestUpdate(); // an older page from the kept log takes a while: drawn as loading
    // the window of rows rendered (chat/window.js) over those pages
    this._win = new ChatWindow({
      source: {
        get version() { return tx.version; }, get hasOlder() { return tx.hasOlder; }, get hasNewer() { return tx.hasNewer; },
        get fresh() { return tx.fresh; }, get paged() { return tx.paged; },
        loadOlder: (n) => tx.loadOlder(n), loadNewer: (n) => tx.loadNewer(n),
        latest: () => (this.history ? tx.openTail() : this._open()),
        keep: (lo, hi, dropTail) => tx.keep(lo, hi, dropTail),
        follow: (at) => { tx.follow = at; if (at) tx.seenAll(); },
      },
      changed: () => this.requestUpdate(), keyOf: (b) => b.key, page: PAGE, trim: TRIM, unload: UNLOAD,
      paused: () => !!this._stale, onUnload: (lo, hi) => this._unloaded(lo, hi),
    });
    this._fetches = []; // the queries this element made (the harness counts them)
    this._opened = new Set(); // '<key>:<slot>' of lazy <details> bodies the user opened
    this._ui = new Map(); // block key → a counter that moves when something kept here for it changed (ChatCtx.rev)
    this._bags = new Map(); // block key → what a widget of its card keeps (a form's values)
    // the files' diffs the reader opened (D210); a load lands on the block's row
    this._diffs = new FileDiffs({ onLoad: (o) => this._touch(o.block || { k: String(o.key) }) });
    this._notices = agentNotices(() => this.requestUpdate(), () => this.renderRoot?.querySelector('bx-chat-composer')?.focus());
    this._media = new AgentMedia(this);
    this._ctx = this._makeCtx();
    this._providers = null;
    this._provider = '';
    this._mode = '';
    this._draft = '';
    this._error = '';
    this._authErr = false;
    this._signinTerm = false;
    this._signedNote = '';
    this._signedSeq = null; // the log's end when a guided sign-in worked
    this._followUp = null;
    this._notOffered = [];
    this.ask = null; this.tiles = null;
    this._started = false; // guard: create the eager session at most once
    this._off = null;
    this._poll = null;
    this._creating = false;
    this._afterStart = null;
    this._starting = null; // the start on its way (_create), shared by every caller meanwhile
    this._onVisible = () => { if (document.visibilityState === 'visible' && this.session) this._refetch(); };
    this.addEventListener('keydown', (e) => agentKey(this, e));
  }

  connectedCallback() {
    super.connectedCallback();
    if (this.history) this._loadHistory(); else if (this.session) this._open(); // the conversation before all else: what follows waits for a place on a slow link
    this._off = onEvent((e) => this._live(e)); this._offKeys = keyboard(this);
    this._offPrefs = onPrefsChanged(() => this.requestUpdate()); // the person changed what they are offered (D340)
    this._notices.connect(); // the lines the person hid (agent-notices.js)
    document.addEventListener('visibilitychange', this._onVisible);
    // a hidden tab folds but does not render (shouldUpdate); shown, it catches up
    this._hostRO = new ResizeObserver(() => { if (this._hidden()) return; shownNow(this); if (this._stale) this.requestUpdate(); });
    this._hostRO.observe(this);
    // the transcript on screen: the session's notifications are read (D347; xbind can't know what a tab shows) —
    // xbind's rows about it, the tile's own that it sent through the door (notify_user: the tile's, grouped by the
    // session), and a scheduled run's that link here
    this._offSeen = seenWhile(this, () => { const id = this.session || this.history; return id ? [{ source: 'xbin', group: `agent/${id}` },
      ...(this.component ? [{ source: this.component, group: `agent/${id}` }] : []), { link: `agent/${id}` }] : null; });
    if (this.history) return;
    this._syncDraft(); // what was typed here and not sent comes back (agent-draft.js)
    this._providersP = this._loadProviders(); // for the sign-in (D178) and mode names, every path
    if (!this.session) this._maybeEager();
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    this._syncDraft(); // (a keystroke whose update had not run yet)
    this._off?.(); this._offKeys?.(); this._offPrefs?.(); this._offSeen?.(); this._notices.disconnect();
    document.removeEventListener('visibilitychange', this._onVisible);
    clearInterval(this._poll); this._poll = null;
    this._win.detach(); leaveFirst(this);
    this._hostRO?.disconnect(); this._hostRO = null;
  }

  // at most one render per frame: a replay's burst of events (or a keystroke
  // plus an event) folds as it arrives and paints once, and updated() — the
  // scroll correction — runs inside the frame, before it paints
  async scheduleUpdate() {
    await new Promise((r) => requestAnimationFrame(r));
    super.scheduleUpdate();
  }

  _hidden() { return !this.isConnected || this.getClientRects().length === 0; }

  // a hidden tab (display:none — another tab is active) keeps folding what
  // arrives, but renders nothing until it is shown (the host's resize)
  shouldUpdate(ch) {
    if (!this._hidden()) { this._stale = false; return true; }
    this._react(ch);
    this._stale = true;
    return false;
  }

  // The unsent words are kept in this browser under the session they are
  // for (agent-draft.js): the shell unmounts a hidden screen's windows, and
  // this element with them. When the key changes — a new session got its
  // id, or this element met the session the window gave it — words put in
  // the box here move with it (and a start made here takes the tile's
  // not-started-yet entry with it, sent or not); words that were only
  // brought back for the old key stay under it, and the box shows what is
  // kept for the new one.
  _syncDraft() {
    if (this.history) return; const k = draftKey(this.session, this.component);
    if (k !== this._draftKey) {
      const was = this._draftKey;
      this._draftKey = k;
      const moved = this._draftOwn || (!!this._draft && this._draft !== this._draftKept);
      this._draftOwn = false;
      if (!moved) {
        this._draftKept = loadDraft(k);
        this._draft = this._draftKept;
        return;
      }
      if (was) saveDraft(was, '');
    }
    saveDraft(k, this._draft);
  }

  // what the properties set in motion, rendered or not
  _react(ch) {
    if (ch.get('session') && this.session && ch.get('session') !== this.session && !this.history) goesOn(this);
    if (ch.has('_draft') || ch.has('session')) this._syncDraft();
    if (ch.has('ended') && this.ended) this._maybePoll();
    // a reattach (the frame set our session after a listing): read the tail
    if (ch.has('session') && this.session && !this._tx.segs.length && !this.ended && !this.history) this._open();
    if (ch.has('provider')) this._maybeEager();
    if (this._followUp) this._maybeFollowUp();
  }

  // the window [start, end) of the loaded blocks is placed right before the
  // render and the reader's view corrected right after it (chat/window.js)
  // the launcher's draft goes into the composer once, as text the person
  // edits and sends — or doesn't: taken when it is set, not on the next
  // update. The window drops it from the tab once the session is there (its
  // element holds it now) and sets '' — before this element's first update
  // when that comes late, which then saw only the '' and lost the words.
  get draft() { return this._draftIn; }
  set draft(v) {
    const old = this._draftIn;
    this._draftIn = v;
    if (typeof v === 'string' && v && !this._draft && !this._drafted) { this._draft = v.slice(0, 8000); this._drafted = true; }
    this.requestUpdate('draft', old);
  }

  willUpdate() {
    this._media.sync();
    this._win.place(this._blocks());
  }

  updated(ch) {
    this._react(ch);
    this._win.after(this._sc());
    footRoom(this.renderRoot.querySelector('.foot'));
  }

  // after pages far from the reader were let go: the memos (and the kit's
  // blocks) of loaded blocks that far out go too; a live tail grown past a
  // few pages is split so its top can go as well
  _unloaded(lo, hi) {
    const tx = this._tx, win = this._win;
    const key = `${win.fromKey}:${win.toKey}:${tx.version}`;
    if (key !== this._memoKey) {
      this._memoKey = key;
      const blocks = this._blocks();
      for (let i = 0; i < blocks.length; i++) if ((i < lo || i >= hi) && blocks[i].$memo) { delete blocks[i].$memo; delete blocks[i].$block; }
    }
    // (tried again only after another page: a turn that cannot be cut yet — an
    // open plan spans it — must not ask on every frame)
    const tail = tx.segs[tx.segs.length - 1], n = tail ? tail.events.length : 0;
    if (!win.busy && win.atBottom && !tx.detached && n > Math.max(3 * PAGE_LIMIT, (this._splitTried || 0) + PAGE_LIMIT)) {
      this._splitTried = n;
      win.load(() => tx.splitTail().then((ok) => { if (ok) this._splitTried = 0; return ok; }));
    }
  }

  // ---- data ----

  // The catalog for a session that exists (its names, modes and sign-in);
  // for one about to start, what this tile's orgs allow (?cwd=, D229) — the
  // chooser offers the person's own harness first when it is among them.
  async _loadProviders() {
    try {
      const fresh = !this.session && !this.resume;
      // &all=1: the harnesses this tile's rules keep out come along, each with why (`unavailable`) — the chooser says it
      const rows = await catalog('/api/xbin/agent/providers' + (fresh && this.component ? `?cwd=${encodeURIComponent(this.component)}&all=1` : ''));
      if (!rows) return;
      const ps = rows.filter((p) => !p.unavailable);
      this._notOffered = rows.filter((p) => p.unavailable);
      this._providers = ps;
      if (!ps.length || this._provider || this.session) return;
      await agentPrefs().load();
      if (this._provider || this.session) return; // chosen meanwhile
      // xbind says which one a start that names none opens on (`default`, D342: the person's own, else
      // xbin Agent where it can start, else the first the person hasn't hidden) — never decided here
      const p = ps.find((x) => x.default) || ps[0];
      this._provider = p.id; this._mode = p.defaultMode || '';
    } catch { /* offline; the composer still shows */ }
  }

  // the provider row of this tab's harness (a bare id while the catalog loads)
  _provRow() {
    const id = this._provider || this.provider || this._tx.meta?.provider || '';
    return (this._providers || []).find((p) => p.id === id) || { id, modes: [] };
  }

  // What a new session starts with (D229): the mode picked in the chooser,
  // else the person's saved mode, model and settings for this harness
  // (agent-prefs.js; never a bypass mode), else the provider's default. A
  // resumed session keeps its own.
  async _startWith() {
    if (this.resume) return { mode: this._mode };
    await Promise.all([this._providersP, agentPrefs().load()]).catch(() => { });
    const saved = agentPrefs().startWith(this._provRow());
    return { ...saved, mode: this._modePicked ? this._mode : (this.mode || saved.mode || this._mode) };
  }

  // Launched from the + menu / chooser with a provider chosen: create the
  // session now (with an empty prompt) so the agent runs session/new and its
  // config options (model, effort, …) land — the model picker then shows
  // before the first prompt, which is the whole point of the eager create.
  _maybeEager() {
    if (this._started || this.session || this.history || this.ended || this._creating || !this.provider) return;
    this._started = true;
    this._provider = this.provider;
    this._mode = this.mode || this._mode || '';
    this._create();
  }

  // A PAST session (the history attribute): the persisted transcript, read-
  // only — no process, no polling, paged like a live one. The foot offers
  // Resume where the agent can reopen it, else a fresh start on this tile.
  async _loadHistory() {
    try {
      await readFirst(this, this._hidden(), () => this._tx.openTail());
      this._historyMeta = this._tx.meta;
      this.requestUpdate();
    } catch (e) { this._error = e.status === 404 ? 'this past session is gone' : e.status ? `could not load it (${e.status})` : String(e.message || e); }
    this.ended = true;
  }

  _doResume() { if (this._historyMeta) this.dispatchEvent(new CustomEvent('bx-resume', { detail: this._historyMeta, bubbles: true })); }
  _doNewHere() { if (this._historyMeta) this.dispatchEvent(new CustomEvent('bx-new-agent', { detail: { provider: this._historyMeta.provider }, bubbles: true })); }

  // the events route of this session (or past session), with a query; pictures by reference, always
  async _get(q) {
    this._fetches.push(q);
    const r = await fetch(this.history ? `/api/xbin/agent/history/${encodeURIComponent(this.history)}/events?${q}&${REFS}`
      : `/api/xbin/term/sessions/${encodeURIComponent(this.session)}/events?${q}&${REFS}`);
    if (!r.ok) throw Object.assign(new Error(`${r.status}`), { status: r.status, to: r.status === 404 ? (await r.json().catch(() => ({}))).to : '' });
    return r.json();
  }

  // read the tail and follow the bottom from it (open, a replay, "jump to
  // latest"); then catch up with whatever the live stream said meanwhile
  _open() {
    if (!this.session) return null;
    return (this._opening ||= readFirst(this, this._hidden(), () => this._openTail()).finally(() => { this._opening = null; }));
  }

  async _openTail() {
    try {
      await this._tx.openTail();
      this._win.reset();
      this._win.toBottom();
      this.requestUpdate();
      this._maybePoll();
      this._refetch();
    } catch (e) {
      if (e.status === 404) this._gone(e); // else transient: the live stream or the next poll recovers — but a first page has neither yet
      else if (!this._tx.segs.length) setTimeout(() => { if (this.isConnected && !this._tx.segs.length) this._open(); }, 2000);
    }
  }

  async _refetch() {
    if (!this.session || this.history || this._going || !this._tx.segs.length) return;
    try {
      const r = await this._get(`since=${this._tx.lastSeq}`);
      if (this._tx.apply(r.events || [], !!r.truncated)) { this.requestUpdate(); heard(this); }
      this._maybePoll();
    } catch (e) { if (e.status === 404) this._gone(e); }
  }

  _reset() { this._tx.reset(); this._win.reset(); this._forget(); }
  _forget() { this._opened.clear(); this._ui.clear(); this._bags.clear(); this._media.reset(); } // what is kept by a block's key

  // a live event for our session; a skipped seq means the hub dropped one,
  // so re-fetch from the last we have rather than trust the gap. A resume's
  // replay arrives as one `replayed` event: it is in the log, read the tail.
  _live(e) {
    if (e.type !== 'session' || !this.session || e.topic !== 'session.' + this.session) return;
    const ev = e.data;
    if (this._going) { this._moved?.(); return; }
    if (ev && ev.type === 'replayed') { this._open(); return; }
    if (!ev || typeof ev.seq !== 'number' || !this._tx.segs.length) return;
    if (ev.seq <= this._tx.lastSeq) return;
    if (ev.seq === this._tx.lastSeq + 1) { if (this._tx.apply([ev])) this.requestUpdate(); heard(this); this._maybePoll(); } else this._refetch(); // a gap: catch up from the log
  }

  // "↓ N new — jump to latest", "load all" (find) and "load earlier": the window's (chat/window.js)
  _jumpLatest() { return this._win.latest(); }
  _loadAll() { return this._win.loadAll(); } _older() { this._win.older(); }

  // Poll while the session's state can still move without this tab hearing
  // of it: a turn that runs, and a session that is starting — its `idle`
  // arrives as one live event, and the events hub drops a slow subscriber
  // without a word, so a tab that missed it would say "starting" for ever
  // (seen on a loaded machine: a resumed session never became idle here).
  _maybePoll() {
    const st = this._status();
    const busy = !this.ended && !this.history && !!this.session && (st === 'running' || st === 'waiting_permission' || st === 'cancelling' || st === 'starting');
    if (busy && !this._poll) this._poll = setInterval(() => this._refetch(), 2000);
    else if (!busy && this._poll) { clearInterval(this._poll); this._poll = null; }
  }

  _gone(err = {}) {
    if (gone(this, err)) return;
    // the session is gone server-side (exited, removed): the frame keeps the
    // tab as ended so the transcript — and the reason — stay readable. (Not
    // _end: that name is the rendered window's end index, a field that
    // shadowed the method, so a 404 threw instead of ending the tab.)
    this.ended = true;
    this._maybePoll();
    this.dispatchEvent(new CustomEvent('bx-exit', { bubbles: true }));
  }

  // ---- actions ----

  // interrupt (Ctrl/⌘+Enter while a turn runs): stop it, then send (D197)
  // files: what the composer staged ([{name, mime, data}], base64); sent(): tell it they went
  async _submit(interrupt = false, files = [], sent = null) {
    const text = this._draft.trim();
    if (!this.session) {
      // no session yet — none, or one whose start is on its way (the
      // launcher's eager start: on a loaded host, or a person's first
      // session on a new encrypted home, a second or more). What was
      // pressed goes once it exists (_create); it was dropped without a
      // word, the text left in the box and the agent idle (the journey
      // pass's stall at "the coding agent: Enter"). The last press is the
      // one that goes — once; an empty one only starts it (the settings
      // pickers show then, the first prompt can wait).
      if (text || files.length) this._afterStart = { text, interrupt, files, sent };
      return this._create();
    }
    if (!text && !files.length) return;
    if (await this._prompt(text, interrupt, files)) { this._draft = ''; if (sent) sent(); } // else keep the draft (and the files) to retry
  }

  // every message goes through …/queue (D197): idle, it starts a turn; while
  // one runs the agent takes it mid-turn, or xbind holds it for the turn's
  // end. Its files go with it as attachments (the session API writes them
  // into the agent's sandbox; an image the model can see goes inline too).
  async _prompt(text, interrupt = false, files = []) {
    try {
      const attachments = files.map((f) => ({ name: f.name, ...(f.mime ? { mime: f.mime } : {}), data: f.data }));
      const r = await fetch(queueURL(this),
        { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ text, interrupt, ...(attachments.length ? { attachments } : {}) }) });
      if (!r.ok) { this._error = (await r.json().catch(() => ({}))).error || `prompt failed (${r.status})`; this._authErr = this._looksAuth(this._error); return false; }
      this._error = ''; this._authErr = false; this._signedNote = ''; this._refetch();
      return true;
    } catch (e) { this._error = String(e.message || e); return false; }
  }

  // _create starts the session — one start at a time: a call while one is
  // on its way waits for that one — and, once it exists, sends what was
  // pressed meanwhile (_submit's _afterStart; a start that failed keeps the
  // text in the box, and says why). → whether it started.
  _create() {
    if (!this._starting) {
      this._starting = (async () => {
        const ok = await this._post();
        const after = this._afterStart;
        this._afterStart = null;
        if (ok && after && await this._prompt(after.text, after.interrupt, after.files)) {
          if (this._draft.trim() === after.text) this._draft = ''; // (what was typed since it was pressed stays)
          if (after.sent) after.sent();
        }
        return ok;
      })().finally(() => { this._starting = null; });
    }
    return this._starting;
  }

  // _post is the start itself: POST /term/sessions. → whether it started.
  async _post() {
    this._creating = true; this._error = '';
    try {
      const start = await this._startWith();
      const r = await fetch('/api/xbin/term/sessions', {
        method: 'POST', headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ cwd: this.component, tiles: (!this.resume && this.tiles) || undefined, kind: 'agent', provider: this._provider, mode: start.mode, model: start.model, options: start.options, resume: this.resume || undefined, vm: this.vm || undefined, home: this.homeAsk && !this.resume ? 'ask' : undefined }),
      });
      const info = await r.json().catch(() => ({}));
      if (r.status === 409 && info.needsHome && this._homeRefused()) return false; // its window asks again, then starts it (D255)
      if (!r.ok) { this._error = info.error || `could not start (${r.status})`; this._authErr = this._looksAuth(this._error); return false; }
      this._draftOwn = true; // the box's words are this session's (_syncDraft)
      this.session = info.id;
      this.setAttribute('session', info.id);
      this.dispatchEvent(new CustomEvent('bx-session', { detail: { id: info.id, kind: 'agent', provider: info.provider, name: info.name,
        net: info.net, scopes: info.scopes, label: info.label, gpu: info.gpu, api: info.api, tiles: info.tiles }, bubbles: true }));
      this._reset();
      this._open();
      return true;
    } catch (e) { this._error = String(e.message || e); return false; }
    finally { this._creating = false; }
  }

  // _homeRefused: the start said its window asked which home it has, and
  // xbind found no answer after all (409 needsHome: the tile changed since
  // the question). The window asks again, over this tab, and calls retry —
  // the session starts then — or closes the tab on Cancel (frame-home.js
  // homeRefused). → false: no window took it (the error is shown instead).
  _homeRefused() {
    const ev = new CustomEvent('bx-home-refused', { bubbles: true, composed: true, cancelable: true,
      detail: { sure: true, retry: () => { if (!this.session) this._create(); }, fail: () => { this._error = 'Not started: xbin could not ask which home it has here'; } } });
    this.dispatchEvent(ev);
    return ev.defaultPrevented;
  }

  _cancel() {
    if (!this.session) return;
    fetch(`/api/xbin/term/sessions/${encodeURIComponent(this.session)}/cancel`, { method: 'POST' }).catch(() => { });
  }

  // → Promise<boolean>: the answer went
  _permit(pid, decision, optionId) {
    const body = optionId ? { optionId } : { decision };
    return fetch(`/api/xbin/term/sessions/${encodeURIComponent(this.session)}/permissions/${encodeURIComponent(pid)}`,
      { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body) })
      .then(async (r) => {
        if (r.ok) { this._error = ''; this._refetch(); return true; }
        this._error = (await r.json().catch(() => ({}))).error || `could not answer (${r.status})`;
        return false;
      }, (e) => { this._error = String(e.message || e); return false; });
  }

  // "keep planning" with feedback: reject the plan, then send the text as the
  // next prompt once the turn the reject ends has settled (Claude ends it as
  // cancelled; the prompt route refuses while a turn runs)
  _rejectPlan(pid, optionId, feedback = '') {
    const text = String(feedback || '').trim();
    if (text) this._followUp = { text, after: this._tx.lastSeq };
    return this._permit(pid, null, optionId);
  }

  _maybeFollowUp() {
    const f = this._followUp;
    const st = this._tx.statusAfter(f.after);
    if (st === 'idle') {
      this._followUp = null;
      this._prompt(f.text).then((ok) => { if (!ok && !this._draft) this._draft = f.text; });
    } else if (this.ended || st === 'error' || st === 'exited') {
      this._followUp = null;
      if (!this._draft) this._draft = f.text; // not lost: the user resends it
    }
  }

  // answer a question the agent asked: accept with the form's values,
  // decline (skip) → Promise<boolean>. (What a form requires is the form's
  // to say: chat/asks.js <bx-chat-form>.)
  _answer(eid, action, content) {
    return fetch(`/api/xbin/term/sessions/${encodeURIComponent(this.session)}/elicitations/${encodeURIComponent(eid)}`,
      { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(action === 'accept' ? { action, content: content || {} } : { action }) })
      .then(async (r) => {
        if (r.ok) { this._error = ''; this._refetch(); return true; }
        this._error = (await r.json().catch(() => ({}))).error || `could not answer (${r.status})`;
        return false;
      }, (e) => { this._error = String(e.message || e); return false; });
  }

  // → Promise<boolean>: it was set
  _setOption(id, value) {
    if (!this.session) return Promise.resolve(false);
    return fetch(`/api/xbin/term/sessions/${encodeURIComponent(this.session)}/options`,
      { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ id, value }) })
      .then(async (r) => {
        if (!r.ok) { this._error = (await r.json().catch(() => ({}))).error || `could not set ${id}`; return false; }
        this._error = ''; this._refetch();
        // the next session of this harness starts the same way (D229)
        agentPrefs().rememberOption(this._provRow(), id === 'mode' ? { id } : this._options().find((o) => o.id === id) || { id }, String(value));
        return true;
      }, (e) => { this._error = String(e.message || e); return false; });
  }

  // the agent's slash commands: the last status that carried them
  _commands() { return this._tx.st.commands || []; }

  // the agent's session settings (model, effort, …): the last status event's
  // options list, as the agent reported it
  _options() { return this._tx.st.options || []; }

  // the agent's permission modes: from the last status that carried them, else
  // the provider's advertised list (a fallback before the first status lands)
  _modes() {
    let ms = this._tx.st.modes || [];
    if (!ms.length) { const p = (this._providers || []).find((x) => x.id === (this.provider || this._provider)); ms = (p && p.modes) || []; }
    return ms;
  }

  _looksAuth(s) { return /sign[\s-]?in|authenticat|not logged in|-32000/i.test(String(s || '')); }

  // the sign-in prompt to show, if any: the backend marks a status with
  // login:{needed,provider,command} when the agent says it is signed out (or a
  // turn hit -32000); a create/prompt error that reads like auth is a fallback
  _login() {
    // signed in here (D178): the agent says "signed out" until a turn works,
    // so the prompt stays down unless one fails again
    if (this._signedSeq != null && this._tx.statusAfter(this._signedSeq) !== 'error') return null;
    const last = this._tx.st.last;
    if (last && last.login && last.login.needed) return last.login;
    if (this._authErr) {
      const p = (this._providers || []).find((x) => x.id === (this.provider || this._provider));
      if (p && p.login) return { needed: true, provider: p.name, command: p.login };
    }
    return null;
  }

  _provName() {
    const p = (this._providers || []).find((x) => x.id === (this.provider || this._provider));
    return (p && p.name) || this.provider || this._provider || 'the agent';
  }

  // open a shell tab in the same window that runs the provider's login command
  // in the agent's home ($HOME is shared): the printed URL is clickable (the
  // web-links addon), far nicer than copying it out of the agent transcript.
  // for: this tab's session — the shell takes the home that session mounts
  // (xbind reads it from the session, D267), not one judged anew for the shell
  _doSignIn(lg) {
    if (!lg || !lg.command) return;
    const forId = this.session && !this.ended && !this.history ? this.session : '';
    this.dispatchEvent(new CustomEvent('bx-open-terminal', { detail: { run: lg.command, ...(forId ? { for: forId } : {}) }, bubbles: true }));
  }

  // the provider's guided sign-in (D178: GET /agent/providers `signin`), if any
  _signinSpec() {
    const p = (this._providers || []).find((x) => x.id === (this.provider || this._provider));
    return (p && p.signin && p.signin.command) ? p.signin : null;
  }

  // xbind keeps sign-ins for this tab's coding agent, and the person may save one (D230)
  _savable() {
    return !this.history && savable(this._providers, this.provider || this._provider);
  }

  // the guided sign-in worked: the prompt goes, the person sends again. A
  // sign-in saved with xbind (D230) reaches the agent at a start, so the
  // session restarts to use it (the frame does: the conversation resumes)
  // — unless it isn't used on this tile, which the strip keeps saying.
  _signedIn(lg, ev) {
    const saved = ev?.detail?.saved, here = ev?.detail?.here;
    if (saved && this.byAgent) { this._providersP = this._loadProviders(); return; } // a session the agent started: the card's own "use it in this session" restarts it (bx-signin-use)
    if (saved) this._savedId = saved.id; // the one to restart on, once trusted: not the default when another one is (D267)
    if (saved && here && here.trust) { this._providersP = this._loadProviders().then(() => this.requestUpdate()); return; } // saved; the trust card asks before it is used here
    if (saved && here && !here.inject) return;
    if (ev?.detail?.device) { this._signedSeq = this._tx.lastSeq; this._authErr = false; this._signedNote = `Signed in to ${lg.provider}.`; return; } // xbind opened the session on it: no restart
    this._signedSeq = this._tx.lastSeq;
    this._authErr = false;
    this._signinTerm = false;
    const asked = this._blocks().some((b) => b.kind === 'msg' && b.role === 'user');
    if (saved) {
      this._signedNote = `Saved as ${saved.name}. ${this.session && !this.ended ? 'Restarting the agent to use it…' : 'New sessions use it.'}`;
      this._providersP = this._loadProviders();
      this._restartOn(saved.id);
      return;
    }
    if (this.byAgent && this.session && !this.ended) { // its own login, in the home the session mounts: a restart takes it up, and sends what waits for it
      this._signedNote = `Signed in to ${lg.provider}. Restarting the agent to use it…`;
      this._restartOn('');
      return;
    }
    this._signedNote = `Signed in to ${lg.provider}.${asked ? ' Send your message again.' : ''}`;
  }

  // a restart for the sign-in the person just gave this session: the saved one named (signin: its id — the restart
  // puts that one in, never the default in its place: D267), or none named (the tile's own login)
  _restartOn(signin) {
    if (this.session && !this.ended) this.dispatchEvent(new CustomEvent('bx-agent-restart', { detail: { quiet: true, what: 'to use your sign-in', signin: signin || undefined }, bubbles: true }));
  }

  // the person chose, on this session's own card, the saved sign-in it runs on (D267: a session their workspace agent started)
  _useHere(ev) {
    const sid = ev?.detail?.signin, name = ev?.detail?.name;
    if (!sid) return;
    this._authErr = false;
    this._signedSeq = this._tx.lastSeq;
    this._signedNote = `Restarting the agent on your saved sign-in${name ? ` ${name}` : ''}…`;
    this._providersP = this._loadProviders();
    this._restartOn(sid);
  }

  // ---- "I trust this tile's source" (D230): the tile's source isn't only
  // this person's, and their saved sign-in waits for their answer ----

  // xbind's question for this tab — the session's own (it started without
  // the sign-in, and says why) or, before a session, the provider row's —
  // or null: nothing is asked, or the person chose to start without
  _trustNeed(evenDeclined = false) {
    if (this.history) return null;
    const prov = (this._providers || []).find((x) => x.id === (this.provider || this._provider));
    const sn = this.session && !this.ended ? this._tx.st.signin : null;
    const t = sn ? sn.trust : prov && prov.saved && prov.saved.trust;
    if (!t) return null; // (where trusting is switched off the card says so, and who can change that: there is one choice)
    return evenDeclined || this._declinedNow() !== trustPrint(t) ? t : null;
  }

  _declinedNow() {
    if (this._decl == null) { // (read once; not a reactive property: it is read while rendering)
      try { this._decl = localStorage.getItem(DECLINED + this.component) || ''; } catch { this._decl = ''; }
    }
    return this._decl;
  }

  _setDeclined(print) {
    this._decl = print;
    this.requestUpdate();
    try { if (print) localStorage.setItem(DECLINED + this.component, print); else localStorage.removeItem(DECLINED + this.component); } catch { /* not kept: asked again next time */ }
  }

  // trusted: the sign-in reaches the agent at a start, so a running session restarts to use it (its conversation resumes)
  _trusted() {
    this._setDeclined('');
    this._authErr = false;
    this._signedNote = `You trust this tile's source. ${this.session && !this.ended ? 'Restarting the agent to use your sign-in…' : 'New sessions here use your sign-in.'}`;
    this._providersP = this._loadProviders().then(() => this.requestUpdate());
    this._restartOn(this._savedId || ''); // the one just saved, if it was (else the default, as a session of theirs takes it)
  }

  _trustCard(t) {
    return html`<bx-agent-signin view="trust" harness=${this.provider || this._provider || ''} provider=${this._provName()} component=${t.tile || this.component /* (on several tiles: the one that asks) */}
      @bx-signin-trusted=${() => this._trusted()} @bx-signin-declined=${() => this._setDeclined(trustPrint(t))}></bx-agent-signin>`;
  }

  // "use a terminal instead": today's shell tab, running the login — or the
  // CLI's fallback when it is too old for the guided command
  _signinTerminal(lg, ev) {
    this._signinTerm = true;
    const spec = this._signinSpec();
    this._doSignIn({ ...lg, command: ev.detail?.fallback && spec?.fallback ? spec.fallback : lg.command });
  }

  _signin(lg) {
    const spec = this._signinSpec();
    const prov = (this._providers || []).find((x) => x.id === (this.provider || this._provider));
    const note = homeLoginNote(this.home);
    if ((spec || prov?.savable || lg.device) && !this._signinTerm) { // (device: its adapter's own sign-in, this session can run it now)
      return html`<bx-agent-signin .spec=${spec} .device=${this.session && !this.ended && !this.history ? lg.device || null : null} harness=${prov?.id || ''} provider=${lg.provider} component=${this.component} home-note=${note}
        session=${this.session || nothing} ?by-agent=${!!this.byAgent}
        @bx-signin-done=${(ev) => this._signedIn(lg, ev)} @bx-signin-use=${(ev) => this._useHere(ev)} @bx-signin-terminal=${(ev) => this._signinTerminal(lg, ev)}></bx-agent-signin>`;
    }
    // the kit says the agent is signed out; how to sign in is this element's (ChatCtx.signin)
    this._signinFill = () => html`${note ? html`<span class="bxc-muted" data-home-login>${note}</span>` : nothing}<button class="bxc-primary" @click=${() => this._doSignIn(lg)} data-tip="Opens a terminal that runs the sign-in command.">Sign in to ${lg.provider}</button>
      ${spec ? html`<button @click=${() => { this._signinTerm = false; }} data-tip="A link to open and a code to paste.">Guided sign-in</button>` : nothing}`;
    return signinView(block('signin', 'signin', { provider: lg.provider || '', command: lg.command || '' }), this._ctx);
  }

  // ---- what the views may ask of this element (ChatCtx, /vendor/chat/blocks.js) ----

  /** chatCtx: the ChatCtx this element hands the chat kit's views. */
  get chatCtx() { return this._ctx; }

  _makeCtx() {
    const a = this;
    return {
      get running() { return !a.ended && a._status() === 'running'; },
      get ended() { return !!a.ended; },
      get readonly() { return !!a.history; },
      get agentName() { return a._provName(); },
      role: 'owner', // whoever may open the tab may answer (the session API decides: creator or admin)
      sessionRules: true, // "always" is xbind's own session rule: offered only when the request can be scoped to one
      feedbackHint: 'Tell the agent what to change (optional)',
      isOpen: (b, slot, dflt) => !!dflt || a._opened.has(b.k + ':' + slot),
      setOpen: (b, slot, open) => { if (open) a._openSlot(b, slot); else if (slot === 'praw' && a._opened.delete(b.k + ':' + slot)) a._touch(b); }, // (a fold the reader closed keeps its body: opening it again is instant; a small call's raw text goes back to its laid-out one)
      rev: (b) => (b.kind === 'notice' ? `${a._ui.get(b.k) || 0}:${a._notices.epoch}` : a._ui.get(b.k) || 0), // (a notice: what the person hid, too)
      state: (b) => a._bag(b),
      // an option's answer; a plan kept with a word: the word goes in as the next message
      permit: (b, ans) => (b.plan && ans.verdict === 'reject' ? a._rejectPlan(b.pid, ans.optionId, ans.feedback) : a._permit(b.pid, ans.decision || null, ans.optionId)),
      permGroup: () => waitingGroup(a._tx), // the requests that wait at once: one approval where the first waits (chat/permgroup.js)
      where: () => whereWords(a), placeOf: (b) => placeOf(a, b), // (on several tiles: which one a card is about)
      ...guardCtx(a), // its Allow: the person's own click, armed, uncovered, the window theirs (agent-armed.js)
      answer: (b, ans) => a._answer(b.eid, ans.action, ans.content),
      // an option that stops the agent asking is confirmed in the window's own dialog (bx-frame's), else the browser's
      confirm: async (text) => (a.ask
        ? (await a.ask({ title: 'Let the agent stop asking?', message: text, buttons: [{ label: 'Cancel', value: null }, { label: 'Allow it', value: 'ok', primary: true }] }))?.button === 'ok'
        : window.confirm(text)),
      fileDiff: (b, set, c) => a._fileDiff(b, set, c),
      openAgent: (b) => a.dispatchEvent(new CustomEvent('bx-agent-open', { detail: { id: String(b.ref) }, bubbles: true })), // a sub-agent's card: its session (D345)
      act: (b) => { if (b.from) a.dispatchEvent(new CustomEvent('bx-agent-open', { detail: { id: b.from, past: true }, bubbles: true })); }, // "goes on from the earlier conversation": that one
      diagnose: (b, o) => agentDiagnose(a, b, o), // kit revision 8: a sub-agent's Diagnose, a message's Inspect request and Why? (agent-trace.js)
      openImage: (b, img) => a._media.openImage(b, img), loadImage: (img, b, want) => a._media.loadImage(img, want),
      imageNow: (b, path) => a._media.now(path, () => a._touch(b)),
      signin: () => (a._signinFill ? a._signinFill() : null),
      // a message's Copy as Markdown: the whole message, its parts a call split included (the kit writes the clipboard)
      markdownOf: (b) => messageText(a._tx.blocks(), Number(b.k)),
      noticeDismiss: (b) => a._notices.hook(b), // xbin's informational lines: a × that hides them by their words (agent-notices.js)
      repaint: () => a.requestUpdate(),
      other(b, depth) { return jobOther(b, this, depth); }, // the door's schedule_propose: its card, Enable (D346)
    };
  }

  // what a card's widget keeps for a block (a form's values, a busy answer): by key, the newest few
  _bag(b) {
    let bag = this._bags.get(b.k);
    if (!bag) {
      if (this._bags.size > 64) this._bags.delete(this._bags.keys().next().value);
      this._bags.set(b.k, (bag = {}));
    }
    return bag;
  }

  // open a lazy body (or a "Show all") of b's, keeping the reader's view
  _openSlot(b, slot) {
    this._opened.add(b.k + ':' + slot);
    this._win.keepView(); // the reader opened it: keep their view, don't chase the bottom
    this._touch(b);
  }
  // b's row (and the rows it is nested in) render again: what is kept here for it changed
  _touch(b) {
    for (let x = b; x; x = x.$up) this._ui.set(x.k, (this._ui.get(x.k) || 0) + 1);
    this.requestUpdate();
  }
  // one file's diff of a change set (agent-diffs.js): the event's own patch, else the route while the session runs.
  // b: the block the change set hangs on — a turn's `changes`, or the call that made it
  _fileDiff(b, set, c) {
    const sel = b.kind === 'changes' ? { turn: b.turn } : { toolCallId: b.rec.id };
    return this._diffs.get({ session: this.session, live: !!this.session && !this.history && !this.ended }, { key: b.k, block: b }, set, c, sel);
  }

  // ---- view model ----

  // the transcript's blocks: the log folded incrementally (agent-fold.js)
  _blocks() { return this._tx.blocks(); }

  _status() { return this._tx.st.status || (this.session ? 'starting' : 'new'); } _statusDetail() { return this.history && this._tx.st.to ? '' : this._tx.st.detail; } // (that its process ended is no news of one that went on)
  _curMode() { return this._tx.st.currentMode || this._mode; }

  // ---- render ----

  render() {
    const status = this.ended ? 'exited' : between(this) ? 'restarting' : this._status();
    const busy = !this.ended && (status === 'running' || status === 'waiting_permission' || status === 'cancelling');
    const lg = this._login();
    const blocks = this._blocks(), tx = this._tx, win = this._win;
    const from = win.start, end = win.end; // willUpdate placed the window
    const rows = (from || end < blocks.length ? blocks.slice(from, end) : blocks).map(blockOf); // the kit's blocks of the rows in the window
    const queue = this.ended || this.history ? [] : tx.st.queue || [];
    const pill = win.pill();
    return html`
      <div class="scroll" tabindex="0" aria-label="the conversation">
        ${topRows(this, from) /* why nothing lies above, "N earlier entries", the grey row while a page comes from disk (agent-top.js) */}
        ${!this.session && !this.provider && !this.history && !blocks.length ? html`<div class="hint">Pick a coding agent, then send a message</div>` : nothing}
        ${!this.session && this.provider && !this.history && !lg ? html`<div class="hint">Starting ${this._provName()}…</div>` : nothing}
        ${readingRows(this)}${rowsView(rows, this._ctx)}
        ${end >= blocks.length && !tx.hasNewer ? activityView(rows, this._ctx) : nothing}
      </div>
      <div class="over">${pill ? html`<button class="bxc-pill" @click=${() => this._jumpLatest()}><bx-icon name="chevron-down"></bx-icon>${pill}</button>` : nothing}</div>
      <div class="foot">
        ${this.ended ? html`<div class="status ended"><span class="dot exited"></span>
          ${wentOn(this) || html`<span>${this.history ? 'a past session, read-only' : 'this session has ended'}</span>`}
          ${tx.st.why ? html`<p class="why" data-why>${tx.st.why}</p>` : nothing}
          ${this.history && !tx.st.to && this._historyMeta?.loadable && !this._historyMeta.resumeGone ? html`<button @click=${this._doResume} data-tip="Reopens this conversation: the agent replays its turns, then goes on.">Resume</button>` : nothing}
          ${this.history && !tx.st.to && this._historyMeta?.resumeGone ? html`<span class="bxc-muted" data-resume-gone>${this._historyMeta.resumeGone}</span>` : nothing}
          ${this.history && !tx.st.to && this._historyMeta && (!this._historyMeta.loadable || this._historyMeta.resumeGone) ? html`<button @click=${this._doNewHere} data-tip=${this._historyMeta.resumeGone ? nothing : 'This agent can’t reopen a session.'}>Start a new session here</button>` : nothing}
        </div>` : nothing}
        <div class="status">
          <span class="dot ${status}"></span>
          <span>${this.history ? 'past session' : this.session ? (status === 'waiting_permission' ? 'waiting for you' : status.replace('_', ' ')) : 'not started'}</span>
          ${tilesChip(this, busy)}${this._curMode() && !this._options().length ? html`<span>${this._curMode()}</span>` : nothing}
          ${tx.st.usage ? html`${contextView(tx.st.usage)}` : nothing}
          ${this.session && llmLabel(tx.st) ? html`<span data-tip=${llmLabel(tx.st).tip}>${llmLabel(tx.st).text}</span>` : nothing}
          ${this.session && !this.ended && !this.history && this._savable() ? html`<bx-agent-switch session=${this.session} harness=${this.provider || this._provider || ''} provider=${this._provName()} component=${this.component} .sn=${tx.st.signin} .waits=${tx.st.restart} ?busy=${busy} @bx-restart-cancel=${() => takeBackRestart(this)}></bx-agent-switch>` /* the sign-in line is a menu (D361) */
            : this.session && signinChip(tx.st.signin, this._provName()) ? html`<span class="signin-chip ${signinChip(tx.st.signin).tone}" data-tip=${signinChip(tx.st.signin, this._provName()).tip}>${signinChip(tx.st.signin).text}</span>` : nothing}
          ${this.session && !this.history ? html`<bx-agent-usage face="header" session=${this.session}></bx-agent-usage>` : nothing}
          ${this._followUp ? html`<span data-tip-title="" data-tip=${this._followUp.text}>your feedback goes in when the turn ends</span>` : nothing}
          ${this._error || this._statusDetail() ? html`<span class="err">${this._error || this._statusDetail()}</span>` : nothing}
          ${this._trustNeed(true) && !this._trustNeed() ? html`<button class="link trust-again" data-tip="xbin asks whether you trust this tile." @click=${() => this._setDeclined('')}>Use my sign-in here…</button>` : nothing}
          <span class=${this.tiles ? 'tail' : 'flat'}>${!lg && this._savable() ? html`<bx-agent-signin class="signins" view="button" harness=${this.provider || this._provider || ''} component=${this.component}
            @bx-signins-changed=${() => { this._providersP = this._loadProviders(); }}></bx-agent-signin>` : nothing}
          ${this._media.button()}${diagnoseButton(this) /* Diagnose context on this conversation, in plain sight (D355) */}</span>
        </div>
        ${this._trustNeed() ? this._trustCard(this._trustNeed()) : lg ? this._signin(lg) : this._signedNote ? html`<div class="status signed"><bx-icon name="ok"></bx-icon>${this._signedNote}</div>` : nothing}
        ${this.session || this.provider || this.history ? nothing : hiddenLine(splitHidden(this._providers || [], this._provider).hidden, (p) => this._picked('provider', p.id))}
        <bx-chat-composer .draft=${this._draft} .fit=${this} .commands=${this._commands()} .queue=${queue}
          .xbinCommands=${xbinOffer(this)} noun="session" agentName=${this._provName()} @bx-chat-command=${(e) => runXbin(this, e.detail)}
          .pickers=${this._pickers()} .unavailable=${this.session || this.provider ? [] : this._notOffered.map((p) => ({ id: p.id, name: p.name, reason: p.unavailable }))}
          ?disabled=${this.ended} ?busy=${busy} ?attach=${!this.ended && !this.history}
          placeholder=${this.ended ? 'the session has ended' : busy ? 'Add to the running turn (Enter); Ctrl+Enter stops it, then sends' : 'Message the agent (Enter to send, Shift+Enter for a newline)'}
          sendLabel=${this.session ? 'Send' : 'Start'}
          sendTitle=${!this.session ? 'start the agent, and send the message' : busy ? 'add it to the turn (Enter), or stop it first (Ctrl+Enter)' : 'send (Enter)'}
          stopTitle="stop the running turn; waiting messages come back here"
          @bx-chat-draft=${(e) => { this._draft = e.detail.text; this._syncDraft(); }}
          @bx-chat-send=${(e) => this._submit(e.detail.interrupt, e.detail.files, e.detail.sent)}
          @bx-chat-stop=${() => stop(this)}
          @bx-chat-take-back=${(e) => takeBack(this, e.detail.id)}
          @bx-chat-pick=${(e) => this._picked(e.detail.id, e.detail.value)}></bx-chat-composer>
      </div>`;
  }

  // The pickers over the message box (the composer draws them). Before a
  // session: the provider and the mode it starts in. With one: a select per
  // setting the agent advertised (model, effort, mode, …), live — changing
  // one calls set_config_option for the next turn.
  _pickers() {
    if (!this.session) {
      // a message pressed while the start is on its way: it waits for it (_submit)
      if (this._afterStart) return [{ id: 'starting', note: 'starting the agent: your message goes in then' }];
      if (this.provider) return [];
      const ps = this._providers || [];
      const prov = ps.find((p) => p.id === this._provider);
      return [
        { id: 'provider', title: 'provider', value: this._provider, options: ps.length ? splitHidden(ps, this._provider).shown.map((p) => ({ value: p.id, name: p.name })) : [{ value: '', name: 'loading…' }] },
        prov?.modes?.length ? { id: 'start-mode', title: 'mode', value: this._curMode(), options: prov.modes.map((m) => ({ value: m.id, name: `${m.name}${m.explicit ? ' (caution)' : ''}` })) } : null,
        // what its model calls would run on (D226; GET /agent/providers' llm) —
        // and, where both the person's own sign-in and the workspace's LLM
        // connector can serve, their saved choice between them (agent-prefs.js)
        this._credentials(prov),
        llmHint(prov) ? { id: 'llm', note: `${llmHint(prov)}${prov.llm.reason ? `: ${prov.llm.reason}` : ''}` } : null,
        savedHint(prov) ? { id: 'signin', note: savedHint(prov) } : null, // their saved sign-in, and whether it is used here (D230)
      ];
    }
    const opts = this._options().filter((o) => o.type === 'select' && Array.isArray(o.options) && o.options.length);
    // the agent exposes its permission mode EITHER as availableModes
    // (session/set_mode) OR as a config option (category "mode") — show one
    // picker, never both, or a "mode" agent renders the select twice
    const hasModeOpt = opts.some((o) => o.category === 'mode' || o.id === 'mode' || (o.name || '').toLowerCase() === 'mode');
    const modes = hasModeOpt ? [] : this._modes();
    if (!opts.length && !modes.length) {
      // eager-created and still starting: the config options (model, effort, …)
      // have not landed yet — say so rather than render an empty row
      const st = this._status();
      return !this.ended && (st === 'starting' || st === 'running') ? [{ id: 'starting', note: 'starting the agent…' }] : [];
    }
    return [
      modes.length ? { id: 'mode', label: 'mode', title: 'permission mode', value: this._curMode(),
        options: modes.map((m) => ({ value: m.id, name: `${m.name || m.id}${m.explicit ? ' (caution)' : ''}`, title: m.description || '' })) } : null,
      ...opts.map((o) => ({ id: o.id, label: o.name, title: o.description || o.name, value: o.currentValue,
        options: o.options.map((v) => ({ value: v.value, name: v.name || v.value, title: v.description || '' })) })),
    ];
  }

  // the picker for a harness's saved credentials choice; null where there is
  // nothing to choose (one of the two can't serve, a rule forces one, or
  // the server keeps no preferences for this caller)
  _credentials(prov) {
    const c = prov && agentPrefs().credentialsChoice(prov);
    return c ? { id: 'credentials', label: 'runs on', title: 'what a new session runs its model calls on (saved)', ...c } : null;
  }

  _picked(id, value) {
    if (id === 'credentials') { // saved, then the listing says what a session runs on now
      const prov = (this._providers || []).find((p) => p.id === this._provider);
      agentPrefs().rememberCredentials(prov, value).then(() => { this._providersP = this._loadProviders(); this.requestUpdate(); });
      this.requestUpdate();
      return;
    }
    if (id === 'provider') {
      this._provider = value;
      this._mode = (this._providers || []).find((x) => x.id === value)?.defaultMode || '';
      this._modePicked = false;
    } else if (id === 'start-mode') { this._mode = value; this._modePicked = true; } else this._setOption(id, value);
  }

  _sc() { return this.renderRoot?.querySelector('.scroll'); }

  // Test hook (the harness): the transcript as plain records, and the actions.
  testApi() { return agentTestApi(this); }
}

const PAGE = 30; // rows the window grows by: the initial tail, and each step up or down
const TRIM = 120; // a window longer than this (and 6 views past the view) is trimmed on that side
const UNLOAD = 3; // pages about this many views beyond the rendered rows are let go

customElements.define('bx-agent', BxAgent);
