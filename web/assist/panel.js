/**
 * assist/panel.js — <bx-assist component="apps/x">, the Assistant tab of the
 * tile window (D287): a coding assistant beside the editor that runs in the
 * browser and calls the workspace's LLM connector as the person, for this
 * tile. It reads the tile's files and PROPOSES changes, which the person
 * accepts or rejects in the editor; it runs no commands.
 *
 *   const el = document.createElement('bx-assist');
 *   el.component = 'apps/x';
 *   el.host = hostFor(buffersFor('apps/x'), 'apps/x');   // assist/host.js
 *   el.addContext({path, selection});                   // "Add to chat" (Ctrl/Cmd+L)
 *   el.newChat();
 *
 * `host` is the tools' (assist/tools.js): the editor's buffers, or a page's
 * own for a test. What it draws is the chat kit's (/docs/frontend-kit.md
 * §The chat kit): the transcript from assist/fold.js's blocks, tool calls
 * as cards of its own words, <bx-chat-composer> with Stop. Around it: the
 * model (GET /llm/v1/models; the workspace's default preselected), New chat,
 * the files it proposed changes to with what the person decided, the
 * parts added to the next message, and — when the connector can't serve —
 * why, in plain words, with what an admin changes. The conversation is kept
 * for the tab's life in sessionStorage per tile (assist/store.js).
 *
 * The conversation is the tile's for the page's life, not the element's:
 * the tab moved to another pane, or closed and opened again, shows it as it
 * is — a turn still running, the proposals still waiting in the editor and
 * what the person decided meanwhile (a closed tab's turn stops after 5 s).
 * New chat keeps the rows of the proposals still waiting. A person the
 * tree says may only read the tile is told so, and the assistant is offered
 * no edit tools (loop.js). An imported tile whose work tree was never
 * filled (D290: the tree says `readonly: "imported"`) says what its code
 * is — the source and the version — and offers Create an editable
 * deployment, which the tile window answers (`bx-import-editable`).
 *
 *   el.focus()                                          // the message box
 *
 * Events: 'bx-open-tab {ref: "f:<path>"}' (bubbles, composed) when a
 * proposed file's row is clicked and the host has no open(path).
 */
