/**
 * <bx-import-follow open tile="apps/calendar"> — Follow a git repository
 * (D292, ui.md §B5): an existing tile's main starts running a repository's
 * code, or a folder of one's, and updates with it (POST
 * /api/xbin/imports/attach, docs/protocol/imports.md). The Deployments
 * panel (web/bx-deploy.js) opens it for a tile manager from the tile-wide
 * page, or from the zero state.
 *
 * The create dialog's Import from git form (workspace-template/shell/
 * shell-import.js) without the Name field: the Repository field looks the
 * source up at once on a paste or Enter and after 700 ms of quiet while a
 * person types (GET /imports/resolve; import-model.js Lookup keeps it well
 * inside what xbind lets a person ask), and shows the card — repository, folder, what it
 * follows (version tags first, a branch, a tag pinned), the version,
 * backend, what it asks for. Once found, xbind's dry run of the attach says
 * What changes: main runs the repository's code from now on; whether that
 * version is identical to what main runs now, or how many files differ
 * (Show the difference: GET /deployments/diff, main against the version's
 * checkpoint); the tile's own files stay. Follow sends the act with the dry
 * run's checkpoint (`expect`), the record's `seq` and the version's
 * `commit`, so it follows exactly what was shown. When the repository names
 * another version by then (409 moved, D293) the dialog looks again by
 * itself, shows What changes for that version with a line saying the
 * repository moved on, and the person follows again — never a version they
 * didn't see. Refusals are xbind's sentences, under the field; a 429 or a
 * 503 is asked again by itself once its time has passed (the look-up and
 * the dry run alike); under a refusal of a private host a workspace admin
 * gets one button, Allow imports from <host>, which adds the host to the
 * workspace's list and looks again (D295). A look-up a host refused because
 * the repository is private opens the sign-in form under the sentence
 * (D296, <bx-import-signin>): the draft made looks again by itself, the dry
 * run and the act send it, and following makes it the tile's.
 *
 * Events (bubbling, composed): `bx-import-followed` {deploy, item} once
 * xbind took the act (item null while a backend's deploy runs: its
 * `imports` event says when it follows); `bx-import-follow-close` when the
 * dialog goes, followed or not.
 *
 * Harness: testApi() — fill(text), now(), state ({look, title, rows,
 * follow, options, changes, diff, error, busy}), setFollow(value),
 * showDiff(), follow(), close().
 */
import { LitElement, html, css, nothing } from 'lit';
import { unsafeHTML } from 'lit';
import { BxDialog } from '/vendor/bx-dialog.js';
import { diffHTML, diffStats, codeCss } from '/vendor/bx-code.js';
import '/vendor/bx-icons.js';
import * as M from '/vendor/import-model.js';
import { viewerAdmin } from '/vendor/import-store.js';
import * as SI from '/vendor/import-signin.js';
import '/vendor/bx-import-signin.js';

const HINT = 'A repository, or a folder in one. Add @branch or @v1.2.0 to choose what it follows.';
const parts = (list) => (list || []).map((p) => (typeof p === 'string' ? p : html`<span class="mono">${p.mono}</span>`));
const clock = (ms) => { const t = Math.max(0, Math.floor(ms / 1000)); return `${Math.floor(t / 60)}:${String(t % 60).padStart(2, '0')}`; };

async function call(path, body, signal) {
  try {
    const r = await fetch(`/api/xbin/${path}`, body === undefined ? { cache: 'no-store', signal }
      : { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body), signal });
    const j = await r.json().catch(() => ({}));
    return r.ok ? { status: r.status, body: j } : { status: r.status, body: j, error: j?.error || `${r.status} ${r.statusText}`, retryAfter: r.headers.get('Retry-After') };
  } catch (e) { return { status: 0, aborted: e?.name === 'AbortError', error: `No answer from xbind (${e?.message || e}). Try again.` }; }
}

