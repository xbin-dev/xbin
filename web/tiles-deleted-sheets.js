/**
 * <bx-deleted-sheet> — the sheets of a deleted tile's acts (D351, D352):
 * the admin console's Deleted tiles tab (/vendor/bx-tiles-deleted.js) and a
 * person's partitions page (Download my data) open one at a time.
 *
 *   kind restored  after a restore: the bindings and grants the delete
 *                  unbound that the person may re-apply, a checklist every
 *                  row of which is TICKED (least manual interaction: one
 *                  click re-applies all), each re-applied through POST
 *                  /bindings and POST /grants as the person — what couldn't
 *                  be is said on its row; what xbind's offer says they may
 *                  not (B1) listed apart, never ticked: "Needs a workspace
 *                  admin", with the route's words
 *   kind archive   the recovery archive: an optional password (Generate
 *                  makes a strong one, shown once with Copy — xbin doesn't
 *                  keep it), a GPG public key only where the record says
 *                  the route takes one, then the browser's own download
 *                  through the one-time link POST …/archive answers (the
 *                  password travels in that POST's body, never a URL);
 *                  mine: a person's own partition data (part: "mine")
 *   kind postpone  move a scheduled wipe later by 1–30 days
 *   kind wipe      wipe now: the very red confirmation — what is destroyed,
 *                  in plain words, and the tile's path typed; its button
 *                  answers a deliberate click (or Space) only
 *
 *   <bx-deleted-sheet kind rec .offer .fetcher .urlOf ?mine>
 *     fetcher(url, init) → Response (the host's identity: the console's
 *     xbin.fetch, the page's own session); urlOf(path) → the URL a
 *     download navigates to (the console's xbin.url, which carries its
 *     frame; the page's identity)
 *   events: bx-deleted-sheet-close {kind, done, data}
 *   testApi(): {kind, state, error, rows, results, password, generate(), canWipe, gpg}
 */
