/**
 * code-view.js — what a code tab shows in the tile window (D202): a file, or
 * a diff, the viewer half of what <bx-code> was (code-tree.js has the lists).
 *
 *   <bx-code-view component="apps/x" path="backend/main.go">
 *     the file in the editor (D286): CodeMirror, its language highlighted,
 *     the lines changed since the last commit marked in the gutter. A
 *     person who may change the tile's files (terminal level on it, as the
 *     server says: `writable`) edits it, and it saves itself about a second
 *     after the last keystroke (code-editor.js; the head says how the save
 *     stands, and has the person's Autosave switch); anyone else reads it.
 *     A write the disk refused because the file changed meanwhile shows
 *     both texts as a diff with Keep mine and Take theirs. It follows the
 *     file live, keeping the cursor and scroll, while nothing is unsaved.
 *     Ctrl/Cmd+S saves now (and never reaches the shell's own Ctrl/Cmd+S);
 *     Ctrl/Cmd+K edits the selection with the assistant, where one is
 *     registered (code-buffers.js setInlineProvider); Ctrl/Cmd+L sends the
 *     selection to it (`bx-assist-open`). With `assist` (the tile window
 *     sets it), the head has an Assistant button that asks for the
 *     Assistant beside the file (`bx-assist-open` {component, path}). The text lives in a buffer of the
 *     window (code-buffers.js) while its tab is open, so a tab switch keeps
 *     unsaved text, undo and a pending proposal. Without the editor's
 *     modules (they load with the first file) it shows the file read-only,
 *     highlighted, as before.
 *   <bx-code-diff component="apps/x" rev="" path="backend/main.go">
 *     rev '' — the uncommitted change (followed live), else a commit; path
 *     narrows it to one file's part. Its head says what it is: the file and
 *     "not committed", or the commit's subject, id, author and time; and
 *     the +/- counts.
 *
 * An imported tile whose work tree was never filled (D290: the code API
 * answers `readonly: "imported"`) reads the version main runs: one line over
 * the code says so — the source and the version — with Create an editable
 * deployment, which the tile window answers (`bx-import-editable`).
 *
 * Both scroll themselves (they fill the tab), draw code and diffs through
 * bx-code's pipeline (codeCss, hl, diffHTML) so every code surface reads
 * the same, and read the endpoints as the signed-in user (codeGet).
 */
import { LitElement, html, css, nothing } from 'lit';
import { unsafeHTML } from 'lit';
import { scrollCss } from '/vendor/scroll-css.js';
import { codeCss, hl, langFor, diffHTML } from '/vendor/bx-code.js';
import { codeGet, watchCode } from '/vendor/code-tree.js';
import { fileDiffs, relTime, commitOf } from '/vendor/code-shared.js';
import { buffersFor } from '/vendor/code-buffers.js';
import { readonlyParts, WORDS as IW } from '/vendor/import-model.js';
import { importRow, watchImport, codeLivesUpstream } from '/vendor/import-store.js';
import '/vendor/bx-icons.js';

