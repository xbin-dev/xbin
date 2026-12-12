/**
 * shell-import.js — the shell's "Create a new tile" dialog with its second
 * tab, Import from git (D290): a tile whose code is a git repository's, or
 * a folder of one, kept up to date by xbind (docs/protocol/imports.md).
 *
 *   newTileDialog(s)  what bx-shell.js renders while s._create is set: the
 *                     blank tile's <bx-dialog> exactly as before, its two
 *                     tabs in the dialog's head; or, on the second tab,
 *                     <bx-import-tile>
 *
 * The tabs are a tablist (←/→, Home and End choose as they move); the
 * choice is not remembered — every open starts on New blank tile. The tab
 * is there only when this xbind answers GET /api/xbin/imports/resolve: an
 * older one answers a plain 404 or 405 (compat.md: detected by its answer,
 * never its version), and someone who may not look a repository up a 401 or
 * 403; then the dialog is today's, byte for byte.
 *
 * Import from git: the Repository field looks the source up at once on a
 * paste or Enter, and after 700 ms of quiet while a person types (a newer
 * look-up replaces an older one's answer; the field keeps the focus
 * throughout; import-model.js Lookup keeps it well inside what xbind lets a
 * person ask, and asks again by itself after a 429), and shows what it found —
 * title, repository, folder, what it follows (a choice: the default branch,
 * version tags, a tag pinned), the version, backend, what it asks for — or
 * why not, under the field — xbind's sentence whole. A pasted https:// or
 * git:// address shows in the field the short way xbind records it
 * (github.com/acme/tiles; D297, import-model.js canonicalSource), the hint
 * line saying so; under a refusal of a
 * private host a workspace admin also gets one button, Allow imports from
 * <host>, which adds the host to the workspace's list and looks again
 * (D295; an xbind from before it: where they allow private hosts, with a
 * button that opens the admin console there, D293). Name and owner follow
 * the blank tab's rules.
 * A look-up a host refused because the repository is private (or isn't
 * there: git can't tell) opens the sign-in form under the sentence (D296,
 * /vendor/bx-import-signin.js): a user name and a token for an https
 * address, an ssh key xbind makes for an ssh one; the sign-in made is a
 * draft of the person's (or, for a workspace admin who picks it, the
 * workspace's), the look-up runs again with it by itself, and the import
 * takes it — the card says which, with Remove. An xbind without sign-ins
 * (no such module, or 404 for /imports/signins) leaves the sentence alone.
 * Enter with a tile found and a name imports (one act from paste to tile);
 * the dialog stays open, the Import button counting the seconds, until
 * xbind answers; then the tile is placed on the screen as a blank tile is
 * and its window opens on the Deploy panel. Closing it while the import
 * runs leaves the import going: the tile appears in the sidebar. The act
 * imports the commit the card showed (`commit`, D297): when the repository
 * names another by then (409 moved) the dialog looks again by itself and
 * says the repository changed since; the person imports once more. A typed
 * address that redirects is looked up where it leads (the card says from
 * where, under Repository), and that address is what the import records.
 *
 * Its words and the look-up are xbind's /vendor/import-model.js, imported
 * only once the route answered (an older xbind has no such module); this
 * file imports nothing new at load, so a current shell on an older xbind
 * loads as before.
 */
import { LitElement, html, css, nothing } from 'lit';
import { BxDialog } from '/vendor/bx-dialog.js';
import '/vendor/bx-icons.js';

const TABS = [['blank', 'New blank tile'], ['import', 'Import from git']];
const HINT = 'A repository, or a folder in one. Add @branch or @v1.2.0 to choose what it follows.';

// whether this xbind imports from git: null until its answer
let present = null, probing = null;
function probe(s) {
  probing ??= fetch('/api/xbin/imports/resolve?source=', { cache: 'no-store' }).then(async (r) => {
    const b = await r.json().catch(() => null);
    // 501: an xbind built without a git source answers every look-up so
    present = !((r.status === 404 || r.status === 405) && !b?.error) && r.status !== 401 && r.status !== 403 && r.status !== 501;
  }, () => { probing = null; }).then(() => s.requestUpdate());
  return probing;
}

