/**
 * code-editor.js — one file of a tile window, open in the editor (D286).
 * A FileBuffer holds the file's editor state (its text, undo history,
 * selection, pending changes) for as long as its tab is in the window, and
 * <bx-code-view> (code-view.js) shows it in a CodeMirror view while the tab
 * is the one in view — so switching tabs keeps unsaved text, undo and a
 * proposal. It is the adapter code-buffers.js lists for the assistant.
 *
 * What it does with the server (docs/protocol/code.md):
 *   - reads GET /code/file (`rev`, `writable`); a person with terminal level
 *     on the tile may write, anyone else reads (the view is read-only);
 *   - writes PUT /code/file {content, base} through code-save.js — about a
 *     second after the last keystroke, at once on blur, a tab switch,
 *     closing and Ctrl/Cmd+S; never two at once; a refused write (409
 *     changed) shows both texts with Keep mine and Take theirs, never
 *     overwriting either silently. A person's pref (`editor` {autosave}) turns
 *     autosave off; then Ctrl/Cmd+S writes;
 *   - follows the file: the tile's save events (code-shared.js savedEvent)
 *     and, while the tab is visible, a conditional re-read (If-None-Match:
 *     the rev) every few seconds — live reload paused sends no events. A
 *     clean buffer takes the disk's text as the smallest edit, so the
 *     cursor and scroll stay where they can; an edited one is left alone
 *     (its write will meet the conflict);
 *   - reads HEAD (GET /code/file …&at=head) for the gutter of changed lines
 *     (code-cm.js), again after a write and when the tab gets the focus.
 * A save is a save as any other: live reload does what it does for one.
 */
import { EditorState, Annotation, Transaction, Compartment, Prec } from '/vendor/cm/state.js';
import { EditorView, keymap } from '/vendor/cm/view.js';
import { setup, cmLanguage, guessIndent, changesGutter, setHead, headField, peekAt } from '/vendor/code-cm.js';
import { pendingExt, stage, restream, decide, chunksOf, openPrompt, promptBusy, closePrompt, promptOf, newChunkId, acceptChunk, rejectChunk, acceptAll, rejectAll } from '/vendor/code-pending.js';
import { SaveMachine, saveWords, tabNote } from '/vendor/code-save.js';
import { lineEdits, patchOf, lineSep, lineMarks } from '/vendor/code-lines.js';
import { buffersFor, inlineProvider } from '/vendor/code-buffers.js';
import { onEvent } from '/vendor/events-socket.js';
import { savedEvent } from '/vendor/code-shared.js';
import { importedRefusal } from '/vendor/import-model.js';

const POLL_MS = 4000;          // the visible tab's conditional re-read
const KEEPALIVE_MAX = 60000;   // a write's body small enough to outlive the page (the browser's 64 KiB)
const fromDisk = Annotation.define(); // a change that is the disk's text, not the person's
const enc = encodeURIComponent;
const MOD = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent || '') ? 'Cmd' : 'Ctrl';

// ---- the person's editor pref: {autosave} under GET/PUT /api/xbin/prefs/editor ----
let prefs = { autosave: true };
let prefsLoad = null;
const prefLs = new Set();
/** editorPrefs(): the person's pref, read once a page. */
export function editorPrefs() {
  prefsLoad ??= fetch('/api/xbin/prefs/editor').then((r) => (r.ok ? r.json() : null)).then((v) => {
    if (v && typeof v === 'object') prefs = { ...prefs, autosave: v.autosave !== false };
    for (const fn of prefLs) fn(prefs);
    return prefs;
  }).catch(() => prefs);
  return prefsLoad;
}
export const autosaveOn = () => prefs.autosave;
/** setAutosave(on): the person turns autosave on or off, for every file, saved for them. */
export function setAutosave(on) {
  prefs = { ...prefs, autosave: !!on };
  for (const fn of prefLs) fn(prefs);
  return fetch('/api/xbin/prefs/editor', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(prefs) }).catch(() => {});
}

