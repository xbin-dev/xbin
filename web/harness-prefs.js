/**
 * <bx-harness-prefs> — a person's own coding agents (D340;
 * docs/harnesses.md §Your coding agents): the settings window's You →
 * Coding agents. One table, a row a coding agent the workspace shows: the
 * coding agent and its version (GET /agent/providers `version`), how it
 * signs in, as a chip (a saved sign-in, one to sign in again, the
 * workspace's LLM connector, one needed, none saved — what /agent/providers
 * and /agent/signins say), Default (one radio column: `harness` of
 * PUT /agent/prefs) and Shown to me (`harnesses.<id>.hidden`; hiding the
 * default clears it, as xbind does — the table shows what the PUT
 * answered). A row opens to what a new session of it starts with — mode
 * (never a bypass one: the launcher's rule), model, what it runs on, the
 * settings kept from sessions — each back to the agent's own default in
 * one step, and its saved sign-ins: make default, rename, remove, add
 * (the sign-in card, <bx-agent-signin>). The coding agents the workspace
 * switched off (GET /agents/policy `harnesses`) come last, dimmed, with
 * why. A change is announced to the page's launchers (bx-agent-prefs).
 * Under the table, sub-agents (D345): "Let xbin Agent start other coding
 * agents" — one switch, off by default — and per coding agent what its
 * sub-agents run on (your sign-in, or the workspace's models: the
 * default), with the coding agent a sub-agent starts on when none is
 * named (subagent-words.js), after xbin Agent's own switch: "Let xbin Agent
 * run workflows", on by default (D411, workflow-words.js), and past how many
 * tokens one is marked as large and starts no more agents (D418). Then "Keep my agent sessions' model requests
 * for Diagnose context" (D354, keep-requests.js): on by default; off
 * offers, in one click, to delete what was kept (DELETE /agent/requests);
 * disabled, with why, where the workspace keeps none (GET /llm
 * sessions.keep).
 *
 * testApi(): rows(), workflows, subagents(), open(id), whenIdle().
 */
import { LitElement, html, css, nothing, unsafeCSS, live } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { liveCssText } from '/vendor/bx-live.js';
import { settingsCssText } from '/vendor/settings-css.js';
import { harnessCssText } from '/vendor/harness-css.js';
import { personRows, signinChip, modeChoice, neverWords, NEVER_TIP, OFF_WORDS } from '/vendor/harness-words.js';
import { signinsApi, kindWords, dayWords, expiryWords, whyNot, nextStep } from '/vendor/agent-signins.js';
import { emailRow, usageKeyOf } from '/vendor/agent-usage.js'; // <bx-agent-usage>: each sign-in's plan, account and usage (D360)
import { agentPrefs, credentialsChoice } from '/vendor/agent-prefs.js';
import { announcePrefs } from '/vendor/harness-hidden.js';
import { ownWords, signOutOwn } from '/vendor/agent-signin-own.js';
import { SUB, subPrefsOf, subRows } from '/vendor/subagent-words.js';
import { WORKFLOWS, workflowsOn, workflowsPatch, tokensSet, tokensRead, tokensPatch } from '/vendor/workflow-words.js';
import { KEEP, keepOn, keepPatch, wsKeep } from '/vendor/keep-requests.js';
import { tipCss } from '/vendor/agent-tip.js'; // data-tip (D414)
import { hideTip } from '/vendor/chat/tip.js';
import '/vendor/bx-agent-jobs.js'; // every tile's scheduled jobs of yours, under the coding agents (D346)

const API = '/api/xbin';
const ICON = { bad: 'error', warn: 'warning', info: 'info', ok: 'ok' };
const get = (p) => fetch(API + p, { credentials: 'same-origin' }).then(async (r) => ({ ok: r.ok, status: r.status, body: await r.json().catch(() => null) }))
  .catch(() => ({ ok: false, status: 0, body: null }));

export class BxHarnessPrefs extends LitElement {
  static properties = {
    settings: { attribute: false },
    _provs: { state: true }, _prefs: { state: true }, _sig: { state: true }, _pol: { state: true },
    _err: { state: true }, _open: { state: true }, _msg: { state: true }, _busy: { state: true },
    _sm: { state: true }, // the sign-ins' own state: {renaming, removing, adding}
    _llm: { state: true }, // GET /llm: the workspace's sessions.keep (D354)
    _wfText: { state: true }, // what was typed for a workflow's tokens and couldn't be saved: {warn?, max?}
    _keepAsk: { state: true }, // keeping was just switched off: offer to delete what is kept
  };