import { LitElement, html, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import { scrollCssText } from '/vendor/bx-scroll.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-md.js'; // the markdown highlighter up front: answers' code is coloured from their first paint
import { diffHTML, langFor } from '/vendor/bx-code.js';
import { rowsView, activityView, usageView } from '/vendor/chat/views.js';
import { useDiffHighlighter } from '/vendor/chat/cards.js';
import { chatCssText } from '/vendor/chat/css.js';
import '/vendor/chat/composer.js';
import { Assistant } from './loop.js';
import { connector, modelChoices, refusal } from './connector.js';
import { LLMError } from './stream.js';
import { AssistView, FILE_WORDS } from './fold.js';
import { load, save, drop, modelFor, rememberModel } from './store.js';
import { assistCss } from './panel-css.js';
import { readonlyParts, WORDS as IW } from '/vendor/import-model.js';
import { importRow } from '/vendor/import-store.js';

useDiffHighlighter(diffHTML, langFor); // the code panels' highlighter is here already: edits' diffs are coloured at once

const storage = (kind) => { try { return globalThis[kind] || null; } catch { return null; } };
const STATE_ICON = { pending: 'wait', all: 'ok', some: 'ok', none: 'xmark', failed: 'warning', lost: 'minus' };
const GONE_MS = 5000; // the tab gone from the page this long (closed, not moved): its turn stops
const lineOf = (text, at) => { let n = 1; for (let i = text.indexOf('\n'); i >= 0 && i < at; i = text.indexOf('\n', i + 1)) n++; return n; };

// words with "the LLM page" as a link to it
const linked = (words, link) => {
  const i = link ? words.indexOf('the LLM page') : -1;
  return i < 0 ? words : html`${words.slice(0, i)}<a href=${link} target="_blank" rel="noopener">the LLM page</a>${words.slice(i + 'the LLM page'.length)}`;
};

/**
 * A tile's conversation for the page's life. The tab's element comes and
 * goes — a move to another pane draws a new one, a closed tab drops it —
 * while the conversation, a turn still running and the proposals waiting in
 * the editor go on here, so the element that shows it next shows them as
 * they are (a proposal decided meanwhile included). sessionStorage keeps it
 * across a reload, where the editor's proposals go with the page.
 */
const LIVE = new Map(); // tile → Session

class Session {
  constructor(tile, host) {
    this.tile = tile;
    this.els = new Set();
    const kept = load(storage('sessionStorage'), tile);
    this.view = kept && kept.view ? AssistView.from(kept.view) : new AssistView();
    this.conn = connector({ tile });
    this.asst = new Assistant({ tile, host, chat: (body, o) => this.conn.chat(body, o), onEvent: (e) => this.event(e) });
    if (kept && kept.conv) this.asst.restore(kept.conv);
    this.asst.model = modelFor(tile, { session: storage('sessionStorage'), local: storage('localStorage') });
    this.models = null;   // modelChoices(): {options, value, windowOf}
    this.blocked = null;  // the connector can't serve: refusal() words; hard: nothing can be sent
    this.readOnly = false; // the person may only read the tile: the assistant explains, proposes nothing
    this.readonlyWhy = ''; // why, in the tree's word: "imported" (D290)
    this.imp = null;       // an imported tile's {spec, version} (its /components row)
    this.parts = [];      // added with "Add to chat": [{path, selection, lines}]
    this.draft = '';
    this.open = new Map(); // a fold's state: "<k>:<slot>" → open
    this.revs = new Map();
    this.loadModels();
  }

  paint() { for (const el of this.els) el._paint(); }

  async loadModels() {
    const conn = this.conn, want = this.asst.model, host = this.asst.host;
    const [st, ms, canEdit, why] = await Promise.all([conn.status(), conn.models(),
      host && typeof host.canEdit === 'function' ? host.canEdit().catch(() => true) : true,
      host && typeof host.readonlyWhy === 'function' ? host.readonlyWhy().catch(() => '') : '']);
    const s = st.ok ? st.data || {} : {};
    if (s.configured === false) this.blocked = { ...refusal(new LLMError('xbin_llm_not_configured', '')), hard: true };
    else if (s.enabled === false) this.blocked = { ...refusal(new LLMError('xbin_llm_disabled', '')), hard: true };
    else if (!ms.ok) this.blocked = refusal(ms.error); // a call may still be admitted for this tile: the box stays open
    this.readOnly = canEdit === false;
    this.readonlyWhy = this.readOnly ? why : '';
    if (this.readonlyWhy === 'imported') this.imp = await importRow(this.tile).catch(() => null);
    this.unlisted = !ms.ok; // the models' list was refused: read again once a call goes through
    this.models = modelChoices(ms.ok && ms.data && Array.isArray(ms.data.data) ? ms.data.data : [], want);
    this.pick(this.models.value, false);
  }

  pick(value, keep = true) {
    this.asst.model = value || '';
    const w = this.models ? this.models.windowOf(value) : 0;
    this.asst.window = w;
    this.view.window = w;
    if (this.view.usage) this.view.usage = { ...this.view.usage, size: w };
    if (keep) { rememberModel(storage('localStorage'), value); this.save(); }
    this.paint();
  }

  // the loop's events
  event(e) {
    if (e.type === 'proposal' && e.decided) {
      const { path, seq } = e;
      e.decided.then((r) => this.decided(path, seq, r), (err) => this.decided(path, seq, err instanceof Error ? err : new Error(String(err))));
    }
    // it answered: whatever said no has changed (and the models it may pick may have too)
    if (e.type === 'done' && !e.error) {
      if (this.blocked && !this.blocked.hard) this.blocked = null;
      if (this.unlisted) this.loadModels();
    }
    // refused as the box above the composer already says: the transcript says it now, once
    if (e.type === 'error' && this.blocked && !this.blocked.hard && e.words && e.words.text === this.blocked.text) this.blocked = { ...this.blocked, said: true };
    if (this.view.apply(e)) this.paint();
    if (e.type === 'tool-done' || e.type === 'done') this.save();
  }

  // a proposal decided in the editor: its row, in whichever view now holds it (New chat keeps the waiting ones)
  decided(path, seq, result) {
    if (this.view.decide(path, seq, result)) { this.save(); this.paint(); }
  }

  save() {
    clearTimeout(this.saveT);
    const { tile, asst, view } = this;
    this.saveT = setTimeout(() => save(storage('sessionStorage'), tile, { model: asst.model, conv: asst.snapshot(), view: view.toJSON() }), 300);
  }

  newChat() {
    this.asst.clear();
    const waiting = this.view.pending(); // still in the editor: their rows stay, and follow what the person decides there
    this.view = new AssistView();
    this.view.window = this.asst.window;
    this.view.files = waiting;
    this.parts = [];
    this.open.clear();
    clearTimeout(this.saveT);
    drop(storage('sessionStorage'), this.tile);
    if (waiting.length) this.save();
    this.paint();
  }
}

function sessionFor(tile, host) {
  let s = LIVE.get(tile);
  if (!s) { s = new Session(tile, host); LIVE.set(tile, s); } else if (host) s.asst.setHost(host);
  return s;
}

const EMPTY_VIEW = new AssistView();

export class BxAssist extends LitElement {
  static properties = {
    component: { type: String },
    host: { attribute: false },
    _tick: { state: true },
  };

  static styles = [unsafeCSS(scrollCssText), unsafeCSS(chatCssText), assistCss];

  constructor() {
    super();
    this.component = '';
    this.host = null;
    this._tick = 0;
    this._s = null;
    this._raf = 0;
    this._stick = true;
    this._ctx = this._makeCtx();
  }

  // the conversation's state, which the tile's session holds
  get _asst() { return this._s ? this._s.asst : null; }
  get _view() { return this._s ? this._s.view : EMPTY_VIEW; }
  get _models() { return this._s ? this._s.models : null; }
  get _blocked() { return this._s ? this._s.blocked : null; }
  get _parts() { return this._s ? this._s.parts : []; }
  set _parts(v) { if (this._s) { this._s.parts = v; this.requestUpdate(); } }
  get _draft() { return this._s ? this._s.draft : ''; }
  set _draft(v) { if (this._s) { this._s.draft = v; this.requestUpdate(); } }

  connectedCallback() {
    super.connectedCallback();
    clearTimeout(this._gone);
    if (this._s) this._s.els.add(this);
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    const s = this._s;
    if (!s) return;
    s.els.delete(this);
    // a move between panes shows the session again at once; a closed tab doesn't, and its turn stops
    this._gone = setTimeout(() => { if (!s.els.size) s.asst.stop(); }, GONE_MS);
  }

  willUpdate(ch) {
    if (ch.has('component') || ch.has('host')) this._setup();
    const sc = this.renderRoot && this.renderRoot.querySelector && this.renderRoot.querySelector('.scroll');
    this._stick = !sc || sc.scrollHeight - sc.scrollTop - sc.clientHeight < 24;
  }

  updated() {
    const sc = this.renderRoot.querySelector('.scroll');
    if (sc && this._stick) sc.scrollTop = sc.scrollHeight;
  }

  // the tile's conversation: the one this page holds, else the kept one, else a new one
  _setup() {
    if (!this.component) return;
    if (this._s && this._s.tile === this.component) { if (this.host) this._s.asst.setHost(this.host); return; }
    if (this._s) this._s.els.delete(this);
    this._s = sessionFor(this.component, this.host);
    if (this.isConnected) this._s.els.add(this);
  }

  _pick(value, keep = true) { if (this._s) this._s.pick(value, keep); }

  // draw again at the next frame (text streams in many small pieces)
  _paint() {
    if (this._raf) return;
    const go = () => { this._raf = 0; this._tick++; };
    this._raf = typeof requestAnimationFrame === 'function' ? requestAnimationFrame(go) : setTimeout(go, 16);
  }

  // ---- what the person does ------------------------------------------------------------------

  async _send({ text, sent }) {
    if (!this._asst || this._asst.running || (this._blocked && this._blocked.hard)) return;
    if (!String(text || '').trim() && !this._parts.length) return;
    const attached = this._parts;
    this._parts = [];
    this._draft = '';
    if (sent) sent();
    await this._asst.send(String(text || '').trim() || 'Look at the part I added.', { attached });
    this._paint();
  }

  /** newChat(): the conversation starts again; proposals still waiting in the editor keep their rows. */
  newChat() { if (this._s) this._s.newChat(); }

  /** focus(): the message box takes the keyboard. */
  async focus() {
    await this.updateComplete;
    const c = this.renderRoot.querySelector('bx-chat-composer');
    if (c) c.focus(); else super.focus();
  }

  /**
   * addContext({path, selection: {from, to, text}}, {focus}): a part of a
   * file goes with the next message ("Add to chat"); at most four, the
   * newest kept; the message box takes the keyboard unless focus is false.
   */
  async addContext({ path = '', selection = null } = {}, { focus = true } = {}) {
    if (!path || !selection || !String(selection.text || '').trim()) return;
    let lines = '';
    try {
      const r = this.host && (await this.host.read(path, {}));
      if (r && typeof r.content === 'string' && Number.isFinite(selection.from)) {
        const a = lineOf(r.content, selection.from), b = lineOf(r.content, Math.max(selection.from, (Number(selection.to) || selection.from) - 1));
        lines = a === b ? `line ${a}` : `lines ${a}–${b}`;
      }
    } catch { lines = ''; }
    const same = (p) => p.path === path && p.selection.from === selection.from && p.selection.to === selection.to;
    this._parts = [...this._parts.filter((p) => !same(p)), { path, selection, lines }].slice(-4);
    if (focus) await this.focus();
  }

  _openFile(path) {
    if (this.host && typeof this.host.open === 'function' && this.host.open(path) !== false) return;
    this.dispatchEvent(new CustomEvent('bx-open-tab', { detail: { ref: 'f:' + path }, bubbles: true, composed: true }));
  }

  // what the chat kit's views ask of their host (blocks.js ChatCtx)
  _makeCtx() {
    const self = this;
    const opens = () => (self._s ? self._s.open : new Map()), revs = () => (self._s ? self._s.revs : new Map());
    const bumpRev = (b) => revs().set(b.k, (revs().get(b.k) || 0) + 1);
    return {
      get running() { return !!(self._asst && self._asst.running); },
      ended: false,
      agentName: 'Assistant',
      role: 'owner',
      isOpen: (b, slot, dflt) => { const v = opens().get(`${b.k}:${slot}`); return v == null ? !!dflt : v; },
      setOpen: (b, slot, open) => { opens().set(`${b.k}:${slot}`, !!open); bumpRev(b); self._paint(); },
      rev: (b) => revs().get(b.k) || 0,
      copy: (text) => (globalThis.navigator && navigator.clipboard ? navigator.clipboard.writeText(text) : undefined),
      copyMessage: (b) => (globalThis.navigator && navigator.clipboard ? navigator.clipboard.writeText(b.text || '').catch(() => {}) : undefined),
      rowAttrs: (b) => (b.kind === 'tool' ? { 'data-tool': b.rec.name, 'data-state': b.state } : b.kind === 'notice' && b.code ? { 'data-code': b.code } : null),
      repaint: () => self._paint(),
    };
  }

  // ---- render --------------------------------------------------------------------------------

  render() {
    const v = this._view, running = !!(this._asst && this._asst.running), m = this._models;
    const hard = !!(this._blocked && this._blocked.hard);
    return html`
      <div class="bar">
        <label title="the model the assistant asks (Default: the workspace’s, as an admin sets it)"><span>Model</span>
          ${m ? html`<select data-model ?disabled=${running || hard} @change=${(e) => this._pick(e.target.value)}>
            ${m.options.length ? m.options.map((o) => html`<option value=${o.value} ?selected=${o.value === this._asst.model}>${o.name}</option>`)
              : html`<option value="" selected>Default</option>`}</select>` : html`<span class="bxc-muted">loading…</span>`}
        </label>
        <button class="quiet" data-new title="start a new conversation" ?disabled=${!v.blocks.length && !this._parts.length} @click=${() => this.newChat()}><bx-icon name="plus"></bx-icon>New chat</button>
      </div>
      <div class="scroll">
        ${v.blocks.length ? rowsView(v.blocks, this._ctx) : this._empty()}
        ${activityView(v.blocks, this._ctx)}
      </div>
      <div class="foot">
        ${this._files()}
        ${this._blockedView()}
        ${this._s && this._s.readOnly && !this._blocked ? html`<div class="ro" data-readonly><bx-icon name="lock"></bx-icon><span>${this._s.readonlyWhy === 'imported'
          ? 'This tile’s code lives in its repository, so the assistant explains changes and proposes none.'
          : 'You can read this tile’s files but not change them, so the assistant explains changes and proposes none.'}</span></div>` : nothing}
        ${this._partsView()}
        <bx-chat-composer .draft=${this._draft} .fit=${this} ?busy=${running} ?sending=${running} ?disabled=${hard}
          placeholder=${running ? 'The assistant is answering' : 'Ask about this tile’s code, or for a change'} label="Message the assistant"
          sendTitle="send (Enter)" stopTitle="stop the assistant"
          @bx-chat-draft=${(e) => { this._draft = e.detail.text; }}
          @bx-chat-send=${(e) => this._send(e.detail)}
          @bx-chat-stop=${() => this._asst && this._asst.stop()}></bx-chat-composer>
        ${v.usage ? html`<div class="status">${usageView(v.usage)}</div>` : nothing}
      </div>`;
  }

  _empty() {
    const mac = /Mac|iPhone|iPad/.test((globalThis.navigator && navigator.platform) || '');
    if (this._s && this._s.readOnly && this._s.readonlyWhy === 'imported') {
      const words = readonlyParts(this._s.imp).map((p) => (typeof p === 'string' ? p : html`<code>${p.mono}</code>`));
      return html`<div class="empty" data-readonly="imported"><div class="lead">Ask about this tile’s code.</div>
        <div>${words}</div>
        <div>The assistant reads the files and explains them. To change them, make an editable deployment: a copy you change and run beside main.</div>
        <div><button class="quiet edit" data-act="editable" @click=${() => this.dispatchEvent(new CustomEvent('bx-import-editable', { bubbles: true, composed: true, detail: { component: this.component } }))}>${IW.editable}</button></div></div>`;
    }
    if (this._s && this._s.readOnly) {
      return html`<div class="empty"><div class="lead">Ask about this tile’s code.</div>
        <div>The assistant reads the tile’s files and explains them.</div></div>`;
    }
    return html`<div class="empty">
      <div class="lead">Ask about this tile’s code, or ask for a change.</div>
      <div>The assistant reads the tile’s files. Its changes come to the editor as proposals: you accept or reject them there.</div>
      <div>To change code in place, select it in the editor and press <kbd>${mac ? 'Cmd+K' : 'Ctrl+K'}</kbd>.</div>
    </div>`;
  }

  _files() {
    const fs = this._view.files;
    if (!fs.length) return nothing;
    return html`<div class="sec">Proposed changes</div>
      <div class="files" role="list">${fs.map((f) => html`<button class="file" role="listitem" data-file=${f.path} data-state=${f.state}
          title=${f.note || `open ${f.path} in the editor`} @click=${() => this._openFile(f.path)}>
        <bx-icon name=${f.created ? 'plus' : 'file'}></bx-icon><span class="p">${f.path}</span>
        <span class="n"><span class="a">+${f.add}</span> <span class="d">−${f.del}</span></span>
        <span class="st ${f.state}"><bx-icon name=${STATE_ICON[f.state] || 'minus'}></bx-icon>${FILE_WORDS[f.state] || f.state}</span>
      </button>`)}</div>`;
  }

  _blockedView() {
    const b = this._blocked;
    if (!b || b.said) return nothing;
    return html`<div class="blocked" role="alert" data-blocked=${b.code || ''}><bx-icon name="warning"></bx-icon><span>${b.text}</span>
      ${b.admin ? html`<span class="admin">${linked(b.admin, b.link)}</span>` : nothing}</div>`;
  }

  _partsView() {
    if (!this._parts.length) return nothing;
    return html`<div class="parts" aria-label="parts that go with the next message">${this._parts.map((p, i) => html`<span class="part" title=${String(p.selection.text || '').slice(0, 400)}>
      <span>${p.path}${p.lines ? ` ${p.lines}` : ''}</span>
      <button title="leave this part out" aria-label="leave this part out" @click=${() => { this._parts = this._parts.filter((_, k) => k !== i); }}><bx-icon name="xmark"></bx-icon></button>
    </span>`)}</div>`;
  }
}

if (!customElements.get('bx-assist')) customElements.define('bx-assist', BxAssist);