// GET /code/file as the signed-in person → {status, data, etag?}
async function getFile(component, path, { rev, head } = {}) {
  const url = `/api/xbin/code/file?component=${enc(component)}&file=${enc(path)}${head ? '&at=head' : ''}`;
  try {
    const r = await fetch(url, { headers: rev ? { 'If-None-Match': `"${rev}"` } : {}, cache: 'no-store' });
    if (r.status === 304) return { status: 304 };
    let data = null;
    try { data = await r.json(); } catch { /* no body */ }
    return { status: r.status, data };
  } catch (e) { return { status: 0, error: String(e?.message || e) }; }
}

// a refused write in words (docs/protocol/code.md: the refusal words)
function saveError(status, msg, refusal) {
  if (status === 413 || refusal === 'size') return 'the file is over 512 KiB';
  if (refusal === 'binary') return 'the text has a NUL character';
  if (refusal === 'notfile') return 'it is no longer a plain file';
  if (status === 403) return msg || 'you may not change this tile\'s files';
  if (status === 0) return 'no connection';
  return msg || `error ${status}`;
}

const opening = new Map(); // component\npath → Promise<FileBuffer>: one buffer a file, whoever opens it first

export class FileBuffer {
  /**
   * FileBuffer.open(component, path, file): the file's buffer — the one
   * already open, or a new one from `file` (GET /code/file's answer; for a
   * file still to be created, {content: '', rev: '', writable: true, create: true}).
   */
  static open(component, path, file) {
    const reg = buffersFor(component);
    const had = reg.get(path);
    if (had instanceof FileBuffer && !had.dead) return Promise.resolve(had);
    const k = `${component}\n${path}`;
    if (!opening.has(k)) {
      if (!file) return Promise.resolve(null); // let go meanwhile: the caller reads the file again
      const p = (async () => {
        const b = new FileBuffer(component, path, reg);
        await b._init(file);
        b._detach = reg.attach(b);
        return b;
      })();
      opening.set(k, p);
      p.finally(() => opening.delete(k));
    }
    return opening.get(k);
  }

  constructor(component, path, reg) {
    this.component = component;
    this.path = path;
    this.reg = reg;
    this.views = 0;
    this.view = null;
    this.dead = false;
    this.gone = false;      // the file left the work tree while the buffer held nothing of the person's
    this.conflict = null;   // {theirs, rev, absent, patch} once a write met a newer file
    this.stale = '';        // the disk's rev, when it changed under unsaved edits
    this._ls = new Set();
    this._proposal = null;  // {resolve, ids, total, accepted}
    this._saves = 0;
    this._headAt = 0;
    this._info = '';
    this._ro = new Compartment();
  }

  async _init(file) {
    const text = String(file.content ?? '');
    this.writable = file.writable === true;
    this.readonly = typeof file.readonly === 'string' ? file.readonly : ''; // why not, in a word: "imported" (D290)
    this.created = !!file.create; // nothing on disk yet: the first write creates it (base '')
    this.sep = lineSep(text);
    await editorPrefs();
    const lang = await cmLanguage(this.path);
    this.state = EditorState.create({ doc: text, extensions: this._extensions(lang, text) });
    this.machine = new SaveMachine({
      put: (t, base) => this._put(t, base), text: () => this.state.doc.toString(),
      base: this.created ? '' : (typeof file.rev === 'string' ? file.rev : null), autosave: prefs.autosave,
      onChange: () => this._machineChanged(),
    });
    this._prefOff = (() => { const fn = (p) => this.machine?.setAutosave(p.autosave); prefLs.add(fn); return () => prefLs.delete(fn); })();
    let t = 0;
    this._evOff = onEvent((e) => {
      if (!savedEvent(e, this.component)) return;
      clearTimeout(t);
      t = setTimeout(() => { this.refresh(); this.readHead(); }, 250);
    });
    this._onVis = () => { if (document.visibilityState === 'visible' && this.view) { this.refresh(); this.readHead(); } };
    document.addEventListener('visibilitychange', this._onVis);
    this._onHide = () => this._lastWrite();
    window.addEventListener('pagehide', this._onHide);
    // the page goes: a small file's write is a keepalive request, which
    // outlives the page; ask the person to stay only when one can't be
    this._onUnload = (e) => {
      const m = this.machine;
      if (!this.writable || !(m.dirty || m.state === 'conflict')) return;
      if (m.state !== 'conflict') this.flush();
      if (m.state === 'conflict' || m.state === 'error' || this._big()) { e.preventDefault(); e.returnValue = ''; }
    };
    window.addEventListener('beforeunload', this._onUnload);
    if (!this.created) this.readHead(); else this._dispatch({ effects: setHead.of({ text: '', absent: true }) });
  }