let model = null; // /vendor/import-model.js, once the route answered
const loadModel = () => (model ??= import('/vendor/import-model.js').catch((e) => { model = null; throw e; }));
// /vendor/import-signin.js (the words) with <bx-import-signin> defined, once a
// refusal offers a sign-in (D296): null when this xbind has none
let signInMod = null;
const loadSignIn = () => (signInMod ??= Promise.all([import('/vendor/import-signin.js'), import('/vendor/bx-import-signin.js')]).then(([w]) => w, () => null));

// the tabs: a tablist, the selected one in the tab order, arrows choose
function tabs(s, cur, slot) {
  return html`<div class="ntabs" role="tablist" aria-label="What to create" slot=${slot || nothing}>
    ${TABS.map(([id, label]) => html`<button type="button" role="tab" class="ntab" data-tab=${id} aria-selected=${String(cur === id)} tabindex=${cur === id ? '0' : '-1'}
      @click=${() => choose(s, id, false)} @keydown=${(e) => tabKeys(s, e, cur)}>${label}</button>`)}
  </div>`;
}
function tabKeys(s, e, cur) {
  const i = TABS.findIndex(([id]) => id === cur);
  const to = { ArrowLeft: i - 1, ArrowRight: i + 1, Home: 0, End: TABS.length - 1 }[e.key];
  if (to === undefined) return;
  e.preventDefault();
  choose(s, TABS[(to + TABS.length) % TABS.length][0], true);
}
// choose(s, tab, keys): the other tab; from the keyboard the focus stays on the tabs,
// from a click it goes where the tab starts (the name, the repository)
function choose(s, tab, keys) {
  if (!s._create || (s._create.tab || 'blank') === tab || s.renderRoot.querySelector('bx-import-tile')?.importing) return; // an import running keeps its tab
  s._create = { ...s._create, tab };
  if (!keys) return;
  s.updateComplete.then(() => requestAnimationFrame(() => {
    const el = tab === 'import' ? s.renderRoot.querySelector('bx-import-tile')?.renderRoot : s.renderRoot.querySelector('bx-dialog');
    el?.querySelector('[role="tab"][aria-selected="true"]')?.focus();
  }));
}

// The blank tab's tabs live in the shell's own tree (slotted into the
// dialog's head), so their rules are here, beside them.
const BLANK_TABS_CSS = html`<style>
  .ntabs { display: flex; gap: 0; margin: 0 0 12px; border-bottom: 1px solid var(--bx-border, #33353F); }
  .ntabs button.ntab { padding: 0 12px; min-height: var(--bx-row, 28px); border: 0; border-bottom: 2px solid transparent; margin-bottom: -1px;
    border-radius: 0; background: none; color: var(--bx-muted, #A3A6B6); font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); cursor: pointer; }
  .ntabs button.ntab:hover { color: var(--bx-text, #E9EAF0); }
  .ntabs button.ntab[aria-selected="true"] { color: var(--bx-text, #E9EAF0); border-bottom-color: var(--bx-accent, #8C9BFF); font-weight: 600; }
  .ntabs button.ntab:focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: -3px; }
</style>`;

export function newTileDialog(s) {
  const c = s._create;
  if (present === null) probe(s);
  if (present && c.tab === 'import') return html`<bx-import-tile open .shell=${s} .spec=${c}></bx-import-tile>`;
  return html`<bx-dialog open .spec=${c} @bx-dialog-resolve=${(e) => s._onNewTile(e.detail)}>${present
    ? html`<div slot="head">${BLANK_TABS_CSS}${tabs(s, 'blank')}</div>` : nothing}</bx-dialog>`;
}

const parts = (list) => (list || []).map((p) => (typeof p === 'string' ? p : html`<span class="mono">${p.mono}</span>`));
const clock = (ms) => { const t = Math.max(0, Math.floor(ms / 1000)); return `${Math.floor(t / 60)}:${String(t % 60).padStart(2, '0')}`; };

