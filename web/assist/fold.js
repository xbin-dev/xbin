/**
 * assist/fold.js — the editor assistant's conversation as the chat kit
 * draws it (D287; /docs/frontend-kit.md §The chat kit): loop.js's events
 * folded into blocks (blocks.js), and the files it proposed changes to
 * with what the person decided.
 *
 *   const v = new AssistView();
 *   v.apply(event)            → true when something a view draws changed
 *   v.blocks                  the transcript: user, thought, assistant, tool (a tool of
 *                             its own: icon, label, outcome, the diff of an edit), notice
 *   v.files                   [{path, add, del, created, state, note, seq}] — state:
 *                             pending | all | some | none | failed | lost (the page was
 *                             reloaded before the person decided)
 *   v.decide(path, seq, res)  the person's decision on a proposal (the panel calls it
 *                             when the proposal's promise settles)
 *   v.usage                   the context in use, for the kit's badge: {used, size}
 *   v.toJSON() / AssistView.from(json)   what the page keeps (store.js)
 *
 * Pure: node's test runner loads it (hack/assist-loop.test.mjs).
 */
import { block, bump, newToolRecord, plain } from '../chat/blocks.js';
import { TOOL_WORDS } from './tools.js';

// a sentence as markdown text: the characters markdown would read as markup escaped
const mdEsc = (s) => String(s).replace(/[\\`*_[\]<>#|]/g, (c) => '\\' + c);

export const FILE_WORDS = Object.freeze({
  pending: 'Waiting for you',
  all: 'Accepted',
  some: 'Partly accepted',
  none: 'Rejected',
  failed: 'Not shown',
  lost: 'Not decided',
});

export class AssistView {
  constructor() {
    this.blocks = [];
    this.files = [];
    this.usage = null;
    this.window = 0;
    this.running = false;
  }

  _find(k) { return this.blocks.find((b) => b.k === k) || null; }
  _add(b) { this.blocks.push(b); return b; }

  // the thought still live in this turn's step stops being live (its time is known)
  _settle(turn, step) {
    const t = this._find(`th${turn}.${step}`);
    if (t && t.live) { t.live = false; t.ms = Math.max(0, Date.now() - (t.at || Date.now())); bump(t); }
  }

  _tool(key, name) {
    let b = this._find(`t${key}`);
    if (!b) {
      const w = TOOL_WORDS[name] || null;
      const rec = newToolRecord(key);
      rec.name = String(name || '');
      rec.kind = w ? w.kind : 'other';
      rec.label = w ? w.writing : String(name || 'a tool');
      b = this._add(block('tool', `t${key}`, { rec, state: 'writing', children: null, icon: w ? w.icon : 'wrench', sub: '', outcome: null, result: '', at: Date.now() }));
    }
    return b;
  }

  /** apply(e): one loop.js event; true when the picture changed. */
  apply(e) {
    if (!e || typeof e !== 'object') return false;
    const { turn = 0, step = 0 } = e;
    switch (e.type) {
      case 'turn': {
        this.running = true;
        const files = (e.attached || []).filter((a) => a && a.path).map((a) => ({ name: a.path, path: a.path, mime: 'text/plain', size: null, sizeText: a.lines || 'selection' }));
        this._add(block('user', `u${turn}`, { text: String(e.text ?? ''), ...(files.length ? { files } : {}), at: Date.now() }));
        return true;
      }
      case 'thinking': {
        const k = `th${turn}.${step}`;
        const t = this._find(k) || this._add(block('thought', k, { text: '', live: true, ms: 0, at: Date.now() }));
        t.text += e.delta || '';
        bump(t);
        return true;
      }
      case 'text': {
        this._settle(turn, step);
        const k = `a${turn}.${step}`;
        const a = this._find(k) || this._add(block('assistant', k, { text: '', at: Date.now() }));
        a.text += e.delta || '';
        bump(a);
        return true;
      }
      case 'call': {
        this._settle(turn, step);
        this._tool(e.key, e.name);
        return true;
      }
      case 'tool-start': {
        this._settle(turn, step);
        const b = this._tool(e.key, e.name);
        b.rec.label = e.label || b.rec.label;
        b.rec.status = 'in_progress';
        b.state = 'running';
        bump(b);
        return true;
      }
      case 'tool-done': {
        const r = e.result || {};
        const b = this._tool(e.key, e.name);
        const rec = b.rec;
        rec.label = r.label || rec.label;
        rec.kind = r.kind || rec.kind;
        rec.status = r.stopped ? 'cancelled' : r.ok ? 'completed' : 'failed';
        if (r.path) rec.locations = [{ path: r.path }];
        if (r.diff) rec.diffs = [{ ...r.diff }];
        b.state = r.stopped ? 'stopped' : r.ok ? 'done' : 'error';
        b.icon = r.icon || b.icon;
        b.outcome = r.ok && r.outcome ? r.outcome : null;
        b.result = r.ok ? r.summary || '' : String(r.summary || r.content || '');
        bump(b);
        return true;
      }
      case 'dropped': {
        for (const key of e.keys || []) {
          const b = this._find(`t${key}`);
          if (b && b.state === 'writing') { b.rec.status = 'cancelled'; b.state = 'stopped'; bump(b); }
        }
        return true;
      }
      case 'proposal': {
        const i = this.files.findIndex((f) => f.path === e.path);
        const row = { path: e.path, add: e.add || 0, del: e.del || 0, created: !!e.created, state: 'pending', note: '', seq: e.seq || 0 };
        if (i >= 0) this.files.splice(i, 1);
        this.files.unshift(row); // the latest first
        return true;
      }
      case 'notice':
        this._add(block('notice', `n${turn}.${step}.${this.blocks.length}`, { text: String(e.text || ''), icon: 'info' }));
        return true;
      case 'error': {
        const w = e.words || {};
        const said = w.text || String((e.error && e.error.message) || e.error || 'error');
        // what an admin changes, with the LLM page as a link where it is said (markdown: the kit's renderer opens it in a new tab)
        const admin = w.admin && w.link ? w.admin.replace(/the LLM page/, `[the LLM page](${w.link})`) : w.admin || '';
        this._add(block('notice', `e${turn}.${step}.${this.blocks.length}`, admin && w.link
          ? { text: `${mdEsc(said)}\n\n${admin}`, md: true, icon: 'warning', tone: 'bad', code: w.code || '' }
          : { text: [said, admin].filter(Boolean).join('\n'), icon: 'warning', tone: 'bad', code: w.code || '' }));
        return true;
      }
      case 'done': {
        this.running = false;
        for (const b of this.blocks) {
          if (b.kind === 'thought' && b.live) { b.live = false; bump(b); }
          if (b.kind === 'tool' && (b.state === 'writing' || b.state === 'running')) { b.state = 'stopped'; b.rec.status = 'cancelled'; bump(b); }
        }
        if (e.stopped) this._add(block('notice', `s${turn}`, { text: 'Stopped.', icon: 'stop' }));
        const last = e.usage && e.usage.last;
        if (last) this.usage = { used: (Number(last.prompt_tokens) || 0) + (Number(last.completion_tokens) || 0), size: this.window || 0 };
        return true;
      }
    }
    return false;
  }

  /**
   * decide(path, seq, result): the person's decision ({accepted} or an
   * Error: the editor dropped it); a newer proposal's row isn't touched. A
   * proposal a newer one replaced ({replaced}) leaves the row to the newer;
   * one whose tab closed before anything of it was taken ({closed}) is "Not
   * decided", as one the page lost.
   */
  decide(path, seq, result) {
    const f = this.files.find((x) => x.path === path);
    if (!f || (seq && f.seq && f.seq !== seq)) return false;
    if (result && result.replaced) return false;
    if (result instanceof Error) { f.state = 'failed'; f.note = result.message || ''; } else {
      const a = result && result.accepted;
      f.state = a === 'all' || a === 'some' || a === 'none' ? a : 'none';
      if (result && result.closed && f.state === 'none') { f.state = 'lost'; f.note = 'its tab closed before you decided'; }
    }
    return true;
  }

  /** pending(): the files whose proposal waits for the person. */
  pending() { return this.files.filter((f) => f.state === 'pending'); }

  toJSON() { return { blocks: plain(this.blocks), files: this.files.map((f) => ({ ...f })), usage: this.usage }; }

  /** from(json): a kept view — what was still running is stopped, a proposal still waiting is lost (the editor's went with the page). */
  static from(j) {
    const v = new AssistView();
    if (!j || typeof j !== 'object') return v;
    v.blocks = (Array.isArray(j.blocks) ? j.blocks : []).filter((b) => b && typeof b.k === 'string' && typeof b.kind === 'string').map((b) => {
      const c = { ...b, v: (Number(b.v) || 0) + 1 };
      if (c.kind === 'thought') c.live = false;
      if (c.kind === 'tool') {
        c.rec = { ...newToolRecord(c.rec && c.rec.id), ...(c.rec || {}) };
        c.children = null;
        if (c.state === 'writing' || c.state === 'running') { c.state = 'stopped'; c.rec.status = 'cancelled'; }
      }
      return c;
    });
    v.files = (Array.isArray(j.files) ? j.files : []).filter((f) => f && typeof f.path === 'string').map((f) => ({ ...f, state: f.state === 'pending' ? 'lost' : f.state }));
    v.usage = j.usage || null;
    return v;
  }
}
