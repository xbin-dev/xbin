// model/config-store.js — the agent's config as a settings view holds it, and
// every change of it saved as it is made (D413). There is no Save, so:
//
//   - a change sends itself alone (PATCH /config): what another window, or
//     the app, set meanwhile stays;
//   - the calls go one after another, reads among them: two quick changes of
//     one field are stored in the order they were made, and a read that was
//     on its way when something was changed never brings the old value back;
//   - until its answer a field shows what was picked; a refused switch or
//     pick goes back to what is stored, a refused text stays as it was typed
//     with why (mark), to be put right;
//   - a text can be taken back (undo): to what the backend held just before
//     each save, which may be another window's.
//
// Pure: no DOM, no lit. What a field is, is model/settings.js.
import * as actions from './actions.js';
import { checkField, patchOf, valueOf } from './settings.js';

/** SAVED_MS: how long a field says that it was saved. */
export const SAVED_MS = 2000;

export class ConfigStore {
  /**
   * @param changed  () => void: something to draw again
   * @param api      {getConfig, patchConfig} (a test's)
   */
  constructor(changed = () => {}, api = actions) {
    this.changed = changed;
    this.api = api;
    this.cfg = null;
    this.pending = new Map(); // key → the value on its way
    this.typed = new Map();   // key → a refused text, as it was typed
    this.marks = new Map();   // key → {state: saving | saved | error, text}
    this.was = new Map();     // key → what a text was before each save, oldest first
    this.queue = Promise.resolve();
    this.refused = null;      // (field, message): told of a refusal besides its mark
  }

  // one call at a time, in order; a failed one doesn't stop the next
  #run(fn) {
    const p = this.queue.then(fn);
    this.queue = p.catch(() => {});
    return p;
  }

  /** load(): the config read again, after every change under way. */
  load() { return this.#run(async () => { this.cfg = await this.api.getConfig(); this.changed(); return this.cfg; }); }

  /** value(f): what its control shows. */
  value(f) {
    if (this.typed.has(f.key)) return this.typed.get(f.key);
    return this.pending.has(f.key) ? this.pending.get(f.key) : valueOf(this.cfg, f);
  }
  mark(f) { return this.marks.get(f.key) || null; }
  /** errors(fields): does one of them hold a refused change? */
  errors(fields) { return fields.some((f) => this.marks.get(f.key)?.state === 'error'); }

  #mark(key, m) { if (m) this.marks.set(key, m); else this.marks.delete(key); this.changed(); return m; }

  /** set(f, raw): a control was changed; → saved? */
  async set(f, raw) {
    const c = checkField(f, raw);
    if (c.error) {
      this.typed.set(f.key, raw);
      this.#mark(f.key, { state: 'error', text: c.error });
      return false;
    }
    this.typed.delete(f.key);
    const show = f.kind === 'switch' ? c.value : valueOf(patchOf(f, c.value), f);
    const shown = this.pending.has(f.key) ? this.pending.get(f.key) : valueOf(this.cfg, f);
    if (show === shown) {
      if (this.mark(f)?.state === 'error') this.#mark(f.key, null);
      return true;
    }
    return this.#save(f, c.value, show, true);
  }

  // value goes to the backend; show: as its control says it; keep: what it was can be taken back to
  async #save(f, value, show, keep) {
    this.pending.set(f.key, show);
    const m = this.#mark(f.key, { state: 'saving', text: '' });
    const mine = () => this.marks.get(f.key) === m; // no later change of this field since
    try {
      await this.#run(async () => {
        const before = f.kind === 'text' && keep ? valueOf(await this.api.getConfig(), f) : null;
        this.cfg = await this.api.patchConfig(patchOf(f, value));
        if (before !== null && before !== value) this.was.set(f.key, [...(this.was.get(f.key) || []), before]);
      });
    } catch (e) {
      const text = (e && e.message) || String(e);
      if (mine()) {
        this.pending.delete(f.key);
        if (f.kind !== 'switch' && f.kind !== 'model' && f.kind !== 'effort') this.typed.set(f.key, show);
        this.#mark(f.key, { state: 'error', text: text.replace(new RegExp(`^${f.key}: `), '') });
      }
      if (this.refused) this.refused(f, text);
      return false;
    }
    if (!mine()) return true;
    this.pending.delete(f.key);
    const done = this.#mark(f.key, { state: 'saved', text: '' });
    const t = setTimeout(() => { if (this.marks.get(f.key) === done) this.#mark(f.key, null); }, SAVED_MS);
    t.unref?.(); // (node's: a test needn't wait for it)
    return true;
  }

  /** undoable(f): can a text be taken back? */
  undoable(f) { return !!(this.was.get(f.key) || []).length; }
  /** undo(f): a text as it was before its last save. */
  async undo(f) {
    const was = this.was.get(f.key) || [];
    if (!was.length) return false;
    const back = was[was.length - 1];
    this.typed.delete(f.key);
    const ok = await this.#save(f, back, back, false);
    if (ok) this.was.set(f.key, (this.was.get(f.key) || []).filter((x, i, l) => i !== l.lastIndexOf(back)));
    this.changed();
    return ok;
  }
}