class BxImportTile extends LitElement {
  static properties = {
    shell: { attribute: false },
    spec: { attribute: false },   // the dialog's spec (s._create): owner, fixed, at, near
    open: { type: Boolean, reflect: true },
    _text: { state: true },       // the Repository field
    _look: { state: true },       // the look-up's last state: {state: 'idle'|'busy'|'found'|'error', answer?, lines?}
    _answer: { state: true },     // the last answer that found a tile, for the field's text
    _follow: { state: true },     // the Follows select's value
    _name: { state: true },
    _owner: { state: true },
    _busy: { state: true },       // the import's start (ms), 0 while none runs
    _err: { state: true },        // the import's refusal
    _ready: { state: true },      // the model module loaded
    _allowing: { state: true },   // the host the admin's one click is allowing ('' none)
    _allowErr: { state: true },   // why it wasn't allowed
    _short: { state: true },      // the field showed the short way (D297): {from, to, parts, keep?}; null none
    _SI: { state: true },         // /vendor/import-signin.js, once a refusal offered a sign-in (D296)
    _offer: { state: true },      // the look-up's state that offered the sign-in form: it stays while the look-up runs again
    _signin: { state: true },     // the sign-in made here (metadata): a draft the look-up and the import send, or the workspace's
    _changed: { state: true },    // the import was refused, the repository changed since the look-up (409 moved): its line; '' none
  };

  // <bx-dialog>'s look (the same box, fields and buttons), with the tabs,
  // the field's look-up mark, the found card and the elapsed import
  static styles = [BxDialog.styles, css`
    /* anchored by its top: the card appearing below the field never moves the field */
    .box { top: max(16px, calc(42% - 120px)); transform: translateX(-50%); max-height: calc(100% - max(16px, calc(42% - 120px)) - 16px); }
    @media (max-height: 640px) { .box { top: 16px; max-height: calc(100% - 32px); } }
    .ntabs { display: flex; margin: 0 0 12px; border-bottom: 1px solid var(--bx-border, #33353F); }
    button.ntab { padding: 0 12px; min-height: var(--bx-row, 28px); border: 0; border-bottom: 2px solid transparent; margin-bottom: -1px; border-radius: 0;
      background: none; color: var(--bx-muted, #A3A6B6); font-weight: 400; }
    button.ntab:hover { background: none; color: var(--bx-text, #E9EAF0); }
    button.ntab[aria-selected="true"] { color: var(--bx-text, #E9EAF0); border-bottom-color: var(--bx-accent, #8C9BFF); font-weight: 600; }
    button.ntab:focus-visible { outline-offset: -3px; box-shadow: none; }
    label:first-of-type { margin-top: 0; }
    .field { position: relative; }
    .field input { padding-right: 32px; }
    .field .look { position: absolute; right: 8px; top: 50%; transform: translateY(-50%); display: inline-flex; color: var(--bx-muted, #A3A6B6); }
    .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
    .hint { margin: 4px 0 0; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .mono { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); font-size: var(--bx-mono-size, 13px); }
    .err { display: flex; flex-direction: column; gap: 4px; }
    .err .l { display: flex; gap: 6px; align-items: baseline; }
    .err .l > span { min-width: 0; overflow-wrap: anywhere; }
    .err bx-icon { margin-right: 0; flex: none; }
    /* what follows a refusal: when xbind looks again, where an admin allows a private host */
    .after { margin: 4px 0 0; padding-left: 22px; color: var(--bx-muted, #A3A6B6); overflow-wrap: anywhere; }
    .after button { margin: 6px 0 0; }
    /* the field showed the short way: Keep git:// puts back what was typed */
    .hint button.link { min-height: 0; margin: 0 0 0 8px; padding: 0; border: 0; background: none; color: var(--bx-link, #8C9BFF); font: inherit; letter-spacing: inherit; text-decoration: underline; cursor: pointer; }
    .hint button.link:hover { background: none; color: var(--bx-text, #E9EAF0); }
    .card { margin: 12px 0 0; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); }
    .card.stale { opacity: .6; }
    .card .ct { padding: 6px 12px; font: var(--bx-font-title, 780 17.5px/22px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); border-bottom: 1px solid var(--bx-border, #33353F); overflow-wrap: anywhere; }
    .card .kv { display: grid; grid-template-columns: 88px minmax(0, 1fr); gap: 0 12px; padding: 4px 12px 8px; align-items: baseline; }
    .card .k { color: var(--bx-muted, #A3A6B6); padding: 4px 0; }
    .card .v { padding: 4px 0; min-width: 0; overflow-wrap: anywhere; display: flex; flex-wrap: wrap; gap: 0 12px; align-items: baseline; }
    .card .v select { margin: -2px 0; }
    .card .v .sub { flex-basis: 100%; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .card .v button.link, .after button.link { min-height: 0; margin: 0; padding: 0; border: 0; background: none; color: var(--bx-link, #8C9BFF); font: inherit; letter-spacing: inherit; font-weight: 400; text-decoration: underline; cursor: pointer; }
    .card .v button.link:hover { background: none; color: var(--bx-text, #E9EAF0); }
    .stale { opacity: .6; }
    .card label.k { display: block; margin: 0; font: inherit; text-transform: none; letter-spacing: 0; }
    .notes { margin: 0; padding: 0 12px 8px; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .notes div + div { margin-top: 2px; }
    .owner { margin: 8px 0 0; color: var(--bx-muted, #A3A6B6); }
    .msg.upd { margin: 12px 0 0; color: var(--bx-muted, #A3A6B6); }
    .msg.changed { margin: 8px 0 0; color: var(--bx-warn, #F2994A); overflow-wrap: anywhere; }
    button[disabled] { opacity: .55; cursor: default; }
    button.primary[disabled]:hover { background: var(--bx-accent, #8C9BFF); }
    input[readonly], select:disabled { opacity: .7; }
  `];

