/**
 * <bx-import-signin> — the sign-in form for a private repository (D296,
 * ui-2.md §1; docs/imported-tiles.md "Private repositories"): what a dialog
 * with a Repository field shows under a look-up a host refused, the Source
 * section of an imported tile in place of its Sign-in row, and the admin
 * console when it adds a workspace's sign-in. The words are
 * web/import-signin.js's.
 *
 *  - A token (an https address): User name, Token or password, Use it for
 *    (this tile; and, for a workspace admin alone, every import from the
 *    repository's owner), one button. Enter in the token field is the
 *    button: the sign-in is made (POST /api/xbin/imports/signins) and the
 *    caller looks again with it.
 *  - An ssh key: Use it for, then one button that makes the key (xbind asks
 *    the host which key types it takes) and shows the key box — the public
 *    key with Copy, its type and why it isn't post-quantum, the host's keys
 *    to compare — and Look again.
 *  - The vault sealed or not set up: its sentence in the form's place, no
 *    fields. An xbind without sign-ins (404 for GET /imports/signins): the
 *    element draws nothing — the caller's sentence stands alone.
 *
 * The secret: a password field (autocomplete new-password), read once into
 * the request's body and the field emptied as the request leaves, whatever
 * its answer; it is never a property of this element, an attribute, in
 * storage, an event's detail or the console.
 *
 * Properties: offer ({kind, host, prefix}: offerOf of the refusal), mode
 * ('draft' — a dialog before the tile exists, `source` the address;
 * 'tile' — an imported tile's own, `tile`; 'workspace' — the admin
 * console's, `place`; 'show' — the key box of `signin` alone), admin
 * (the workspace choice), refused (the last sign-in was refused: the token
 * field is focused), signin (a key made: its box).
 * Events (bubbling, composed; metadata only): `bx-signin-made` {signin} —
 * made (a token's: look again with it); `bx-signin-again` {signin} — Look
 * again (a key's, once added at the host).
 */
import { LitElement, html, css, nothing } from 'lit';
import '/vendor/bx-icons.js';
import * as S from '/vendor/import-signin.js';
import { sandboxed } from '/vendor/bx-kit.js';

const W = S.SIGNIN;
// a page's own fetch; in a sandboxed tile (the admin console) the in-frame
// client's, which attaches the frame's credential and fetches directly
const xfetch = (url, opts) => (sandboxed() && window.xbin?.fetch ? window.xbin.fetch : fetch)(url, opts);
let seq = 0;

// whether this xbind keeps sign-ins, and its vault: one look per page for
// half a minute, asked again after a refusal that names the vault
let vaultLook = null, vaultAt = 0;
export function signInVault({ again = false } = {}) {
  if (again || !vaultLook || Date.now() - vaultAt > 30000) {
    vaultAt = Date.now();
    vaultLook = xfetch('/api/xbin/imports/signins', { cache: 'no-store' }).then(async (r) => {
      if (r.status === 404 || r.status === 405 || r.status === 501) return { absent: true };
      const b = await r.json().catch(() => null);
      return { vault: String(b?.vault || '') };
    }, () => { vaultLook = null; return { vault: '' }; });
  }
  return vaultLook;
}

// keyBox(view, el): the key box of ui-2.md §1 (keyView's), with Copy
export function keyBox(v, el) {
  if (!v) return nothing;
  return html`<div class="kb" data-key-box>
    <p class="lead">${v.lead}</p>
    <div class="key"><code class="pub" data-public-key>${v.key}</code>
      <button type="button" class="copy" data-act="copy-key" aria-label=${`${W.copy} the public key`} @click=${() => el._copy(v.key)}>${el._copied ? W.copied : W.copy}</button></div>
    <div class="facts">
      <span class="k">${W.keyType}</span><span class="v" data-key-type>${v.type}${v.why ? html`<span class="sub" data-key-why>${v.why}</span>` : nothing}</span>
      ${v.hostKeys.map((k, i) => html`<span class="k">${i ? '' : W.hostKey}</span><span class="v" data-host-key><span class="mono">${k.fingerprint}</span> <span class="t">${k.type}</span></span>`)}
      ${v.compare ? html`<span class="k"></span><span class="v sub">${v.compare}</span>` : nothing}
    </div>
  </div>`;
}
export const keyBoxCss = css`
  .kb { display: flex; flex-direction: column; gap: 6px; }
  .kb .lead { margin: 0; overflow-wrap: anywhere; }
  .kb .key { display: flex; gap: 8px; align-items: flex-start; }
  .kb .pub { flex: 1; min-width: 0; display: block; box-sizing: border-box; padding: 6px 8px; max-height: 9em; overflow: auto;
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028);
    font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); font-size: var(--bx-mono-size, 13px); line-height: 16px;
    white-space: pre-wrap; word-break: break-all; user-select: all; }
  .kb .copy { flex: none; }
  .kb .facts { display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: 2px 12px; align-items: baseline; }
  .kb .facts .k { color: var(--bx-muted, #A3A6B6); }
  .kb .facts .v { min-width: 0; overflow-wrap: anywhere; }
  .kb .facts .t { color: var(--bx-muted, #A3A6B6); }
  .kb .sub { display: block; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
  .kb .mono { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); font-size: var(--bx-mono-size, 13px); }
  @media (max-width: 480px) { .kb .key { flex-direction: column; } }
`;