  static styles = [unsafeCSS(settingsCssText), unsafeCSS(liveCssText), unsafeCSS(harnessCssText), tipCss, css`
    .bxs-table.subs.dim tbody { opacity: 0.6; }
    .bxs-table.subs > tbody > tr > th { border-bottom: 0; border-top: 1px solid var(--bx-border, #33353F); padding: 6px 16px 6px 0; white-space: normal; }
    .bxs-table.subs > tbody > tr:first-child > th { border-top: 0; }
    .bxs-table.subs .seg { display: inline-flex; gap: 12px; flex-wrap: wrap; }
    .bxs-table.subs .seg label { display: inline-flex; align-items: center; gap: 4px; white-space: nowrap; }
    .wftok { display: flex; flex-wrap: wrap; gap: 4px 24px; padding: 0 0 4px; }
    .wftok-f { display: inline-flex; align-items: center; gap: 8px; }
    .wftok-f input { width: 112px; text-align: right; }
    .wftok-f input[aria-invalid] { border-color: var(--bx-danger, #FF7A7A); }
    .bxs-table.subs .sub-note { display: block; font-weight: 400; color: var(--bx-muted, #A3A6B6); }
  `];

  constructor() {
    super();
    this.settings = null;
    this._provs = null; this._prefs = undefined; this._sig = null; this._pol = null;
    this._err = ''; this._open = new Set(); this._msg = null; this._busy = ''; this._sm = {}; this._llm = null; this._keepAsk = false; this._wfText = {};
    this.api = signinsApi();
    this._run = 0; this._writes = 0;
  }

  connectedCallback() {
    super.connectedCallback();
    this._load();
    import('/vendor/events-socket.js').then((es) => {
      if (!this.isConnected) return;
      this._off = es.onEvent((e) => { if (e && (e.type === 'agents' || e.type === 'llm')) this._load(); });
    }).catch(() => {});
  }

  disconnectedCallback() { super.disconnectedCallback(); this._off?.(); }

  async _load() {
    const run = ++this._run, wrote = this._writes;
    const [pv, pf, sg, pol, llm] = await Promise.all([get('/agent/providers'), get('/agent/prefs'), get('/agent/signins'), get('/agents/policy'), get('/llm')]);
    if (run !== this._run) return;
    if (!pv.ok) { this._err = pv.status ? `The coding agents could not be read (${pv.status}).` : 'xbind could not be reached. Try again.'; return; }
    this._err = '';
    this._provs = Array.isArray(pv.body) ? pv.body : [];
    if (wrote === this._writes) this._prefs = pf.ok ? pf.body : null; // null: this session keeps none (view-as, a preview); a write since answered newer
    this._sig = sg.ok ? sg.body : null;
    this._pol = pol.ok ? pol.body : null;
    this._llm = llm.ok ? llm.body : null;
  }

  // one write of the preferences (a merge patch); the table shows what xbind answered, and the page's launchers follow
  async _put(key, patch, id = '') {
    this._busy = key; this._msg = null; this._writes++;
    try {
      const r = await fetch(`${API}/agent/prefs`, { method: 'PUT', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(patch) });
      const b = await r.json().catch(() => null);
      if (!r.ok) { this._msg = { id, tone: 'bad', text: (b && b.error) || `That couldn't be saved (${r.status}).` }; return false; }
      this._prefs = b;
      agentPrefs().load(true).catch(() => {});
      announcePrefs(b);
      return true;
    } catch {
      this._msg = { id, tone: 'bad', text: 'xbind could not be reached. Try again.' };
      return false;
    } finally { this._busy = ''; }
  }

  async _hide(r, shown) {
    const wasDefault = r.isDefault;
    const ok = await this._put(`hide:${r.id}`, { harnesses: { [r.id]: { hidden: shown ? null : true } } }, r.id);
    if (ok && !shown && wasDefault && !(this._prefs && this._prefs.harness)) {
      this._msg = { id: r.id, tone: 'info', text: `${r.name} was your default: pick another` };
    }
  }

  // ---- the saved sign-ins of one coding agent ----

  async _sigAct(key, fn, id) {
    this._busy = key; this._msg = null;
    try {
      await fn();
      this._sm = {};
      const [sg, pv] = await Promise.all([get('/agent/signins'), get('/agent/providers')]);
      if (sg.ok) this._sig = sg.body;
      if (pv.ok && Array.isArray(pv.body)) this._provs = pv.body;
      this.dispatchEvent(new CustomEvent('bx-signins-changed', { bubbles: true, composed: true }));
    } catch (e) {
      this._msg = { id, tone: 'bad', text: [e.message || String(e), nextStep(e)].filter(Boolean).join(' ') };
    } finally { this._busy = ''; }
  }

