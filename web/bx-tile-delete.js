/**
 * <bx-tile-delete> — the shell's Delete… dialog for one tile (D351): the
 * tile menu's Admin, Delete… (workspace-template/shell/shell-delete.js
 * loads this module when it is first asked for — an older xbind has none,
 * and the shell says so). xbind's own chrome: the words are xbind's
 * (/vendor/tile-delete-words.js), the person's own session does the acts.
 *
 * Show the plan, then ask: it reads GET /tiles/delete-preview (cheap, no
 * walk) and draws, before anything can be typed, either why this tile
 * can't be deleted (a system component, a tile holding others, an
 * offloaded one, a delete under way…) or what deleting it does — what
 * stops; every binding and grant unbound, both directions, by name; what
 * is held and until when; people's data in it; what is never held and
 * what a restore doesn't bring back. Then the tile's path, typed. A
 * workspace admin may tick "Wipe now instead of in 7 days", which asks for
 * the path typed a second time below the plain words of what that
 * destroys. The destructive button is never the focused one, is enabled
 * only once the path is typed, never answers Enter, and answers a click
 * (or Space on it) only once it has been in front of the person a moment
 * (/vendor/agent-armed.js).
 *
 *   <bx-tile-delete .tile=${'apps/crm'} .admin=${true} .fetcher=${fetch}>
 *     fetcher(url, init) → Response: the person's own session (the shell's
 *     raw fetch — xbin.fetch would act as the shell tile, which is refused)
 *   events: bx-tile-delete-close {deleted: POST /tiles/delete's answer | null}
 *   testApi(): {state, typed(v), typeAgain(v), setWipeNow(b), canDelete, error, model}
 */
import { LitElement, html, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { ArmedButtons } from '/vendor/agent-armed.js';
import { tdBaseCssText, tdModalCssText } from '/vendor/tile-delete-css.js';
import {
  routes, answer, missingWords, previewModel, deleteBody, dateWords, untilWords, plural,
} from '/vendor/tile-delete-words.js';

const post = (f, url, body) => f(url, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });

export class BxTileDelete extends LitElement {
  static properties = {
    tile: { type: String },
    admin: { type: Boolean },
    fetcher: { attribute: false },
    _st: { state: true },   // loading | ready | refused | missing | failed | busy
    _m: { state: true },    // previewModel
    _typed: { state: true },
    _wipeNow: { state: true },
    _typedWipe: { state: true },
    _err: { state: true },
  };

  static styles = [unsafeCSS(tdBaseCssText), unsafeCSS(tdModalCssText)];

  #armed = new ArmedButtons(this);
  #onKey = (e) => { if (e.key === 'Escape' && this._st !== 'busy') { e.stopPropagation(); this.#close(null); } };

  constructor() {
    super();
    this.tile = '';
    this.admin = false;
    this.fetcher = (u, i) => fetch(u, i);
    this._st = 'loading';
    this._m = null;
    this._typed = '';
    this._wipeNow = false;
    this._typedWipe = '';
    this._err = '';
  }