export class BxImportSignin extends LitElement {
  static properties = {
    offer: { attribute: false },   // {kind: 'token'|'ssh', host, prefix}
    mode: { type: String },        // draft | tile | workspace | show
    source: { type: String },      // a draft's address
    tile: { type: String },        // a tile's own
    place: { type: String },       // the workspace's place (mode workspace)
    admin: { type: Boolean },      // the workspace choice
    refused: { attribute: false }, // the sign-in the host refused (its metadata): the token field focused
    signin: { attribute: false },  // a key made, or one to show: its box
    _vault: { state: true },       // '' open (or not known yet), 'sealed', 'locked'; null: no sign-ins on this xbind
    _scope: { state: true },       // the Use it for choice
    _user: { state: true },        // the user name (not secret)
    _busy: { state: true },
    _err: { state: true },
    _copied: { state: true },
  };

  static styles = [keyBoxCss, css`
    :host { display: block; margin: 10px 0 0; color: var(--bx-text, #E9EAF0); font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
    :host([hidden]) { display: none; }
    .si { display: flex; flex-direction: column; gap: 6px; padding: 10px 12px; border: 1px solid var(--bx-border-strong, #666A7E);
      border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); }
    :host([mode="show"]) .si { padding: 8px 12px; }
    .h { font-weight: 600; overflow-wrap: anywhere; }
    /* each field under its label, as the dialog's Repository: the whole width for a hint */
    .grid { display: flex; flex-direction: column; gap: 4px; }
    .grid > label, .grid > .lbl { margin-top: 4px; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif);
      letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; }
    input[type="text"], input[type="password"] { width: 100%; box-sizing: border-box; min-height: var(--bx-control-h, 28px); font: inherit; letter-spacing: inherit; padding: 4px 8px;
      border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); }
    input::placeholder { color: var(--bx-subtle, #8E91A2); opacity: 1; }
    .scopes { display: flex; flex-wrap: wrap; gap: 4px 16px; }
    .scopes label { display: inline-flex; gap: 6px; align-items: baseline; cursor: pointer; overflow-wrap: anywhere; }
    .scopes input { margin: 0; accent-color: var(--bx-accent, #8C9BFF); }
    .sub { margin: 0; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); overflow-wrap: anywhere; }
    .sub.warn { color: var(--bx-warn, #F2994A); }
    .vault { margin: 0; color: var(--bx-warn, #F2994A); overflow-wrap: anywhere; }
    .err { margin: 0; display: flex; gap: 6px; align-items: baseline; color: var(--bx-danger, #FF7A7A); }
    .err > span { min-width: 0; overflow-wrap: anywhere; }
    .btns { display: flex; justify-content: flex-end; gap: 8px; flex-wrap: wrap; }
    button { box-sizing: border-box; min-height: var(--bx-control-h, 28px); font: inherit; letter-spacing: inherit; font-weight: 600; padding: 4px 11px; border-radius: var(--bx-radius, 2px); cursor: pointer;
      border: 1px solid var(--bx-border-strong, #666A7E); background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); }
    button:hover:not([disabled]) { background: var(--bx-hover, #2A2B34); }
    button.primary { background: var(--bx-accent, #8C9BFF); border-color: var(--bx-accent, #8C9BFF); color: var(--bx-accent-ink, #0B0C12); }
    button.primary:hover:not([disabled]) { background: var(--bx-accent-hover, #A9B4FF); border-color: var(--bx-accent-hover, #A9B4FF); }
    button[disabled] { opacity: .55; cursor: default; }
    :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); box-shadow: var(--bx-focus-halo, 0 0 0 2px #0B0C12); }
    @media (max-width: 820px) { button, input[type="text"], input[type="password"] { min-height: 44px; } }
  `];

  constructor() {
    super();
    this.mode = 'draft'; this.offer = null; this.source = ''; this.tile = ''; this.place = ''; this.admin = false; this.refused = null; this.signin = null;
    this._vault = ''; this._scope = ''; this._user = ''; this._busy = false; this._err = ''; this._copied = false;
    this._id = `si${++seq}`;
  }