  _extensions(lang, text) {
    return [
      EditorState.lineSeparator.of(this.sep),
      this._ro.of(EditorState.readOnly.of(!this.writable)),
      setup({ readOnly: false, others: () => this._others(), indent: guessIndent(text) }),
      lang || [],
      changesGutter(),
      pendingExt({ submit: (text2, range) => this._runInline(text2, range), stop: () => this._inlineAbort?.abort() }),
      Prec.high(keymap.of([
        { key: 'Mod-s', run: () => { this.flush(); return true; } },
        { key: 'Mod-k', run: () => this.inline() },
        { key: 'Mod-l', run: (view) => this.assist(view.dom) },
      ])),
      EditorView.updateListener.of((u) => this._onUpdate(u)),
      EditorView.domEventHandlers({
        focus: () => { this.reg.focused(this.path); if (Date.now() - this._headAt > 3000) this.readHead(); },
        blur: () => { if (prefs.autosave) this.flush(); },
      }),
      EditorView.contentAttributes.of({ 'aria-label': this.path }),
    ];
  }

  // ---- the state, with or without a view ----
  _dispatch(spec) {
    if (this.view) { this.view.dispatch(spec); return; }
    const tr = this.state.update(spec);
    this.state = tr.state;
    this._onTr(tr);
  }
  _onUpdate(u) { this.state = u.state; for (const tr of u.transactions) this._onTr(tr); }
  _onTr(tr) {
    if (tr.docChanged && !tr.annotation(fromDisk) && this.writable) this.machine?.edited();
    if (this._proposal) {
      for (const e of tr.effects) {
        if (!e.is(decide) || !this._proposal.ids.has(e.value.id)) continue;
        this._proposal.ids.delete(e.value.id);
        if (e.value.accepted) this._proposal.accepted++;
      }
      if (!this._proposal.ids.size) { const p = this._proposal; this._proposal = null; p.resolve({ accepted: verdict(p) }); }
    }
    if (tr.docChanged || tr.effects.length) this._changed();
  }

  // ---- the adapter code-buffers.js lists ----
  text() { return this.state.doc.toString(); }
  rev() { return this.machine?.base ?? ''; }
  info() {
    const m = this.machine, pending = chunksOf(this.state).length > 0;
    return { dirty: !!m && (m.dirty || ['dirty', 'saving', 'error', 'conflict'].includes(m.state)), pending, note: tabNote(m) || (pending ? 'proposed' : '') };
  }
  cursorInfo() {
    const s = this.state, r = s.selection.main, line = s.doc.lineAt(r.head);
    return { selection: { from: r.from, to: r.to, text: s.sliceDoc(r.from, r.to) }, cursor: { offset: r.head, line: line.number, col: r.head - line.from + 1 } };
  }
  propose(content, label = '') {
    if (!this.writable) return Promise.reject(new Error(this.readonly === 'imported' ? importedRefusal(this.path) : `${this.path} is read-only for you: changing this tile's files needs terminal level on the tile`));
    const target = String(content).split(/\r?\n/);
    const es = lineEdits(this.state.doc.toJSON(), target, this.sep, 1);
    const prev = this._proposal;
    this._proposal = null;
    if (prev) prev.resolve({ accepted: verdict(prev), replaced: true });
    const chunks = es.map((e) => ({ id: newChunkId(), from: e.from, to: e.to, insert: e.insert, kind: e.kind }));
    if (!chunks.length) { this._dispatch({ effects: stage.of({ group: 'p', label, chunks: [] }) }); return Promise.resolve({ accepted: 'all', unchanged: true }); }
    const p = new Promise((resolve) => { this._proposal = { resolve, ids: new Set(chunks.map((c) => c.id)), total: chunks.length, accepted: 0 }; });
    this._dispatch({ effects: stage.of({ group: 'p', label, chunks }) });
    return p;
  }
  proposedText() {
    const cs = chunksOf(this.state, 'p');
    return cs.length ? this.state.update({ changes: cs.map((c) => ({ from: c.from, to: c.to, insert: c.insert })) }).newDoc.toString() : this.text();
  }
  release() {
    if (this.dead) return;
    // a file with text not on disk (a conflict, a write that keeps failing)
    // is kept: its tab opens on it again, nothing lost while the page lives
    const done = () => { if (!this.views && !this.reg.held(this.path) && !this.machine?.dirty && this.machine?.state !== 'conflict') this._dispose(); };
    if (this.machine?.dirty && this.machine.state !== 'conflict') this.machine.flush().then(done); else done();
  }