  constructor() {
    super();
    this._text = ''; this._look = { state: 'idle' }; this._answer = null; this._follow = ''; this._name = ''; this._owner = null;
    this._busy = 0; this._err = ''; this._errAt = null; this._ready = false; this._defaults = undefined; this._lookup = null; this._tick = 0;
    this._allowing = ''; this._allowErr = '';
    this._short = null; this._asTyped = false; this._changed = '';
    this._SI = null; this._offer = null; this._signin = null; this._imported = false;
    this._onKey = (e) => { if (e.key === 'Escape') { e.stopPropagation(); this._close(); } };
  }

  connectedCallback() {
    super.connectedCallback();
    document.addEventListener('keydown', this._onKey, true);
    loadModel().then((M) => {
      this._M = M;
      this._lookup = new M.Lookup({ get: (t, ref, signal) => this._resolve(t, ref, signal), onState: (st) => this._state(st), shape: (t) => this._shape(t) });
      this._ready = true;
      if (this._text) this._lookup.input(this._text);
    }, () => { this._err = 'This xbind\'s import words didn\'t load. Reload the page and try again.'; });
    fetch('/api/xbin/imports', { cache: 'no-store' }).then((r) => (r.ok ? r.json() : null)).then((d) => { this._defaults = d?.defaults || null; }, () => { this._defaults = null; });
    this.updateComplete.then(() => this.renderRoot.querySelector('#src')?.focus());
  }
  disconnectedCallback() {
    document.removeEventListener('keydown', this._onKey, true);
    if (!this._busy) this._dropDraft(); // (an import under way takes it)
    this._lookup?.stop();
    clearInterval(this._tick);
    super.disconnectedCallback();
  }

  async _resolve(text, ref, signal) {
    const sg = this._draftFor(text);
    const q = new URLSearchParams({ source: text, ...(ref ? { ref } : {}), ...(sg ? { signin: sg.id } : {}) });
    const r = await fetch(`/api/xbin/imports/resolve?${q}`, { cache: 'no-store', signal });
    return { status: r.status, body: await r.json().catch(() => null), retryAfter: r.headers.get('Retry-After') };
  }

  // a look-up's state: a found tile fills the card, the name and Follows
  _state(st) {
    this._look = st;
    if (st.state === 'error') this._offerFrom(st);
    if (st.state !== 'found') { if (st.state !== 'busy') this._answer = null; return; }
    this._offer = null;
    const M = this._M, a = st.answer, keepName = this._answer && this._name && this._answer.source?.spec === a.source?.spec;
    const chosen = keepName && this._follow; // the same source looked up again for a Follows change: the person's choice stands
    this._answer = { ...a, text: st.text, signin: this._usedFor(st.text) };
    this._follow = chosen && M.followOptions(a).options.some((o) => o.value === chosen) ? chosen : M.followOptions(a).value;
    if (!keepName) this._name = M.tileName(a, (this.shell?._components || []).map((c) => c.path));
    this._err = '';
  }

