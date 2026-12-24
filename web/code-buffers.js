/**
 * code-buffers.js — the open files of one tile's window (D286): what the
 * editor holds, read and changed through one object per tile, so the
 * assistant (and anything else in the shell) works on what the person sees
 * — their unsaved text included — and proposes changes the person accepts
 * in the editor. Light on purpose: no DOM, no CodeMirror (the editor,
 * code-editor.js, registers each open file here), so the window imports it
 * for its tabs' words and hack/code-buffers.test.mjs runs it under node.
 *
 *   buffersFor(component)                one per component per page
 *     .active()       {path, selection: {from, to, text}, cursor: {offset,
 *                     line, col}} of the file last focused, or null
 *     .open()         [{path, dirty, pending}]
 *     .read(path, {proposed})   Promise<{content, rev} | {absent} |
 *                     {binary} | {truncated}>: an open file's text, unsaved
 *                     edits included, else the file as the server has it;
 *                     proposed: with its pending proposal applied
 *     .propose(path, newContent, {label})   stage newContent as a pending
 *                     change of the file, shown in its editor (its tab
 *                     opens) as chunks to accept or reject; a second
 *                     proposal for a file replaces the first (which then
 *                     resolves {accepted, replaced: true}); resolves
 *                     {accepted: 'all' | 'some' | 'none'} once every chunk
 *                     is decided ({…, closed: true}: its tab closed, or the
 *                     editor let it go, before every chunk was). A path that
 *                     doesn't exist is a new file. Nothing of it is written
 *                     before it is accepted. The promise carries `staged`:
 *                     a promise that settles once the proposal is staged —
 *                     rejecting, with words a person (and a model) reads,
 *                     when the file can't take one: read-only for this
 *                     person, binary, too large, no window to show it in
 *                     (then the decision rejects too)
 *     .openFile(path) the file's tab, opened (or brought forward) in the
 *                     window; false when there is no window to ask
 *     .on('change', fn)   open files, their dirty state or pending
 *                     proposals changed (also: which one is focused);
 *                     returns the unsubscribe
 *   setInlineProvider(fn)  the editor's Ctrl/Cmd+K: fn({component, path,
 *                     before, selected, after, instruction, signal}) → an
 *                     async iterable of text pieces, the replacement for
 *                     the selection (or the text to insert); null removes
 *                     it, and without one the command is not offered
 *   inlineProvider()  the one registered, or null
 *
 * The editor's side (code-editor.js): attach(adapter) → detach, get(path),
 * focused(path), waiting(path). The window's side (frame-ide-view.js):
 * setOpener(fn(path)) opens a file's tab (false: it couldn't), hold(paths)
 * says which file tabs the window has — a file whose tab is gone and that no
 * view shows is written out and let go (adapter.release()), and a proposal
 * still waiting for a tab that closed resolves {accepted: 'none', closed}.
 *
 * An adapter: {path, views, text(), rev(), info() → {dirty, pending, note},
 * cursorInfo() → {selection, cursor}, propose(content, label) → Promise,
 * proposedText(), release()}.
 */
import { importedRefusal } from './import-model.js'; // an imported tile's words (D290): pure, as this module is

const ALL = new Map();
const MAX_BYTES = 512 * 1024; // what the editor opens and saves (PUT /code/file)
let provider = null;

/** buffersFor(component): the one registry of that component's open files on this page. */
export function buffersFor(component) {
  const c = String(component || '');
  let b = ALL.get(c);
  if (!b) { b = new Buffers(c); ALL.set(c, b); }
  return b;
}

/** setInlineProvider(fn): what the editor's inline edit (Ctrl/Cmd+K) asks; null: none. */
export function setInlineProvider(fn) {
  provider = typeof fn === 'function' ? fn : null;
  for (const b of ALL.values()) b.changed();
}
export const inlineProvider = () => provider;

const enc = encodeURIComponent;

export class Buffers {
  constructor(component, { fetch: f } = {}) {
    this.component = component;
    this._fetch = f || ((...a) => fetch(...a));
    this._bufs = new Map();     // path → adapter
    this._waiting = new Map();  // path → {content, label, resolve, reject}: proposals for files with no editor yet
    this._ls = new Set();
    this._held = null;          // the window's file tabs, once it said
    this._focus = '';
    this._opener = null;
  }

  // ---- what other code calls ----
  active() {
    const a = this._bufs.get(this._focus);
    return a ? { path: a.path, ...a.cursorInfo() } : null;
  }

  open() {
    const out = [...this._bufs.values()].map((a) => { const i = a.info(); return { path: a.path, dirty: !!i.dirty, pending: !!i.pending }; });
    for (const p of this._waiting.keys()) if (!this._bufs.has(p)) out.push({ path: p, dirty: false, pending: true });
    return out;
  }

  async read(path, { proposed = false } = {}) {
    const a = this._bufs.get(path);
    if (a) return { content: proposed ? a.proposedText() : a.text(), rev: a.rev() };
    const w = proposed ? this._waiting.get(path) : null;
    const r = await this._fetch(`/api/xbin/code/file?component=${enc(this.component)}&file=${enc(path)}`);
    if (r.status === 404) return w ? { content: w.content, rev: '' } : { absent: true };
    if (!r.ok) {
      let msg = '';
      try { msg = (await r.json()).error || ''; } catch { /* not JSON */ }
      throw new Error(msg || (r.status === 403 ? `no code access for ${this.component}` : `error ${r.status}`));
    }
    const d = await r.json();
    if (d.binary) return { binary: true, size: d.size };
    if (d.truncated) return { truncated: true, size: d.size };
    return { content: w ? w.content : String(d.content ?? ''), rev: typeof d.rev === 'string' ? d.rev : '' };
  }