  _signins(r) {
    const h = this._sig && (this._sig.harnesses || []).find((x) => x.id === r.id);
    if (!this._sig) return html`<p class="bxs-note">Your saved sign-ins could not be read here.</p>`;
    const not = whyNot(this._sig);
    if (!this._sig.available) return html`<p class="bxs-note" data-signins-why>${not}</p>`;
    if (r.row.connectorOnly) return html`<p class="bxs-note" data-signins-none>Runs on the workspace's models, metered to you${r.row.unavailable ? html`. Not available now: ${r.row.unavailable}` : ''}</p>`; // xbin Agent (D342)
    if (!h) return html`<p class="bxs-note" data-signins-none>Signs in on each tile${r.row.login ? html`: <code>${r.row.login}</code> in a terminal there` : ''}</p>
      <bx-agent-usage face="row" data-home-usage label="Your own login in your home" key=${`home:${r.id}`}></bx-agent-usage>`;
    const sm = this._sm, busy = !!this._busy, now = Date.now(), list = h.signins || [];
    const adding = sm.adding === r.id;
    const own = h.ownLogin, ow = own ? ownWords(own, r.name) : null;
    // the CLI's own login in the person's home (Codex's ChatGPT one): named, and signed out by the CLI's own logout in a session of theirs
    const ownRow = own ? html`<p class="bxs-note" data-own-login><b data-tip=${ow.tip}>${ow.text}</b>
      ${own.logout && own.tile ? html`<button class="quiet" data-own-logout ?disabled=${busy} data-tip=${`Runs ${own.logout} in a session of yours on ${own.tile}`}
        @click=${() => this._sigAct(`logout:${r.id}`, () => signOutOwn(own.tile, own.logout), r.id)}>Sign out</button>`
        : own.logout ? html`<span>Sign out: <code>${own.logout}</code> in a terminal on a tile of yours</span>` : nothing}</p>
      <bx-agent-usage face="row" data-home-usage key=${`home:${r.id}`}></bx-agent-usage>` : nothing; // its account, plan and meters (D360)
    return html`${not ? html`<p class="bxs-note">${not}</p>` : nothing}${ownRow}
      ${list.length ? html`<div class="scroll-x"><table class="bxs-table sg" aria-label=${`Your saved ${r.name} sign-ins`}>
        <thead><tr><th>Name</th><th>Kind</th><th>Account and usage</th><th>Saved</th><th>Last used</th><th>Status</th><th class="act"><span class="vh">Actions</span></th></tr></thead>
        <tbody>${list.map((s) => {
          const exp = expiryWords(s, now), bad = s.refusedAt ? `refused ${dayWords(s.refusedAt, now)}: sign in again` : exp;
          if (sm.renaming === s.id) {
            const save = (e) => { e.preventDefault(); const v = e.currentTarget.querySelector('input').value.trim(); if (v && v !== s.name) this._sigAct(`ren:${s.id}`, () => this.api.rename(s.id, v), r.id); else this._sm = {}; };
            return html`<tr data-signin=${s.id}><td colspan="7"><form class="st-cell" @submit=${save} @keydown=${(e) => { if (e.key === 'Escape') { e.stopPropagation(); this._sm = {}; } }}>
              <input class="rename" maxlength="40" aria-label="The sign-in's name" .value=${s.name} ?disabled=${busy}>
              <button class="primary" type="submit" ?disabled=${busy}>Save</button><button type="button" @click=${() => { this._sm = {}; }}>Cancel</button></form></td></tr>`;
          }
          if (sm.removing === s.id) {
            return html`<tr data-signin=${s.id}><td colspan="7"><div class="banner bad" role="alert"><bx-icon name="warning"></bx-icon>
              <span>Remove <b>${s.name}</b>? Coding agents running on it are ended. The ${kindWords(s.kind)} stays valid at ${r.name}'s provider.</span>
              <button class="danger" data-remove-yes ?disabled=${busy} @click=${() => this._sigAct(`rm:${s.id}`, () => this.api.remove(s.id), r.id)}>Remove</button>
              <button @click=${() => { this._sm = {}; }}>Cancel</button></div></td></tr>`;
          }
          return html`<tr data-signin=${s.id}>
            <th scope="row">${s.name}${s.default ? html` <span class="bxs-chip ok">Default</span>` : nothing}</th>
            <td>${kindWords(s.kind)}</td><td><bx-agent-usage face="row" key=${`saved:${s.id}`} kind=${s.kind}></bx-agent-usage></td><td>${dayWords(s.createdAt, now)}</td><td>${s.lastUsedAt ? dayWords(s.lastUsedAt, now) : 'not yet'}</td>
            <td>${bad ? html`<span class="sw bad" data-tip=${s.refused || nothing}><bx-icon name="warning"></bx-icon><span>${bad}</span></span>` : html`<span class="muted">usable</span>`}</td>
            <td class="act">${s.default || not ? nothing : html`<button data-make-default ?disabled=${busy} @click=${() => this._sigAct(`def:${s.id}`, () => this.api.makeDefault(s.id), r.id)}>Make default</button>`}<button data-rename ?disabled=${busy}
              @click=${() => { this._sm = { renaming: s.id }; this.updateComplete.then(() => this.renderRoot.querySelector('input.rename')?.select()); }}>Rename</button><button data-remove ?disabled=${busy} @click=${() => { this._sm = { removing: s.id }; }}>Remove</button></td></tr>`;
        })}</tbody></table></div>` : html`<p class="bxs-note" data-signins-none>None saved${h.guided ? '' : `. Takes ${(h.keys || []).map((k) => k.label).join(', or ')}.`}</p>`}
      ${own ? nothing : html`<bx-agent-usage face="row" data-home-usage label="Your own login in your home" key=${`home:${r.id}`}></bx-agent-usage>`}
      ${adding ? html`<bx-agent-signin class="adding" harness=${r.id} provider=${r.name} data-add
          @bx-signin-done=${(e) => { e.stopPropagation(); this._sigAct('added', async () => {}, r.id); }}></bx-agent-signin>
          <div><button class="quiet" data-add-done @click=${() => { this._sm = {}; }}>Done adding</button></div>`
        : !not && list.length < (h.max || 8) ? html`<div><button data-add @click=${() => { import('/vendor/agent-signin.js').then(() => { this._sm = { adding: r.id }; }); }}>
          <bx-icon name="plus"></bx-icon>${h.guided ? 'Add a sign-in' : 'Add a key'}</button></div>` : nothing}`;
  }