  // ---- what the element shows ----
  onChange(fn) { this._ls.add(fn); return () => this._ls.delete(fn); }
  _changed() {
    for (const fn of [...this._ls]) { try { fn(); } catch { /* the element's own trouble */ } }
    const i = JSON.stringify(this.info());
    if (i !== this._info) { this._info = i; this.reg.changed(); }
  }
  /** words(): the head's word for the file — its save, or read-only. */
  words() {
    if (!this.writable) return { text: 'read-only', tone: '' };
    if (this.stale && this.machine.state !== 'conflict') return { text: 'Changed on disk too', tone: 'warn' };
    return saveWords(this.machine, { mod: MOD });
  }
  get autosave() { return prefs.autosave; }
  flush() { return this.machine && this.writable ? this.machine.flush() : Promise.resolve('clean'); }

  /** attachView(parent, root): show the buffer in a view under parent (root: its shadow root). */
  attachView(parent, root) {
    if (this.view) { this._saveView(); this.views = Math.max(0, this.views - 1); } // one view at a time: the newest
    this.views++;
    const view = new EditorView({ state: this.state, parent, root });
    this.view = view;
    const sc = this._scroll;
    if (sc) requestAnimationFrame(() => { if (this.view === view) { view.scrollDOM.scrollTop = sc.top; view.scrollDOM.scrollLeft = sc.left; } });
    this._poll = setInterval(() => { if (document.visibilityState === 'visible') this.refresh(); }, POLL_MS);
    this.refresh();
    if (Date.now() - this._headAt > 3000) this.readHead();
    this.reg.focused(this.path);
    return view;
  }
  detachView(view) {
    if (this.view !== view) return; // a view another attach replaced: destroyed and counted then
    this._saveView();
    this.views = Math.max(0, this.views - 1);
    // a tab switch writes when autosave is on; closing the tab always does
    // (release): with autosave off, nothing typed is lost either
    if (prefs.autosave) this.flush();
    if (!this.views && !this.reg.held(this.path)) this.release();
  }
  _saveView() {
    const v = this.view;
    this._scroll = { top: v.scrollDOM.scrollTop, left: v.scrollDOM.scrollLeft };
    this.state = v.state;
    v.destroy();
    this.view = null;
    clearInterval(this._poll);
  }