  propose(path, content, { label = '' } = {}) {
    path = String(path || '').replace(/^\/+/, '');
    if (!path) return refused(new Error('propose: no path'));
    if (typeof content !== 'string') return refused(new Error('propose: the content is not text'));
    let decide;
    const p = new Promise((resolve, reject) => { decide = { resolve, reject }; });
    p.catch(() => {}); // a caller that only awaits `staged` leaves no rejection unheard
    p.staged = this._stage(path, content, label, decide);
    p.staged.catch((e) => decide.reject(e));
    return p;
  }

  // stage a proposal: in the open editor at once; for a file with no editor
  // yet, once the server says this person may change it, waiting for its tab
  async _stage(path, content, label, decide) {
    if (!this._opener) throw new Error(`no editor is open for ${this.component}`);
    if (!this._bufs.has(path)) await this._mayPropose(path);
    const a = this._bufs.get(path);
    if (a) {
      let d;
      try { d = Promise.resolve(a.propose(content, label)); } catch (e) { d = Promise.reject(e); }
      d.then(decide.resolve, decide.reject);
      this.openFile(path); // its tab comes forward, so the person sees what waits
      // the editor refuses at once (a read-only file) or takes it
      await Promise.race([d.then(() => {}), new Promise((r) => setTimeout(r, 0))]);
      return;
    }
    const old = this._waiting.get(path);
    if (old) old.resolve({ accepted: 'none', replaced: true });
    this._waiting.set(path, { content, label, resolve: decide.resolve, reject: decide.reject });
    this.changed();
    // its tab opens, and its editor takes the proposal when it does (attach)
    if (!this.openFile(path) && !this._bufs.has(path)) {
      const w = this._waiting.get(path);
      if (w && w.resolve === decide.resolve) this._waiting.delete(path);
      this.changed();
      throw new Error('the window has no room for another tab: close some, then ask again');
    }
  }

  // whether this person may change the file (it exists) or make it (it
  // doesn't): the server's writable, else why not in words
  async _mayPropose(path) {
    const q = `component=${enc(this.component)}`;
    const fail = (r, d) => new Error((d && d.error) || (r.status === 403 ? `no code access for ${this.component}` : `error ${r.status}`));
    let r = await this._fetch(`/api/xbin/code/file?${q}&file=${enc(path)}`, { cache: 'no-store' });
    if (r.status === 404) {
      r = await this._fetch(`/api/xbin/code/tree?${q}`, { cache: 'no-store' });
      const t = await r.json().catch(() => null);
      if (!r.ok || !t) throw fail(r, t); // nobody said it may be made: the save would be the first to tell
      if (t.writable === false) throw new Error(t.readonly === 'imported' ? importedRefusal(path, true) : `${path} can't be made: you may not change this tile's files (that needs terminal level on the tile)`);
      return;
    }
    let d = null;
    try { d = await r.json(); } catch { d = null; }
    if (!r.ok) throw fail(r, d);
    if (d?.binary) throw new Error(`${path} is a binary file: the editor can't change it`);
    if (d?.truncated) throw new Error(`${path} is over ${MAX_BYTES / 1024} KiB: the editor can't open it`);
    if (d?.writable === false) throw new Error(d.readonly === 'imported' ? importedRefusal(path) : `${path} is read-only for you: changing this tile's files needs terminal level on the tile`);
  }

  openFile(path) {
    if (!this._opener) return false;
    try { return this._opener(String(path || '').replace(/^\/+/, '')) !== false; } catch { return false; /* the window went */ }
  }

  on(ev, fn) {
    if (ev !== 'change' || typeof fn !== 'function') throw new Error(`buffers: no event ${ev}`);
    this._ls.add(fn);
    return () => this._ls.delete(fn);
  }

  // ---- the editor's side ----
  attach(adapter) {
    const path = adapter.path;
    this._bufs.set(path, adapter);
    const w = this._waiting.get(path);
    if (w) { this._waiting.delete(path); adapter.propose(w.content, w.label).then(w.resolve, w.reject); }
    this.changed();
    return () => {
      if (this._bufs.get(path) !== adapter) return;
      this._bufs.delete(path);
      if (this._focus === path) this._focus = '';
      this.changed();
    };
  }
  get(path) { return this._bufs.get(path) || null; }
  waiting(path) { return this._waiting.has(path); }
  focused(path) { if (this._focus !== path) { this._focus = path; this.changed(); } }

  // ---- the window's side ----
  setOpener(fn) { this._opener = typeof fn === 'function' ? fn : null; }
  hold(paths) {
    this._held = new Set(paths);
    for (const a of [...this._bufs.values()]) if (!a.views && !this._held.has(a.path)) a.release();
    // a proposal whose tab closed before its editor opened goes with it
    for (const [p, w] of [...this._waiting]) if (!this._held.has(p)) { this._waiting.delete(p); w.resolve({ accepted: 'none', closed: true }); this.changed(); }
  }
  held(path) { return !!this._held?.has(path); }

  changed() { for (const fn of [...this._ls]) { try { fn(); } catch { /* a listener's own trouble */ } } }
}

// a refused proposal: the decision and `staged` both reject
function refused(e) {
  const p = Promise.reject(e);
  p.catch(() => {});
  p.staged = Promise.reject(e);
  p.staged.catch(() => {});
  return p;
}