  // ---- what a new session starts with ----

  _defaults(r) {
    const saved = (this._prefs && this._prefs.harnesses && this._prefs.harnesses[r.id]) || {};
    const m = modeChoice(r.row, saved), cred = this._prefs ? credentialsChoice(this._prefs, r.row) : null;
    const opts = Object.entries(saved.options || {});
    const ro = !this._prefs || !!this._busy;
    const id = (k) => `hp-${r.id}-${k}`;
    return html`<div class="bxs-rows dflt">
      ${(r.row.modes || []).length ? html`<div class="bxs-row" data-default="mode" data-tip=${m.never.length ? NEVER_TIP : nothing}>
        <div class="bxs-label"><span class="bxs-name" id=${id('mode')}>Mode</span>
          ${m.never.length ? html`<span class="bxs-about">${neverWords(m.never)}</span>` : nothing}</div>
        <div class="bxs-ctl"><select class="bxs-field" data-mode aria-labelledby=${id('mode')} ?disabled=${ro}
          @change=${(e) => this._put(`mode:${r.id}`, { harnesses: { [r.id]: { mode: e.target.value || null } } }, r.id)}>
          ${m.options.map((o) => html`<option value=${o.value} ?selected=${o.value === m.value}>${o.name}</option>`)}</select></div></div>` : nothing}
      <div class="bxs-row" data-default="model" data-tip=${`As ${r.name} names it.`}>
        <div class="bxs-label"><span class="bxs-name" id=${id('model')}>Model</span></div>
        <div class="bxs-ctl"><input class="bxs-field mono" data-model aria-labelledby=${id('model')} placeholder="The agent's own default" .value=${saved.model || ''} ?disabled=${ro} spellcheck="false"
            @change=${(e) => this._put(`model:${r.id}`, { harnesses: { [r.id]: { model: e.target.value.trim() || null } } }, r.id)}>
          ${saved.model ? html`<button class="quiet" data-clear="model" ?disabled=${ro} @click=${() => this._put(`model:${r.id}`, { harnesses: { [r.id]: { model: null } } }, r.id)}>Clear</button>` : nothing}</div></div>
      ${cred ? html`<div class="bxs-row" data-default="credentials" data-tip="Whose model calls serve it, where your sign-in and the workspace's models both can.">
        <div class="bxs-label"><span class="bxs-name" id=${id('cred')}>Runs on</span></div>
        <div class="bxs-ctl"><select class="bxs-field" data-credentials aria-labelledby=${id('cred')} ?disabled=${ro}
          @change=${(e) => this._put(`cred:${r.id}`, { harnesses: { [r.id]: { credentials: e.target.value || null } } }, r.id)}>
          ${cred.options.map((o) => html`<option value=${o.value} ?selected=${o.value === cred.value}>${o.name}</option>`)}</select></div></div>` : nothing}
      <div class="bxs-row bxs-start" data-default="options" data-tip="Those you changed in a session (effort, reasoning), kept for the next one.">
        <div class="bxs-label"><span class="bxs-name">Other settings</span></div>
        <div class="bxs-ctl col">${opts.length ? opts.map(([k, val]) => html`<span class="st-cell" data-option=${k}><span class="mono">${k}</span><span class="bxs-chip">${val}</span>
            <button class="quiet" data-clear=${`option:${k}`} ?disabled=${ro} @click=${() => this._put(`opt:${r.id}`, { harnesses: { [r.id]: { options: { [k]: null } } } }, r.id)}>Clear</button></span>`)
          : html`<span class="bxs-note">None kept</span>`}</div></div>
    </div>`;
  }