const viewCss = css`
  /* UI text in the UI face; code, paths and ids in the code face (D184) */
  :host { display: flex; flex-direction: column; height: 100%; min-height: 0; box-sizing: border-box;
    font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); color: var(--bx-text, #E9EAF0); background: var(--bx-code-bg, #16171D); }
  .head { flex: none; display: flex; align-items: center; gap: 8px; min-height: 26px; padding: 0 12px; box-sizing: border-box;
    border-bottom: 1px solid var(--bx-border, #33353F); background: var(--bx-panel, #1F2028); color: var(--bx-muted, #A3A6B6);
    font: var(--bx-font-code, 500 13px/18px "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); white-space: nowrap; overflow: hidden; }
  .head .crumb { overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  .head .crumb b { color: var(--bx-text, #E9EAF0); font-weight: 400; }
  .head .stat { margin-left: auto; flex: none; font-variant-numeric: tabular-nums; }
  .dhead { flex: none; display: flex; flex-direction: column; gap: 2px; padding: 8px 12px; border-bottom: 1px solid var(--bx-border, #33353F);
    background: var(--bx-panel, #1F2028); }
  .dhead .t { font: var(--bx-font-title, 780 17.5px/22px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); overflow-wrap: anywhere; }
  .dhead .m { display: flex; flex-wrap: wrap; align-items: baseline; gap: 8px; color: var(--bx-muted, #A3A6B6);
    font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); font-variant-numeric: tabular-nums; }
  .dhead .m .id { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
  .main { flex: 1; overflow: auto; min-height: 0; }
  pre, code { font: var(--bx-font-code, 500 13px/18px "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
  pre { margin: 0; padding: 8px 12px; white-space: pre; tab-size: 4; }
  .fileview { display: flex; align-items: stretch; min-width: max-content; }
  .gutter { position: sticky; left: 0; padding: 8px 8px 8px 12px; text-align: right; z-index: 1;
    color: var(--bx-subtle, #8E91A2); font-variant-numeric: tabular-nums; background: var(--bx-code-bg, #16171D);
    border-right: 1px solid var(--bx-border, #33353F); user-select: none; -webkit-user-select: none; }
  .code { flex: 1; }
  .pl { color: var(--bx-diff-add, #5EDBA5); }
  .mi { color: var(--bx-diff-del, #FF8F8F); }
  .muted { color: var(--bx-muted, #A3A6B6); padding: 12px; display: block; }
  .err { color: var(--bx-danger, #FF7A7A); padding: 12px; display: block; }
  .err bx-icon { margin-right: 6px; }
`;

// the editor's frame: the head's save word and switch, the conflict, the host CodeMirror draws in
const editCss = css`
  .head { flex-wrap: wrap; row-gap: 0; }
  .head .stat.ok { color: var(--bx-ok, #A3CF5E); }
  .head .stat.warn { color: var(--bx-warn, #F2994A); }
  .head .stat.danger { color: var(--bx-danger, #FF7A7A); white-space: normal; }
  .head .auto { flex: none; display: inline-flex; align-items: center; gap: 4px; cursor: pointer; color: var(--bx-muted, #A3A6B6);
    font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .head .auto input { margin: 0; font: inherit; letter-spacing: inherit; color: inherit; accent-color: var(--bx-accent, #8C9BFF); }
  .head .ask { flex: none; display: inline-flex; align-items: center; gap: 4px; box-sizing: border-box; height: 22px; padding: 0 6px; margin-right: -6px;
    border: 0; border-radius: var(--bx-radius, 2px); background: transparent; color: var(--bx-muted, #A3A6B6); cursor: pointer;
    font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .head .ask:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-hover, #2A2B34); }
  .ed { flex: 1; min-height: 0; display: flex; flex-direction: column; }
  .ed > .cm-editor { flex: 1; min-height: 0; }
  .ed[hidden] { display: none; }
  .conflict { flex: none; display: flex; flex-direction: column; max-height: 45%; min-height: 0; border-bottom: 1px solid var(--bx-border, #33353F);
    background: var(--bx-warn-bg, #382F2C); color: var(--bx-text, #E9EAF0); }
  .conflict .ctop { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; padding: 6px 12px; }
  .conflict .ctop .why { flex: 1 1 240px; min-width: 0; }
  .conflict .ctop bx-icon { color: var(--bx-warn, #F2994A); }
  .conflict .legend { padding: 0 12px 4px; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .conflict pre.diff { flex: 1; min-height: 0; overflow: auto; margin: 0; padding: 4px 0; background: var(--bx-code-bg, #16171D); border-top: 1px solid var(--bx-border, #33353F); }
  .conflict pre.diff > span { padding: 0 12px; }
  button { font: inherit; letter-spacing: inherit; }
  .conflict button { box-sizing: border-box; height: var(--bx-control-h, 28px); padding: 0 12px; border-radius: var(--bx-radius, 2px); cursor: pointer;
    font-weight: 600; color: var(--bx-text, #E9EAF0); background: var(--bx-panel, #1F2028); border: 1px solid var(--bx-border-strong, #666A7E); }
  .conflict button.primary { color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF); border-color: var(--bx-accent, #8C9BFF); }
  .conflict button:hover { background: var(--bx-hover, #2A2B34); }
  .conflict button.primary:hover { background: var(--bx-accent-hover, #A9B4FF); }
  :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); }
  /* an imported tile's code (D290): what it is, and the way to an editable copy */
  .roline { flex: none; display: flex; align-items: center; flex-wrap: wrap; gap: 4px 8px; padding: 4px 12px; box-sizing: border-box;
    border-bottom: 1px solid var(--bx-border, #33353F); background: var(--bx-info-bg, #30323B); color: var(--bx-text, #E9EAF0); }
  .roline > bx-icon { color: var(--bx-info, #A9B4C6); }
  .roline .t { flex: 1 1 240px; min-width: 0; overflow-wrap: anywhere; }
  .roline .mono { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); font-size: var(--bx-mono-size, 13px); }
  .roline button { box-sizing: border-box; height: var(--bx-control-h, 28px); padding: 0 12px; border-radius: var(--bx-radius, 2px); cursor: pointer; flex: none;
    font: inherit; letter-spacing: inherit; font-weight: 600; color: var(--bx-text, #E9EAF0); background: var(--bx-panel, #1F2028); border: 1px solid var(--bx-border-strong, #666A7E); }
  .roline button:hover { background: var(--bx-hover, #2A2B34); }
`;
const IS_MAC = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent || '');