export class BxImportFollow extends LitElement {
  static properties = {
    tile: { type: String },
    open: { type: Boolean, reflect: true },
    _text: { state: true },
    _look: { state: true },    // the look-up's last state (import-model.js Lookup)
    _answer: { state: true },  // the last answer that found a tile
    _follow: { state: true },  // the Follows select's value
    _dry: { state: true },     // the attach's dry run: null, 'busy', its answer
    _dryErr: { state: true },
    _diff: { state: true },    // null, 'busy', {patch, stats} or {error}
    _busy: { state: true },    // the act's start (ms)
    _err: { state: true },
    _again: { state: true },   // seconds until the dry run asks again by itself (after a 429 or a 503)
    _moved: { state: true },   // the version shown before the repository moved on (409 moved): '' none
    _admin: { state: true },   // the viewer is a workspace admin
    _canOpen: { state: true }, // this shell opens the admin console at a place (bx-open-tile)
    _allowing: { state: true }, // the host the admin's one click is allowing ('' none)
    _allowErr: { state: true }, // why it wasn't allowed
    _short: { state: true },   // the field showed the short way (D297): {from, to, parts, keep?}; null none
    _offer: { state: true },   // the look-up's state that offered the sign-in form (D296): it stays while the look-up runs again
    _signin: { state: true },  // the sign-in made here (metadata): a draft the look-up, the dry run and the act send, or the workspace's
  };

  static styles = [BxDialog.styles, codeCss, css`
    .box { width: min(560px, 94vw); top: max(16px, calc(40% - 160px)); transform: translateX(-50%); max-height: calc(100% - max(16px, calc(40% - 160px)) - 16px); }
    @media (max-height: 640px) { .box { top: 16px; max-height: calc(100% - 32px); } }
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
    .after { margin: 4px 0 0; padding-left: 22px; color: var(--bx-muted, #A3A6B6); overflow-wrap: anywhere; }
    .after button { margin: 6px 0 0; }
    /* the field showed the short way: Keep git:// puts back what was typed */
    .hint button.link { min-height: 0; margin: 0 0 0 8px; padding: 0; border: 0; background: none; color: var(--bx-link, #8C9BFF); font: inherit; letter-spacing: inherit; text-decoration: underline; cursor: pointer; }
    .hint button.link:hover { background: none; color: var(--bx-text, #E9EAF0); }
    .what .moved { color: var(--bx-warn, #F2994A); overflow-wrap: anywhere; }
    .card .v button.link { min-height: 0; margin: 0; padding: 0; border: 0; background: none; color: var(--bx-link, #8C9BFF); font: inherit; letter-spacing: inherit; font-weight: 400; text-decoration: underline; cursor: pointer; }
    .card .v button.link:hover { background: none; color: var(--bx-text, #E9EAF0); }
    .err.stale { opacity: .6; }
    .card { margin: 12px 0 0; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); }
    .card.stale { opacity: .6; }
    .card .ct { padding: 6px 12px; font: var(--bx-font-title, 780 17.5px/22px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); border-bottom: 1px solid var(--bx-border, #33353F); overflow-wrap: anywhere; }
    .card .kv { display: grid; grid-template-columns: 88px minmax(0, 1fr); gap: 0 12px; padding: 4px 12px 8px; align-items: baseline; }
    .card .k { color: var(--bx-muted, #A3A6B6); padding: 4px 0; }
    .card .v { padding: 4px 0; min-width: 0; overflow-wrap: anywhere; display: flex; flex-wrap: wrap; gap: 0 12px; align-items: baseline; }
    .card .v select { margin: -2px 0; }
    .card .v .sub { flex-basis: 100%; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .card label.k { display: block; margin: 0; font: inherit; text-transform: none; letter-spacing: 0; }
    .notes { margin: 0; padding: 0 12px 8px; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .what { margin: 12px 0 0; display: flex; flex-direction: column; gap: 4px; }
    .what h4 { margin: 0; font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em);
      text-transform: uppercase; color: var(--bx-muted, #A3A6B6); }
    .what .muted { color: var(--bx-muted, #A3A6B6); }
    .what button.link { align-self: flex-start; min-height: var(--bx-control-h, 28px); }
    pre.diff { margin: 6px 0 0; max-height: 260px; overflow: auto; border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); }
    .msg.upd { margin: 12px 0 0; color: var(--bx-muted, #A3A6B6); }
    /* the acts stay in view while the card, What changes and a difference scroll above them */
    .box > .btns { position: sticky; bottom: -16px; margin: 12px -16px -16px; padding: 12px 16px 16px; background: var(--bx-panel, #1F2028);
      border-top: 1px solid var(--bx-border, #33353F); }
    button[disabled] { opacity: .55; cursor: default; }
    button.primary[disabled]:hover { background: var(--bx-accent, #8C9BFF); }
    input[readonly], select:disabled { opacity: .7; }
    @media (max-width: 820px) { button, select, input { min-height: 44px; } }
  `];

