/**
 * <bx-import-source tile="apps/calendar"> — the Source section at the top of
 * an imported tile's Deploy panel (D290, docs/protocol/imports.md): where
 * its code comes from, what the import follows, the version main runs, how
 * updates install and when it was last checked; below them the one box the
 * import's state calls for (an update waiting, installing, needing a
 * person, failed, held, pinned, a failed check); and its acts — Check for
 * updates, Update now, What changes, Try again, Hold and Resume updates,
 * Roll back, the settings forms in place, Stop following. While fetching
 * the repository fails (state.fetch, D293) a row says why and when xbind
 * tries again; under a refusal of a private host a workspace admin gets one
 * button, Allow imports from <host>, which adds the host to the workspace's
 * list and looks again (D295: a check, or the form's look-up). Resume says
 * that xbind looks at the repository now (it checks at once, and installs
 * what it finds as the policy says). A
 * repository whose address redirects (it moved, D297) installs nothing: its
 * box says where it answers now, and Follow it there (POST /imports/moved
 * {tile, to}) makes the import that address; once the old address answers
 * by itself again, Follow <new> or Stay with <old> ({tile, stay}). Either
 * refused because it answers somewhere else again (409 moved): the item is
 * read again and the line says so. A Sign-in row (D296,
 * web/import-signin.js signInRow) says what the tile's runs sign in with —
 * its own token or key, or the workspace's — or that its last check needed
 * one, was refused, met a host key it doesn't trust or a sealed vault; its
 * acts open the sign-in form in place (<bx-import-signin>, mode tile: the
 * tile's own, then a check), show the key, remove it, look at and trust a
 * new host key, or make a post-quantum key once the host takes one.
 *
 * The words and which buttons a viewer gets are web/import-model.js's
 * (sourceView): a button the viewer may not use is absent, and someone who
 * manages none of it reads one line saying who does. The item comes from
 * web/import-store.js, which follows the tile's `imports` events; every
 * answer that carries the item (a check, a settings change, an update) is
 * the newest word at once. Confirmations go through the host frame's dialog
 * (`frame._ask`), the More menu through its menu (`frame._menu`), as the
 * rest of the panel's. Two acts are the panel's own (web/bx-deploy.js):
 * What changes and Review and update fetch the version (POST
 * /imports/fetch, nothing deployed) and ask the panel for its diff with
 * `bx-import-diff` {checkpoint, commit, version, update}; Show the log asks
 * for the primary's deploy log with `bx-import-log`; `bx-import-acted`
 * {route} says an act went through (the panel drops a review it made
 * stale). All bubble and are composed.
 *
 * Harness: testApi() — view (the rows, the box, More, the note, in words),
 * act(id), refresh(), openMore(), form, setPolicy(choice, wait), setFollow(value), save(),
 * cancel(), text(), error, said, busy.
 */
import { LitElement, html, css, nothing } from 'lit';
import '/vendor/bx-icons.js';
import * as M from '/vendor/import-model.js';
import { importItem, ensureImport, watchImport, setImportItem, loadImport, importInstalling, setInstalling, importDefaults, viewerAdmin } from '/vendor/import-store.js';
import { refreshFrameInfo } from '/vendor/frame-info.js';
import * as SI from '/vendor/import-signin.js';
import '/vendor/bx-import-signin.js';

const SHEET = typeof matchMedia === 'function' ? matchMedia('(max-width: 820px)') : { matches: false };
const GLYPH = { info: 'info', warn: 'warning', danger: 'error' };
const KIND_GLYPH = { held: 'pause', pinned: 'pin', installing: 'download' };
// parts(list): a sentence of parts — words, and the mono ones (versions, paths, names)
const parts = (list) => (list || []).map((p) => (typeof p === 'string' ? p : html`<span class="mono">${p.mono}</span>`));

async function call(path, body) {
  try {
    const r = await fetch(`/api/xbin/${path}`, body === undefined ? { cache: 'no-store' }
      : { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body) });
    const j = await r.json().catch(() => ({}));
    return r.ok ? { status: r.status, body: j } : { status: r.status, body: j, error: j?.error || `${r.status} ${r.statusText}`, retryAfter: r.headers.get('Retry-After') };
  } catch (e) { return { status: 0, error: String(e?.message || e) }; }
}
// the item an answer carries: {item} (update), or the item itself (check, settings)
const itemIn = (b) => (b?.item?.import ? b.item : b?.import ? b : null);

export class BxImportSource extends LitElement {
  static properties = {
    tile: { type: String },
    frame: { attribute: false },     // the host <bx-frame>: its dialog and its menus
    deploying: { attribute: false }, // the primary's status.deploying, from the deployments state: an update's phase
    _item: { state: true },
    _form: { state: true },          // {kind: 'policy', choice, wait} | {kind: 'follow', value, options, loading, error}
    _busy: { state: true },
    _err: { state: true },
    _said: { state: true },
    _admin: { state: true },         // the viewer is a workspace admin (a refusal of a private host says where they allow them)
    _allowing: { state: true },      // the host the admin's one click is allowing ('' none)
    _allowErr: { state: true },      // why it wasn't allowed
    _si: { state: true },            // the Sign-in row's form in place: {kind: 'token'|'key'|'show'|'hostkey'|'newkey', …} | null
    _signins: { state: true },       // GET /imports/signins?tile= (and the workspace's, for an admin): {vault, list} | null
  };