  _details(r) {
    return html`<div class="det two" id=${`hp-more-${r.id}`}>
      <section aria-labelledby=${`hp-d-${r.id}`}><h4 id=${`hp-d-${r.id}`}>A new session starts with</h4>${this._defaults(r)}</section>
      <section aria-labelledby=${`hp-s-${r.id}`}><h4 id=${`hp-s-${r.id}`}>Saved sign-ins</h4>${this._signins(r)}</section>
    </div>`;
  }

  _row(r, withVer, span) {
    const open = this._open.has(r.id), ro = !this._prefs || !!this._busy;
    const chip = r.off ? null : signinChip(r.row, this._sig);
    const msg = this._msg && this._msg.id === r.id ? this._msg : null;
    return html`<tbody data-bxs-row data-harness=${r.id} class=${r.off ? 'off' : r.hidden ? 'mine-off' : ''}>
      <tr class="h">
        <th scope="row">${r.name}${r.hidden && !r.off ? html`<span class="bxs-chip nm-chip">Hidden from you</span>` : nothing}</th>
        ${withVer ? html`<td class="ver c-in ${r.version ? '' : 'none'}" data-label="Version">${r.version || 'unknown'}</td>` : nothing}
        ${r.off ? html`<td class="c-wide off-why" colspan=${withVer ? 3 : 3}><span class="muted" data-off>${OFF_WORDS}</span></td><td class="c-x"></td>` : html`
        <td class="c-wide" data-label="Sign-in"><span class="bxs-chip ${chip.tone} ${chip.needs ? 'bx-needs-you' : ''}" data-signin-chip data-tip=${chip.tip || nothing}>${chip.tone === 'ok' ? html`<bx-icon name="ok"></bx-icon>` : chip.tone === 'warn' ? html`<bx-icon name="warning"></bx-icon>` : nothing}${chip.text}</span><bx-agent-usage face="chip" key=${usageKeyOf(this._sig, r.id)}></bx-agent-usage></td>
        <td class="c-dflt c-wide" data-label="Default"><input type="radio" name="hp-default" data-default-radio .checked=${r.isDefault} ?disabled=${ro || r.hidden}
          aria-label=${`Start ${r.name} by default`} data-tip=${r.hidden ? `Show ${r.name} first` : r.isDefault && !r.picked ? 'xbin’s default, while you have picked none' : `New sessions start ${r.name}`}
          @change=${() => this._put(`dflt:${r.id}`, { harness: r.id }, r.id)}></td>
        <td class="c-mine c-wide" data-label="Shown to me"><label class="bxs-switch"><input type="checkbox" role="switch" data-mine .checked=${!r.hidden} ?disabled=${ro}
          aria-label=${`Offer ${r.name} to me`} @change=${(e) => this._hide(r, e.target.checked)}><span class="bxs-track"></span></label></td>
        <td class="c-x"><button class="quiet x" aria-expanded=${open ? 'true' : 'false'} aria-controls=${`hp-more-${r.id}`} aria-label=${`${open ? 'Hide' : 'Show'} how ${r.name} starts, and its sign-ins`}
          data-tip="Defaults and saved sign-ins" @click=${() => { const s = new Set(this._open); if (open) s.delete(r.id); else s.add(r.id); this._open = s; }}><bx-icon name="chevron-down"></bx-icon></button></td>`}
      </tr>
      ${msg ? html`<tr class="note"><td colspan=${span}><div class="why ${msg.tone}" role="status"><bx-icon name=${ICON[msg.tone] || 'info'}></bx-icon><span>${msg.text}</span></div></td></tr>` : nothing}
      ${open && !r.off ? html`<tr class="more"><td colspan=${span}>${this._details(r)}</td></tr>` : nothing}
    </tbody>`;
  }