  // ---- writes ----
  async _put(text, base) {
    const body = JSON.stringify({ content: text, base: base ?? '' });
    let r;
    try {
      r = await fetch(`/api/xbin/code/file?component=${enc(this.component)}&file=${enc(this.path)}`, {
        method: 'PUT', headers: { 'Content-Type': 'application/json' }, body, keepalive: new Blob([body]).size < KEEPALIVE_MAX,
      });
    } catch { return { error: 'no connection', retry: true }; }
    let d = {};
    try { d = await r.json(); } catch { /* no body */ }
    if (r.ok && typeof d.rev === 'string') { this._saves++; this.created = false; this.stale = ''; return { rev: d.rev }; }
    if (r.status === 409 && (d.refusal === 'changed' || d.refusal === 'exists')) return { conflict: d.refusal, rev: typeof d.rev === 'string' ? d.rev : '' };
    return { error: saveError(r.status, d.error, d.refusal), retry: r.status >= 500 || r.status === 429 || r.status === 408 };
  }
  _machineChanged() {
    const m = this.machine;
    if (m.state === 'saved' && this._lastState !== 'saved') this.readHead();
    if (m.state === 'conflict' && !this.conflict && !this._conflictLoading) this._loadConflict();
    this._lastState = m.state;
    this._changed();
  }
  // the page goes: the last write, as a keepalive request, when one is due and none is out
  _lastWrite() {
    const m = this.machine;
    if (!m || !this.writable || !m.dirty || m.state === 'saving' || m.state === 'conflict') return;
    if (this._big()) return; // beforeunload asked the person to stay
    m.flush(); // its request is a keepalive one
  }
  _big() { return new Blob([this.text()]).size >= KEEPALIVE_MAX - 512; }

  // ---- the conflict ----
  async _loadConflict() {
    this._conflictLoading = true;
    const r = await getFile(this.component, this.path);
    this._conflictLoading = false;
    if (this.dead || this.machine.state !== 'conflict') return;
    const absent = r.status === 404;
    const theirs = absent ? '' : String(r.data?.content ?? '');
    const rev = absent ? '' : (r.data?.rev ?? this.machine.conflict?.rev ?? '');
    const mine = this.text();
    if (!absent && theirs === mine) { this.machine.loaded(rev); return; } // the same text: nothing to choose
    this.conflict = { theirs, rev, absent, binary: !!(r.data?.binary || r.data?.truncated), patch: patchOf(this.path, theirs, mine, this.sep) };
    this._changed();
  }
  /** keepMine(): write the person's text over the disk's. */
  keepMine() {
    const c = this.conflict;
    if (!c) return Promise.resolve();
    this.conflict = null;
    this.stale = '';
    if (c.absent) this.created = true;
    return this.machine.keepMine(c.absent ? '' : c.rev);
  }
  /** takeTheirs(): the disk's text in the editor (undo brings the person's back), nothing written. */
  takeTheirs() {
    const c = this.conflict;
    if (!c) return;
    this.conflict = null;
    this.stale = '';
    if (c.absent) { this.gone = true; this.machine.loaded(''); this._changed(); return; }
    this._takeText(c.theirs, { history: true });
    this.machine.loaded(c.rev);
    this.readHead();
  }