  static styles = css`
    :host { display: block; flex: none; max-height: 60%; overflow: auto; box-sizing: border-box; padding: 8px 12px 12px;
      border-bottom: 1px solid var(--bx-border, #33353F); container: src / inline-size;
      font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); color: var(--bx-text, #E9EAF0); background: var(--bx-panel, #1F2028); }
    button, select, input { font: inherit; letter-spacing: inherit; color: inherit; }
    :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); box-shadow: var(--bx-focus-halo, 0 0 0 2px #0B0C12); }
    .mono { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); font-size: var(--bx-mono-size, 13px); }
    .sh { display: flex; align-items: center; gap: 8px; min-height: var(--bx-row, 28px); }
    .h { font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em);
      text-transform: uppercase; color: var(--bx-muted, #A3A6B6); }
    .grow { flex: 1; }
    .kv { display: grid; grid-template-columns: 96px minmax(0, 1fr) auto; gap: 4px 12px; align-items: baseline; }
    .k { color: var(--bx-muted, #A3A6B6); }
    .v { min-width: 0; overflow-wrap: anywhere; }
    .line { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 12px; }
    .subj { color: var(--bx-text, #E9EAF0); }
    .sub { display: block; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .a { justify-self: end; }
    a.repo { color: inherit; text-decoration: none; display: inline-flex; align-items: center; gap: 4px; }
    a.repo:hover { text-decoration: underline; }
    a.repo bx-icon { color: var(--bx-muted, #A3A6B6); --bx-icon-size: 12px; }
    .btns { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
    .btn { display: inline-flex; align-items: center; gap: 6px; box-sizing: border-box; min-height: var(--bx-control-h, 28px); padding: 0 11px; cursor: pointer;
      background: var(--bx-panel, #1F2028); border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); font-weight: 600; white-space: nowrap; }
    .btn:hover:not([disabled]) { background: var(--bx-hover, #2A2B34); }
    .btn[disabled] { opacity: .5; cursor: default; }
    .btn.primary { background: var(--bx-accent, #8C9BFF); border-color: var(--bx-accent, #8C9BFF); color: var(--bx-accent-ink, #0B0C12); }
    .btn.primary:hover:not([disabled]) { background: var(--bx-accent-hover, #A9B4FF); border-color: var(--bx-accent-hover, #A9B4FF); }
    .btn.quiet { border-color: transparent; background: none; color: var(--bx-muted, #A3A6B6); }
    .btn.quiet:hover:not([disabled]) { color: var(--bx-text, #E9EAF0); background: var(--bx-hover, #2A2B34); }
    .btn .caret { color: var(--bx-muted, #A3A6B6); }
    /* the state's box: the status tint behind its glyph, its words and its acts */
    .box { display: flex; gap: 8px; align-items: flex-start; margin-top: 12px; padding: 8px 12px; border-radius: var(--bx-radius, 2px);
      background: var(--bx-panel-2, #262730); border: 1px solid var(--bx-border, #33353F); }
    .box > bx-icon { flex: none; margin-top: 1px; color: var(--bx-muted, #A3A6B6); }
    .box.info { background: var(--bx-info-bg, #30323B); border-color: transparent; } .box.info > bx-icon { color: var(--bx-info, #A9B4C6); }
    .box.warn { background: var(--bx-warn-bg, #382F2C); border-color: transparent; } .box.warn > bx-icon { color: var(--bx-warn, #F2994A); }
    .box.danger { background: var(--bx-danger-bg, #3A2B32); border-color: transparent; } .box.danger > bx-icon { color: var(--bx-danger, #FF7A7A); }
    .bb { display: flex; flex-direction: column; gap: 4px; min-width: 0; flex: 1; }
    .bt { font-weight: 600; }
    .bv { display: flex; flex-wrap: wrap; gap: 0 12px; align-items: baseline; }
    .muted { color: var(--bx-muted, #A3A6B6); }
    .box .btns { margin-top: 4px; }
    /* a moved repository's buttons name addresses: they wrap rather than run past a phone's edge */
    .box[data-state="moved"] .btn { white-space: normal; overflow-wrap: anywhere; text-align: start; max-width: 100%; padding-block: 4px; }
    .note { margin: 12px 0 0; color: var(--bx-muted, #A3A6B6); }
    .err { margin-top: 8px; color: var(--bx-danger, #FF7A7A); white-space: pre-wrap; display: flex; gap: 6px; align-items: baseline; }
    .err > span { min-width: 0; overflow-wrap: anywhere; }
    .v.warn .line > span:first-child { color: var(--bx-warn, #F2994A); }
    .hint { display: block; margin-top: 4px; color: var(--bx-muted, #A3A6B6); overflow-wrap: anywhere; }
    .hint .btn { margin-top: 4px; }
    .said { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .said:empty { display: none; }
    /* a form in place of a row's value */
    .form { display: flex; flex-direction: column; gap: 6px; margin-top: 4px; padding: 8px 12px; border: 1px solid var(--bx-border-strong, #666A7E);
      border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); }
    .form label.r { display: flex; gap: 8px; align-items: baseline; cursor: pointer; }
    .form input[type=radio] { margin: 0; accent-color: var(--bx-accent, #8C9BFF); }
    .form .wait { display: flex; gap: 12px; align-items: center; flex-wrap: wrap; }
    select { box-sizing: border-box; min-height: var(--bx-control-h, 28px); padding: 0 6px; max-width: 100%; cursor: pointer;
      background: var(--bx-panel, #1F2028); border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
    .form .fb { display: flex; justify-content: flex-end; gap: 6px; margin-top: 4px; }
    /* narrow (a phone, a pane beside the terminal): the action under its value */
    @container src (max-width: 520px) {
      .kv { grid-template-columns: 80px minmax(0, 1fr); }
      .a { grid-column: 2; justify-self: start; }
      .a:empty { display: none; }
    }
    @media (max-width: 820px) { :host { max-height: 75%; } .btn, select { min-height: 44px; } }
    /* the Sign-in row: its acts side by side, the form in place under it */
    .a .btns { justify-content: flex-end; }
    .si-form { display: block; margin-top: 4px; }
    .si-form bx-import-signin { margin: 0; }
    .hk { display: flex; flex-direction: column; gap: 2px; margin: 2px 0 6px; }
    .hk > span { overflow-wrap: anywhere; }
    @container src (max-width: 520px) { .a .btns { justify-content: flex-start; } }
  `;