  render() {
    if (this._err) return html`<div class="bxs-rows"><div class="bxs-block"><div class="banner bad" role="status"><bx-icon name="error"></bx-icon><span>${this._err}</span><button @click=${() => this._load()}>Try again</button></div></div></div>`;
    if (!this._provs) return html`<div class="bxs-rows"><div class="bxs-block muted" role="status">Reading your coding agents…</div></div>`;
    const rows = personRows({ providers: this._provs, prefs: this._prefs, policy: this._pol });
    // (a Version column only where one of the CLIs has one: xbin Agent's, xbind's own, alone would read "unknown" four times)
    const withVer = rows.some((r) => r.version && !r.row.hostProgram), span = withVer ? 6 : 5;
    const top = this._msg && !this._msg.id ? this._msg : null;
    return html`<div class="bxs-rows"><div class="bxs-block" data-setting="harness-prefs">
      ${this._prefs === null ? html`<div class="banner info" role="status"><bx-icon name="info"></bx-icon><span>In your own session only, not while you view as someone else</span></div>` : nothing}
      ${top ? html`<div class="banner ${top.tone}" role="status"><bx-icon name=${ICON[top.tone] || 'info'}></bx-icon><span>${top.text}</span></div>` : nothing}
      ${rows.length ? html`<table class="bxs-table ht p" aria-label="Your coding agents">
        <thead><tr><th>Coding agent</th>${withVer ? html`<th>Version</th>` : nothing}<th>Sign-in</th><th class="c-dflt">Default</th><th class="c-mine"><span class="tipped" data-tip="Hidden, your launchers fold it under Hidden by you. It can still be started, and running sessions go on.">Shown to me</span></th><th class="c-x"><span class="vh">Details</span></th></tr></thead>
        ${rows.map((r) => this._row(r, withVer, span))}
      </table>` : html`<p class="bxs-note">This workspace runs no coding agent.</p>`}
      ${rows.length && this._prefs !== null ? emailRow() : nothing}
    </div>${rows.length ? html`${this._workflows(rows)}${this._subagents(rows)}` : nothing}${this._keep()}${this._prefs === null ? nothing : html`<div class="bxs-block" data-setting="agent-jobs"><bx-agent-jobs all></bx-agent-jobs></div>`}</div>`;
  }

  // ---- workflows (D411): xbin Agent's own ----

  _workflows(rows) {
    if (this._prefs === null || !rows.some((r) => r.id === 'xbin' && !r.off)) return nothing; // (view-as: the person's own setting)
    const on = workflowsOn(this._prefs), ro = !this._prefs || !!this._busy, msg = this._msg && this._msg.id === 'workflows' ? this._msg : null;
    const set = (v) => { const p = workflowsPatch(this._prefs, v); if (p) this._put('workflows', p, 'workflows'); };
    return html`<div class="bxs-block" data-setting="workflows">
      <div class="bxs-row" data-tip=${WORKFLOWS.tip} data-tip-doc="/docs/harnesses.md#workflows">
        <div class="bxs-label"><span class="bxs-name" id="hp-wf">${WORKFLOWS.name}</span><span class="bxs-about" data-wf-about>${WORKFLOWS.about}</span></div>
        <div class="bxs-ctl"><label class="bxs-switch"><input type="checkbox" role="switch" data-workflows aria-labelledby="hp-wf" .checked=${live(on) /* (a write xbind refused: back where it was) */} ?disabled=${ro}
          @change=${(e) => set(e.target.checked)}><span class="bxs-track"></span></label></div></div>
      ${on ? html`<div class="wftok">${this._wfTokens('warn', ro)}${this._wfTokens('max', ro)}</div>` : nothing}
      ${msg ? html`<div class="why ${msg.tone}" role="status"><bx-icon name=${ICON[msg.tone] || 'info'}></bx-icon><span>${msg.text}</span></div>` : nothing}
    </div>`;
  }