  // ---- following the disk ----
  _takeText(text, { history = false } = {}) {
    const lines = this.state.doc.toJSON();
    const to = text.split(this.sep);
    const changes = lineEdits(lines, to, this.sep, 1).map((e) => ({ from: e.from, to: e.to, insert: e.insert }));
    if (changes.length) this._dispatch({ changes, annotations: [fromDisk.of(true), ...(history ? [] : [Transaction.addToHistory.of(false)])] });
  }
  /** refresh(): read the file again if it changed (If-None-Match), and take it when nothing of the person's is unsaved. */
  async refresh() {
    if (this.dead) return;
    if (this._refreshing) { this._refreshAgain = true; return; }
    this._refreshing = true;
    try {
      for (;;) {
        this._refreshAgain = false;
        const m = this.machine, v0 = m.version, s0 = this._saves;
        const rev = this.stale || m.base;
        const r = await getFile(this.component, this.path, { rev: rev || undefined });
        if (this.dead) return;
        if (m.version !== v0 || this._saves !== s0 || m.state === 'saving') { if (!this._refreshAgain) break; continue; }
        this._fromDisk(r);
        if (!this._refreshAgain) break;
      }
    } finally { this._refreshing = false; }
  }
  _fromDisk(r) {
    const m = this.machine;
    if (r.status === 304 || r.status === 0 || r.status >= 500) return;
    const clean = !m.dirty && m.state !== 'conflict' && m.state !== 'error';
    if (r.status === 404) {
      if (this.created) return; // not written yet: of course it isn't there
      if (clean) { this.gone = true; this._changed(); }
      return;
    }
    const d = r.data;
    if (!d || r.status !== 200) return;
    if (d.binary || d.truncated) { if (clean) { this.gone = true; this._changed(); } return; }
    if (typeof d.writable === 'boolean' && d.writable !== this.writable) this._setWritable(d.writable);
    if ((typeof d.readonly === 'string' ? d.readonly : '') !== this.readonly) { this.readonly = typeof d.readonly === 'string' ? d.readonly : ''; this._changed(); }
    if (this.gone) { this.gone = false; this._changed(); }
    const text = String(d.content ?? ''), rev = typeof d.rev === 'string' ? d.rev : '';
    if (text === this.text()) { m.loaded(rev); this.stale = ''; return; }
    if (clean) {
      this.stale = '';
      if (lineSep(text) !== this.sep) { this._rebuild(text).then(() => m.loaded(rev)); return; }
      this._takeText(text);
      m.loaded(rev);
      return;
    }
    if (rev && rev !== m.base && this.stale !== rev) { this.stale = rev; this._changed(); }
  }
  /** recheck(): read the file whole again — what may be done to it changed (an imported tile's folder was filled, D292), its bytes perhaps not. */
  async recheck() {
    if (this.dead) return;
    const r = await getFile(this.component, this.path);
    if (!this.dead) this._fromDisk(r);
  }
  _setWritable(on) {
    this.writable = on;
    this._dispatch({ effects: this._ro.reconfigure(EditorState.readOnly.of(!on)) });
    this._changed();
  }
  // a file whose line ends changed under a clean buffer: a fresh state in the new ends
  async _rebuild(text) {
    this.sep = lineSep(text);
    if (this._proposal) { const p = this._proposal; this._proposal = null; p.resolve({ accepted: verdict(p), closed: true }); }
    const lang = await cmLanguage(this.path);
    const head = this.state.field(headField, false);
    this.state = EditorState.create({ doc: text, extensions: this._extensions(lang, text) });
    if (this.view) this.view.setState(this.state);
    if (head?.head != null) this._dispatch({ effects: setHead.of({ text: head.head, absent: head.absent }) });
    this._changed();
  }

  /** readHead(): the file as committed, for the gutter (a repository without it: every line new; none: no marks). */
  async readHead() {
    if (this.dead || this._headBusy) return;
    this._headBusy = true;
    this._headAt = Date.now();
    try {
      const r = await getFile(this.component, this.path, { head: true });
      if (this.dead) return;
      const d = r.data;
      let head = { text: null };
      if (r.status === 200 && d && d.at === 'head') {
        if (d.absent) head = { text: '', absent: true };
        else if (!d.norepo && !d.binary && !d.truncated && typeof d.content === 'string') head = { text: d.content };
      } else if (r.status !== 200 && this.state.field(headField).head != null) return; // keep what it has
      const f = this.state.field(headField);
      if (f.head !== head.text || f.absent !== !!head.absent) this._dispatch({ effects: setHead.of(head) });
    } finally { this._headBusy = false; }
  }
  /** marks(): the gutter's marks now, [{line (1-based), kind}] (the test surface's). */
  marks() {
    const f = this.state.field(headField);
    return lineMarks(f.hunks, this.state.doc.lines).map((m) => ({ line: m.line + 1, kind: m.kind }));
  }
  peek(line) { return this.view ? peekAt(this.view, line - 1) : false; }

