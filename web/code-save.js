/**
 * code-save.js — when the tile window's editor saves a file (D286), pure:
 * no DOM, no fetch of its own (it is handed `put`), its clock and timers
 * passed in, so hack/code-save.test.mjs drives it under node.
 *
 * States: 'clean' (the text is what was read), 'dirty' (edited, not saved
 * yet), 'saving' (a write is out), 'saved' (the last write landed and
 * nothing was typed since), 'conflict' (the file changed on disk under the
 * edit: nothing more is written until the person chooses), 'error' (a write
 * failed; it is tried again by itself when the failure may pass).
 *
 * Autosave: a write about DELAY after the last edit (and at the latest
 * MAX_WAIT after the first unsaved one, so a long run of typing is not
 * hours unsaved), and at once on flush() — the editor flushes on blur and
 * a tab switch, on closing and on Ctrl/Cmd+S. Without autosave, only
 * flush() writes (the editor then flushes on Ctrl/Cmd+S and on closing). Writes never overlap:
 * an edit while one is out is written after it lands, at once when flush()
 * asked for it. Each write carries `base`, the rev the text was read or
 * last written at; the server refuses it (409) when the file is no longer
 * at that rev — the conflict.
 *
 *   const m = new SaveMachine({ put, text, onChange, autosave, base });
 *   put(text, base) → Promise<{rev} | {conflict: 'changed'|'exists', rev}
 *                     | {error, retry}>   (a throw is a failure to retry)
 *   m.edited()        the text changed (the person typed, a change was accepted)
 *   m.flush()         write now → Promise that settles once nothing is out
 *   m.loaded(rev)     the text is the disk's at rev (opened, taken from disk)
 *   m.keepMine(rev)   a conflict: write this text over the disk's rev
 *   m.setAutosave(on)
 *   m.state, m.base, m.dirty, m.error, m.retryIn(), m.conflict ({kind, rev})
 *   saveWords(m, {mod}) → {text, tone}: what the editor's head says
 *   tabNote(m)        → the tab's short word, or ''
 */

export const SAVE = { delay: 1000, maxWait: 10000, retry: [2000, 5000, 15000, 30000] };

export class SaveMachine {
  constructor({ put, text, onChange = () => {}, autosave = true, base = null, timers = {}, delay = SAVE.delay, maxWait = SAVE.maxWait, retry = SAVE.retry }) {
    this._put = put;
    this._text = text;
    this._onChange = onChange;
    this.autosave = autosave;
    this.base = base;
    this._t = { set: timers.set || ((f, ms) => setTimeout(f, ms)), clear: timers.clear || ((h) => clearTimeout(h)), now: timers.now || (() => Date.now()) };
    this._delay = delay; this._maxWait = maxWait; this._retry = retry;
    this.state = 'clean';
    this.version = 0;      // edits so far
    this._savedV = 0;      // the version the disk holds
    this._out = false;     // a write is out
    this._again = false;   // flush() asked while one was out
    this._timer = null; this._first = 0; this._retryTimer = null; this._retryAt = 0;
    this._attempts = 0;
    this.error = '';
    this.conflict = null;  // {kind, rev}
    this._waiters = [];
    this._dead = false;
  }

  get dirty() { return this.version !== this._savedV; }
  retryIn() { return this._retryTimer ? Math.max(0, this._retryAt - this._t.now()) : 0; }

  edited() {
    if (this._dead) return;
    this.version++;
    if (this.state === 'conflict') { this._emit(); return; }
    if (!this._out) this._set('dirty');
    if (this.autosave) { this._clearRetry(); this._schedule(); } // the next write is the retry
    this._emit();
  }

  flush() {
    if (this._dead) return Promise.resolve(this.state);
    this._clearTimer();
    if (this.state === 'conflict') return Promise.resolve(this.state);
    if (this._out) { if (this.dirty) this._again = true; return this._settled(); }
    if (!this.dirty && this.state !== 'error') return Promise.resolve(this.state);
    this._write();
    return this._settled();
  }

  loaded(rev) {
    this._clearTimer(); this._clearRetry();
    this.base = rev;
    this._savedV = this.version;
    this.conflict = null; this.error = ''; this._attempts = 0;
    if (!this._out) this._set('clean');
    this._emit();
  }

