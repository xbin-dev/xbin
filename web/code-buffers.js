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
 *                     is decided. A path that doesn't exist is a new file.
 *                     Nothing of it is written before it is accepted.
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
 * setOpener(fn(path)) opens a file's tab, hold(paths) says which file tabs
 * the window has — a file whose tab is gone and that no view shows is
 * written out and let go (adapter.release()).
 *
 * An adapter: {path, views, text(), rev(), info() → {dirty, pending, note},
 * cursorInfo() → {selection, cursor}, propose(content, label) → Promise,
 * proposedText(), release()}.
 */

const ALL = new Map();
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
    if (!path) return Promise.reject(new Error('propose: no path'));
    if (typeof content !== 'string') return Promise.reject(new Error('propose: the content is not text'));
    const a = this._bufs.get(path);
    let p;
    if (a) p = a.propose(content, label);
    else {
      const old = this._waiting.get(path);
      if (old) old.resolve({ accepted: 'none', replaced: true });
      p = new Promise((resolve, reject) => this._waiting.set(path, { content, label, resolve, reject }));
      this.changed();
    }
    // its tab opens (or comes forward), so the person sees what waits
    try { this._opener?.(path); } catch { /* the window went */ }
    return p;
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
  }
  held(path) { return !!this._held?.has(path); }

  changed() { for (const fn of [...this._ls]) { try { fn(); } catch { /* a listener's own trouble */ } } }
}