export class BxCodeView extends LitElement {
  static properties = {
    component: { type: String },
    path: { type: String },
    assist: { type: Boolean }, // the head offers the Assistant (bx-assist-open): the tile window, which answers it
    _file: { state: true },   // the plain view's file (no editor modules): {content|binary|truncated|size}
    _err: { state: true },
    _gone: { state: true },   // the file isn't in the work tree (deleted, renamed, never there)
    _mode: { state: true },   // '' loading | 'edit' the editor | 'plain' the highlighted read-only view
    _imp: { state: true },    // an imported tile's /components import ({spec, version}), for the read-only line
  };
  static styles = [scrollCss, codeCss, viewCss, editCss];

  constructor() {
    super();
    this._file = null; this._err = ''; this._gone = false; this._mode = '';
    this._gen = 0; this._buf = null; this._view = null; this._key = '';
    this._host = document.createElement('div');
    this._host.className = 'ed code';
    // Ctrl/Cmd+S here saves this file — and stops: the shell binds it too (an org screen's draft)
    this._onKey = (e) => {
      if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && (e.key === 's' || e.key === 'S')) {
        e.preventDefault(); e.stopPropagation();
        this._buf?.flush();
      }
    };
  }
  connectedCallback() {
    super.connectedCallback();
    this.addEventListener('keydown', this._onKey);
    // the plain view follows the file itself; the editor's buffer does its own following
    this._off = watchCode(() => (this._mode === 'plain' ? this.component : ''), () => this._loadPlain(true));
    if (this.component && this.path && !this._buf && this.hasUpdated) this._open();
  }
  disconnectedCallback() {
    this.removeEventListener('keydown', this._onKey);
    this._off?.();
    this._impOff?.(); this._impOff = null; this._impFor = '';
    this._release();
    super.disconnectedCallback();
  }
  willUpdate(ch) {
    if ((ch.has('component') || ch.has('path')) && (ch.get('component') !== undefined || ch.get('path') !== undefined)) {
      this._release(); this._file = null; this._gone = false; this._err = ''; this._mode = '';
    }
  }
  updated(ch) { if ((ch.has('component') || ch.has('path')) && this.component && this.path) this._open(); }

  _release() {
    this._gen++;
    if (this._buf) { this._bufOff?.(); if (this._view) this._buf.detachView(this._view); }
    this._buf = null; this._view = null; this._bufOff = null;
  }

  // the file's buffer — the window's, when the tab was open before — in the editor
  async _open() {
    const c = this.component, p = this.path, gen = ++this._gen;
    const reg = buffersFor(c);
    let file = null;
    if (!reg.get(p)) {
      const r = await codeGet(`code/file?component=${encodeURIComponent(c)}&file=${encodeURIComponent(p)}`);
      if (gen !== this._gen) return;
      if (r.status === 404) {
        // a proposal for a file that doesn't exist yet: it opens as a new file
        if (!reg.waiting(p)) { this._gone = true; this._err = ''; return; }
        file = { content: '', rev: '', writable: true, create: true };
      } else if (r.err) { this._err = r.err; return; }
      else file = r.data;
      if (file.binary || file.truncated) { this._file = file; this._mode = 'plain'; return; }
    }
    let ed;
    try { ed = await import('/vendor/code-editor.js'); } catch { ed = null; }
    if (gen !== this._gen) return;
    if (!ed) { this._loadPlain(false); return; }
    const buf = await ed.FileBuffer.open(c, p, file);
    if (gen !== this._gen) return;
    if (!buf) { this._open(); return; } // its buffer went between the look and the open: read it again
    this._ed = ed;
    this._buf = buf;
    this._bufOff = buf.onChange(() => this._bufChanged());
    this._mode = 'edit';
    this._gone = buf.gone;
    await this.updateComplete;
    if (gen !== this._gen) return;
    this._view = buf.attachView(this._host, this.renderRoot);
    this._key = this._bufKey();
    // a buffer read before an imported tile's folder was filled (D292): the fill is announced once, to the views
    // holding the buffer then (_roLine's watch) — one opened again meanwhile (_release → _open) held none, and
    // would show it read-only for good. Ask now whether the folder is filled; if so, read it again whole
    if (buf.readonly === 'imported') codeLivesUpstream(c).then((up) => { if (!up && this._buf === buf && buf.readonly === 'imported') buf.recheck?.(); }, () => {});
  }
  _bufKey() {
    const b = this._buf;
    if (!b) return '';
    const w = b.words();
    return `${w.text}|${w.tone}|${!!b.conflict}|${b.gone}|${b.writable}|${b.autosave}|${b.readonly || ''}`;
  }
  _bufChanged() {
    const k = this._bufKey();
    if (k === this._key) return;
    this._key = k;
    this._gone = !!this._buf?.gone;
    this.requestUpdate();
  }

  // quiet: a live refresh — no loading flicker, the scroll kept, a render only when the file changed
  async _loadPlain(quiet) {
    const c = this.component, p = this.path;
    if (!c || !p) return;
    const r = await codeGet(`code/file?component=${encodeURIComponent(c)}&file=${encodeURIComponent(p)}`);
    if (c !== this.component || p !== this.path) return;
    // a file that isn't there (deleted while open, a tab restored from the
    // pref after a rename) says so in a sentence, also on a live refresh
    if (r.status === 404) { this._gone = true; this._err = ''; this._file = null; return; }
    if (r.err) { if (!quiet) this._err = r.err; return; }
    this._err = ''; this._gone = false; this._mode = 'plain';
    const f = r.data, was = this._file;
    if (quiet && was && was.content === f.content && was.binary === f.binary && was.truncated === f.truncated) return;
    const main = this.renderRoot.querySelector('.main');
    const st = main?.scrollTop, sl = main?.scrollLeft;
    this._file = f;
    if (!quiet || !main) return;
    await this.updateComplete;
    main.scrollTop = st ?? 0; main.scrollLeft = sl ?? 0;
  }

  _plain() {
    const f = this._file;
    if (!f) return html`<span class="muted">loading…</span>`;
    if (f.binary) return html`<span class="muted">binary file (${f.size} bytes)</span>`;
    if (f.truncated) return html`<span class="muted">file too large to display (${f.size} bytes)</span>`;
    const content = f.content ?? '';
    let n = content.split('\n').length;
    if (content.endsWith('\n')) n--; // a trailing newline isn't its own line
    if (n < 1) n = 1;
    const nums = Array.from({ length: n }, (_, i) => i + 1).join('\n');
    return html`
      <div class="fileview">
        <pre class="gutter" aria-hidden="true">${nums}</pre>
        <pre class="hljs code"><code>${unsafeHTML(hl(content, langFor(this.path)))}</code></pre>
      </div>`;
  }

  // the head's Assistant button: the window opens the Assistant beside this file
  _askAssist() {
    this.dispatchEvent(new CustomEvent('bx-assist-open', { bubbles: true, composed: true, detail: { component: this.component, path: this.path } }));
  }

  // the read-only line of an imported tile's code (D290)
  _roLine() {
    const why = this._mode === 'edit' ? this._buf?.readonly : this._file?.readonly;
    if (why !== 'imported') return nothing;
    const c = this.component;
    if (this._impFor !== c) {
      this._impFor = c;
      importRow(c).then((r) => { if (this.component === c) this._imp = r; });
      // once an editable deployment fills the tile's folder (D292), the file is the work tree's and writable:
      // read again whole (its bytes may be the same, so a conditional read would say nothing changed)
      this._impOff?.();
      this._impOff = watchImport(c, (it) => {
        if (!it?.import?.seeded || this.component !== c) return;
        if (this._buf?.readonly === 'imported') this._buf.recheck?.();
        else if (this._mode === 'plain' && this._file?.readonly === 'imported') this._loadPlain(true);
      });
    }
    return html`<div class="roline" data-readonly="imported"><bx-icon name="lock"></bx-icon>
      <span class="t">${readonlyParts(this._imp).map((p) => (typeof p === 'string' ? p : html`<span class="mono">${p.mono}</span>`))}</span>
      ${this.assist ? html`<button data-act="editable" @click=${() => this.dispatchEvent(new CustomEvent('bx-import-editable', { bubbles: true, composed: true, detail: { component: c } }))}>${IW.editable}</button>` : nothing}
    </div>`;
  }

  _conflict() {
    const c = this._buf?.conflict;
    if (!c) return nothing;
    return html`<div class="conflict" role="alert">
      <div class="ctop"><bx-icon name="warning"></bx-icon>
        <span class="why">${c.absent ? 'This file was deleted on disk while you edited it.' : 'This file changed on disk while you edited it. Nothing was overwritten.'}</span>
        <button class="primary" data-act="keep" title=${c.absent ? 'Write your text to the file again' : 'Write your text over the version on disk'} @click=${() => this._buf.keepMine()}>Keep mine</button>
        <button data-act="theirs" title=${c.absent ? 'Let the file go' : 'Show the version on disk instead (undo brings yours back)'} @click=${() => { this._buf.takeTheirs(); this._view?.focus(); }}>Take theirs</button>
      </div>
      ${c.absent || c.binary ? nothing : html`<div class="legend">− on disk now, + yours</div>
        <pre class="diff hljs">${unsafeHTML(diffHTML(c.patch))}</pre>`}
    </div>`;
  }

  render() {
    const parts = (this.path || '').split('/');
    const name = parts.pop();
    const b = this._mode === 'edit' ? this._buf : null;
    const w = b ? b.words() : { text: this._mode === 'plain' ? 'read-only' : '', tone: '' };
    const gone = html`<span class="muted gone">There's no ${this.path} in this tile's files: it may have been deleted or renamed.</span>`;
    return html`
      <div class="head" title=${`${this.component} / ${this.path}`}>
        <bx-icon name="file"></bx-icon>
        <span class="crumb">${parts.length ? html`${parts.join(' / ')} / ` : nothing}<b>${name}</b></span>
        <span class=${`stat ${w.tone}`} data-save=${b?.machine?.state || ''}>${w.text}</span>
        ${b?.writable ? html`<label class="auto" title="Save about a second after you stop typing; off: ${IS_MAC ? 'Cmd' : 'Ctrl'}+S saves">
          <input type="checkbox" .checked=${b.autosave} @change=${(e) => this._ed.setAutosave(e.target.checked)}>Autosave</label>` : nothing}
        ${this.assist ? html`<button class="ask" data-act="assist" title=${`Ask the Assistant about this file (${IS_MAC ? 'Cmd' : 'Ctrl'}+L sends the selection)`}
          @click=${() => this._askAssist()}><bx-icon name="chat"></bx-icon>Assistant</button>` : nothing}
      </div>
      ${this._roLine()}
      ${this._conflict()}
      ${this._err ? html`<div class="main"><span class="err"><bx-icon name="error"></bx-icon>${this._err}</span></div>`
        : this._gone ? html`<div class="main">${gone}</div>${this._mode === 'edit' ? html`<div hidden>${this._host}</div>` : nothing}`
        : this._mode === 'edit' ? this._host
        : html`<div class="main">${this._mode === 'plain' ? this._plain() : html`<span class="muted">loading…</span>`}</div>`}`;
  }

}
customElements.define('bx-code-view', BxCodeView);