  // past how many tokens a workflow is marked as large, and starts no more agents (D418): saved when the field is left, or on Enter
  _wfTokens(key, ro) {
    const typed = this._wfText[key], id = `hp-wf-${key}`;
    const save = async (e) => {
      const text = e.target.value, n = tokensRead(text), hold = (v) => { const { [key]: _, ...rest } = this._wfText; this._wfText = v === undefined ? rest : { ...rest, [key]: v }; };
      if (n === null) { hideTip(); hold(text); this._msg = { id: 'workflows', tone: 'bad', text: `${WORKFLOWS[key + 'Name']}: ${WORKFLOWS.range}` }; return; }
      const p = tokensPatch(this._prefs, key, n);
      if (this._msg && this._msg.id === 'workflows') this._msg = null;
      hold(p && !(await this._put('workflows', p, 'workflows')) ? text : undefined);
      this.requestUpdate(); // ("5M" that was 5,000,000 already: drawn as it stands)
    };
    return html`<span class="wftok-f" data-tip=${typed === undefined ? WORKFLOWS[key + 'Tip'] : nothing /* (why it can't be saved is under it) */} data-tip-doc="/docs/harnesses.md#workflows"><label for=${id}>${WORKFLOWS[key + 'Name']}</label>
      <input id=${id} class="bxs-num" data-wf-tokens=${key} inputmode="text" autocomplete="off" spellcheck="false" placeholder=${WORKFLOWS[key + 'None']} aria-describedby=${`${id}-u`}
        aria-invalid=${typed === undefined ? nothing : 'true'} .value=${live(typed ?? tokensSet(this._prefs, key))} ?disabled=${ro} @change=${save}><span class="bxs-about" id=${`${id}-u`}>${WORKFLOWS.unit}</span></span>`;
  }

  // ---- sub-agents (D345) ----

  _subagents(rows) {
    const sp = subPrefsOf(this._prefs), ro = !this._prefs || !!this._busy, off = !!this._pol && this._pol.subagents === 'off';
    const list = subRows({ rows, prefs: this._prefs, signins: this._sig });
    const msg = this._msg && this._msg.id === 'subagents' ? this._msg : null;
    const put = (key, sub) => this._put(key, { subagents: sub }, 'subagents');
    return html`<div class="bxs-block" data-setting="subagents">
      <div class="bxs-row" data-tip=${SUB.tip} data-tip-doc="/docs/harnesses.md#sub-agents">
        <div class="bxs-label"><span class="bxs-name" id="hp-sub">${SUB.name}</span>${off ? html`<span class="bxs-about" data-sub-about>${SUB.off}</span>` : nothing}</div>
        <div class="bxs-ctl"><label class="bxs-switch"><input type="checkbox" role="switch" data-sub-on aria-labelledby="hp-sub" .checked=${sp.on && !off} ?disabled=${ro || off}
          @change=${(e) => put('sub:on', { on: e.target.checked })}><span class="bxs-track"></span></label></div></div>
      ${msg ? html`<div class="why ${msg.tone}" role="status"><bx-icon name=${ICON[msg.tone] || 'info'}></bx-icon><span>${msg.text}</span></div>` : nothing}
      ${list.length ? html`<table class="bxs-table subs ${sp.on && !off ? '' : 'dim'}" aria-label="What sub-agents run on">
        <thead><tr><th>Coding agent</th><th>Runs on</th><th class="c-dflt">Default</th></tr></thead>
        <tbody>${list.map((r) => html`<tr data-sub=${r.id}>
            <th scope="row">${r.name}${r.note ? html`<span class="sub-note" data-sub-note>${r.note}</span>` : nothing}</th>
            <td>${r.fixed ? html`<span class="muted">${SUB.modelsWord}</span>` : html`<span class="seg" role="radiogroup" aria-label=${`What ${r.name} sub-agents run on`}>
              <label><input type="radio" name=${`hp-sub-${r.id}`} data-sub-use="signin" .checked=${r.use === 'signin'} ?disabled=${ro} @change=${() => put(`sub:${r.id}`, { use: { [r.id]: 'signin' } })}>${SUB.signinWord}</label>
              <label><input type="radio" name=${`hp-sub-${r.id}`} data-sub-use="connector" .checked=${r.use === 'connector'} ?disabled=${ro} @change=${() => put(`sub:${r.id}`, { use: { [r.id]: null } })}>${SUB.modelsWord}</label></span>`}</td>
            <td class="c-dflt"><input type="radio" name="hp-sub-dflt" data-sub-default .checked=${r.isDefault} ?disabled=${ro} aria-label=${`Start ${r.name} for a sub-agent that names none`}
              @change=${() => put('sub:dflt', { harness: r.id })}></td></tr>`)}
          <tr data-sub-first><th scope="row" class="muted">${SUB.firstWord}</th><td></td><td class="c-dflt"><input type="radio" name="hp-sub-dflt" data-sub-default .checked=${!sp.harness} ?disabled=${ro}
            aria-label=${`For a sub-agent that names none, start ${SUB.firstWord.toLowerCase()}`} @change=${() => put('sub:dflt', { harness: null })}></td></tr>
        </tbody></table>` : nothing}
    </div>`;
  }