  constructor() {
    super();
    this._text = ''; this._look = { state: 'idle' }; this._answer = null; this._follow = ''; this._dry = null; this._dryErr = '';
    this._diff = null; this._busy = 0; this._err = ''; this._gen = 0; this._defaults = undefined;
    this._again = 0; this._moved = ''; this._admin = false; this._canOpen = false; this._dryCtl = null; this._dryTimer = 0;
    this._dryAt = null; this._errAt = null; this._allowing = ''; this._allowErr = '';
    this._short = null; this._asTyped = false;
    this._offer = null; this._signin = null; this._followed = false;
    this._lookup = new M.Lookup({ get: (t, ref, signal) => this._resolve(t, ref, signal), onState: (st) => this._state(st), shape: (t) => this._shape(t) });
    this._onKey = (e) => { if (e.key === 'Escape' && this.open) { e.stopPropagation(); this._close(); } };
  }

  connectedCallback() {
    super.connectedCallback();
    document.addEventListener('keydown', this._onKey, true);
    call('imports').then((r) => { this._defaults = r.body?.defaults || null; this.requestUpdate(); });
    viewerAdmin().then((a) => {
      this._admin = a;
      // whether this shell opens a tile at a place (an older one doesn't take the event: words only)
      this._canOpen = a && !window.dispatchEvent(new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile: M.PRIVATE_HOSTS.tile, probe: true } }));
    });
    this.updateComplete.then(() => this.renderRoot.querySelector('#src')?.focus());
  }
  disconnectedCallback() {
    document.removeEventListener('keydown', this._onKey, true);
    if (!this._busy) this._dropDraft(); // (an act under way takes it)
    this._lookup.stop();
    this._stopDry();
    clearInterval(this._tick);
    super.disconnectedCallback();
  }

  async _resolve(text, ref, signal) {
    const sg = this._draftFor(text);
    const q = new URLSearchParams({ source: text, ...(ref ? { ref } : {}), ...(sg ? { signin: sg.id } : {}) });
    const r = await fetch(`/api/xbin/imports/resolve?${q}`, { cache: 'no-store', signal });
    return { status: r.status, body: await r.json().catch(() => null), retryAfter: r.headers.get('Retry-After') };
  }

  // a look-up's state: a found tile fills the card, then xbind is asked what following it changes
  _state(st) {
    this._look = st;
    if (st.state === 'error') this._offer = st.needsSignIn ? st : null;
    if (st.state !== 'found') {
      if (st.state !== 'busy') { this._answer = null; this._dry = null; this._diff = null; }
      return;
    }
    this._offer = null;
    const a = st.answer, same = this._answer && this._answer.source?.spec === a.source?.spec;
    const chosen = same && this._follow;
    this._answer = { ...a, text: st.text, signin: this._usedFor(st.text) };
    const o = M.followOptions(a);
    this._follow = chosen && o.options.some((x) => x.value === chosen) ? chosen : o.value;
    this._err = '';
    this._dryRun();
  }

  // the dry run in flight, and its wait to ask again, end with whatever superseded them
  _stopDry() {
    try { this._dryCtl?.abort(); } catch { /* gone */ }
    this._dryCtl = null;
    clearTimeout(this._dryTimer);
    this._again = 0;
  }

  async _dryRun() {
    const a = this._answer;
    this._stopDry();
    const gen = ++this._gen;
    if (!a) return;
    this._dry = 'busy'; this._dryErr = ''; this._diff = null;
    const ctl = this._dryCtl = typeof AbortController === 'function' ? new AbortController() : null;
    const r = await call('imports/attach', { tile: this.tile, source: a.source.spec, follow: M.followOf(this._follow), dryRun: true, ...this._signinBody(a) }, ctl?.signal);
    if (gen !== this._gen) return;
    this._dryCtl = null;
    if (r.error) {
      this._dry = null; this._dryErr = r.error; this._dryAt = r.body || null;
      // xbind asks for fewer look-ups, or is busy: asked again by itself once its time has passed
      const wait = M.waitOf(r);
      if (wait) {
        this._again = wait;
        const tick = () => { if (gen !== this._gen) return; if (--this._again <= 0) this._dryRun(); else this._dryTimer = setTimeout(tick, 1000); };
        this._dryTimer = setTimeout(tick, 1000);
      }
      return;
    }
    this._dry = r.body;
  }

  _input(e) {
    this._text = e.target.value;
    this._err = ''; this._allowErr = ''; this._offer = null;
    if (!this._text.trim()) this._asTyped = false;
    if (this._answer && this._answer.text !== this._text.trim()) { this._answer = null; this._dry = null; this._dryErr = ''; this._diff = null; this._moved = ''; this._stopDry(); this._gen++; }
    if (this._look.state === 'error') this._look = { state: 'idle' };
    // a paste (or a drop) asks at once; typing after a pause
    this._lookup.input(this._text, { paste: e.inputType === 'insertFromPaste' || e.inputType === 'insertFromDrop' });
  }

  // the field shows the short form of what was pasted, or typed once typing
  // pauses (D297: import-model.js canonicalSource), the caret where it was,
  // and the hint line says so; after Keep git:// it shows what is typed
  _shape(t) {
    if (this._asTyped || this._text.trim() !== t) return t;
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
    this._lookup.now(s.from);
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
    if (this._ready && this._answer.text === t) this._go();
    else this._lookup.now(t);
  }

  _followChanged(v) {
    this._follow = v;
    this._dry = null; this._diff = null; this._moved = ''; this._stopDry(); this._gen++;
    if (this._answer) this._lookup.now(this._answer.text, M.refOf(v));
  }

  get _found() { return !!this._answer && this._look.state === 'found'; }
  get _ready() { return this._found && this._dry && this._dry !== 'busy' && !this._dryErr; }

  async _showDiff() {
    const d = this._dry;
    if (this._diff && this._diff !== 'busy') { this._diff = null; return; }
    if (!d?.checkpoint) return;
    this._diff = 'busy';
    try {
      const r = await fetch(`/api/xbin/deployments/diff?${new URLSearchParams({ tile: this.tile, from: 'deployment:main', to: d.checkpoint })}`, { cache: 'no-store' });
      const text = await r.text();
      if (this._dry !== d) return;
      if (!r.ok) { let msg = ''; try { msg = JSON.parse(text).error; } catch { /* not JSON */ } this._diff = { error: msg || `${r.status} ${r.statusText}` }; return; }
      this._diff = { patch: text, stats: diffStats(text) };
    } catch (e) { this._diff = { error: String(e?.message || e) }; }
  }

  async _go() {
    const a = this._answer, d = this._dry;
    if (!this._ready || this._busy) return;
    this._busy = Date.now(); this._err = '';
    this._tick = setInterval(() => this.requestUpdate(), 1000);
    const body = { tile: this.tile, source: a.source.spec, follow: M.followOf(this._follow), ...this._signinBody(a) };
    // what was reviewed, all of it: the act follows exactly that version (its checkpoint, the record's seq, the commit)
    if (d.checkpoint) body.expect = d.checkpoint;
    if (Number.isInteger(d.seq)) body.seq = d.seq;
    if (d.version?.commit) body.commit = d.version.commit;
    const r = await call('imports/attach', body);
    clearInterval(this._tick);
    this._busy = 0;
    if (r.error) {
      if (r.status === 409 && r.body?.refusal === 'moved') {
        // the repository names another version than the one shown: look again
        // (the card and What changes for the version it names now), and say so; the person follows again
        this._moved = M.versionText(a.version) || M.short(d.version?.commit);
        this._lookup.now(a.text, M.refOf(this._follow));
        return;
      }
      if (r.status === 409 && r.body?.refusal === 'signin' && a.signin) { // the draft it named is used, or gone: the form again (D296)
        const sg = a.signin;
        this._signin = null; this._answer = null; this._dry = null; this._stopDry(); this._gen++;
        this._look = { state: 'error', text: a.text, error: r.error, lines: [r.error], needsSignIn: { host: sg.host, prefix: sg.prefix || '', kinds: [sg.kind] } };
        this._offer = this._look;
        return;
      }
      this._err = r.error; this._errAt = r.body || null;
      // what main runs moved since the dry run: ask again, so what is shown is what follows
      if (r.status === 409 && /seq|expect|changed since/i.test(r.error)) this._dryRun();
      return;
    }
    this._followed = true; // its draft is the tile's now
    this.dispatchEvent(new CustomEvent('bx-import-followed', { bubbles: true, composed: true, detail: { deploy: r.body?.deploy ?? null, item: r.body?.item || null } }));
    this._close();
  }

  // under a refusal of a private host, for a workspace admin: one button
  // that allows the host and looks again (D295); under a sentence of an
  // xbind before it, where they allow private hosts (and the admin console
  // opened there, when this shell does that). s: the look-up's state, or a
  // refusal's sentence and its answer.
  _refused(s) {
    const host = M.hostToAllow(s, this._admin);
    if (host) {
      const busy = this._allowing === host;
      return html`<div class="after" data-allow-host=${host}><button type="button" data-act="allow-host" ?disabled=${busy || !!this._busy}
          @click=${() => this._allow(host)}>${busy ? M.ALLOW_HOSTS.allowing(host) : M.ALLOW_HOSTS.button(host)}</button>
        ${this._allowErr ? html`<div role="alert" data-allow-error>${this._allowErr}</div>` : nothing}</div>`;
    }
    const line = M.adminLine(s?.error, this._admin);
    if (!line) return nothing;
    return html`<div class="after" data-admin-line>${line}
      ${this._canOpen ? html`<div><button type="button" data-act="open-admin" @click=${() => this._openAdmin()}>${M.PRIVATE_HOSTS.open}</button></div>` : nothing}</div>`;
  }
  // the one click: the host on the workspace's list, then the look-up (and its dry run) again
  async _allow(host) {
    if (this._allowing) return;
    this._allowing = host; this._allowErr = '';
    const r = await M.allowHost(host);
    this._allowing = '';
    if (!r.ok) { this._allowErr = M.ALLOW_HOSTS.failed(r.error); return; }
    this._err = ''; this._errAt = null; this._dryErr = ''; this._dryAt = null;
    this._lookup.now(this._text.trim(), this._answer ? M.refOf(this._follow) : '');
  }
  _openAdmin() {
    const ev = new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile: M.PRIVATE_HOSTS.tile, at: M.PRIVATE_HOSTS.at } });
    if (!window.dispatchEvent(ev)) this._close();
  }

  _close() {
    this.open = false;
    if (!this._busy) this._dropDraft();
    this._lookup.stop();
    this._stopDry();
    this.dispatchEvent(new CustomEvent('bx-import-follow-close', { bubbles: true, composed: true }));
  }

  // ---- sign-ins (D296) ----

  // _draftFor(text): the draft made here, when the text dials its host; _usedFor: or the workspace's made here
  _draftFor(text) { const sg = this._signin; return sg?.scope === 'draft' && SI.hostOf(text) === sg.host ? sg : null; }
  _usedFor(text) { const sg = this._signin; return this._draftFor(text) || (sg?.scope === 'workspace' && SI.hostOf(text) === sg.host ? sg : null); }
  _signinBody(a) { return a?.signin?.scope === 'draft' ? { signin: a.signin.id } : {}; }
  _signInForm() {
    const st = this._offer, look = this._look, offer = st && look.state !== 'found' ? SI.offerOf(st) : null;
    if (!offer) return nothing;
    const key = this._signin?.kind === 'ssh' && this._signin.host === offer.host ? this._signin : null;
    return html`${look.state === 'busy' ? html`<p class="err stale" data-lookup-error-stale>${(st.lines || []).map((l) => html`<span class="l"><bx-icon name="error"></bx-icon><span>${l}</span></span>`)}</p>` : nothing}
      <bx-import-signin mode="draft" .offer=${offer} .source=${st.text || this._text.trim()} ?admin=${this._admin}
        .refused=${look.state === 'error' ? SI.refusedOf(look) : null} .signin=${key}
        @bx-signin-made=${(e) => this._made(e.detail?.signin)} @bx-signin-again=${() => this._again()}></bx-import-signin>`;
  }
  _made(sg) {
    if (!sg?.id) return;
    const was = this._signin;
    this._signin = sg;
    if (was?.scope === 'draft' && was.id !== sg.id) this._remove(was.id);
    if (sg.kind === 'token') this._again();
    // a key made: the refusal before it is said by the key box now (add it, then look again)
    else if (this._look.state === 'error') this._offer = this._look = { ...this._look, lines: [], error: '' };
  }
  _again() { const t = this._text.trim(); if (t) this._lookup.now(t, this._answer ? M.refOf(this._follow) : ''); }
  _remove(id) { return fetch(`/api/xbin/imports/signins/${encodeURIComponent(id)}`, { method: 'DELETE' }).catch(() => null); }
  async _removeSignIn() {
    const sg = this._signin;
    if (!sg) return;
    this._signin = null;
    if (sg.scope === 'draft') await this._remove(sg.id);
    this._again();
  }
  _dropDraft() { const sg = this._signin; if (sg?.scope === 'draft' && !this._followed) { this._signin = null; this._remove(sg.id); } }
  _signInRow(a) {
    const sg = a?.signin;
    if (!sg) return nothing;
    const ws = sg.scope === 'workspace';
    return html`<div class="kv" data-found-signin><span class="k">${SI.SIGNIN.row}</span><span class="v"><span>${ws ? `The workspace's for ${SI.placeText(sg)}` : SI.kindText(sg)}</span>
      ${ws ? nothing : html`<button type="button" class="link" data-act="remove-signin" ?disabled=${!!this._busy} @click=${() => this._removeSignIn()}>${SI.SIGNIN.remove}</button>`}</span></div>`;
  }

  _card() {
    const a = this._answer;
    if (!a) return nothing;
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

  _what() {
    if (!this._found) return nothing;
    if (this._dryErr) return html`<p class="err" role="alert" data-attach-error>${this._dryErr.split('\n').filter(Boolean).map((l) => html`<span class="l"><bx-icon name="error"></bx-icon><span>${l}</span></span>`)}</p>
      ${this._again ? html`<p class="after" data-retry>${M.retryLine(this._again)}</p>` : nothing}${this._refused({ ...(this._dryAt || {}), error: this._dryErr })}`;
    if (this._dry === 'busy' || !this._dry) return html`<div class="what"><h4>${M.FOLLOW.heading}</h4><span class="muted"><bx-icon name="wait"></bx-icon> ${M.FOLLOW.checking}</span></div>`;
    const c = M.attachChanges(this._dry), dv = this._diff;
    return html`<div class="what" data-what-changes>
      <h4>${M.FOLLOW.heading}</h4>
      ${this._moved ? html`<div class="moved" data-moved>${M.movedLine(this._moved, M.versionText(this._answer?.version))}</div>` : nothing}
      ${c.lines.map((l, i) => html`<div>${i === 0 ? html`<span class="mono">main</span>${l.slice(4)}` : l}</div>`)}
      ${c.diff ? html`<button type="button" class="link" data-act="diff" @click=${() => this._showDiff()}>${dv && dv !== 'busy' ? M.FOLLOW.hideDiff : M.FOLLOW.showDiff}</button>` : nothing}
      ${dv === 'busy' ? html`<span class="muted">…</span>` : dv?.error ? html`<span class="err"><span class="l"><bx-icon name="error"></bx-icon><span>${dv.error}</span></span></span>`
        : dv?.patch != null ? html`<pre class="diff" data-diff>${unsafeHTML(diffHTML(dv.patch))}</pre>` : nothing}
    </div>`;
  }

  render() {
    const look = this._look, busy = !!this._busy;
    const lines = look.state === 'error' ? look.lines || [look.error] : [];
    const label = busy ? `Following… ${clock(Date.now() - this._busy)}` : M.FOLLOW.act;
    return html`
      <div class="backdrop" @click=${() => { if (!busy) this._close(); }}></div>
      <div class="box" role="dialog" aria-modal="true" aria-labelledby="fl-title">
        <h3 id="fl-title">${M.FOLLOW.title}</h3>
        <label for="src">Repository</label>
        <div class="field">
          <input id="src" name="source" autocomplete="off" spellcheck="false" placeholder="github.com/owner/repo/folder" aria-describedby="src-hint"
            .value=${this._text} ?readonly=${busy} @input=${(e) => this._input(e)} @keydown=${(e) => this._fieldKeys(e)}>
          ${look.state === 'busy' ? html`<span class="look" role="status"><bx-icon name="wait"></bx-icon><span class="sr">${M.WORDS.lookup}</span></span>` : nothing}
        </div>
        <p class="hint" id="src-hint">${this._hint()}</p>
        ${lines.length ? html`<p class="err" role="alert" data-lookup-error>${lines.map((l) => html`<span class="l"><bx-icon name="error"></bx-icon><span>${l}</span></span>`)}</p>
          ${look.retryIn ? html`<p class="after" data-retry>${M.retryLine(look.retryIn)}</p>` : nothing}${this._refused(look)}` : this._card()}
        ${this._signInForm()}
        ${this._what()}
        ${this._found ? html`<p class="msg upd">${M.createSentence(this._defaults === undefined ? null : this._defaults, M.followOf(this._follow))}</p>` : nothing}
        ${this._err ? html`<p class="err" role="alert" data-follow-error><span class="l"><bx-icon name="error"></bx-icon><span>${this._err}</span></span></p>${this._refused({ ...(this._errAt || {}), error: this._err })}` : nothing}
        <div class="btns">
          <button type="button" ?disabled=${busy} @click=${() => this._close()}>Cancel</button>
          <button type="button" class="primary" data-act="follow" ?disabled=${!this._ready || busy} @click=${() => this._go()}>${label}</button>
        </div>
      </div>`;
  }

  testApi() {
    const el = this;
    return {
      fill(text) { el._text = text; el._input({ target: { value: text } }); },
      paste(text) { el._text = text; el._input({ target: { value: text }, inputType: 'insertFromPaste' }); },
      keepTyped: () => el._keepTyped(),
      now: () => el._lookup.now(el._text),
      get state() {
        const a = el._answer, v = a ? M.foundView(a) : null, d = el._dry && el._dry !== 'busy' ? el._dry : null;
        return { text: el._text, short: el._short && el._text.trim() === el._short.to ? M.plain(el._short.parts) : '', look: el._look.state, lines: el._look.lines || [], title: v?.title || '', rows: v ? v.rows.filter((r) => !r.select).map((r) => [r.label, M.plain(r.parts)]) : [],
          follow: el._follow, options: a ? M.followOptions(a).options.map((o) => o.label) : [], ready: !!el._ready, dryError: el._dryErr || '',
          changes: d ? M.attachChanges(d).lines : [], same: d ? d.same : undefined, changed: d?.changed ?? null,
          version: a ? M.versionText(a.version) : '', moved: el._moved ? M.movedLine(el._moved, M.versionText(a?.version)) : '',
          retry: el._look.retryIn || el._again || 0, adminLine: M.adminLine(el._look.error || el._dryErr || el._err, el._admin),
          allowHost: M.hostToAllow(el._look, el._admin) || M.hostToAllow({ ...(el._dryAt || {}), error: el._dryErr }, el._admin) || M.hostToAllow({ ...(el._errAt || {}), error: el._err }, el._admin),
          diff: el._diff && el._diff !== 'busy' ? { files: el._diff.stats?.files ?? null, error: el._diff.error || '' } : null, error: el._err || '', busy: !!el._busy,
          offer: el._offer ? SI.offerOf(el._offer) : null, signin: el._answer?.signin ? SI.kindText(el._answer.signin) : '' };
      },
      setFollow: (v) => el._followChanged(v),
      showDiff: () => el._showDiff(),
      follow: () => el._go(),
      close: () => el._close(),
    };
  }
}
if (!customElements.get('bx-import-follow')) customElements.define('bx-import-follow', BxImportFollow);