export class BxCodeDiff extends LitElement {
  static properties = {
    component: { type: String },
    rev: { type: String },    // '' — the uncommitted change; else a commit
    path: { type: String },   // optional: one file's part of it
    _diff: { state: true },   // git/diff's {diff, repo}
    _commit: { state: true }, // the commit's git/log row, when rev is set
    _err: { state: true },
  };
  static styles = [scrollCss, codeCss, viewCss];

  constructor() { super(); this.rev = ''; this.path = ''; this._diff = null; this._commit = null; this._err = ''; }
  connectedCallback() {
    super.connectedCallback();
    // a commit never changes; the uncommitted change follows the work tree
    this._off = watchCode(() => (this.rev ? '' : this.component), () => this._load(true));
  }
  disconnectedCallback() { this._off?.(); super.disconnectedCallback(); }
  updated(ch) {
    if (!(ch.has('component') || ch.has('rev') || ch.has('path')) || !this.component) return;
    if (ch.has('component') || ch.has('rev')) { this._diff = null; this._commit = null; }
    this._load(false);
  }

  async _load(quiet) {
    const c = this.component, rev = this.rev || '';
    if (!c) return;
    const q = encodeURIComponent(c);
    const [d, l] = await Promise.all([
      codeGet(`git/diff?component=${q}${rev ? `&rev=${encodeURIComponent(rev)}` : ''}`),
      rev && !this._commit ? codeGet(`git/log?component=${q}&limit=50`) : Promise.resolve(null),
    ]);
    if (c !== this.component || rev !== (this.rev || '')) return;
    if (d.err) { if (!quiet) this._err = d.err; return; }
    this._err = '';
    this._diff = d.data;
    if (l?.data) this._commit = commitOf(l.data, rev);
  }

