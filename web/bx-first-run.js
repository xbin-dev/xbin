/**
 * bx-first-run.js — <bx-first-run>, the first-run sheet (/vendor/bx-first-run.js,
 * D237, D276; docs/auth.md §Owner login mechanics): xbin's own chrome over the
 * shell. The owner's first visit becomes their account, the vault, a language
 * model and their workspace agent, in two pages:
 *
 *   page 1 — "Welcome to your workspace"          shown in the bootstrap state (GET /api/xbin/first-run:
 *                                                 the owner token's browser session, no accounts yet)
 *     a username (admin, selected), a password    POST /users {id, role: admin}, then
 *                                                 POST /first-run/session: this browser signs in as it
 *     the vault's passphrase, twice — or          POST /vault-unseal, as the account — only when the vault
 *     Generate (and Copy)                         is unconfigured (once, to unlock, when sealed — tried
 *                                                 first; none when the host unseals it)
 *   page 2 — "Connect a language model"           only when no model is in force (an admin's, or the
 *                                                 host's file, XBIN_LLM_CONFIG) and the host doesn't hold
 *                                                 the setting: no skip
 *     a provider (OpenAI, OpenRouter, Other:      PUT /llm/upstreams/{name} {baseURL, key} (the key under
 *     its base URL), its API key                  the vault — set up or opened here first when it isn't),
 *                                                 GET /llm/v1/models (one refused, unreachable or empty:
 *                                                 said in place, the upstream taken out again)
 *     the default model (one preselected)         POST /llm/upstreams/{name}/test {model}, then
 *                                                 PUT /llm/config {defaults: {model}}
 *   last — the person's workspace agent           PUT /delegate/workspace {enabled: true, who: "me"} (or
 *                                                 {who: "me"}), as the account — only where nobody switched
 *                                                 it before; what the host's file decided stays
 *
 * then the page reloads as the account; the dock is not opened (the welcome
 * tile leads). Page 2 is "owed" from the moment this browser is the
 * account's (localStorage OWED_KEY = the account's id) until a default model
 * is set: a reload meanwhile mounts the sheet on page 2 again (the shell's
 * hook, for that account only). It is no gate of xbind's: a workspace
 * without a model stays usable, its setup steps and the admin alert say
 * what is missing. A step after the account that fails is said as what is
 * left — the person is signed in by then, never locked out.
 *
 * A temporary demo (xbind run with XBIN_TEMP_DEMO, D304: GET /first-run
 * {demo: true}) has no page 1: the sheet asks nothing and makes one call,
 * POST /first-run/demo, after which this browser is signed in as the demo's
 * account (xbind makes it, with a password nobody knows: the workspace's
 * sign-in link is how its person comes back). Then as above: page 2 where
 * no model is in force, the workspace agent, the reload.
 *
 * Rendered into the light DOM, in document.body, so a password manager sees
 * an ordinary sign-up form (autocomplete username and new-password); the
 * vault's fields and the provider's key belong to forms of their own that
 * say they aren't a sign-in. Never inside a frame: there it removes itself
 * and says nothing (the person opens the workspace directly).
 *
 * Keyboard-first: focus starts in the username (its "admin" selected, so
 * typing replaces it), Enter moves on (a field that isn't right yet says why
 * in place), Enter in the last field is the page's button. Errors sit under
 * their field (aria-describedby). On a phone it fills the visible part of
 * the screen — above the keyboard — with the button row pinned under it.
 *
 * Mounted by the hook of today's shells and of the shells since D237 (same
 * element, no attributes, events bx-first-run-made {user, agent, left}).
 *
 *   testApi()   {plan, page, phase, errors, busy, left, made, demo, fields: {id, provider, url, model}, generated, copied, models}
 */