  connectedCallback() {
    super.connectedCallback();
    if (this.mode === 'show') return;
    signInVault().then((v) => { this._vault = v.absent ? null : v.vault; });
  }
  disconnectedCallback() {
    const sec = this._secretEl();
    if (sec) sec.value = ''; // nothing typed outlives the form
    clearTimeout(this._copyTimer);
    super.disconnectedCallback();
  }
  updated(ch) {
    // a sign-in the host refused: the token field (emptied when it was sent) takes the focus
    if (ch.has('refused') && this.refused) this.updateComplete.then(() => this._secretEl()?.focus());
    if (ch.has('offer') && ch.get('offer') && S.placeText(ch.get('offer')) !== S.placeText(this.offer)) { this._scope = ''; this._err = ''; }
  }

  _secretEl() { return this.renderRoot?.querySelector?.('input[type="password"]') || null; }
  get _choices() { return this.mode === 'workspace' ? [] : S.scopeChoices(this.offer, { admin: this.admin, tile: this.mode === 'tile' }); }
  get _chosen() { return this.mode === 'workspace' ? 'workspace' : this._scope || this._choices[0]?.value || 'draft'; }
  // where the sign-in serves, as the body names it
  _at() {
    const scope = this._chosen;
    const place = this.mode === 'workspace' ? this.place : this._choices.find((c) => c.value === 'workspace')?.place || '';
    return { scope, at: { source: this.source, tile: this.tile, place } };
  }

  // _send(body) → the request, under way: POST /imports/signins (the caller empties its field as it leaves)
  _send(body) { return xfetch('/api/xbin/imports/signins', { method: 'POST', headers: { 'content-type': 'application/json' }, body }); }

  async _token() {
    const el = this._secretEl();
    if (this._busy || !el) return;
    if (!el.value) { this._err = W.noToken; el.focus(); return; }
    const { scope, at } = this._at();
    this._busy = true; this._err = '';
    let r = null, b = {};
    try {
      const sent = this._send(JSON.stringify(S.tokenBody(scope, at, this._user.trim(), el.value)));
      el.value = ''; // the secret leaves with the request and nowhere else
      r = await sent;
      b = await r.json().catch(() => ({}));
    } catch (e) {
      b = { error: `No answer from xbind (${e?.message || e}). Try again.` };
    } finally {
      el.value = '';
      this._busy = false;
    }
    if (!r?.ok) return this._refusedMake(r, b, el);
    this.dispatchEvent(new CustomEvent('bx-signin-made', { bubbles: true, composed: true, detail: { signin: b.signin || null } }));
  }

  async _key() {
    if (this._busy) return;
    const { scope, at } = this._at();
    this._busy = true; this._err = '';
    let r = null, b = {};
    try {
      r = await this._send(JSON.stringify(S.keyBody(scope, at)));
      b = await r.json().catch(() => ({}));
    } catch (e) { b = { error: `No answer from xbind (${e?.message || e}). Try again.` }; } finally { this._busy = false; }
    if (!r?.ok) return this._refusedMake(r, b);
    this.signin = b.signin || null;
    this.dispatchEvent(new CustomEvent('bx-signin-made', { bubbles: true, composed: true, detail: { signin: b.signin || null } }));
  }

  // a sign-in xbind didn't make: the vault's sentence in the form's place, else its words under the form
  _refusedMake(r, b, el) {
    if (r?.status === 503 && /^vault-/.test(b?.refusal || '')) { this._vault = b.refusal === 'vault-locked' ? 'locked' : 'sealed'; signInVault({ again: true }); return; }
    this._err = W.failedMake(b?.error || `error ${r?.status || 0}`);
    el?.focus();
  }

  _again() {
    this.dispatchEvent(new CustomEvent('bx-signin-again', { bubbles: true, composed: true, detail: { signin: this.signin } }));
  }

  async _copy(text) {
    try { await navigator.clipboard.writeText(text); } catch {
      // (a page without the clipboard API: the key is selected for the person's own copy)
      const sel = getSelection?.(), code = this.renderRoot.querySelector('[data-public-key]');
      if (sel && code) { sel.removeAllRanges(); const rg = document.createRange(); rg.selectNodeContents(code); sel.addRange(rg); }
      try { document.execCommand('copy'); } catch { /* selected: the person copies */ }
    }
    this._copied = true;
    clearTimeout(this._copyTimer);
    this._copyTimer = setTimeout(() => { this._copied = false; }, 2000);
  }