  // ---- the inline edit and the chat ----
  inlineOffered() { return !!inlineProvider() && this.writable; }
  /** inline(view): open the inline prompt at the selection (Ctrl/Cmd+K). */
  inline() {
    if (!this.inlineOffered() || !this.view) return false;
    const r = this.state.selection.main;
    this._dispatch({ effects: [rejectInline(this.state), openPrompt.of({ from: r.from, to: r.to })].flat() });
    // the next keystroke is the instruction's: the prompt has the focus now, not a frame later
    this.view.dom.querySelector('.cm-inline input')?.focus();
    return true;
  }
  async _runInline(instruction, { from, to }) {
    const provider = inlineProvider();
    if (!provider) return;
    this._inlineAbort?.abort();
    const ac = new AbortController();
    this._inlineAbort = ac;
    const s = this.state, id = newChunkId();
    const args = { component: this.component, path: this.path, before: s.sliceDoc(0, from), selected: s.sliceDoc(from, to), after: s.sliceDoc(to), instruction, signal: ac.signal };
    this._dispatch({ effects: [promptBusy.of(true), stage.of({ group: 'i', label: instruction, chunks: [{ id, from, to, insert: '', kind: 'inline', streaming: true }] })] });
    let acc = '', last = 0, error = '';
    const norm = (t) => t.replace(/\r?\n/g, this.sep);
    try {
      for await (const piece of provider(args)) {
        if (ac.signal.aborted) break;
        acc += String(piece ?? '');
        if (Date.now() - last > 40) { last = Date.now(); this._dispatch({ effects: restream.of({ id, insert: norm(acc) }) }); }
      }
    } catch (e) { if (!ac.signal.aborted) error = String(e?.message || e || 'failed'); }
    if (this._inlineAbort === ac) this._inlineAbort = null;
    if (this.dead || !chunksOf(this.state, 'i').some((c) => c.id === id)) return;
    if (ac.signal.aborted && !acc) { this._dispatch({ effects: [decide.of({ id, accepted: false }), closePrompt.of(null)] }); return; }
    this._dispatch({ effects: [restream.of({ id, insert: norm(acc), streaming: false, error: error || undefined }), closePrompt.of(null)] });
    this.view?.focus();
  }
  /** assist(): "add to chat" — the selection to whoever listens for bx-assist-open (the assistant). */
  assist(from = this.view?.dom) {
    const r = this.state.selection.main;
    (from || document).dispatchEvent(new CustomEvent('bx-assist-open', {
      bubbles: true, composed: true,
      detail: { component: this.component, path: this.path, selection: { from: r.from, to: r.to, text: this.state.sliceDoc(r.from, r.to) } },
    }));
    return true;
  }
  // the test surface's handles on the pending changes (frame-testapi.js)
  chunks(group) { return chunksOf(this.state, group).map((c) => ({ id: c.id, group: c.group, from: c.from, to: c.to, insert: c.insert, kind: c.kind, streaming: !!c.streaming, error: c.error || '' })); }
  accept(id) { return this.view ? acceptChunk(this.view, id) : false; }
  reject(id) { return this.view ? rejectChunk(this.view, id) : false; }
  acceptAll(group = 'p') { return this.view ? acceptAll(this.view, group) : false; }
  rejectAll(group = 'p') { return this.view ? rejectAll(this.view, group) : false; }
  prompt() { return promptOf(this.state); }

  // the other open files of the tile, for autocomplete
  _others() {
    const out = [];
    for (const o of this.reg.open()) { if (o.path === this.path) continue; const a = this.reg.get(o.path); if (a instanceof FileBuffer) out.push(a.state.doc); }
    return out;
  }

  _dispose() {
    if (this.dead) return;
    this.dead = true;
    this.machine?.dispose();
    this._evOff?.(); this._prefOff?.();
    document.removeEventListener('visibilitychange', this._onVis);
    window.removeEventListener('pagehide', this._onHide);
    window.removeEventListener('beforeunload', this._onUnload);
    clearInterval(this._poll);
    this._inlineAbort?.abort();
    if (this._proposal) { const p = this._proposal; this._proposal = null; p.resolve({ accepted: verdict(p), closed: true }); }
    this._detach?.();
    this._ls.clear();
  }
}

function verdict(p) { return p.accepted === 0 ? 'none' : p.accepted === p.total ? 'all' : 'some'; }
// a new inline prompt drops the last inline change still waiting
function rejectInline(state) { return chunksOf(state, 'i').map((c) => decide.of({ id: c.id, accepted: false })); }