import { LitElement, html, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import {
  WORDS, DONE_KEY, OWED_KEY, SKIP_KEY, DEFAULT_ID, plan, agentPlan, modelOwed, check, checkModel, idError, newPassphrase,
  PROVIDERS, providerOf, upstreamName, modelsOf, pickModel, connectError, owes, fieldOf, lostAccount,
} from '/vendor/first-run-words.js';

async function call(path, { method = 'GET', body } = {}) {
  try {
    const r = await fetch('/api/xbin' + path, {
      method, credentials: 'same-origin', cache: 'no-store',
      headers: body !== undefined ? { 'Content-Type': 'application/json' } : {},
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    let data = null;
    try { data = await r.json(); } catch { /* not JSON */ }
    const e = data && data.error;
    return { ok: r.ok, status: r.status, data, error: (typeof e === 'string' && e) || (e && e.message) || (r.ok ? '' : `xbin answered ${r.status}`) };
  } catch {
    return { ok: false, status: 0, data: null, error: WORDS.errors.offline };
  }
}

// this browser's mark: the account whose page 2 it still owes
const owed = {
  get() { try { return localStorage.getItem(OWED_KEY) || ''; } catch { return ''; } },
  set(id) { try { localStorage.setItem(OWED_KEY, id); } catch { /* no storage: a reload ends the flow, the setup steps stay */ } },
  clear() { try { localStorage.removeItem(OWED_KEY); } catch { /* none */ } },
};
const hostOf = (url) => { try { return new URL(url).host || url; } catch { return url; } };
const q = encodeURIComponent;

// one stylesheet for the light DOM, scoped by the element's name — under :root, so it outranks the page's .bx
// controls (theme.css: .bx input, .bx button); theme tokens only. The sheet is modal over an inert shell: its
// layer is above every layer of the shell's (the phone drawer's 3600, dialogs' and toasts' 4000) — at 1000 the
// closed drawer's shadow was painted over the sheet's left edge on a phone
const CSS = `
:root bx-first-run { position: fixed; inset: 0; z-index: 5000; display: flex; overflow: auto; padding: 24px 16px; box-sizing: border-box;
  background: var(--bx-scrim); color: var(--bx-text); font: var(--bx-font); letter-spacing: var(--bx-tracking-ui); overscroll-behavior: contain; }
:root bx-first-run * { box-sizing: border-box; }
:root bx-first-run .plate { margin: auto; width: min(480px, 100%); background: var(--bx-panel); border: 1px solid var(--bx-border-strong);
  border-top: 3px solid var(--bx-text); border-radius: var(--bx-radius); box-shadow: var(--bx-shadow-pop); }
:root bx-first-run .xbar { display: flex; align-items: center; gap: 8px; padding: 4px 16px; background: var(--bx-text); color: var(--bx-bg);
  font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; }
:root bx-first-run .main { padding: 16px 20px 20px; display: flex; flex-direction: column; gap: 4px; }
:root bx-first-run h1 { margin: 0; font: var(--bx-font-heading); letter-spacing: var(--bx-tracking-heading); overflow-wrap: anywhere; }
:root bx-first-run p { margin: 0; overflow-wrap: anywhere; }
:root bx-first-run .lead { margin: 4px 0 8px; color: var(--bx-muted); }
:root bx-first-run form { display: contents; }
:root bx-first-run label { display: block; margin: 10px 0 4px; font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); font-weight: 600; }
:root bx-first-run input, :root bx-first-run select { width: 100%; min-width: 0; min-height: var(--bx-control-h); padding: 4px 8px; background: var(--bx-panel); color: var(--bx-text);
  border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); font: var(--bx-font); letter-spacing: var(--bx-tracking-ui); }
:root bx-first-run input.mono { font-family: var(--bx-mono); letter-spacing: var(--bx-tracking-code); }
:root bx-first-run input[aria-invalid="true"], :root bx-first-run select[aria-invalid="true"] { border-color: var(--bx-danger); }
:root bx-first-run input:disabled, :root bx-first-run select:disabled { opacity: .6; }
:root bx-first-run :focus-visible { outline: var(--bx-focus-outline); outline-offset: var(--bx-focus-offset); box-shadow: var(--bx-focus-halo); }
:root bx-first-run .hint { margin-top: 4px; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); overflow-wrap: anywhere; }
:root bx-first-run .hint b { color: var(--bx-text); font-weight: 600; }
:root bx-first-run .hint.mono, :root bx-first-run .mono { font-family: var(--bx-mono); letter-spacing: var(--bx-tracking-code); }
:root bx-first-run .err { display: flex; gap: 6px; align-items: flex-start; margin-top: 4px; color: var(--bx-danger); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); overflow-wrap: anywhere; }
:root bx-first-run .err bx-icon, :root bx-first-run .ok bx-icon { flex: none; }
:root bx-first-run .ok { display: flex; gap: 6px; align-items: flex-start; margin: 4px 0 0; overflow-wrap: anywhere; }
:root bx-first-run .ok bx-icon { color: var(--bx-ok); margin-top: 1px; }
:root bx-first-run fieldset { margin: 14px 0 0; padding: 10px 12px 12px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); min-width: 0; }
:root bx-first-run legend { padding: 0 4px; font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase; color: var(--bx-muted); }
:root bx-first-run fieldset > label:first-of-type { margin-top: 6px; }
:root bx-first-run .line { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
:root bx-first-run .line > input { flex: 1 1 220px; width: auto; }
:root bx-first-run .line > button { flex: none; width: auto; }
:root bx-first-run .keep { margin-top: 8px; }
:root bx-first-run .agent { display: flex; gap: 8px; align-items: flex-start; margin: 14px 0 0; padding: 10px 12px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); }
:root bx-first-run .agent bx-icon { flex: none; margin-top: 1px; }
:root bx-first-run .seg { display: flex; }
:root bx-first-run .seg button { flex: 1 1 0; width: auto; min-width: 0; margin-left: -1px; border-radius: 0; font-weight: 400; }
:root bx-first-run .seg button:first-child { margin-left: 0; border-radius: var(--bx-radius) 0 0 var(--bx-radius); }
:root bx-first-run .seg button:last-child { border-radius: 0 var(--bx-radius) var(--bx-radius) 0; }
:root bx-first-run .seg button[aria-pressed="true"] { position: relative; z-index: 1; font-weight: 600; color: var(--bx-selection-text);
  background: var(--bx-selection); border-color: var(--bx-accent); }
:root bx-first-run .seg button[aria-pressed="true"]:hover:not(:disabled) { background: var(--bx-selection); }
:root bx-first-run .btns { display: flex; flex-direction: column; gap: 8px; margin-top: 16px; }
:root bx-first-run button, :root bx-first-run a.btn { display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: var(--bx-control-h); width: 100%;
  padding: 6px 12px; border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius); background: var(--bx-panel); color: var(--bx-text);
  font: var(--bx-font); letter-spacing: var(--bx-tracking-ui); font-weight: 600; text-align: center; text-decoration: none; cursor: pointer; white-space: normal; }
:root bx-first-run button:hover:not(:disabled), :root bx-first-run a.btn:hover { background: var(--bx-hover); }
:root bx-first-run button.primary, :root bx-first-run a.btn.primary { background: var(--bx-accent); border-color: var(--bx-accent); color: var(--bx-accent-ink); }
:root bx-first-run button.primary:hover:not(:disabled), :root bx-first-run a.btn.primary:hover { background: var(--bx-accent-hover); border-color: var(--bx-accent-hover); }
:root bx-first-run button:disabled { opacity: .55; cursor: default; }
:root bx-first-run .token { margin-top: 12px; padding-top: 10px; border-top: 1px solid var(--bx-border); }
:root bx-first-run .status { margin-top: 10px; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); min-height: 16px; }
:root bx-first-run ul.left { margin: 8px 0 0; padding-left: 20px; display: flex; flex-direction: column; gap: 6px; }
@media (max-width: 520px) {
  :root bx-first-run { padding: 0; scroll-padding-bottom: 96px; } /* a field scrolled to above the pinned buttons */
  :root bx-first-run .plate { width: 100%; min-height: 100%; border-left: 0; border-right: 0; border-bottom: 0; border-radius: 0; box-shadow: none; display: flex; flex-direction: column; }
  :root bx-first-run .main { padding: 14px 16px 0; flex: 1 0 auto; }
  :root bx-first-run .btns { position: sticky; bottom: 0; z-index: 2; margin-top: auto; padding: 12px 0 calc(12px + env(safe-area-inset-bottom, 0px)); background: var(--bx-panel); }
  :root bx-first-run .token { margin-bottom: 16px; }
  :root bx-first-run .line > input { flex-basis: 100%; } /* the passphrase whole, Copy and Generate under it */
}
/* a phone's keyboard zooms into a field under 16 px (iOS): a field, a picker and a button are 16 px where fingers are */
@media (max-width: 520px), (pointer: coarse) {
  :root bx-first-run input, :root bx-first-run select, :root bx-first-run button, :root bx-first-run a.btn { font-size: 16px; min-height: 44px; }
}
`;
function style() {
  if (document.getElementById('bx-first-run-css')) return;
  const s = document.createElement('style');
  s.id = 'bx-first-run-css';
  s.textContent = CSS;
  document.head.append(s);
}

// the field keys, with each one's input id
const IDS = { id: 'bxfr-id', password: 'bxfr-pw', vault: 'bxfr-vault', repeat: 'bxfr-repeat', url: 'bxfr-url', key: 'bxfr-key', model: 'bxfr-model', form: 'bxfr-form' };

export class BxFirstRun extends LitElement {
  static properties = {
    plan: { attribute: false },
    _f: { state: true }, _err: { state: true }, _busy: { state: true }, _left: { state: true }, _made: { state: true },
    _page: { state: true }, _p2: { state: true }, _gen: { state: true }, _copied: { state: true }, _demo: { state: true },
  };

  createRenderRoot() { return this; }

  constructor() {
    super();
    this.plan = null;
    this._f = { id: DEFAULT_ID, password: '', vault: '', repeat: '', provider: PROVIDERS[0].id, url: '', key: '', model: '' };
    this._err = {}; this._busy = ''; this._left = null; this._made = null;
    this._page = 'account'; // 'account' (page 1) | 'model' (page 2)
    this._p2 = null;        // page 2: {vault, plain, vaultWhy, phase: provider | pick, name, who, other, models, own}
    this._gen = false; this._copied = ''; // the vault's passphrase was generated here; Copy's outcome: '' | copied | manual
    this._demo = null;      // a temporary demo's run, in place of page 1: null (not one) | {error}
    this._focused = '';
  }

  connectedCallback() {
    super.connectedCallback();
    let framed = true;
    try { framed = window.top !== window.self; } catch { /* a cross-origin top: framed */ }
    if (framed) { this.remove(); return; } // a sheet that asks for a password is never drawn inside another page
    style();
    try { localStorage.removeItem(SKIP_KEY); } catch { /* none */ } // "Not now" is gone (D276): this browser is asked like any other
    // on a phone the sheet is the part of the screen the keyboard leaves
    this._vv = () => {
      const v = window.visualViewport;
      if (!v) return;
      this.style.top = `${Math.round(v.offsetTop)}px`;
      this.style.height = `${Math.round(v.height)}px`;
      this.style.bottom = 'auto';
    };
    window.visualViewport?.addEventListener('resize', this._vv);
    window.visualViewport?.addEventListener('scroll', this._vv);
    this._vv();
    if (!this.plan && this._page === 'account') this.load();
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    window.visualViewport?.removeEventListener('resize', this._vv);
    window.visualViewport?.removeEventListener('scroll', this._vv);
  }

  /**
   * load(): which page, and what it asks — page 2 again when this browser
   * owes the signed-in account its model (a reload during it), else page 1,
   * read from xbind (the vault, the model, the workspace agent's switch).
   */
  async load() {
    const mark = owed.get();
    if (mark) {
      const who = await call('/whoami');
      const me = who.ok && who.data && who.data.kind === 'user' ? who.data.id : '';
      if (owes(mark, me)) { this._f = { ...this._f, id: me }; await this._toModel(); return; }
      if (who.ok) owed.clear(); // another account's, or the token's: not owed here
    }
    const [v, l, w, c, fr1] = await Promise.all([call('/vault-status'), call('/llm'), call('/delegate/workspace'), call('/llm/config'), call('/first-run')]);
    const fr = fr1.ok ? fr1 : await call('/first-run'); // asked once more: whether this is a temporary demo decides if a form is drawn at all
    this.plan = plan({ vault: v.ok ? v.data : null, llm: l.ok ? l.data : null, ws: w.ok ? w.data : null, cfg: c.ok ? c.data : null });
    if (fr.ok && fr.data && fr.data.demo) {
      // a temporary demo: nothing is asked — and where its state moved on since the shell looked (another tab
      // signed this browser in), there is nothing for a sheet to do: the workspace as it is now — under the
      // demo's own words while it reloads, never page 1's form (the plan above would draw it)
      if (fr.data.bootstrap) this._demoRun(); else { this._demo = {}; this._finish(); }
    }
  }

  updated() {
    // focus where a page starts: the username (its value selected), page 2's key or its model
    const at = this._page === 'model' ? `model:${this._p2 && this._p2.phase}` : this.plan && !this._demo ? 'account' : '';
    if (!at || this._focused === at || this._left || this._made) return;
    this._focused = at;
    if (at === 'account') this._focus('id', true);
    else if (at === 'model:pick') this._focus('model');
    else if (at === 'model:provider') this._focus(providerOf(this._f.provider).id === 'other' ? 'url' : 'key');
  }

  testApi() {
    const p2 = this._p2;
    return {
      plan: this.plan, page: this._page, phase: p2 ? p2.phase : '', p2: p2 ? { ...p2, models: [...(p2.models || [])] } : null,
      errors: { ...this._err }, busy: this._busy, left: this._left, made: this._made, demo: this._demo ? { ...this._demo } : null,
      fields: { id: this._f.id, provider: this._f.provider, url: this._f.url, model: this._f.model },
      generated: this._gen, copied: this._copied, models: p2 ? [...(p2.models || [])] : [],
    };
  }

  _focus(k, select = false) {
    this.updateComplete.then(() => {
      const el = this.querySelector(`#${IDS[k] || IDS.id}`);
      if (!el) return;
      el.focus();
      if (select && typeof el.select === 'function') el.select();
    });
  }

  _vaultKind() { return this._page === 'model' ? (this._p2 && this._p2.vault) || '' : (this.plan && this.plan.vault) || ''; }

  _order() {
    const v = this._vaultKind(), vf = v === 'new' ? ['vault', 'repeat'] : v === 'unlock' ? ['vault'] : [];
    if (this._page === 'model') {
      if (this._p2 && this._p2.phase === 'pick') return ['model'];
      return [...(providerOf(this._f.provider).id === 'other' ? ['url'] : []), 'key', ...vf];
    }
    return ['id', 'password', ...vf];
  }

  _set(k, value) {
    const f = { ...this._f, [k]: k === 'id' ? value.toLowerCase() : value };
    this._f = f;
    if ((k === 'vault' || k === 'repeat') && this._copied) this._copied = ''; // a passphrase changed by hand: Copy copies it again
    if (this._err[k] || this._err.form) { const e = { ...this._err }; delete e[k]; delete e.form; this._err = e; }
  }

  _key(e) {
    if (e.key !== 'Enter' || e.isComposing || this._busy || e.target.localName !== 'input') return;
    e.preventDefault();
    const k = e.target.dataset.k;
    const err = this._page === 'model' ? checkModel(this._f, this._p2, k) : check(this._f, this.plan, k);
    if (err[k]) { this._err = { ...this._err, [k]: err[k] }; return; }
    const order = this._order(), next = order[order.indexOf(k) + 1];
    if (next) this._focus(next);
    else if (this._page === 'model') this._connect(); else this._submit();
  }

  _fail(k, msg) {
    this._busy = '';
    this._err = { [k]: msg };
    if (k !== 'form') this._focus(k);
  }

  // ---- the vault's passphrase: Generate, Copy ----

  _generate() {
    const pass = newPassphrase();
    this._f = { ...this._f, vault: pass, repeat: pass };
    this._gen = true; this._copied = '';
    const e = { ...this._err }; delete e.vault; delete e.repeat; this._err = e;
  }

  async _copy() {
    const text = this._f.vault;
    let ok = false;
    try {
      if (navigator.clipboard && window.isSecureContext) { await navigator.clipboard.writeText(text); ok = true; }
    } catch { /* refused: the field's text, selected */ }
    if (!ok) {
      const el = this.querySelector(`#${IDS.vault}`);
      if (el) { el.focus(); el.select(); try { el.setSelectionRange(0, text.length); } catch { /* not a text field */ } }
      try { ok = document.execCommand('copy'); } catch { ok = false; }
    }
    this._copied = ok ? 'copied' : 'manual';
  }

  // ---- a temporary demo: no page 1 ----

  /**
   * _demoRun(): the one call a temporary demo's first run is — xbind makes
   * the demo's account (or finds it) and this browser is signed in as it;
   * then the sheet's ordinary end. Nothing was asked, so nothing can be
   * corrected: an answer that was lost after xbind signed the browser in is
   * found by asking who this browser is now; a 409 (the workspace's
   * accounts aren't the demo's any more: they sign in at /login) gives the
   * workspace back as it is; anything else is said in place, with Try
   * again.
   */
  async _demoRun() {
    if (this._busy) return;
    this._demo = {};
    this._busy = WORDS.busy.demo;
    const r = await call('/first-run/demo', { method: 'POST' });
    let id = r.ok && r.data && r.data.user ? r.data.user.id : '';
    if (!id) {
      const who = await call('/whoami');
      if (who.ok && who.data && who.data.kind === 'user') id = who.data.id;
    }
    if (!id && r.status === 409) return this._finish();
    if (!id) {
      this._busy = '';
      this._demo = { error: r.error || WORDS.errors.offline };
      this.updateComplete.then(() => this.querySelector('[data-retry]')?.focus());
      return;
    }
    // signed in as the demo's account from here
    this._f = { ...this._f, id };
    const p = this.plan;
    if (p.model) { owed.set(id); return this._toModel(); }
    // a vault xbind could not open by itself (one from before the demo, or rekeyed since) is said, not passed over
    return this._end(p.vault === 'unlock' ? [WORDS.vaultLockedLeft] : p.vault === 'new' ? [WORDS.vaultLeft(WORDS.noPassphrase)] : []);
  }

  // ---- page 1: the account ----

  async _submit() {
    const p = this.plan;
    if (this._busy || !p) return;
    const errs = check({ ...this._f, id: this._f.id.trim() }, p);
    const first = this._order().find((k) => errs[k]);
    if (first) {
      this._err = errs;
      this._focus(first);
      return;
    }
    this._err = {};
    const f = this._f, id = f.id.trim();
    // a locked vault first: its passphrase is the one thing here that can be mistyped and typed again
    if (p.vault === 'unlock') {
      this._busy = WORDS.busy.vault;
      const r = await call('/vault-unseal', { method: 'POST', body: { passphrase: f.vault } });
      if (!r.ok) return this._fail('vault', r.status === 403 ? WORDS.errors.wrongUnlock : r.error);
      this.plan = { ...p, vault: '' }; // open now: not asked again if the account needs another try
    }
    this._busy = WORDS.busy.account;
    // no name: the account is called by its username (POST /users's default)
    let r = await call('/users', { method: 'POST', body: { id, role: 'admin', password: f.password } });
    let found = false;
    if (!r.ok && (r.status === 0 || (r.status === 409 && fieldOf('account', r.status, r.error) === 'id'))) {
      // a lost answer, or a retry after one: whether this attempt's account
      // exists is read again before anything is said — never a second admin
      const [fr, us] = await Promise.all([call('/first-run'), call('/users')]);
      const next = lostAccount({ status: r.status, bootstrap: fr.ok && fr.data ? !!fr.data.bootstrap : null,
        ids: us.ok && us.data ? (us.data.users || []).map((u) => u.id) : null, id });
      if (next === 'unknown') return this._fail('form', WORDS.errors.unknownMade);
      if (next === 'nothing') return this._fail('form', WORDS.errors.nothingMade);
      if (next === 'swap') found = true; // the swap, with the password just typed, tells whether it is this attempt's
    }
    if (!r.ok && !found) return this._fail(fieldOf('account', r.status, r.error), r.status === 409 ? WORDS.errors.taken : r.error);
    this._busy = WORDS.busy.signin;
    r = await call('/first-run/session', { method: 'POST', body: { id, password: f.password } });
    if (!r.ok && found && r.status === 401) return this._fail('id', WORDS.errors.taken); // an account of that name, not this attempt's
    if (!r.ok) { this._busy = ''; this._made = { id, why: r.error }; return; }
    // signed in as the account from here: what fails now is said as what is left
    this._f = { ...this._f, id };
    if (p.model) owed.set(id); // a reload from here comes back to page 2, as this account
    let vaultWhy = '';
    if (p.vault === 'new') {
      this._busy = WORDS.busy.vault;
      const v = await call('/vault-unseal', { method: 'POST', body: { passphrase: f.vault } });
      if (!v.ok) vaultWhy = v.error;
    }
    if (p.model) return this._toModel(vaultWhy);
    return this._end(vaultWhy ? [WORDS.vaultLeft(vaultWhy)] : []);
  }

  // ---- page 2: a language model ----

  /**
   * _toModel(vaultWhy): page 2, read from xbind as the account — or, when
   * nothing is owed any more (a model in force with a default, the setting
   * not an admin's here), on to the last step. vaultWhy: page 1's vault
   * setup failed — it is asked again here, before the key needs it.
   */
  async _toModel(vaultWhy = '') {
    this._busy = WORDS.busy.loading;
    const [v, c, l] = await Promise.all([call('/vault-status'), call('/llm/config'), call('/llm')]);
    const cfg = c.ok ? c.data : null, llm = l.ok ? l.data : null;
    // nothing owed any more: a default model is set, the setting is the host's, or it isn't this account's (an admin's)
    const done = (llm && llm.configured && llm.defaults && llm.defaults.model) || c.status === 403 || (llm && cfg && !llm.configured && !modelOwed(llm, cfg));
    if (done) { owed.clear(); return this._end(vaultWhy ? [WORDS.vaultLeft(vaultWhy)] : []); }
    const mode = v.ok && v.data ? v.data.mode : '';
    const p2 = { vault: mode === 'unconfigured' ? 'new' : mode === 'sealed' ? 'unlock' : '', plain: mode === 'plaintext', vaultWhy, phase: 'provider', name: '', who: '', other: false, models: [], own: true };
    if (llm && llm.configured) {
      // a provider is in (a reload after Connect): its models, to choose the default from
      const list = await call('/llm/v1/models');
      const ups = ((cfg && cfg.upstreams) || []).filter((u) => u.source !== 'host');
      const models = ((list.ok && list.data && list.data.data) || []).map((m) => m && m.id).filter((id) => typeof id === 'string' && id && !id.startsWith('xbin/')
        && ups.some((u) => id.startsWith(`${u.name}/`)));
      if (models.length) {
        const u = ups.find((x) => models[0].startsWith(`${x.name}/`)) || ups[0];
        const pv = PROVIDERS.find((x) => x.baseURL && u && x.baseURL === u.baseURL);
        this._p2 = { ...p2, phase: 'pick', name: u ? u.name : '', who: pv ? pv.label : u ? u.name : '', other: !pv, models, own: false, baseURL: u ? u.baseURL : '' };
        this._f = { ...this._f, provider: pv ? pv.id : 'other', url: pv ? '' : (u && u.baseURL) || '', model: models.includes(this._f.model) ? this._f.model : pickOf(models, u ? u.name : '', pv) };
        this._page = 'model';
        this._busy = '';
        return;
      }
    }
    this._p2 = p2;
    this._page = 'model';
    this._busy = '';
    if (vaultWhy && p2.vault) this._err = { vault: WORDS.errors.vaultFailed(vaultWhy) };
  }

  async _connect() {
    const p2 = this._p2;
    if (this._busy || !p2) return;
    if (p2.phase === 'pick') return this._continue();
    const f = this._f, pv = providerOf(f.provider), other = pv.id === 'other';
    const errs = checkModel(f, p2);
    const first = this._order().find((k) => errs[k]);
    if (first) { this._err = errs; this._focus(first); return; }
    this._err = {};
    const url = other ? f.url.trim() : pv.baseURL;
    const name = other ? upstreamName(url) : pv.name, who = other ? hostOf(url) : pv.label;
    // the vault first: the key is sealed under it
    if (p2.vault) {
      this._busy = WORDS.busy.vault;
      const r = await call('/vault-unseal', { method: 'POST', body: { passphrase: f.vault } });
      if (!r.ok) return this._fail('vault', p2.vault === 'unlock' && r.status === 403 ? WORDS.errors.wrongUnlock : r.error);
      this._p2 = { ...this._p2, vault: '', vaultWhy: '' };
    }
    this._busy = WORDS.busy.key;
    const key = f.key.trim();
    const put = await call(`/llm/upstreams/${q(name)}`, { method: 'PUT', body: { baseURL: url, ...(key ? { key } : {}) } });
    if (!put.ok) return this._refused(connectError('upstream', put, who, other), '');
    this._busy = WORDS.busy.models(who);
    const list = await call('/llm/v1/models');
    const ms = list.ok ? modelsOf(list.data, name) : [];
    const listError = list.ok && list.data && list.data.upstream_errors ? list.data.upstream_errors[name] : '';
    let e = null;
    if (!list.ok) e = connectError('models', list, who, other);
    else if (!ms.length && listError) e = connectError('models', { listError }, who, other);
    else if (!ms.length) e = connectError('models', { empty: true }, who, other);
    if (e) return this._refused(e, name);
    this._p2 = { ...this._p2, phase: 'pick', name, who, other, models: ms.map((m) => `${name}/${m.id}`), own: true, baseURL: url };
    this._f = { ...this._f, key: '', model: `${name}/${pickModel(ms, pv.prefer)}` };
    this._busy = '';
  }

  // _refused(e, name): a step of Connect failed — the upstream it put in is taken out again (name), and it is said in place
  async _refused(e, name) {
    if (name) await call(`/llm/upstreams/${q(name)}`, { method: 'DELETE' });
    if (e.field === 'vault') { // the vault was sealed meanwhile, or isn't set up: its fields again
      const v = await call('/vault-status');
      const mode = v.ok && v.data ? v.data.mode : '';
      this._p2 = { ...this._p2, vault: mode === 'unconfigured' ? 'new' : mode === 'sealed' ? 'unlock' : '' };
    }
    if (e.field === 'key') this._f = { ...this._f, key: '' }; // refused: pasted again, not edited
    this._fail(e.field === 'model' ? 'form' : e.field, e.text);
  }

  async _continue() {
    const p2 = this._p2, model = this._f.model;
    if (this._busy || !p2) return;
    if (!model) return this._fail('model', WORDS.errors.noModel);
    this._err = {};
    const at = model.indexOf('/'), up = model.slice(0, at), bare = model.slice(at + 1);
    this._busy = WORDS.busy.trying(model);
    const t = await call(`/llm/upstreams/${q(up)}/test`, { method: 'POST', body: { model: bare } });
    const e = !t.ok ? connectError('test', { ...t, model }, p2.who, p2.other) : !t.data || !t.data.ok ? connectError('test', { result: { ...(t.data || {}), model } }, p2.who, p2.other) : null;
    if (e && e.field === 'key') {
      // the key was refused: back to the provider, the key asked again (an upstream this page put in is taken out)
      if (p2.own) await call(`/llm/upstreams/${q(up)}`, { method: 'DELETE' });
      this._p2 = { ...p2, phase: 'provider', models: [] };
      this._f = { ...this._f, key: '', url: p2.other ? (p2.baseURL || this._f.url) : this._f.url };
      this._focused = 'model:provider';
      return this._fail('key', e.text);
    }
    if (e) return this._fail(e.field === 'model' ? 'model' : e.field, e.text);
    this._busy = WORDS.busy.model;
    const r = await call('/llm/config', { method: 'PUT', body: { defaults: { model } } });
    if (!r.ok) return this._fail('model', r.error);
    owed.clear();
    return this._end([]);
  }

  // ---- the last step: the workspace agent, then the workspace ----

  async _end(left) {
    const [w, l] = await Promise.all([call('/delegate/workspace'), call('/llm')]);
    const a = agentPlan(l.ok ? l.data : null, w.ok ? w.data : null);
    let on = a.kind === 'host-on';
    if (a.kind === 'offer') {
      this._busy = WORDS.busy.agent;
      const r = await call('/delegate/workspace', { method: 'PUT', body: a.body });
      if (r.ok) on = true; else left.push(WORDS.agentLeft(r.error));
    }
    this._busy = '';
    this.dispatchEvent(new CustomEvent('bx-first-run-made', { bubbles: true, detail: { user: this._f.id, agent: on, left: left.length } }));
    if (left.length) { this._left = left; this.updateComplete.then(() => this.querySelector('[data-continue]')?.focus()); return; }
    this._finish();
  }

  _finish() {
    try { sessionStorage.setItem(DONE_KEY, 'done'); } catch { /* no storage: nothing follows from it */ }
    this._busy = WORDS.busy.done;
    location.replace('/'); // the shell again, as the account — not at the token's screen, which isn't theirs
  }

  // ---- drawing ----

  _field(k, label, input, hint = nothing) {
    const err = this._err[k];
    return html`<label for=${IDS[k]}>${label}</label>${input(err)}${hint}
      ${err ? html`<div class="err" id=${`${IDS[k]}-err`} data-err=${k}><bx-icon name="error"></bx-icon><span>${err}</span></div>` : nothing}`;
  }

  _input(k, { type = 'text', ac, form, hint = '', extra = {} } = {}) {
    const err = this._err[k] || (extra.invalid ? 'live' : '');
    return html`<input id=${IDS[k]} data-k=${k} name=${extra.name || k} type=${type} autocomplete=${ac} form=${form || nothing}
      class=${extra.mono ? 'mono' : nothing} placeholder=${extra.placeholder || nothing}
      .value=${this._f[k]} ?disabled=${!!this._busy} aria-invalid=${err ? 'true' : 'false'}
      aria-describedby=${[hint, this._err[k] ? `${IDS[k]}-err` : ''].filter(Boolean).join(' ') || nothing}
      autocapitalize=${extra.cap || nothing} autocorrect=${extra.cap === 'none' ? 'off' : nothing} spellcheck=${extra.spell === false ? 'false' : nothing}
      inputmode=${extra.mode || nothing} enterkeyhint=${extra.enter || nothing}
      data-1p-ignore=${extra.ignore ? '' : nothing} data-lpignore=${extra.ignore ? 'true' : nothing} data-bwignore=${extra.ignore ? 'true' : nothing}
      @input=${(e) => this._set(k, e.target.value)}>`;
  }

  render() {
    const model = this._page === 'model' && this._p2;
    if (!this.plan && !model) {
      return html`<div class="plate" role="dialog" aria-modal="true" aria-busy="true" aria-label=${this._page === 'model' ? WORDS.modelTitle : WORDS.title}>
        <div class="xbar"><bx-icon name="shield"></bx-icon><span>${WORDS.bar}</span></div>
        ${this._busy ? html`<div class="main"><div class="status" role="status" aria-live="polite">${this._busy}</div></div>` : nothing}</div>`;
    }
    const state = this._made ? 'made' : this._left ? 'left' : model ? 'model' : this._demo ? 'demo' : 'form';
    return html`<div class="plate" role="dialog" aria-modal="true" aria-labelledby="bxfr-h" data-state=${state} data-page=${model ? 'model' : 'account'}
      data-phase=${model ? this._p2.phase : nothing}>
      <div class="xbar"><bx-icon name="shield"></bx-icon><span>${WORDS.bar}</span></div>
      <div class="main">${this._made ? this._madeView() : this._left ? this._leftView() : model ? this._modelPage() : this._demo ? this._demoView() : this._form(this.plan)}</div>
    </div>`;
  }

  // the vault's fields: new (a passphrase, its repeat, Generate, Copy) or unlock (one)
  _vault(kind, lead = '') {
    if (kind === 'unlock') {
      return html`<fieldset data-vault="unlock"><legend>${WORDS.vault}</legend>
        <p class="hint" id="bxfr-vault-hint">${WORDS.vaultUnlockLine}</p>
        ${this._field('vault', WORDS.vaultUnlock, () => this._input('vault', { type: 'password', ac: 'off', form: 'bxfr-vaultform', hint: 'bxfr-vault-hint', extra: { name: 'vault-passphrase', ignore: true } }))}
      </fieldset>`;
    }
    if (kind !== 'new') return nothing;
    const busy = !!this._busy, gen = this._gen;
    const passInput = () => this._input('vault', { type: gen ? 'text' : 'password', ac: 'off', form: 'bxfr-vaultform', hint: 'bxfr-vault-hint',
      extra: { name: 'vault-passphrase', ignore: true, mono: gen, cap: 'none', spell: false } });
    return html`<fieldset data-vault="new"><legend>${WORDS.vault}</legend>
      ${lead ? html`<p class="hint">${lead}</p>` : nothing}
      <p class="hint" id="bxfr-vault-hint">${WORDS.vaultLine}</p>
      ${this._field('vault', WORDS.vaultNew, () => html`<div class="line">${passInput()}
        ${gen ? html`<button type="button" data-copy ?disabled=${busy} aria-describedby=${this._copied === 'manual' ? 'bxfr-copy-hint' : nothing}
          @click=${() => this._copy()}><bx-icon name=${this._copied === 'copied' ? 'ok' : 'copy'}></bx-icon>${this._copied === 'copied' ? WORDS.copied : WORDS.copy}</button>` : nothing}
        <button type="button" data-generate ?disabled=${busy} @click=${() => this._generate()}>${WORDS.generate}</button></div>`)}
      ${this._copied === 'manual' ? html`<p class="hint" id="bxfr-copy-hint" data-copy-hint role="status">${WORDS.copyBy}</p>` : nothing}
      ${this._field('repeat', WORDS.vaultRepeat, () => this._input('repeat', { type: gen ? 'text' : 'password', ac: 'off', form: 'bxfr-vaultform',
        extra: { name: 'vault-passphrase-again', ignore: true, mono: gen, cap: 'none', spell: false } }))}
      ${gen ? html`<p class="keep" data-keep>${WORDS.keepIt}</p>` : nothing}
    </fieldset>`;
  }

  _form(p) {
    const busy = !!this._busy;
    const live = idError(this._f.id.trim());
    return html`
      <h1 id="bxfr-h">${WORDS.title}</h1>
      <p class="lead">${WORDS.lead}</p>
      <form id="bxfr-form" novalidate autocomplete="on" @submit=${(e) => { e.preventDefault(); this._submit(); }} @keydown=${this._key}>
        ${this._field('id', WORDS.username, () => this._input('id', { ac: 'username', hint: live && !this._err.id ? 'bxfr-id-hint' : '',
          extra: { name: 'username', cap: 'none', spell: false, invalid: !!live, enter: 'next' } }),
          live && !this._err.id ? html`<div class="hint" id="bxfr-id-hint" data-id-rule>${live}</div>` : nothing)}
        ${this._field('password', WORDS.password, () => this._input('password', { type: 'password', ac: 'new-password', hint: 'bxfr-pw-hint', extra: { enter: p.vault ? 'next' : 'go' } }),
          html`<div class="hint" id="bxfr-pw-hint">${WORDS.passwordHint}</div>`)}
      </form>
      <form id="bxfr-vaultform" novalidate autocomplete="off" @submit=${(e) => { e.preventDefault(); this._submit(); }} @keydown=${this._key}></form>
      <div @keydown=${this._key}>${this._vault(p.vault)}</div>
      ${p.line ? html`<div class="agent" data-agent=${p.agent.kind}><bx-icon name="agent"></bx-icon><p>${p.line}</p></div>` : nothing}
      ${this._err.form ? html`<div class="err" data-err="form" role="alert"><bx-icon name="error"></bx-icon><span>${this._err.form}</span></div>` : nothing}
      <div class="btns">
        <button type="submit" form="bxfr-form" class="primary" data-primary ?disabled=${busy}>${p.primary}</button>
        <div class="status" role="status" aria-live="polite">${this._busy}</div>
      </div>
      <p class="hint token" data-token>${WORDS.token}</p>`;
  }

  _modelPage() {
    const p2 = this._p2, busy = !!this._busy, pv = providerOf(this._f.provider), other = pv.id === 'other';
    const head = html`<h1 id="bxfr-h">${WORDS.modelTitle}</h1><p class="lead">${WORDS.modelLead}</p>`;
    const formErr = this._err.form ? html`<div class="err" data-err="form" role="alert"><bx-icon name="error"></bx-icon><span>${this._err.form}</span></div>` : nothing;
    if (p2.phase === 'pick') {
      const one = p2.models.every((m) => m.startsWith(`${p2.name}/`));
      const err = this._err.model;
      return html`${head}
        <p class="ok" data-connected role="status"><bx-icon name="ok"></bx-icon><span>${WORDS.connected(p2.who || p2.name, p2.models.length)}</span></p>
        <form id="bxfr-modelform" novalidate @submit=${(e) => { e.preventDefault(); this._continue(); }}>
          <label for=${IDS.model}>${WORDS.model}</label>
          <select id=${IDS.model} data-k="model" ?disabled=${busy} aria-invalid=${err ? 'true' : 'false'}
            aria-describedby=${['bxfr-model-hint', err ? 'bxfr-model-err' : ''].filter(Boolean).join(' ')}
            @change=${(e) => this._set('model', e.target.value)}>
            ${p2.models.map((m) => html`<option value=${m} ?selected=${m === this._f.model}>${one ? m.slice(p2.name.length + 1) : m}</option>`)}
          </select>
          <div class="hint" id="bxfr-model-hint">${WORDS.modelHint}</div>
          ${err ? html`<div class="err" id="bxfr-model-err" data-err="model"><bx-icon name="error"></bx-icon><span>${err}</span></div>` : nothing}
        </form>
        ${formErr}
        <div class="btns">
          <button type="submit" form="bxfr-modelform" class="primary" data-primary ?disabled=${busy}>${WORDS.continue}</button>
          <div class="status" role="status" aria-live="polite">${this._busy}</div>
        </div>`;
    }
    const keyHint = p2.plain ? WORDS.keyPlain : other ? WORDS.keyHintOther : WORDS.keyHint;
    return html`${head}
      <form id="bxfr-provform" novalidate autocomplete="off" @submit=${(e) => { e.preventDefault(); this._connect(); }} @keydown=${this._key}>
        <label id="bxfr-prov-l">${WORDS.provider}</label>
        <div class="seg" role="group" aria-labelledby="bxfr-prov-l">${PROVIDERS.map((x) => html`<button type="button" data-provider=${x.id}
          aria-pressed=${x.id === pv.id ? 'true' : 'false'} ?disabled=${busy}
          @click=${() => { this._set('provider', x.id); this._err = {}; this._focus(x.id === 'other' ? 'url' : 'key'); }}>${x.label}</button>`)}</div>
        ${other ? this._field('url', WORDS.baseURL, () => this._input('url', { type: 'url', ac: 'off', hint: 'bxfr-url-hint',
          extra: { name: 'provider-url', ignore: true, mono: true, cap: 'none', spell: false, mode: 'url', placeholder: WORDS.baseURLExample, enter: 'next' } }),
          html`<div class="hint" id="bxfr-url-hint">${WORDS.baseURLHint}</div>`)
          : html`<p class="hint" data-calls>${WORDS.callsGoTo(pv.baseURL)}</p>`}
        ${this._field('key', WORDS.key, () => this._input('key', { type: 'password', ac: 'off', hint: 'bxfr-key-hint',
          extra: { name: 'provider-api-key', ignore: true, cap: 'none', spell: false, enter: p2.vault ? 'next' : 'go' } }),
          html`<div class="hint" id="bxfr-key-hint" data-key-hint>${keyHint}</div>`)}
      </form>
      <form id="bxfr-vaultform" novalidate autocomplete="off" @submit=${(e) => { e.preventDefault(); this._connect(); }} @keydown=${this._key}></form>
      <div @keydown=${this._key}>${this._vault(p2.vault, p2.vault === 'new' ? WORDS.vaultForKey : '')}</div>
      ${formErr}
      <div class="btns">
        <button type="submit" form="bxfr-provform" class="primary" data-primary ?disabled=${busy}>${WORDS.connect}</button>
        <div class="status" role="status" aria-live="polite">${this._busy}</div>
      </div>`;
  }

  _demoView() {
    const why = this._demo.error;
    // the status sits under the words while there is no button (on a phone the button row is pinned to the bottom)
    return html`<h1 id="bxfr-h">${WORDS.demoTitle}</h1>
      <p class="lead">${WORDS.demoLead}</p>
      ${why ? html`<div class="err" data-err="form" role="alert"><bx-icon name="error"></bx-icon><span>${WORDS.demoFailed(why)}</span></div>
        <div class="btns"><button type="button" class="primary" data-retry @click=${() => this._demoRun()}>${WORDS.demoRetry}</button></div>`
        : html`<div class="status" role="status" aria-live="polite" data-demo-status>${this._busy}</div>`}`;
  }

  _leftView() {
    return html`<h1 id="bxfr-h">${WORDS.leftTitle}</h1>
      <p class="lead">${WORDS.leftText(this._f.id)}</p>
      <ul class="left" data-left>${this._left.map((x) => html`<li>${x}</li>`)}</ul>
      <div class="btns"><button type="button" class="primary" data-continue @click=${() => this._finish()}>${WORDS.continueLeft}</button></div>`;
  }

  _madeView() {
    return html`<h1 id="bxfr-h">${WORDS.madeTitle}</h1>
      <p class="lead" data-made>${WORDS.madeText(this._made.id, this._made.why)}</p>
      <div class="btns"><a class="btn primary" href="/login" data-signin-link>${WORDS.signIn}</a></div>`;
  }
}

// pickOf(models, upstream, preset): the model to preselect among public names (a reload on page 2)
function pickOf(models, name, pv) {
  const mine = models.filter((m) => m.startsWith(`${name}/`)).map((m) => ({ id: m.slice(name.length + 1) }));
  const id = pickModel(mine, pv ? pv.prefer : []);
  return id ? `${name}/${id}` : models[0] || '';
}

if (!customElements.get('bx-first-run')) customElements.define('bx-first-run', BxFirstRun);