  connectedCallback() {
    super.connectedCallback();
    document.addEventListener('keydown', this.#onKey, true);
    this.#load();
  }
  disconnectedCallback() {
    super.disconnectedCallback();
    document.removeEventListener('keydown', this.#onKey, true);
  }

  async #load() {
    this._st = 'loading';
    try {
      const a = await answer(await this.fetcher(routes.preview(this.tile)));
      if (a.missing) { this._st = 'missing'; return; }
      if (!a.ok) { this._err = a.error; this._st = 'failed'; return; }
      this._m = previewModel(a.data, { admin: this.admin });
      this._st = this._m.refusal ? 'refused' : 'ready';
    } catch {
      this._err = 'xbind could not be reached: try again.';
      this._st = 'failed';
    }
    await this.updateComplete;
    // focus: the typed field when there is one, else Close — never the destructive button
    (this.renderRoot.querySelector('#typed') ?? this.renderRoot.querySelector('button[data-close]'))?.focus();
  }

  get #body() { return deleteBody(this.tile, this._typed, { wipeNow: this._wipeNow, typedWipe: this._typedWipe }); }

  async #delete(e) {
    if (!this.#armed.may(e) || this._st !== 'ready') return;
    const body = this.#body;
    if (!body) return;
    this._st = 'busy';
    this._err = '';
    try {
      const a = await answer(await post(this.fetcher, routes.del, body));
      if (a.ok) { this.#close(a.data); return; }
      this._err = a.missing ? missingWords('delete') : a.error;
    } catch {
      this._err = 'xbind could not be reached: nothing was deleted. Try again.';
    }
    this._st = 'ready';
  }

  #close(deleted) {
    this.dispatchEvent(new CustomEvent('bx-tile-delete-close', { detail: { deleted }, bubbles: true, composed: true }));
  }

  // Enter in a field does nothing: the destructive button answers a deliberate click (or Space on it) alone
  #noEnter = (e) => { if (e.key === 'Enter') e.preventDefault(); };

  render() {
    const m = this._m, st = this._st;
    return html`<div class="scrim" @click=${() => st !== 'busy' && this.#close(null)}></div>
      <div class="box ${st === 'ready' || st === 'busy' ? 'danger' : ''}" role="dialog" aria-modal="true" aria-labelledby="t" data-state=${st}>
        <h3 id="t"><bx-icon name="trash"></bx-icon><span>${st === 'refused' ? html`<span class="mono">${this.tile}</span> can’t be deleted` : html`Delete <span class="mono">${this.tile}</span>`}</span></h3>
        ${st === 'loading' ? this.#loading()
          : st === 'missing' ? html`<p class="note" data-missing><bx-icon name="info"></bx-icon><span>${missingWords('delete')} Until then, switch it off instead (Admin, Disable).</span></p>${this.#closeOnly()}`
          : st === 'failed' ? html`<p class="err" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></p>${this.#closeOnly()}`
          : st === 'refused' ? html`<p class="err" role="alert" data-refusal><bx-icon name="error"></bx-icon><span>${m.refusal}</span></p>
              ${m.hint ? html`<p>${m.hint}</p>` : nothing}${this.#closeOnly()}`
          : this.#plan(m)}
      </div>`;
  }

  #loading() {
    return html`<p class="muted" role="status">Reading what deleting <span class="mono">${this.tile}</span> does…</p>
      <div class="skel" aria-hidden="true"><i></i><i></i><i></i><i></i><i></i><i></i></div>
      <div class="btns"><button data-close @click=${() => this.#close(null)}>Cancel</button><button class="danger fill" disabled>Delete</button></div>`;
  }

  #closeOnly() {
    return html`<div class="btns"><button data-close @click=${() => this.#close(null)}>Close</button></div>`;
  }

  // a line only a workspace admin may put back after this person's restore (xbind's verdict, B1)
  #needTpl(x) {
    return x.needsAdmin ? html`<span class="pill warn" title=${x.why}><bx-icon name="lock"></bx-icon>needs an admin to put back</span>` : nothing;
  }

  #plan(m) {
    const busy = this._st === 'busy', ok = !!this.#body;
    const nb = m.consumers.length + m.own.length, ng = m.grants.length;
    const on = dateWords(m.wipeAt), inN = untilWords(m.wipeAt);
    const label = this._wipeNow ? 'Delete and wipe now' : `Delete ${this.tile}`;
    return html`
      <p class="lead">It stops now and leaves every screen. Everything of it is held, restorable in place, until
        <b data-wipe-date>${on}</b>${inN ? html` <span class="muted">(${inN})</span>` : nothing}; then it is wiped.</p>
      ${m.warnings.map((w) => html`<p class="note warn" data-warning=${w.key}><bx-icon name="warning"></bx-icon><span>${w.text}</span></p>`)}
      <h4>Stops now</h4>
      <ul class="lines" data-stops>${m.stops.map((s) => html`<li><bx-icon name="pause"></bx-icon><span>${s}</span></li>`)}</ul>
      <h4>Unbound and revoked<span class="n">${plural(nb, 'binding')}, ${plural(ng, 'grant')}</span></h4>
      ${nb + ng === 0 ? html`<p class="muted" data-unbound>Nothing is bound to it, and no grant names it.</p>` : html`
        <ul class="lines" data-unbound>
          ${m.consumers.map((b) => html`<li data-bind="to" data-needs-admin=${String(b.needsAdmin)}><bx-icon name="link"></bx-icon><span class="bind"><span class="mono">${b.consumer}</span><span class="pill">${b.slot}</span>
            <span class="arrow">bound to</span><span class="mono">${b.provider}</span>${b.route ? html`<span class="pill">${b.route}</span>` : nothing}${this.#needTpl(b)}</span></li>`)}
          ${m.own.map((b) => html`<li data-bind="own" data-needs-admin=${String(b.needsAdmin)}><bx-icon name="plug"></bx-icon><span class="bind"><span class="pill">${b.slot}</span>
            <span class="arrow">bound to</span><span class="mono">${b.provider}</span>${b.route ? html`<span class="pill">${b.route}</span>` : nothing}${this.#needTpl(b)}</span></li>`)}
          ${m.grants.map((g) => html`<li data-grant data-needs-admin=${String(g.needsAdmin)}><bx-icon name="key"></bx-icon><span class="bind"><span class="mono">${g.from}</span>
            <span class="arrow">may use</span><span class="mono">${g.target}</span><span class="pill">${g.role}</span>${this.#needTpl(g)}</span></li>`)}
        </ul>
        <p class="muted">${m.needsAdmin
          ? `A restore offers each one back to re-apply in one click, except the ${m.needsAdmin === 1 ? 'one' : m.needsAdmin} marked: only a workspace admin may put ${m.needsAdmin === 1 ? 'it' : 'those'} back.`
          : 'A restore offers each one back, ticked, to re-apply in one click.'}</p>`}
      <h4>Held until ${on}</h4>
      <p data-held>${m.held}</p>
      ${m.people ? html`<p class="muted">${m.people}</p>` : nothing}
      ${m.partitions ? html`<p class="note" data-partitions><bx-icon name="people"></bx-icon><span>${m.partitions}</span></p>` : nothing}
      <div class="cols">
        <section><h4>Never held or wiped</h4>
          <ul class="lines" data-not-held>${m.notHeld.map((s) => html`<li><bx-icon name="info"></bx-icon><span>${s}</span></li>`)}</ul></section>
        <section><h4>Not brought back by a restore</h4>
          <ul class="lines" data-not-back>${m.notBack.map((s) => html`<li><bx-icon name="xmark"></bx-icon><span>${s}</span></li>`)}</ul></section>
      </div>
      ${m.wipeNow ? html`
        <label class="chk"><input type="checkbox" data-wipe-now .checked=${this._wipeNow} ?disabled=${busy}
          @change=${(e) => { this._wipeNow = e.target.checked; this._typedWipe = ''; }} @keydown=${this.#noEnter}>Wipe now instead of in 7 days</label>
        ${this._wipeNow ? html`<div class="wipe-now" data-wipe-words>
          <ul class="lines">${m.wipeNow.map((s) => html`<li><bx-icon name="danger"></bx-icon><span>${s}</span></li>`)}</ul>
          <label class="typed" for="typed2">Type <code>${this.tile}</code> again to wipe it now</label>
          <input id="typed2" class="mono" autocomplete="off" spellcheck="false" .value=${this._typedWipe} ?disabled=${busy}
            @input=${(e) => { this._typedWipe = e.target.value; }} @keydown=${this.#noEnter}>
        </div>` : nothing}` : nothing}
      <label class="typed" for="typed">Type <code>${this.tile}</code> to delete it</label>
      <input id="typed" class="mono" autocomplete="off" spellcheck="false" aria-describedby="t" .value=${this._typed} ?disabled=${busy}
        @input=${(e) => { this._typed = e.target.value; }} @keydown=${this.#noEnter}>
      ${this._err ? html`<p class="err" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></p>` : nothing}
      <div class="btns">
        <button data-close ?disabled=${busy} @click=${() => this.#close(null)}>Cancel</button>
        <button class="danger fill" data-delete data-armed=${`${ok}:${this._wipeNow}`} ?disabled=${!ok || busy}
          @click=${(e) => this.#delete(e)} @keydown=${this.#armed.key}>${busy ? 'Deleting…' : label}</button>
      </div>`;
  }

  // ---- test surface (hack/ui-harness: tileDelete) ----
  testApi() {
    const el = this;
    return {
      get state() { return el._st; },
      get model() { return el._m; },
      get error() { return el._err; },
      get canDelete() { return !!el.#body && el._st === 'ready'; },
      get wipeNowOffered() { return !!el._m?.wipeNow; },
    };
  }
}

customElements.define('bx-tile-delete', BxTileDelete);