  _scopes() {
    const c = this._choices;
    if (c.length < 2) return nothing;
    const chosen = c.find((x) => x.value === this._chosen);
    return html`<span class="lbl" id=${`${this._id}-use`}>${W.useFor}</span>
      <div class="scopes" role="radiogroup" aria-labelledby=${`${this._id}-use`}>${c.map((x) => html`<label><input type="radio" name=${`${this._id}-scope`} value=${x.value}
        .checked=${x.value === this._chosen} ?disabled=${this._busy} @change=${() => { this._scope = x.value; }}><span>${x.label}</span></label>`)}</div>
      ${chosen?.says ? html`<p class="sub warn" data-workspace-says>${chosen.says}</p>` : nothing}`;
  }

  _tokenForm() {
    const id = this._id, label = this.mode === 'workspace' ? W.submitAdd : this.mode === 'tile' ? W.submitTile : W.submit;
    return html`<div class="h" id=${`${id}-h`}>${W.signInTo(this.offer?.host || S.splitPlace(this.place).host)}</div>
      <div class="grid">
        <label for=${`${id}-user`}>${W.user}</label>
        <input id=${`${id}-user`} type="text" data-signin-user autocomplete="off" spellcheck="false" placeholder=${W.userHint} .value=${this._user} ?disabled=${this._busy}
          @input=${(e) => { this._user = e.target.value; this._err = ''; }}
          @keydown=${(e) => { if (e.key === 'Enter') { e.preventDefault(); const s = this._secretEl(); if (s?.value) this._token(); else s?.focus(); } }}>
        <label for=${`${id}-secret`}>${W.token}</label>
        <input id=${`${id}-secret`} type="password" data-signin-secret autocomplete="new-password" spellcheck="false" ?disabled=${this._busy}
          @input=${() => { this._err = ''; }} @keydown=${(e) => { if (e.key === 'Enter') { e.preventDefault(); this._token(); } }}>
        ${this._scopes()}
      </div>
      <p class="sub">${W.enough}</p>
      ${this._err ? html`<p class="err" role="alert" data-signin-error><bx-icon name="error"></bx-icon><span>${this._err}</span></p>` : nothing}
      <div class="btns"><button type="button" class="primary" data-act="signin" ?disabled=${this._busy} @click=${() => this._token()}>${this._busy ? W.signing : label}</button></div>`;
  }

  _keyForm() {
    if (this.signin?.publicKey) {
      const again = this.mode === 'draft' ? W.lookAgain : this.mode === 'tile' ? W.checkAgain : '';
      return html`${keyBox(S.keyView(this.signin), this)}
        ${again ? html`<div class="btns"><button type="button" class="primary" data-act="look-again" @click=${() => this._again()}>${again}</button></div>` : nothing}`;
    }
    const ws = this._chosen === 'workspace' && this.mode !== 'workspace';
    const label = this._busy ? W.making : this.mode === 'workspace' ? W.makeKeyAdd : ws ? `Make a key for ${this._at().at.place}` : W.makeKey;
    return html`${this._choices.length > 1 ? html`<div class="grid">${this._scopes()}</div>` : nothing}
      ${this._err ? html`<p class="err" role="alert" data-signin-error><bx-icon name="error"></bx-icon><span>${this._err}</span></p>` : nothing}
      <div class="btns"><button type="button" class="primary" data-act="make-key" ?disabled=${this._busy} @click=${() => this._key()}>${label}</button></div>`;
  }

  render() {
    if (this.mode === 'show') return this.signin?.publicKey ? html`<div class="si">${keyBox(S.keyView(this.signin), this)}</div>` : nothing;
    if (this._vault === null) return nothing; // an xbind without sign-ins: the caller's sentence alone
    const kind = this.offer?.kind || 'token';
    const sealed = S.vaultSaid(this._vault);
    return html`<div class="si" role="group" aria-labelledby=${`${this._id}-h`} data-signin-form=${kind}>
      ${sealed ? html`<span class="h" id=${`${this._id}-h`} hidden>${W.signInTo(this.offer?.host || '')}</span><p class="vault" role="status" data-vault>${sealed}</p>`
        : kind === 'ssh' ? html`<span class="h" id=${`${this._id}-h`} hidden>${W.signInTo(this.offer?.host || '')}</span>${this._keyForm()}` : this._tokenForm()}
    </div>`;
  }

  // the harness's surface: what is drawn, in words (never the secret: the field's emptiness alone)
  testApi() {
    const el = this;
    return {
      get state() {
        const r = el.renderRoot;
        return { kind: el.offer?.kind || '', vault: el._vault, scopes: el._choices.map((c) => c.label), scope: el._chosen, busy: el._busy, error: el._err,
          secretEmpty: !el._secretEl()?.value, focused: !!r?.activeElement?.matches?.('[data-signin-secret]'),
          key: el.signin?.publicKey ? S.keyView(el.signin) : null };
      },
      setScope: (v) => { el._scope = v; },
    };
  }
}
if (!customElements.get('bx-import-signin')) customElements.define('bx-import-signin', BxImportSignin);