  _input(e) {
    this._text = e.target.value;
    this._err = ''; this._allowErr = ''; this._offer = null;
    if (!this._text.trim()) this._asTyped = false;
    if (this._answer && this._answer.text !== this._text.trim()) { this._answer = null; this._changed = ''; }
    if (this._look.state === 'error') this._look = { state: 'idle' }; // what was said of the old text goes with it
    // a paste (or a drop) asks at once; typing after a pause
    this._lookup?.input(this._text, { paste: e.inputType === 'insertFromPaste' || e.inputType === 'insertFromDrop' });
  }

  // the field shows the short form of what was pasted, or typed once typing
  // pauses (D297; an older xbind's model has no such rule: the text stays),
  // the caret where it was, and the hint line says so; after Keep git:// it
  // shows what is typed
  _shape(t) {
    const M = this._M;
    if (this._asTyped || !M?.canonicalSource || this._text.trim() !== t) return t;
    const to = M.canonicalSource(t);
    if (to === t) return t;
    const el = this.renderRoot?.querySelector('#src');
    const caret = M.caretAfter(this._text, to, el?.selectionStart ?? undefined);
    this._short = { from: t, to, ...M.shortLine(t, to) };
    this._text = to;
    if (el) { el.value = to; try { el.setSelectionRange(caret, caret); } catch { /* not focused */ } }
    return to;
  }
  _keepTyped() {
    const s = this._short;
    if (!s) return;
    this._asTyped = true; this._short = null;
    this._input({ target: { value: s.from } });
    this._lookup?.now(s.from);
    this.updateComplete.then(() => this.renderRoot.querySelector('#src')?.focus());
  }
  _hint() {
    const s = this._short;
    if (!s || this._text.trim() !== s.to) return HINT;
    return html`<span data-short>${parts(s.parts)}</span>${s.keep ? html`<button type="button" class="link" data-act="keep-typed" @click=${() => this._keepTyped()}>${s.keep}</button>` : nothing}`;
  }

  _fieldKeys(e) {
    if (e.key !== 'Enter') return;
    e.preventDefault();
    const t = this._text.trim();
    if (this._found && this._answer.text === t) this._import();
    else this._lookup?.now(t);
  }

  _followChanged(v) {
    this._follow = v;
    if (this._answer) this._lookup?.now(this._answer.text, this._M.refOf(v));
  }

  get _found() { return !!this._answer && this._look.state === 'found'; }
  get importing() { return !!this._busy; }

  _ownerFacts() {
    const s = this.shell, opts = s?._ownerOptions?.() ?? [], c = this.spec || {};
    const def = c.owner ?? (s?._isAdmin ? '' : (s?._myId ? 'user:' + s._myId : ''));
    const value = this._owner ?? def;
    const label = (opts.find((o) => o.value === value)?.label ?? (value || 'workspace')).replace(/^— | —$/g, '');
    return { opts, value, label, fixed: !!c.fixed, pick: opts.length > 1 && !c.fixed };
  }