  constructor() {
    super();
    this._item = null; this._form = null; this._busy = false; this._err = ''; this._said = '';
    this._prev = undefined; this._admin = false; this._canOpen = false; this._errAt = null; this._allowing = ''; this._allowErr = '';
    this._si = null; this._signins = null; this._siFor = '';
  }

  connectedCallback() {
    super.connectedCallback();
    this._watch();
    viewerAdmin().then((a) => {
      this._admin = a;
      // whether this shell opens a tile at a place (an older one doesn't take the event: words only)
      this._canOpen = a && !window.dispatchEvent(new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile: M.PRIVATE_HOSTS.tile, probe: true } }));
    });
  }
  disconnectedCallback() { this._off?.(); this._off = null; this._for = ''; clearTimeout(this._formTimer); super.disconnectedCallback(); }
  updated(ch) {
    if (ch.has('tile')) this._watch();
    if (ch.has('_item') || ch.has('_admin')) this._loadSignIns();
  }

  _watch() {
    const t = this.tile;
    if (!t || t === this._for) return;
    this._off?.();
    this._for = t;
    Object.assign(this, { _item: importItem(t), _form: null, _err: '', _said: '', _prev: undefined, _si: null, _signins: null, _siFor: '' });
    this._off = watchImport(t, (it) => { if (this.tile === t) { this._item = it; this.requestUpdate(); } });
    ensureImport(t).then((it) => { if (this.tile === t && it) this._item = it; });
  }

  _opts() {
    const d = this.deploying, mine = importInstalling(this.tile);
    const installing = mine || (d && this._item?.next?.commit ? { commit: this._item.next.commit, phase: d.phase || '' } : null);
    return { now: Date.now(), installing: installing ? { ...installing, phase: installing.phase || d?.phase || '' } : null, prev: this._prev || null, admin: this._admin };
  }
  get _view() { return M.sourceView(this._item, this._opts()); }

  // ---- acts ----

  async _post(route, body) {
    if (this._busy) return null;
    this._busy = true; this._err = ''; this._errAt = null; this._said = '';
    try {
      const r = await call(`imports/${route}`, { tile: this.tile, ...body });
      if (r.error) {
        this._err = r.error; this._errAt = r.body || null;
        // refused because the repository moved meanwhile: the item says so (its box), read again
        if (r.body?.refusal === 'repository-moved') loadImport(this.tile, { force: true });
        return null;
      }
      const it = itemIn(r.body);
      if (it && !('signin' in it)) {
        // an act's item lacks the sign-in GET /imports adds (D296): the one
        // before stays until the item is read again, at once
        setImportItem(this.tile, this._item?.signin ? { ...it, signin: this._item.signin } : it);
        loadImport(this.tile, { force: true });
      } else if (it) setImportItem(this.tile, it);
      // the panel's review of a version is stale once an act went through (fetch is the review's own)
      if (route !== 'fetch') this.dispatchEvent(new CustomEvent('bx-import-acted', { bubbles: true, composed: true, detail: { route } }));
      return r.body || {};
    } finally { this._busy = false; }
  }

  async _ask(spec) {
    const back = this.shadowRoot?.activeElement;
    try { return await this.frame?._ask?.(spec); } finally { back?.focus?.(); }
  }

  async _update(to) {
    const cur = this._item?.import?.current?.commit;
    const b = await this._post('update', { to, ...(cur ? { expect: cur } : {}) });
    if (!b) return null;
    if (b.deploy != null && to) setInstalling(this.tile, { commit: to });
    if (!itemIn(b)) loadImport(this.tile, { force: true });
    return b;
  }
  // updateTo(commit): the panel's review confirmed (Review and update, or Update from What
  // changes). Not `update`: that is Lit's own render step, which a method of that name replaces.
  updateTo(commit) { return this._update(commit); }

  async _diff(a) {
    const b = await this._post('fetch', { commit: a.commit });
    if (!b?.checkpoint) { if (b && !this._err) this._err = 'xbind fetched nothing to compare.'; return; }
    const can = this._item?.can?.update;
    this.dispatchEvent(new CustomEvent('bx-import-diff', { bubbles: true, composed: true,
      detail: { checkpoint: b.checkpoint, commit: a.commit, version: a.version || M.short(a.commit), update: can === true || can?.ok === true } }));
  }

  async _loadPrev() {
    const cur = this._item?.import?.current;
    const r = await call(`deployments/log?${new URLSearchParams({ tile: this.tile, deployment: 'main', limit: '20' })}`);
    this._prev = M.prevVersion(r.body?.entries || [], cur, this._item) || null;
  }

  async _more(e) {
    const anchor = e.currentTarget.getBoundingClientRect();
    if (this._prev === undefined) await this._loadPrev();
    const items = (this._view?.more || []).map((m) => ({ label: m.label, action: () => this._act(m.id) }));
    if (this.frame && items.length) this.frame._menu = { items, anchor, sheet: SHEET.matches };
  }

  // act(id): a row's, the box's or the More menu's act; false: none such for this viewer
  async _act(id) {
    const v = this._view;
    if (!v || this._busy) return false;
    const a = [...v.rows.map((r) => r.action).filter(Boolean), ...(v.box?.actions || []), ...v.more].find((x) => x.id === id);
    if (!a) return false;
    switch (id) {
      case 'check': {
        const before = this._item?.import?.current?.commit;
        const b = await this._post('check', {});
        if (b) {
          const it = itemIn(b) || this._item;
          this._said = M.checkedSaid(it, { ...this._opts(), before });
          const go = it?.installing?.commit || it?.next?.commit;
          if (b.deploy && go && go !== it?.import?.current?.commit) setInstalling(this.tile, { commit: go, tag: it.installing?.tag || it.next?.tag || '' });
        }
        return !!b;
      }
      case 'update': case 'retry': return !!(await this._update(a.to));
      case 'diff': case 'review': await this._diff(a); return true;
      case 'log': this.dispatchEvent(new CustomEvent('bx-import-log', { bubbles: true, composed: true })); return true;
      case 'hold': return !!(await this._post('settings', { hold: true }));
      case 'resume': {
        // updates install again, and xbind checks the repository at once by itself (D289)
        const b = await this._post('settings', { hold: false });
        if (b) this._said = 'Updates resumed. xbind is checking the repository now.';
        return !!b;
      }
      case 'tags': return !!(await this._post('settings', { follow: { kind: 'tags' } }));
      case 'followMoved': case 'stayMoved': return this._moved(a);
      case 'policy': return this._openPolicy();
      case 'follow': return this._openFollow();
      case 'rollback': {
        const ans = await this._ask(M.rollbackDialog(this._item, { commit: a.to, tag: this._prev?.tag }));
        if (ans?.button !== 'ok') return false;
        return !!(await this._update(a.to));
      }
      case 'detach': {
        const ans = await this._ask(M.detachDialog(this._item));
        if (ans?.button !== 'ok') return false;
        const version = M.versionText(this._item?.import?.current); // what main keeps running, said beside Resume live reload
        const b = await this._post('detach', {});
        if (!b) return false;
        await refreshFrameInfo(this.tile).catch(() => { });
        setImportItem(this.tile, null);
        this.dispatchEvent(new CustomEvent('bx-import-detached', { bubbles: true, composed: true, detail: { version } }));
        return true;
      }
      default: return false;
    }
  }

  // Follow it there ({to}: what the box showed), or Stay with the old address
  // ({stay}); a note of xbind's (a sign-in for the old host dropped) after the
  // line. 409 moved — it answers somewhere else again: the item read again,
  // its box naming where, and the person looks before following
  async _moved(a) {
    const stay = a.id === 'stayMoved', old = this._item?.import?.spec || '';
    const b = await this._post('moved', stay ? { stay: true } : { to: a.to });
    if (b) {
      this._said = [stay ? M.stayedLine(old) : M.followedLine(a.to), typeof b.note === 'string' ? b.note : ''].filter(Boolean).join(' ');
      return true;
    }
    const at = this._errAt;
    if (at?.refusal === 'moved') {
      this._err = ''; this._errAt = null;
      await loadImport(this.tile, { force: true });
      this._said = M.movedAgainLine(at.to);
    }
    return false;
  }

  // ---- the forms in place ----

  _focusForm() { this.updateComplete.then(() => this.renderRoot.querySelector('.form input, .form select')?.focus()); }

  _openPolicy() {
    const f = M.policyForm(this._item, importDefaults() || this._item?.effective);
    this._form = { kind: 'policy', choice: f.choice, wait: f.wait };
    this._focusForm();
    return true;
  }

  async _openFollow() {
    const rec = this._item?.import;
    if (!rec) return false;
    const here = M.followOptions({ source: { ...rec, follow: rec.follow }, tags: [] });
    this._form = { kind: 'follow', value: here.value, options: here.options, loading: true, error: '' };
    this._focusForm();
    return this._lookFollow(rec);
  }
  // what the repository offers now: its branches and version tags (one look, as the create dialog's);
  // a 429 or a 503 is asked again by itself once its time has passed, while the form is open
  async _lookFollow(rec) {
    clearTimeout(this._formTimer);
    // tile: the look-up runs with this tile's own sign-in (D296; an xbind from before it ignores the parameter)
    const r = await call(`imports/resolve?${new URLSearchParams({ source: rec.spec, tile: this.tile })}`);
    if (this._form?.kind !== 'follow') return true; // closed meanwhile
    const f = this._form;
    if (r.error || !r.body?.source) {
      const wait = M.waitOf(r);
      this._form = { ...f, loading: false, error: r.error || '', marker: r.body?.marker || '', host: r.body?.host || '', again: wait };
      if (wait) {
        const tick = () => {
          const cur = this._form;
          if (cur?.kind !== 'follow' || !cur.again) return;
          if (cur.again <= 1) { this._form = { ...cur, again: 0, loading: true, error: '' }; this._lookFollow(rec); return; }
          this._form = { ...cur, again: cur.again - 1 };
          this._formTimer = setTimeout(tick, 1000);
        };
        this._formTimer = setTimeout(tick, 1000);
      }
      return true;
    }
    const o = M.followOptions({ ...r.body, source: { ...r.body.source, follow: rec.follow } });
    this._form = { ...f, loading: false, error: '', marker: '', host: '', again: 0, value: f.value || o.value, options: o.options };
    return true;
  }

  async _save() {
    const f = this._form;
    if (!f) return false;
    const body = f.kind === 'policy' ? { policy: M.policyBody(f.choice, f.wait) } : { follow: M.followOf(f.value) };
    const b = await this._post('settings', body);
    if (!b) return false;
    this._closeForm(f.kind);
    return true;
  }
  _closeForm(kind) {
    this._form = null;
    this.updateComplete.then(() => this.renderRoot.querySelector(`[data-act="${kind === 'policy' ? 'policy' : 'follow'}"]`)?.focus());
  }

  _formKeys(e) {
    if (e.key !== 'Escape') return;
    e.stopPropagation(); e.preventDefault();
    this._closeForm(this._form?.kind);
  }

  _policyForm() {
    const f = this._form, form = M.policyForm(this._item, importDefaults() || this._item?.effective);
    return html`<div class="form" role="group" aria-label="Updates" @keydown=${(e) => this._formKeys(e)}>
      ${form.options.map((o) => html`<label class="r"><input type="radio" name="upd" value=${o.value} .checked=${f.choice === o.value}
        @change=${() => { this._form = { ...f, choice: o.value }; }}><span>${o.label}</span></label>`)}
      ${f.choice === 'auto' ? html`<div class="wait"><label for="wait" class="k">Wait</label>
          <select id="wait" @change=${(e) => { this._form = { ...this._form, wait: e.target.value }; }}>
            ${M.choices(M.WAITS, f.wait).map((w) => html`<option value=${w.value} ?selected=${w.selected}>${w.label}</option>`)}</select></div>
        <span class="sub">${form.hint}</span>` : nothing}
      <div class="fb"><button class="btn" @click=${() => this._closeForm('policy')}>Cancel</button>
        <button class="btn primary" ?disabled=${this._busy} @click=${() => this._save()}>Save</button></div>
    </div>`;
  }

  _followForm() {
    const f = this._form;
    return html`<div class="form" role="group" aria-label="Follows" @keydown=${(e) => this._formKeys(e)}>
      <select aria-label="What it follows" @change=${(e) => { this._form = { ...this._form, value: e.target.value }; }}>
        ${f.options.map((o) => html`<option value=${o.value} ?selected=${o.value === f.value}>${o.label}</option>`)}</select>
      ${f.loading ? html`<span class="sub"><bx-icon name="wait"></bx-icon> ${M.WORDS.lookup}…</span>` : nothing}
      ${f.error ? html`<span class="sub" data-form-error>${f.error}</span>` : nothing}
      ${f.again ? html`<span class="sub" data-retry>${M.retryLine(f.again)}</span>` : nothing}
      ${this._hint(M.adminLine(f.error, this._admin), M.hostToAllow(f, this._admin),
        () => { this._form = { ...this._form, loading: true, error: '', marker: '', host: '' }; return this._lookFollow(this._item?.import); })}
      <span class="sub">Saving checks the repository at once, and installs what it then follows.</span>
      <div class="fb"><button class="btn" @click=${() => this._closeForm('follow')}>Cancel</button>
        <button class="btn primary" ?disabled=${this._busy} @click=${() => this._save()}>Save</button></div>
    </div>`;
  }

  // ---- the Sign-in row (D296) ----

  get _siRow() { return SI.signInRow(this._item, { admin: this._admin, vault: this._signins?.vault, full: this._signinFull() }); }
  // the row's sign-in in full (its public key, host keys, prefix), from the lists this viewer may read
  _signinFull(id = this._item?.signin?.id) { return (this._signins?.list || []).find((s) => s.id === id) || null; }
  // the tile's sign-ins and the vault (who may change its import settings), and the workspace's (an admin):
  // asked when the item says something of sign-ins, once per state of it
  async _loadSignIns() {
    const it = this._item, sg = it?.signin, c = it?.state?.check?.signin;
    if (!it?.import || (!sg && !c)) { this._signins = null; this._siFor = ''; return; }
    const key = JSON.stringify([it.tile, sg, c, this._admin]);
    if (key === this._siFor) return;
    this._siFor = key;
    const set = it.can?.settings === true || it.can?.settings?.ok === true, t = this.tile;
    const [own, ws] = await Promise.all([set ? call(`imports/signins?${new URLSearchParams({ tile: t })}`) : null,
      this._admin && sg?.scope === 'workspace' ? call('imports/signins') : null]);
    if (this.tile !== t || this._siFor !== key) return;
    this._signins = { vault: own?.body?.vault || ws?.body?.vault || '', list: [...(own?.body?.signins || []), ...(ws?.body?.signins || [])] };
  }

  async _siAct(id) {
    const r = this._siRow;
    if (!r || this._busy) return false;
    const sg = r.signin || this._item?.signin;
    switch (id) {
      case 'signin-replace': case 'signin-new':
        if ((r.offer?.kind || sg?.kind) === 'ssh') { this._si = { kind: 'key', offer: r.offer || { kind: 'ssh', host: sg.host, prefix: '' } }; return true; }
        this._si = { kind: 'token', offer: r.offer || { kind: 'token', host: sg?.host || '', prefix: '' } };
        return true;
      case 'signin-show': {
        if (this._si?.kind === 'show') { this._si = null; return true; }
        if (!this._signinFull(sg?.id)) { this._siFor = ''; await this._loadSignIns(); }
        this._si = { kind: 'show', signin: this._signinFull(sg?.id) || sg };
        return true;
      }
      case 'signin-remove': {
        this._busy = true; this._err = ''; this._said = '';
        const b = await fetch(`/api/xbin/imports/signins/${encodeURIComponent(sg.id)}`, { method: 'DELETE' }).then(async (x) => (x.ok ? null : (await x.json().catch(() => ({}))).error || `error ${x.status}`), (e) => String(e?.message || e));
        this._busy = false;
        if (b) { this._err = b; return false; }
        this._si = null;
        this._said = 'The sign-in is removed.';
        await loadImport(this.tile, { force: true });
        return true;
      }
      case 'signin-hostkey': return this._hostKeys(sg);
      case 'signin-newkey': this._si = { kind: 'newkey', offer: { kind: 'ssh', host: sg.host, prefix: '' } }; return true;
      case 'signin-manage': window.dispatchEvent(new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile: M.PRIVATE_HOSTS.tile, at: 'settings/signins' } })); return true;
      default: return false;
    }
  }
  // Look at the new key: the keys the host presents now beside those the sign-in trusts
  async _hostKeys(sg) {
    this._busy = true; this._err = '';
    const r = await call(`imports/signins/${encodeURIComponent(sg.id)}/hostkey`, {});
    this._busy = false;
    if (r.error) { this._err = r.error; return false; }
    this._si = { kind: 'hostkey', signin: sg, view: SI.hostKeysView(r.body) };
    return true;
  }
  // Trust the new key: exactly the keys shown, then a check
  async _trust() {
    const f = this._si;
    if (f?.kind !== 'hostkey' || this._busy) return false;
    this._busy = true; this._err = '';
    const r = await call(`imports/signins/${encodeURIComponent(f.signin.id)}/hostkey`, { fingerprints: f.view.fingerprints });
    this._busy = false;
    if (r.error) { this._err = r.error; if (r.status === 409) await this._hostKeys(f.signin); return false; }
    this._si = null;
    return this._act('check');
  }
  // Make the new key: the tile's key made again (post-quantum, the host takes it now) and shown, Check again under it
  async _newKey() {
    const f = this._si;
    if (f?.kind !== 'newkey' || this._busy) return false;
    this._busy = true; this._err = '';
    const r = await call('imports/signins', SI.keyBody('tile', { tile: this.tile }));
    this._busy = false;
    if (r.error) { this._err = r.error; return false; }
    this._si = { kind: 'key', offer: f.offer, signin: r.body?.signin || null };
    return true;
  }
  // a sign-in made in place: a token's is checked at once; a key's once the person added it (Check again)
  async _siMade(sg) {
    if (sg?.kind === 'token') { this._si = null; await this._act('check'); }
  }
  async _siAgain() { this._si = null; await this._act('check'); }

  _siForm(r) {
    const f = this._si;
    if (!f) return nothing;
    const close = html`<button class="btn quiet" data-act="signin-cancel" @click=${() => { this._si = null; }}>${SI.SIGNIN.cancel}</button>`;
    if (f.kind === 'show') {
      return html`<span class="si-form" data-signin-show><bx-import-signin mode="show" .signin=${f.signin}></bx-import-signin></span>`;
    }
    if (f.kind === 'hostkey') {
      const v = f.view, list = (l) => l.map((k) => html`<span><span class="mono">${k.fingerprint}</span> <span class="muted">${k.type}</span></span>`);
      return html`<span class="si-form" data-signin-hostkeys>
        <span class="sub">${SI.SIGNIN.trusted}</span><span class="hk" data-trusted>${list(v.trusted)}</span>
        <span class="sub">${SI.SIGNIN.presents}</span><span class="hk" data-now>${list(v.now)}</span>
        <span class="sub">${v.says}</span>
        <span class="btns">${v.same ? nothing : html`<button class="btn primary" data-act="signin-trust" ?disabled=${this._busy} @click=${() => this._trust()}>${SI.SIGNIN.trustNewKey}</button>`}${close}</span></span>`;
    }
    if (f.kind === 'newkey' && !f.go) {
      return html`<span class="si-form" data-signin-newkey><span class="sub">${SI.newKeyLine(f.offer.host)}</span>
        <span class="btns"><button class="btn primary" data-act="signin-newkey-go" ?disabled=${this._busy} @click=${() => this._newKey()}>${this._busy ? SI.SIGNIN.making : SI.SIGNIN.makeNewKey}</button>${close}</span></span>`;
    }
    return html`<span class="si-form" data-signin-form-in-place><bx-import-signin mode="tile" .tile=${this.tile} .offer=${f.offer} .signin=${f.signin || null}
        .refused=${r?.state === 'refused' && f.kind === 'token' ? r.signin : null}
        @bx-signin-made=${(e) => this._siMade(e.detail?.signin)} @bx-signin-again=${() => this._siAgain()}></bx-import-signin>
      <span class="btns">${close}</span></span>`;
  }

  // a failed check whose sentence the Sign-in row says already, with its act: no second box of the same words
  _saidBySignIn(v) {
    return v?.kind === 'checkFailed' && ['needed', 'refused', 'hostkey', 'sealed'].includes(this._siRow?.state);
  }

  _siRowHtml(r) {
    if (!r) return nothing;
    return html`<span class="k">${r.label}</span>
      <span class=${'v' + (r.tone ? ' ' + r.tone : '')} data-row="signin" data-signin-state=${r.state} title=${r.title || nothing}>
        <span class="line"><span>${parts(r.parts)}</span></span>
        ${r.sub ? html`<span class="sub" data-signin-sub>${r.sub}</span>` : nothing}
        ${r.pq ? html`<span class="sub" data-signin-pq>${r.pq.line} <button class="btn quiet" data-act=${r.pq.action.id} ?disabled=${this._busy} @click=${() => this._siAct(r.pq.action.id)}>${r.pq.action.label}</button></span>` : nothing}
        ${this._siForm(r)}
      </span>
      <span class="a">${r.actions.length ? html`<span class="btns">${r.actions.map((a) => html`<button class="btn" data-act=${a.id} ?disabled=${this._busy}
        aria-pressed=${a.id === 'signin-show' ? String(this._si?.kind === 'show') : nothing} @click=${() => this._siAct(a.id)}>${a.id === 'signin-show' && this._si?.kind === 'show' ? SI.SIGNIN.hideKey : a.label}</button>`)}</span>` : nothing}</span>`;
  }

  // ---- rendering ----

  _btn(a, primary = false) {
    return html`<button class=${'btn' + (primary || a.primary ? ' primary' : '')} data-act=${a.id} ?disabled=${this._busy} @click=${() => this._act(a.id)}>${a.label}</button>`;
  }

  // _hint(line, host, again): under a refusal of a private host, for a
  // workspace admin, the one button that allows host and then looks again
  // (again: a check, or the form's look-up; D295); without a host — a
  // sentence of an xbind before D295 — line, with the admin console opened
  // at its setting when this shell does that
  _hint(line, host, again) {
    if (host) {
      const busy = this._allowing === host;
      return html`<span class="hint" data-allow-host=${host}><span><button class="btn" data-act="allow-host" ?disabled=${busy || this._busy}
          @click=${() => this._allow(host, again)}>${busy ? M.ALLOW_HOSTS.allowing(host) : M.ALLOW_HOSTS.button(host)}</button></span>
        ${this._allowErr ? html`<span role="alert" data-allow-error>${this._allowErr}</span>` : nothing}</span>`;
    }
    if (!line) return nothing;
    return html`<span class="hint" data-admin-line>${line}
      ${this._canOpen ? html`<span><button class="btn" data-act="open-admin" @click=${() => this._openAdmin()}>${M.PRIVATE_HOSTS.open}</button></span>` : nothing}</span>`;
  }
  // the one click: the host on the workspace's list, then a look again
  async _allow(host, again) {
    if (this._allowing) return;
    this._allowing = host; this._allowErr = '';
    const r = await M.allowHost(host);
    this._allowing = '';
    if (!r.ok) { this._allowErr = M.ALLOW_HOSTS.failed(r.error); return; }
    this._err = ''; this._errAt = null;
    await (again || (() => this._checkAgain()))();
  }
  // a check, when this viewer has it; else the item read again
  async _checkAgain() {
    if (!(await this._act('check'))) await loadImport(this.tile, { force: true });
  }
  _openAdmin() {
    window.dispatchEvent(new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile: M.PRIVATE_HOSTS.tile, at: M.PRIVATE_HOSTS.at } }));
  }

  _row(r) {
    const form = this._form && ((this._form.kind === 'policy' && r.id === 'updates') || (this._form.kind === 'follow' && r.id === 'follows'));
    const text = r.href
      ? html`<a class="repo mono" href=${r.href} target="_blank" rel="noopener" title="Open the repository">${r.parts[0]?.mono}<bx-icon name="popout"></bx-icon></a>`
      : parts(r.parts);
    return html`<span class="k">${r.label}</span>
      <span class=${'v' + (r.tone ? ' ' + r.tone : '')} data-row=${r.id} title=${r.title || nothing}>
        <span class="line"><span>${text}</span>${r.subject ? html`<span class="subj">${r.subject}</span>` : nothing}</span>
        ${r.sub ? html`<span class="sub" data-sub>${Array.isArray(r.sub) ? parts(r.sub) : r.sub}</span>` : nothing}
        ${this._hint(r.hint, r.allow)}
        ${form ? (this._form.kind === 'policy' ? this._policyForm() : this._followForm()) : nothing}
      </span>
      <span class="a">${r.action && !form ? html`<button class="btn" data-act=${r.action.id} ?disabled=${this._busy}
        @click=${() => this._act(r.action.id)}>${r.action.label}</button>` : nothing}</span>`;
  }

  _box(b, kind) {
    if (!b) return nothing;
    const icon = KIND_GLYPH[kind] || GLYPH[b.tone] || 'info';
    return html`<div class=${'box' + (b.tone ? ' ' + b.tone : '')} data-state=${kind} role=${b.tone === 'danger' ? 'alert' : 'status'}>
      <bx-icon name=${icon}></bx-icon>
      <div class="bb">
        ${b.title ? html`<div class="bt">${b.title}</div>` : nothing}
        ${b.version ? html`<div class="bv"><span class="mono">${b.version.text}</span>${b.version.subject ? html`<span>${b.version.subject}</span>` : nothing}</div>` : nothing}
        <div title=${b.title2 || nothing}>${parts(b.parts)}</div>
        ${b.sub ? html`<div>${parts(b.sub)}</div>` : nothing}
        ${b.phase ? html`<div class="muted">${b.phase}</div>` : nothing}
        ${this._hint(b.hint, b.allow)}
        ${b.actions.length ? html`<div class="btns">${b.actions.map((a) => this._btn(a))}</div>` : nothing}
      </div>
    </div>`;
  }

  render() {
    const v = this._view;
    if (!v) return nothing;
    return html`<section aria-label="Source">
      <div class="sh"><span class="h">${M.WORDS.title}</span><span class="grow"></span>
        ${v.more.length ? html`<button class="btn quiet" data-act="more" aria-haspopup="menu" ?disabled=${this._busy}
          @click=${(e) => this._more(e)}>${M.WORDS.more}<bx-icon class="caret" name="caret-down"></bx-icon></button>` : nothing}</div>
      <div class="kv">${v.rows.map((r) => html`${this._row(r)}${r.id === (v.rows.some((x) => x.id === 'folder') ? 'folder' : 'repo') ? this._siRowHtml(this._siRow) : nothing}`)}</div>
      ${this._saidBySignIn(v) ? nothing : this._box(v.box, v.kind)}
      ${v.note ? html`<p class="note">${v.note}</p>` : nothing}
      ${this._err ? html`<div class="err" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>${this._hint(M.adminLine(this._err, this._admin), M.hostToAllow({ ...(this._errAt || {}), error: this._err }, this._admin))}` : nothing}
      <div class="said" aria-live="polite">${this._said}</div>
    </section>`;
  }

  testApi() {
    const el = this;
    return {
      get view() {
        const v = el._view;
        if (!v) return null;
        return { kind: v.kind, boxShown: !!v.box && !el._saidBySignIn(v), rows: v.rows.map((r) => ({ id: r.id, label: r.label, text: M.plain(r.parts), subject: r.subject || '', sub: M.plain(r.sub), hint: r.hint || '', action: r.action?.label || '' })),
          box: v.box ? { title: v.box.title || '', text: M.plain(v.box.parts), sub: v.box.sub ? M.plain(v.box.sub) : '', hint: v.box.hint || '', allow: v.box.allow || '', actions: v.box.actions.map((a) => a.label) } : null,
          more: v.more.map((m) => m.label), note: v.note };
      },
      get signin() {
        const r = el._siRow, f = el._si;
        return r ? { state: r.state, text: M.plain(r.parts), actions: r.actions.map((a) => a.label), pq: r.pq?.line || '', vault: el._signins?.vault ?? null,
          form: f ? f.kind : '', key: f?.kind === 'show' ? SI.keyView(f.signin) : null, hostKeys: f?.kind === 'hostkey' ? f.view : null } : null;
      },
      signinAct: (id) => el._siAct(id),
      act: (id) => el._act(id),
      refresh: () => loadImport(el.tile, { force: true }), // the item again, as an imports event does
      openMore: () => el.renderRoot.querySelector('[data-act="more"]')?.click(),
      get form() { return el._form ? { ...el._form } : null; },
      setPolicy(choice, wait) { if (el._form?.kind === 'policy') el._form = { ...el._form, choice, ...(wait ? { wait } : {}) }; },
      setFollow(value) { if (el._form?.kind === 'follow') el._form = { ...el._form, value }; },
      save: () => el._save(),
      cancel: () => el._closeForm(el._form?.kind),
      text() { return (el.renderRoot?.textContent || '').replace(/\s+/g, ' ').trim(); },
      get error() { return el._err || null; },
      get said() { return el._said || ''; },
      get busy() { return !!el._busy; },
    };
  }
}
if (!customElements.get('bx-import-source')) customElements.define('bx-import-source', BxImportSource);