  keepMine(rev) {
    if (this.state !== 'conflict') return Promise.resolve(this.state);
    this.base = rev;
    this.conflict = null;
    this._set('dirty');
    this._savedV = -1; // write even when no key was pressed since
    return this.flush();
  }

  setAutosave(on) {
    this.autosave = !!on;
    if (this.autosave && this.dirty && this.state === 'dirty') this._schedule(true);
    if (!this.autosave) this._clearTimer();
    this._emit();
  }

  dispose() {
    this._dead = true;
    this._clearTimer(); this._clearRetry();
    for (const w of this._waiters.splice(0)) w(this.state);
  }

  // ---- inside ----
  _schedule(now = false) {
    const t = this._t.now();
    if (!this._timer) this._first = t;
    this._clearTimer(true);
    const wait = now ? 0 : Math.max(0, Math.min(this._delay, this._first + this._maxWait - t));
    this._timer = this._t.set(() => { this._timer = null; this._first = 0; this._write(); }, wait);
  }
  _clearTimer(keepFirst = false) { if (this._timer) this._t.clear(this._timer); this._timer = null; if (!keepFirst) this._first = 0; }
  _clearRetry() { if (this._retryTimer) this._t.clear(this._retryTimer); this._retryTimer = null; this._retryAt = 0; }

  async _write() {
    if (this._dead || this.state === 'conflict') return;
    if (this._out) { this._again = true; return; }
    if (!this.dirty && this.state !== 'error') { this._wake(); return; }
    this._clearRetry();
    this._out = true; this._again = false;
    const v = this.version, text = this._text();
    this._set('saving'); this._emit();
    let r;
    try { r = await this._put(text, this.base); } catch (e) { r = { error: String(e?.message || e || 'no answer'), retry: true }; }
    this._out = false;
    if (this._dead) { this._wake(); return; }
    if (r && typeof r.rev === 'string' && !r.conflict && !r.error) {
      this.base = r.rev; this._savedV = v; this._attempts = 0; this.error = '';
      if (this.dirty) {
        this._set('dirty');
        if (this._again) { this._emit(); this._write(); return; }
        if (this.autosave) this._schedule();
      } else this._set('saved');
    } else if (r && r.conflict) {
      this._clearTimer();
      this.conflict = { kind: r.conflict, rev: r.rev ?? '' };
      this._set('conflict');
    } else {
      this.error = (r && r.error) || 'not saved';
      this._set('error');
      if (r && r.retry) {
        const ms = this._retry[Math.min(this._attempts, this._retry.length - 1)];
        this._attempts++;
        this._retryAt = this._t.now() + ms;
        this._retryTimer = this._t.set(() => { this._retryTimer = null; this._retryAt = 0; this._write(); }, ms);
      }
    }
    this._emit();
    this._wake();
  }

  _set(s) { this.state = s; }
  _emit() { try { this._onChange(this); } catch { /* a listener's own trouble */ } }
  _settled() { return new Promise((res) => { this._waiters.push(res); if (!this._out && !this._again) this._wake(); }); }
  _wake() { if (this._out) return; for (const w of this._waiters.splice(0)) w(this.state); }
}

/** saveWords(m, {mod}): what the editor's head says of the save, {text, tone}. */
export function saveWords(m, { mod = 'Ctrl' } = {}) {
  if (!m) return { text: '', tone: '' };
  switch (m.state) {
    case 'dirty': return { text: m.autosave ? 'Unsaved' : `Unsaved — ${mod}+S saves`, tone: '' };
    case 'saving': return { text: 'Saving…', tone: '' };
    case 'saved': return { text: 'Saved', tone: 'ok' };
    case 'conflict': return { text: m.conflict?.kind === 'exists' ? 'Created elsewhere too' : 'Changed on disk', tone: 'warn' };
    case 'error': {
      const s = Math.ceil(m.retryIn() / 1000);
      return { text: `Not saved: ${m.error}${s ? `. Trying again in ${s} s` : `. ${mod}+S tries again`}`, tone: 'danger' };
    }
    default: return { text: m.autosave ? '' : 'Autosave off', tone: '' };
  }
}

/** tabNote(m): the file tab's word for a save that needs a look, or ''. */
export function tabNote(m) {
  if (!m) return '';
  return { dirty: 'unsaved', saving: 'saving', conflict: 'conflict', error: 'not saved' }[m.state] || '';
}