  async _import() {
    const M = this._M, a = this._answer;
    if (!M || !a || this._busy || !this._found) return;
    const path = M.pathFor(a, this._name);
    if (!path) { this._err = 'Enter a name with letters or digits.'; return; }
    const o = this._ownerFacts(), body = { source: a.source.spec, path, follow: M.followOf(this._follow) };
    if (a.signin?.scope === 'draft') body.signin = a.signin.id; // the draft the look-up went through with: the tile's from now (D296)
    if (o.value) body.owner = o.value; // "" (workspace) = the admin default, omit
    // the commit the card showed: imported, or nothing (D297). Sent only to an
    // xbind whose model knows it (createMovedLine): an older one refuses a field it doesn't know
    if (M.createMovedLine && /^[0-9a-f]{40}$/i.test(a.version?.commit || '')) body.commit = a.version.commit;
    this._err = ''; this._changed = '';
    this._busy = Date.now();
    this._tick = setInterval(() => this.requestUpdate(), 1000);
    let r, d = {};
    try {
      // the shell runs as the person's cookie: a raw fetch, as the blank tab's /create
      r = await fetch('/api/xbin/imports', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
      d = await r.json().catch(() => ({}));
    } catch (e) { d = { error: `No answer from xbind (${e?.message || e}). Try again.` }; }
    clearInterval(this._tick);
    this._busy = 0;
    if (r?.status === 409 && d.refusal === 'signin' && a.signin && !this._closed) { this._signInAgain(a, d.error); return; }
    if (r?.status === 409 && d.refusal === 'moved' && body.commit && !this._closed) {
      // the repository names another commit than the card showed: look again (the card then
      // shows what it names now), say so, and the person imports once more
      this._changed = M.createMovedLine();
      this._lookup?.now(a.text, M.refOf(this._follow));
      return;
    }
    if (!r?.ok) { if (!this._closed) { this._err = d.error || `The import failed (error ${r?.status}).`; this._errAt = d; } return; }
    this._imported = true;
    this._done(d.path || path);
  }

  // placed as a blank tile is (beside the tile whose menu asked), its window on the Deploy panel
  async _done(path) {
    const s = this.shell, c = this.spec || {};
    if (this._closed) { s?._load?.(); return; }
    if (s._create === c || s._create?.tab === 'import') s._create = null;
    await s._load();
    if (!s._isOpen(path)) s._toggle(path, c.at ?? null, c.near ?? null);
    s._frameOpen(path, 'deployments');
  }

  _close() {
    const s = this.shell;
    this._closed = true;
    if (!this._busy) this._dropDraft();
    if (s?._create && s._create.tab === 'import') s._create = null;
  }

  // under a refusal of a private host, for a workspace admin: one button
  // that allows the host and looks again (D295); under a sentence of an
  // xbind before it, where they allow private hosts and the admin console
  // opened there (shell-route.js takes bx-open-tile); nothing for anyone
  // else. s: the look-up's state, or the import's refusal and its answer.
  _refused(s) {
    const M = this._M, sh = this.shell, admin = !!sh?._isAdmin;
    const host = M?.hostToAllow?.(s, admin) || '';
    if (host) {
      const busy = this._allowing === host;
      return html`<div class="after" data-allow-host=${host}><button type="button" data-act="allow-host" ?disabled=${busy || !!this._busy}
          @click=${() => this._allow(host)}>${busy ? M.ALLOW_HOSTS.allowing(host) : M.ALLOW_HOSTS.button(host)}</button>
        ${this._allowErr ? html`<div role="alert" data-allow-error>${this._allowErr}</div>` : nothing}</div>`;
    }
    const line = M?.adminLine?.(s?.error, admin);
    if (!line) return nothing;
    const P = M.PRIVATE_HOSTS, there = (sh._components || []).some((c) => c.path === P.tile);
    return html`<div class="after" data-admin-line>${line}
      ${there ? html`<div><button type="button" data-act="open-admin" @click=${() => this._openAdmin()}>${P.open}</button></div>` : nothing}</div>`;
  }
  // the one click: the host on the workspace's list, then the same look-up again
  async _allow(host) {
    const M = this._M;
    if (this._allowing) return;
    this._allowing = host; this._allowErr = '';
    const r = await M.allowHost(host);
    this._allowing = '';
    if (!r.ok) { this._allowErr = M.ALLOW_HOSTS.failed(r.error); return; }
    this._err = ''; this._errAt = null;
    this._lookup?.now(this._text.trim(), this._answer ? M.refOf(this._follow) : '');
  }
  _openAdmin() {
    const P = this._M.PRIVATE_HOSTS;
    const ev = new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile: P.tile, at: P.at } });
    if (!window.dispatchEvent(ev)) this._close();
  }

  // ---- sign-ins (D296) ----

  // _draftFor(text): the draft made here, when the text dials its host — sent with the look-up and the import
  _draftFor(text) {
    const sg = this._signin, SI = this._SI;
    return sg?.scope === 'draft' && SI && SI.hostOf(text) === sg.host ? sg : null;
  }
  // _usedFor(text): the sign-in made here that a look-up of text went through with — the draft it sent, or the workspace's for its host
  _usedFor(text) {
    const sg = this._signin, SI = this._SI;
    return this._draftFor(text) || (sg?.scope === 'workspace' && SI && SI.hostOf(text) === sg.host ? sg : null);
  }
  // a refusal that offers a sign-in: the form opens (the words loaded first)
  _offerFrom(st) {
    if (!st.needsSignIn) { this._offer = null; return; }
    this._offer = st;
    if (!this._SI) loadSignIn().then((SI) => { this._SI = SI; });
  }
  _signInForm() {
    const SI = this._SI, st = this._offer, look = this._look;
    const offer = SI && st && look.state !== 'found' ? SI.offerOf(st) : null;
    if (!offer) return nothing;
    const busy = look.state === 'busy';
    // a key made for this host stays in view while the host refuses it (not added yet)
    const key = this._signin?.kind === 'ssh' && this._signin.host === offer.host ? this._signin : null;
    return html`${busy ? html`<p class="err stale" data-lookup-error-stale>${(st.lines || []).map((l) => html`<span class="l"><bx-icon name="error"></bx-icon><span>${l}</span></span>`)}</p>` : nothing}
      <bx-import-signin mode="draft" .offer=${offer} .source=${st.text || this._text.trim()} ?admin=${!!this.shell?._isAdmin}
        .refused=${look.state === 'error' ? SI.refusedOf(look) : null} .signin=${key}
        @bx-signin-made=${(e) => this._made(e.detail?.signin)} @bx-signin-again=${() => this._again()}></bx-import-signin>`;
  }
  // a sign-in made: kept (a draft replaces the one made before, which goes); a token's looks again at once
  _made(sg) {
    if (!sg?.id) return;
    const was = this._signin;
    this._signin = sg;
    if (was?.scope === 'draft' && was.id !== sg.id) this._remove(was.id);
    if (sg.kind === 'token') this._again();
    // a key made: the refusal before it is said by the key box now (add it, then look again)
    else if (this._look.state === 'error') this._offer = this._look = { ...this._look, lines: [], error: '' };
  }
  _again() {
    const t = this._text.trim();
    if (t) this._lookup?.now(t, this._answer ? this._M.refOf(this._follow) : '');
  }
  _remove(id) { return fetch(`/api/xbin/imports/signins/${encodeURIComponent(id)}`, { method: 'DELETE' }).catch(() => null); }
  // the import refused the draft it named (409 signin: used already, or gone):
  // xbind's sentence, and the form open again for a new one
  _signInAgain(a, error) {
    const sg = a.signin, e = error || 'That sign-in can\'t be used any more: make it again.';
    this._signin = null; this._answer = null;
    this._look = { state: 'error', text: a.text, error: e, lines: [e], needsSignIn: { host: sg.host, prefix: sg.prefix || '', kinds: [sg.kind] } };
    this._offer = this._look;
  }
  // Remove on the card: the draft goes, and the look-up runs without it
  async _removeSignIn() {
    const sg = this._signin;
    if (!sg) return;
    this._signin = null;
    if (sg.scope === 'draft') await this._remove(sg.id);
    this._again();
  }
  // the dialog closed without an import: its draft goes now rather than in an hour
  _dropDraft() {
    const sg = this._signin;
    if (sg?.scope === 'draft' && !this._imported) { this._signin = null; this._remove(sg.id); }
  }

  _card() {
    const M = this._M, a = this._answer;
    if (!M || !a) return nothing;
    const v = M.foundView(a), f = M.followOptions(a), stale = this._look.state === 'busy';
    return html`<div class=${'card' + (stale ? ' stale' : '')} data-found>
      <div class="ct">${v.title}</div>
      <div class="kv">${v.rows.map((r) => r.select
        ? html`<label class="k" for="follow">${r.label}</label><span class="v"><select id="follow" ?disabled=${!!this._busy}
            @change=${(e) => this._followChanged(e.target.value)}>${f.options.map((o) => html`<option value=${o.value} ?selected=${o.value === this._follow}>${o.label}</option>`)}</select></span>`
        : html`<span class="k">${r.label}</span><span class="v"><span>${parts(r.parts)}</span>${r.subject ? html`<span>${r.subject}</span>` : nothing}${r.sub ? html`<span class="sub" data-sub>${parts(r.sub)}</span>` : nothing}</span>`)}</div>
      ${this._signInRow(a)}
      ${v.notes.length ? html`<div class="notes">${v.notes.map((n) => html`<div>${n}</div>`)}</div>` : nothing}
    </div>`;
  }
  // the card's quiet row: which sign-in the look-up went through with, and Remove (a draft's)
  _signInRow(a) {
    const SI = this._SI, sg = a?.signin;
    if (!SI || !sg) return nothing;
    const ws = sg.scope === 'workspace';
    return html`<div class="kv" data-found-signin><span class="k">${SI.SIGNIN.row}</span><span class="v"><span>${ws ? `The workspace's for ${SI.placeText(sg)}` : SI.kindText(sg)}</span>
      ${ws ? nothing : html`<button type="button" class="link" data-act="remove-signin" ?disabled=${!!this._busy} @click=${() => this._removeSignIn()}>${SI.SIGNIN.remove}</button>`}</span></div>`;
  }

  render() {
    const M = this._M, look = this._look, busy = !!this._busy, found = this._found, shown = !!this._answer;
    const o = this._ownerFacts();
    const lines = look.state === 'error' ? look.lines || [look.error] : [];
    const label = busy ? `Importing… ${clock(Date.now() - this._busy)}` : 'Import';
    return html`
      <div class="backdrop" @click=${() => this._close()}></div>
      <div class="box" role="dialog" aria-modal="true" aria-labelledby="nt-title">
        <h3 id="nt-title">${this.spec?.title || 'Create a new tile'}</h3>
        ${tabs(this.shell, 'import')}
        <div role="tabpanel" aria-label="Import from git">
          <label for="src">Repository</label>
          <div class="field">
            <input id="src" name="source" autocomplete="off" spellcheck="false" placeholder="github.com/owner/repo/folder" aria-describedby="src-hint"
              .value=${this._text} ?readonly=${busy} @input=${(e) => this._input(e)} @keydown=${(e) => this._fieldKeys(e)}>
            ${look.state === 'busy' ? html`<span class="look" role="status"><bx-icon name="wait"></bx-icon><span class="sr">${M?.WORDS.lookup || 'Looking it up'}</span></span>` : nothing}
          </div>
          <p class="hint" id="src-hint">${this._hint()}</p>
          ${lines.length ? html`<p class="err" role="alert" data-lookup-error>${lines.map((l) => html`<span class="l"><bx-icon name="error"></bx-icon><span>${l}</span></span>`)}</p>
            ${look.retryIn ? html`<p class="after" data-retry>${M.retryLine(look.retryIn)}</p>` : nothing}${this._refused(look)}` : this._card()}
          ${this._changed && shown ? html`<p class="msg changed" role="status" data-changed>${this._changed}</p>` : nothing}
          ${this._signInForm()}
          ${shown ? html`
            <label for="nm">Name</label>
            <input id="nm" name="name" .value=${this._name} ?readonly=${busy} @input=${(e) => { this._name = e.target.value; this._err = ''; }}
              @keydown=${(e) => { if (e.key === 'Enter') { e.preventDefault(); this._import(); } }}>
            ${o.pick ? html`<label for="ow">Owner</label><select id="ow" ?disabled=${busy} @change=${(e) => { this._owner = e.target.value; }}>
                ${o.opts.map((x) => html`<option value=${x.value} ?selected=${x.value === o.value}>${x.label}</option>`)}</select>`
              : o.fixed ? html`<p class="owner">Owner: ${o.label}.</p>` : nothing}
            <p class="msg upd">${M ? M.createSentence(this._defaults === undefined ? null : this._defaults, M.followOf(this._follow)) : ''}</p>` : nothing}
          ${this._err ? html`<p class="err" role="alert" data-import-error><span class="l"><bx-icon name="error"></bx-icon><span>${this._err}</span></span></p>${this._refused({ ...(this._errAt || {}), error: this._err })}` : nothing}
          <div class="btns">
            <button type="button" title=${busy ? 'The import goes on: the tile appears in the sidebar when it is done.' : nothing} @click=${() => this._close()}>${busy ? 'Close' : 'Cancel'}</button>
            <button type="button" class="primary" data-act="import" ?disabled=${!found || busy || !this._name.trim()} @click=${() => this._import()}>${label}</button>
          </div>
        </div>
      </div>`;
  }
}
if (!customElements.get('bx-import-tile')) customElements.define('bx-import-tile', BxImportTile);