  // the part of the diff this tab shows, and its counts
  _part() {
    const all = this._diff?.diff || '';
    const files = fileDiffs(all);
    const shown = this.path ? files.filter((f) => f.path === this.path || f.from === this.path) : files;
    return {
      text: this.path ? shown.map((f) => f.text).join('') : all,
      add: shown.reduce((n, f) => n + f.add, 0), del: shown.reduce((n, f) => n + f.del, 0), files: shown.length,
    };
  }

  _head(p) {
    // the counts: +/- and, for every file, how many — each a fact of the head's row (.m)
    const stat = p.files ? html`<span><span class="pl">+${p.add}</span> <span class="mi">−${p.del}</span></span>${this.path ? nothing : html`<span>${p.files} file${p.files === 1 ? '' : 's'}</span>`}` : nothing;
    if (!this.rev) {
      return html`<div class="dhead">
        <span class="t">${this.path || 'Every file'}</span>
        <span class="m"><span>not committed, compared with the last commit</span>${stat}</span></div>`;
    }
    const c = this._commit;
    return html`<div class="dhead">
      <span class="t">${c ? (c.subject ?? c.message) : `commit ${this.rev.slice(0, 8)}`}${this.path ? html` — ${this.path}` : nothing}</span>
      <span class="m"><span class="id">${(c?.short || this.rev).slice(0, 8)}</span>
        ${c?.author ? html`<span>${c.author}</span>` : nothing}
        ${c?.date ? html`<span title=${c.date}>${relTime(Date.parse(c.date) / 1000)}</span>` : nothing}
        ${stat}</span></div>`;
  }

  render() {
    if (this._err) return html`<span class="err"><bx-icon name="error"></bx-icon>${this._err}</span>`;
    if (!this._diff) return html`<span class="muted">loading…</span>`;
    if (this._diff.repo === false) return html`<span class="muted">not a git repo</span>`;
    const p = this._part();
    return html`
      ${this._head(p)}
      <div class="main">
        ${this._diff.note ? html`<span class="muted" data-note>${this._diff.note}</span>` : nothing}
        ${p.text ? html`<pre class="diff hljs">${unsafeHTML(diffHTML(p.text))}</pre>`
          : this._diff.note ? nothing
          : html`<span class="muted">${this.rev ? 'no changes in this commit' : this.path ? 'this file has no uncommitted changes now' : 'nothing to commit'}</span>`}
      </div>`;
  }
}
customElements.define('bx-code-diff', BxCodeDiff);