import { LitElement, html, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { ArmedButtons } from '/vendor/agent-armed.js';
import { tdBaseCssText, tdModalCssText } from '/vendor/tile-delete-css.js';
import {
  routes, answer, missingWords, offerRows, reapply, reapplySummary, restoredLine, genPassword, archiveBody, gpgOffered,
  looksArmored, postponeDays, postponedTo, dateWords, dateTimeWords, untilWords, wipeNowWords, typedOK, plural,
} from '/vendor/tile-delete-words.js';

export class BxDeletedSheet extends LitElement {
  static properties = {
    kind: { type: String },
    rec: { attribute: false },     // the record as GET /tiles/deleted lists it
    offer: { attribute: false },   // restored: the restore's answer
    fetcher: { attribute: false },
    urlOf: { attribute: false },
    mine: { type: Boolean },
    _st: { state: true },          // ready | busy | done | failed
    _err: { state: true },
    _rows: { state: true },
    _res: { state: true },
    _pw: { state: true },
    _shown: { state: true },       // the generated password, shown once
    _key: { state: true },
    _gpgOff: { state: true },
    _days: { state: true },
    _typed: { state: true },
    _copied: { state: true },
  };

  static styles = [unsafeCSS(tdBaseCssText), unsafeCSS(tdModalCssText)];

  #armed = new ArmedButtons(this);
  #onKey = (e) => { if (e.key === 'Escape' && this._st !== 'busy') { e.stopPropagation(); this.#close(false); } };

  constructor() {
    super();
    this.kind = 'archive';
    this.rec = null;
    this.offer = null;
    this.fetcher = (u, i) => fetch(u, i);
    this.urlOf = (u) => u;
    this.mine = false;
    this._st = 'ready';
    this._err = '';
    this._rows = [];
    this._res = null;
    this._pw = '';
    this._shown = '';
    this._key = '';
    this._gpgOff = false;
    this._days = '7';
    this._typed = '';
    this._copied = false;
  }

  willUpdate(ch) {
    if (ch.has('offer') && this.kind === 'restored') { this._rows = offerRows(this.offer?.offer); this._res = null; }
  }
  connectedCallback() {
    super.connectedCallback();
    document.addEventListener('keydown', this.#onKey, true);
    this.updateComplete.then(() => this.renderRoot.querySelector('[data-first]')?.focus());
  }
  disconnectedCallback() { super.disconnectedCallback(); document.removeEventListener('keydown', this.#onKey, true); }

  #close(done, data = null) {
    this.dispatchEvent(new CustomEvent('bx-deleted-sheet-close', { detail: { kind: this.kind, done, data }, bubbles: true, composed: true }));
  }
  #post(url, body) { return this.fetcher(url, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }); }
  #noEnter = (e) => { if (e.key === 'Enter') e.preventDefault(); };

  // ---- restored: the re-apply checklist ----
  async #reapply() {
    this._st = 'busy';
    try { this._res = await reapply(this._rows, (u, b) => this.#post(u, b)); } catch (e) { this._err = String(e?.message ?? e); }
    this._st = 'done';
  }
  // one binding or grant by name (a row's line)
  #bindTpl(kind, l) {
    return kind === 'grant'
      ? html`<span class="mono">${l.from}</span><span class="arrow">may use</span><span class="mono">${l.target}</span><span class="pill">${l.role}</span>`
      : html`<span class="mono">${l.consumer}</span><span class="pill">${l.slot}</span><span class="arrow">bound to</span><span class="mono">${l.provider}</span>${l.route ? html`<span class="pill">${l.route}</span>` : nothing}`;
  }
  // what the person may not re-apply (xbind's verdict, B1): by name, with the route's words, never ticked
  #apartTpl(list) {
    return html`<ul class="lines" data-apart>${list.map((r) => html`<li data-row="apart" data-needs-admin=${String(!!r.needsAdmin)}>
      <bx-icon name=${r.needsAdmin ? 'lock' : 'info'}></bx-icon>${r.of
        ? html`<span class="bind">${this.#bindTpl(r.of, r.line)}${r.why ? html`<span class="muted">${r.why}</span>` : nothing}</span>`
        : html`<span>${r.text}</span>`}</li>`)}</ul>`;
  }
  #restored() {
    const rows = this._rows.filter((r) => r.kind !== 'admin'), apart = this._rows.filter((r) => r.kind === 'admin');
    const admin = apart.filter((r) => r.needsAdmin || !r.of), none = apart.filter((r) => r.of && !r.needsAdmin);
    const res = new Map((this._res ?? []).map((r) => [r.key, r]));
    const n = rows.filter((r) => r.checked).length, busy = this._st === 'busy';
    const tick = (r, v) => { this._rows = this._rows.map((x) => (x === r ? { ...x, checked: v } : x)); };
    return html`<h3><bx-icon name="ok" class="ok"></bx-icon><span>${restoredLine(this.offer)}</span></h3>
      ${rows.length ? html`<p>${this._res ? reapplySummary(this._rows, this._res) + '.' : 'The delete unbound these. Each is re-applied as you, under your own checks: untick what should stay unbound.'}</p>
        <ul class="lines" data-reapply>${rows.map((r) => {
          const out = res.get(r.key);
          return html`<li data-row=${r.kind} data-result=${out ? (out.ok ? 'ok' : 'failed') : ''}>
            ${out ? html`<bx-icon name=${out.ok ? 'ok' : 'error'} class=${out.ok ? 'ok' : 'danger-t'}></bx-icon>`
              : html`<input type="checkbox" aria-label="re-apply" .checked=${r.checked} ?disabled=${busy} @change=${(e) => tick(r, e.target.checked)}>`}
            <span class="bind">${this.#bindTpl(r.kind, r.line)}
              ${out && !out.ok ? html`<span class="danger-t">${out.error}</span>` : nothing}</span></li>`;
        })}</ul>` : html`<p class="muted">${apart.length ? 'Nothing the delete unbound is yours to re-apply.' : 'The delete unbound nothing: there is nothing to re-apply.'}</p>`}
      ${admin.length ? html`<h4 data-needs-admin-head>Needs a workspace admin</h4>
        <p class="muted">Left unbound: a workspace admin puts ${admin.length === 1 ? 'it' : 'these'} back (the admin console, or bx bind and bx grant).</p>${this.#apartTpl(admin)}` : nothing}
      ${none.length ? html`<h4>Can’t be re-applied as things stand</h4>${this.#apartTpl(none)}` : nothing}
      ${this._err ? html`<p class="err" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></p>` : nothing}
      <div class="btns">${this._res || !rows.length
        ? html`<button class="primary" data-first @click=${() => this.#close(true, this._res)}>Close</button>`
        : html`<button ?disabled=${busy} @click=${() => this.#close(false)}>Skip</button>
          <button class="primary" data-first data-reapply-go ?disabled=${busy || !n} @click=${() => this.#reapply()}>${busy ? 'Re-applying…' : `Re-apply ${n}`}</button>`}</div>`;
  }

  // ---- archive ----
  #generate() { this._pw = genPassword(); this._shown = this._pw; this._copied = false; }
  async #copy() {
    try { await navigator.clipboard.writeText(this._shown); this._copied = true; } catch { this._copied = false; this._err = 'Copy failed: select the password and copy it.'; }
  }
  async #download() {
    const key = this._key.trim();
    if (key && !looksArmored(key)) { this._err = 'That is not an armored OpenPGP public key (-----BEGIN PGP PUBLIC KEY BLOCK-----).'; return; }
    this._st = 'busy';
    this._err = '';
    try {
      const a = await answer(await this.#post(routes.archive(this.rec.id), archiveBody({ password: this._pw, recipient: key, mine: this.mine })));
      if (!a.ok) {
        if (a.status === 501 && key) { this._gpgOff = true; this._key = ''; this._err = missingWords('gpg'); }
        else this._err = a.missing ? missingWords(this.mine ? 'mine' : 'archive') : a.error;
        this._st = 'ready';
        return;
      }
      const link = document.createElement('a');
      link.href = this.urlOf(a.data.url);
      link.download = '';
      link.rel = 'noopener';
      (this.renderRoot.querySelector('.box') ?? document.body).append(link);
      link.click();
      link.remove();
      this._pw = '';
      this._shown = ''; // shown once: gone with the sheet
      this._st = 'done';
    } catch {
      this._err = 'xbind could not be reached: try again.';
      this._st = 'ready';
    }
  }
  #archive() {
    const r = this.rec, busy = this._st === 'busy', gpg = gpgOffered(r) && !this._gpgOff;
    const until = dateWords(r?.wipe?.at || r?.wipesAt);
    if (this._st === 'done') {
      return html`<h3><bx-icon name="download"></bx-icon><span>Downloading</span></h3>
        <p>Your browser saves the archive${this.mine ? ' of your data' : ''} as it streams.${this._pwUsed ? ' Keep the password with it: without it the archive can’t be opened.' : ''}</p>
        <div class="btns"><button class="primary" data-first @click=${() => this.#close(true)}>Close</button></div>`;
    }
    return html`<h3><bx-icon name="archive"></bx-icon><span>${this.mine ? html`Download your data from <span class="mono">${r?.tile}</span>` : html`Recovery archive of <span class="mono">${r?.tile}</span>`}</span></h3>
      <p>${this.mine ? 'A tar of your own partition of it: your data and nothing of anyone else’s.'
        : 'A tar of the held tile: its code, its data, its history and deployment state, and a record of what the delete unbound. People’s partition data is not in it: each person downloads their own.'}
        It can be downloaded until the wipe on ${until}.</p>
      <label class="typed" for="pw">Password <span class="muted">(optional: the archive is encrypted with it)</span></label>
      <div class="pw"><input id="pw" data-first class="mono" type=${this._shown && this._shown === this._pw ? 'text' : 'password'} autocomplete="new-password" spellcheck="false"
          .value=${this._pw} ?disabled=${busy} @input=${(e) => { this._pw = e.target.value; this._shown = ''; }} @keydown=${this.#noEnter}>
        <button data-generate ?disabled=${busy} @click=${() => this.#generate()}><bx-icon name="key"></bx-icon>Generate</button>
        ${this._shown && this._shown === this._pw ? html`<button data-copy ?disabled=${busy} @click=${() => this.#copy()}><bx-icon name=${this._copied ? 'check' : 'copy'}></bx-icon>${this._copied ? 'Copied' : 'Copy'}</button>` : nothing}</div>
      ${this._shown && this._shown === this._pw ? html`<p class="note warn" data-secret><bx-icon name="warning"></bx-icon>
        <span>xbin does not keep this password: store it now. It is shown only here, and without it the archive can’t be opened.</span></p>`
        : this._pw ? html`<p class="muted" data-secret>xbin does not keep the password: without it the archive can’t be opened.</p>` : nothing}
      ${gpg ? html`<label class="typed" for="gpg">GPG public key <span class="muted">(optional: encrypt to it instead)</span></label>
        <textarea id="gpg" class="mono" rows="4" placeholder="-----BEGIN PGP PUBLIC KEY BLOCK-----" spellcheck="false" .value=${this._key} ?disabled=${busy}
          @input=${(e) => { this._key = e.target.value; }}></textarea>` : nothing}
      ${this._err ? html`<p class="err" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></p>` : nothing}
      <div class="btns"><button ?disabled=${busy} @click=${() => this.#close(false)}>Cancel</button>
        <button class="primary" data-download ?disabled=${busy} @click=${() => { this._pwUsed = !!this._pw; this.#download(); }}><bx-icon name="download"></bx-icon>${busy ? 'Preparing…' : 'Download'}</button></div>`;
  }

  // ---- postpone ----
  async #postpone() {
    const days = postponeDays(this._days);
    if (!days) return;
    this._st = 'busy';
    this._err = '';
    try {
      const a = await answer(await this.#post(routes.postpone(this.rec.id), { days }));
      if (a.ok) { this.#close(true, a.data); return; }
      this._err = a.missing ? missingWords('postpone') : a.error;
    } catch { this._err = 'xbind could not be reached: try again.'; }
    this._st = 'ready';
  }
  #postponeTpl() {
    const r = this.rec, at = r?.wipe?.at || r?.wipesAt, days = postponeDays(this._days), busy = this._st === 'busy';
    return html`<h3><bx-icon name="clock"></bx-icon><span>Postpone the wipe of <span class="mono">${r?.tile}</span></span></h3>
      <p>Its wipe is due ${dateTimeWords(at)} (${untilWords(at)}). It stays restorable, and its archive downloadable, until the new date.</p>
      <label class="typed" for="days">Days later <span class="muted">(1 to 30)</span></label>
      <input id="days" data-first type="number" min="1" max="30" step="1" .value=${this._days} ?disabled=${busy} style="width:8em"
        @input=${(e) => { this._days = e.target.value; }} @keydown=${(e) => { if (e.key === 'Enter') { e.preventDefault(); this.#postpone(); } }}>
      <p class="muted" data-new-date>${days ? `The wipe moves to ${dateTimeWords(postponedTo(at, days))}.` : 'A whole number of days, 1 to 30.'}</p>
      ${this._err ? html`<p class="err" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></p>` : nothing}
      <div class="btns"><button ?disabled=${busy} @click=${() => this.#close(false)}>Cancel</button>
        <button class="primary" data-postpone ?disabled=${busy || !days} @click=${() => this.#postpone()}>${busy ? 'Postponing…' : `Postpone ${days ? plural(days, 'day') : ''}`}</button></div>`;
  }

  // ---- wipe now ----
  async #wipe(e) {
    if (!this.#armed.may(e) || !typedOK(this.rec?.tile, this._typed)) return;
    this._st = 'busy';
    this._err = '';
    try {
      const a = await answer(await this.#post(routes.wipe(this.rec.id), { confirm: this.rec.tile }));
      if (a.ok) { this.#close(true, a.data); return; }
      this._err = a.missing ? missingWords('wipe') : a.error;
    } catch { this._err = 'xbind could not be reached: nothing was wiped. Try again.'; }
    this._st = 'ready';
  }
  #wipeTpl() {
    const r = this.rec, busy = this._st === 'busy', ok = typedOK(r?.tile, this._typed);
    return html`<h3><bx-icon name="danger"></bx-icon><span>Wipe <span class="mono">${r?.tile}</span> now</span></h3>
      <p>Instead of on ${dateWords(r?.wipe?.at || r?.wipesAt)}, everything of it is destroyed now:</p>
      <ul class="lines" data-wipe-words>${wipeNowWords(r ?? {}).map((s) => html`<li><bx-icon name="danger" class="danger-t"></bx-icon><span>${s}</span></li>`)}</ul>
      <p class="muted">To keep a copy, download its recovery archive first.</p>
      <label class="typed" for="typed">Type <code>${r?.tile}</code> to wipe it now</label>
      <input id="typed" data-first class="mono" autocomplete="off" spellcheck="false" .value=${this._typed} ?disabled=${busy}
        @input=${(e) => { this._typed = e.target.value; }} @keydown=${this.#noEnter}>
      ${this._err ? html`<p class="err" role="alert"><bx-icon name="error"></bx-icon><span>${this._err}</span></p>` : nothing}
      <div class="btns"><button ?disabled=${busy} @click=${() => this.#close(false)}>Cancel</button>
        <button class="danger fill" data-wipe data-armed=${String(ok)} ?disabled=${!ok || busy} @click=${(e) => this.#wipe(e)}
          @keydown=${this.#armed.key}>${busy ? 'Wiping…' : `Wipe ${r?.tile} now`}</button></div>`;
  }

  render() {
    const body = this.kind === 'restored' ? this.#restored() : this.kind === 'postpone' ? this.#postponeTpl()
      : this.kind === 'wipe' ? this.#wipeTpl() : this.#archive();
    return html`<div class="scrim" @click=${() => this._st !== 'busy' && this.#close(this._st === 'done', this._res)}></div>
      <div class="box ${this.kind === 'wipe' ? 'danger' : ''}" role="dialog" aria-modal="true" data-sheet=${this.kind} data-state=${this._st}>${body}</div>`;
  }

  testApi() {
    const el = this;
    return {
      get kind() { return el.kind; },
      get state() { return el._st; },
      get error() { return el._err; },
      get rows() { return el._rows.map((r) => ({ kind: r.kind, checked: r.checked, body: r.body, text: r.text, of: r.of ?? '', needsAdmin: !!r.needsAdmin, line: r.line ?? null })); },
      get results() { return el._res; },
      get password() { return el._pw; },
      get shownPassword() { return el._shown; },
      get gpg() { return gpgOffered(el.rec) && !el._gpgOff; },
      get canWipe() { return typedOK(el.rec?.tile, el._typed); },
    };
  }
}

customElements.define('bx-deleted-sheet', BxDeletedSheet);