  // ---- keeping sessions' model requests (D354) ----

  async _keepSet(on) {
    const patch = keepPatch(this._prefs, on);
    if (!patch) return;
    this._keepAsk = false;
    if (await this._put('keep', patch, 'keep') && !on) this._keepAsk = true;
  }

  async _keepDrop() {
    this._busy = 'keep:drop'; this._msg = null;
    try {
      const r = await fetch(`${API}/agent/requests`, { method: 'DELETE', credentials: 'same-origin' });
      const b = r.ok ? null : await r.json().catch(() => null);
      this._msg = r.ok ? { id: 'keep', tone: 'ok', text: KEEP.deleted } : { id: 'keep', tone: 'bad', text: (b && b.error) || `They couldn't be deleted (${r.status})` };
      if (r.ok) this._keepAsk = false;
    } catch {
      this._msg = { id: 'keep', tone: 'bad', text: 'xbind could not be reached. Try again.' };
    } finally { this._busy = ''; }
  }

  _keep() {
    if (this._prefs === null) return nothing; // (view-as: the person's own setting)
    const ws = wsKeep(this._llm), off = ws === false, on = keepOn(this._prefs), ro = !this._prefs || !!this._busy;
    const msg = this._msg && this._msg.id === 'keep' ? this._msg : null;
    return html`<div class="bxs-block" data-setting="keep-requests">
      <div class="bxs-row" data-tip=${KEEP.tip} data-tip-doc="/docs/llm.md#what-is-kept-of-an-agent-sessions-calls">
        <div class="bxs-label"><span class="bxs-name" id="hp-keep">${KEEP.name}</span>${off ? html`<span class="bxs-about" data-keep-about>${KEEP.offWorkspace}</span>` : nothing}</div>
        <div class="bxs-ctl"><label class="bxs-switch"><input type="checkbox" role="switch" data-keep aria-labelledby="hp-keep" .checked=${on && !off} ?disabled=${ro || off}
          @change=${(e) => this._keepSet(e.target.checked)}><span class="bxs-track"></span></label></div></div>
      ${this._keepAsk && !on ? html`<div class="why info" role="status" data-keep-ask><bx-icon name="info"></bx-icon><span>${KEEP.offSaid} ${KEEP.ask}</span>
        <button class="primary" data-keep-delete autofocus ?disabled=${!!this._busy} @click=${() => this._keepDrop()}>${KEEP.deleteWord}</button>
        <button class="quiet" data-keep-leave ?disabled=${!!this._busy} @click=${() => { this._keepAsk = false; }}>${KEEP.leaveWord}</button></div>` : nothing}
      ${msg ? html`<div class="why ${msg.tone}" role="status"><bx-icon name=${ICON[msg.tone] || 'info'}></bx-icon><span>${msg.text}</span></div>` : nothing}
    </div>`;
  }

  testApi() {
    const s = this;
    return {
      get workflows() { return workflowsOn(s._prefs); },
      get workflowTokens() { return { warn: tokensSet(s._prefs, 'warn'), max: tokensSet(s._prefs, 'max') }; },
      get keep() { return { on: keepOn(s._prefs), workspace: wsKeep(s._llm), asking: s._keepAsk }; },
      subagents: () => (s._provs ? subRows({ rows: personRows({ providers: s._provs, prefs: s._prefs, policy: s._pol }), prefs: s._prefs, signins: s._sig }) : []),
      get sub() { return subPrefsOf(s._prefs); },
      rows: () => (s._provs ? personRows({ providers: s._provs, prefs: s._prefs, policy: s._pol }).map((r) => ({ id: r.id, hidden: r.hidden, isDefault: r.isDefault, off: r.off, version: r.version,
        signin: r.off ? null : signinChip(r.row, s._sig) })) : []),
      get prefs() { return s._prefs; },
      get message() { return s._msg; },
      open: (id) => { if (!s._open.has(id)) { const n = new Set(s._open); n.add(id); s._open = n; } return s.updateComplete; },
      reload: () => s._load(),
      whenIdle: () => s.updateComplete,
    };
  }
}

if (!customElements.get('bx-harness-prefs')) customElements.define('bx-harness-prefs', BxHarnessPrefs);
