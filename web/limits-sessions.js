/**
 * limits-sessions.js — <bx-session-limits>: the limits on open sessions
 * per person (D320, docs/isolation.md §Sessions per person), the Sessions
 * section of xbind's /xbin/limits page and of the admin console's runtime →
 * limits tab. Terminals and agent sessions are one pool, counted per
 * person.
 *
 * One block per scope the viewer governs (GET /limits/sessions): the
 * workspace's — the limit for each person and the total for everyone
 * together, each with the use beside it — for a workspace admin, and each
 * org's (its limit for each person on its tiles) for a workspace admin and
 * that org's admins. Under the settings, the people with sessions open in
 * the scope now or a limit of their own there: their count, the limit
 * that applies, where it comes from (default, own, org), "at limit" when
 * they can open no more; an inline edit of a person's own limit with
 * "Back to the default", and a line to give someone one. A viewer who
 * governs nothing reads their own lines. Every write goes through PUT
 * /limits/sessions[/people/{user}]; the server judges it and answers the
 * whole view again.
 *
 * `.fetcher`: plain fetch by default (the person's session), the admin
 * console's xbin.fetch there. Lit by its /vendor URL (xbind's page has no
 * import map). Words: /vendor/sesslimits-kit.js. testApi() is the
 * harness's surface.
 */
import { LitElement, html, css, nothing } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { limitsCss, followEvents } from '/vendor/bx-limits.js';
import {
  BOUNDS, parseLimit, settingText, settingFrom, source, applies, atLimit, orgName, scopeTitle, personName, totalWarning, ownWarning,
  scopeBody, personBody, personPath, sessCall, scopesOf, mineLines,
} from '/vendor/sesslimits-kit.js';

const plainFetch = (...a) => fetch(...a);
const keyOf = (s) => (s?.scope === 'org' ? `org:${s.org}` : 'workspace');
const clock = (d) => `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}:${String(d.getSeconds()).padStart(2, '0')}`;

export class BxSessionLimits extends LitElement {
  static properties = {
    fetcher: { attribute: false },
    _data: { state: true }, _loadErr: { state: true }, _readAt: { state: true },
    _edit: { state: true },  // the open editor: "<scope>|perPerson", "<scope>|total", "<scope>|person|<user>"
    _text: { state: true },  // what the editor holds
    _add: { state: true },   // the "give someone a limit" line per scope: {open, user, text}
    _busy: { state: true }, _err: { state: true }, // per editor key
  };
  static styles = [limitsCss, css`
    :host { display: block; }
    .head { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 12px; margin: 0 0 8px; }
    .head h3 { margin: 0; font: var(--bx-font-title, 780 17.5px/22px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
    .grow { flex: 1; }
    .alert { display: flex; gap: 8px; align-items: flex-start; padding: 8px 12px; margin: 0 0 8px; border-radius: var(--bx-radius, 2px); }
    .alert.error { background: var(--bx-danger-bg, #3A2B32); } .alert.error bx-icon { color: var(--bx-danger, #FF7A7A); }
    .alert.warn { background: var(--bx-warn-bg, #382F2C); } .alert.warn bx-icon { color: var(--bx-warn, #F2994A); }
    .scope { border-top: 1px solid var(--bx-border-strong, #666A7E); padding: 6px 0 10px; }
    .scope.compact { padding: 0; }
    .sh { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 12px; min-height: var(--bx-row, 28px); }
    .sh .title { font-weight: 600; }
    .sh .act, .set .act { margin-left: auto; }
    /* the scope's settings: label, value, where from, the use beside it, the act — a line that wraps */
    .set { display: flex; flex-wrap: wrap; align-items: center; gap: 2px 12px; min-height: var(--bx-row, 28px); border-top: 1px solid var(--bx-border, #33353F); }
    .set .k { flex: 0 0 auto; min-width: 12em; white-space: nowrap; }
    .set .v, td.n { font-weight: 600; font-variant-numeric: tabular-nums; }
    .set .v { min-width: 2.5em; }
    .from { display: inline-flex; flex-wrap: wrap; gap: 0 8px; align-items: baseline; }
    .word { font-weight: 600; }
    table { border-collapse: collapse; width: 100%; margin-top: 6px; font-variant-numeric: tabular-nums; }
    th { text-align: left; padding: 4px 12px 4px 0; color: var(--bx-muted, #A3A6B6); border-bottom: 2px solid var(--bx-text, #E9EAF0); white-space: nowrap;
      font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; }
    td { height: var(--bx-row, 28px); padding: 0 12px 0 0; border-top: 1px solid var(--bx-border, #33353F); vertical-align: middle; }
    td.who .mono { white-space: nowrap; }
    td.who .meta { margin-left: 8px; }
    td.acts { text-align: right; white-space: nowrap; }
    td.acts button + button { margin-left: 6px; }
    tr.sub > td { border-top: 0; height: auto; padding-bottom: 6px; }
    .edit { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin: 2px 0 4px; padding: 6px 8px; border: 1px solid var(--bx-border, #33353F);
      border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); }
    input.n { width: 6em; }
    input.user { width: 14em; }
    .add { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-top: 6px; }
    .empty { color: var(--bx-muted, #A3A6B6); padding: 4px 0; }
    .mine { display: grid; grid-template-columns: minmax(10em, max-content) max-content minmax(0, 1fr); gap: 0 12px; align-items: center; }
    .mine > * { min-height: var(--bx-row, 28px); display: flex; align-items: center; border-bottom: 1px solid var(--bx-border, #33353F); }
    @media (max-width: 720px) {
      .set .k { flex: 1 0 100%; }
      thead { display: none; }
      table, tbody { display: block; }
      tr.row { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 12px; border-top: 1px solid var(--bx-border, #33353F); padding: 4px 0; }
      tr.row > td { display: block; border: 0; height: auto; padding: 0; }
      tr.sub, tr.sub > td { display: block; }
      td.who, td.acts { flex: 1 0 100%; }
      td[data-l]::before { content: attr(data-l) " "; color: var(--bx-muted, #A3A6B6);
        font: var(--bx-font-micro, 800 13px/14px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; }
      td.acts { text-align: left; padding-top: 2px; }
      td.blank { display: none; }
      .mine { grid-template-columns: minmax(0, 1fr) max-content; }
      .mine .d { grid-column: 1 / -1; }
    }
  `];

  constructor() {
    super();
    this._data = null; this._loadErr = ''; this._absent = false; this._edit = ''; this._text = ''; this._add = {}; this._busy = ''; this._err = {};
    this._offs = [];
  }
  get _fetch() { return this.fetcher ?? plainFetch; }

  connectedCallback() {
    super.connectedCallback();
    // after the first update: a fetcher set before this module was loaded (the admin console loads it
    // late) is applied then, and a first read without it would go out with no credentials
    this.updateComplete.then(() => { if (this.isConnected) this._load(); });
    // a governor's change (limits), people and orgs (users), and the viewer's own sessions opening and ending (term)
    this._offs.push(followEvents((e) => { if (['limits', 'users', 'reload', 'term'].includes(e?.type)) this._soon(); }));
  }
  disconnectedCallback() { super.disconnectedCallback(); for (const f of this._offs.splice(0)) f(); clearTimeout(this._t); }
  _soon() { clearTimeout(this._t); this._t = setTimeout(() => this._load(), 300); }

  async _load() {
    const r = await sessCall(this._fetch, 'GET', '/limits/sessions');
    if (!r.ok) { this._absent = r.status === 404 && !this._data; this._loadErr = r.error; this.requestUpdate(); return; } // 404: an xbind without session limits shows none
    this._data = r.data ?? {}; this._loadErr = ''; this._readAt = new Date();
    this.dispatchEvent(new CustomEvent('session-limits-loaded', { detail: this._data }));
  }

  // one write; its answer is the whole view
  async _put(key, path, body) {
    this._busy = key; this._err = { ...this._err, [key]: '' };
    const r = await sessCall(this._fetch, 'PUT', path, body);
    this._busy = '';
    if (!r.ok) { this._err = { ...this._err, [key]: r.error }; return false; }
    if (r.data) { this._data = r.data; this._readAt = new Date(); }
    if (this._edit === key) { this._edit = ''; this._text = ''; }
    return true;
  }

  _open(key, text) { this._edit = key; this._text = text; this._err = { ...this._err, [key]: '' }; }

  _saveEdit(key, scope, field, user) {
    const p = parseLimit(this._text, this._bounds());
    if (p.error) { this._err = { ...this._err, [key]: p.error }; return; }
    const v = p.clear ? null : p.value;
    if (user != null) this._put(key, personPath(user), personBody(scope, v));
    else this._put(key, '/limits/sessions', scopeBody(scope, field, v));
  }

  _bounds() { return { min: this._data?.bounds?.min ?? BOUNDS.min, max: this._data?.bounds?.max ?? BOUNDS.max }; }

  _editor(key, scope, { field = '', user = null, label, now, back = '' }) {
    const err = this._err[key], busy = this._busy === key, b = this._bounds();
    const p = parseLimit(this._text, b);
    const warn = !p.error && p.value && scope.scope === 'workspace' ? ownWarning(p.value, this._data?.workspace) : '';
    return html`<div class="edit" data-editor=${key}>
      <label class="k" for="e">${label}</label>
      <input id="e" class="n" inputmode="numeric" .value=${this._text} placeholder=${`${b.min}–${b.max}`} aria-describedby="eh"
        @input=${(e) => { this._text = e.target.value; this._err = { ...this._err, [key]: '' }; }}
        @keydown=${(e) => { if (e.key === 'Enter') this._saveEdit(key, scope, field, user); if (e.key === 'Escape') this._edit = ''; }}>
      <button class="small primary" data-save ?disabled=${busy || !!p.error || p.clear} @click=${() => this._saveEdit(key, scope, field, user)}>Save</button>
      <button class="small quiet" ?disabled=${busy} @click=${() => { this._edit = ''; }}>Cancel</button>
      ${back ? html`<button class="small" data-back ?disabled=${busy} @click=${() => { this._text = ''; this._saveEdit(key, scope, field, user); }}>${back}</button>` : nothing}
      <span id="eh" class="meta">${p.error ? p.error : warn || now}</span>
      ${err ? html`<span class="err" role="alert"><bx-icon name="error"></bx-icon>${err}</span>` : nothing}
    </div>`;
  }

  _setting(scope, field) {
    const sk = keyOf(scope), key = `${sk}|${field}`, l = scope[field] ?? {};
    const org = scope.scope === 'org';
    const label = field === 'total' ? 'Everyone together' : org ? 'Each person here' : 'Each person';
    const useWord = field === 'total' ? `open now: ${l.open ?? 0}` : `most open now: ${l.open ?? 0}`;
    const isSet = org ? Number(l.value) > 0 : !!l.set;
    const def = field === 'total' ? this._data?.defaults?.total : this._data?.defaults?.perPerson;
    const back = !isSet ? '' : org ? 'Remove' : `Back to the default (${def})`;
    return html`
      <div class="set" data-setting=${key}>
        <span class="k">${label}</span>
        <span class="v" data-value>${settingText(l)}</span>
        <span class="meta" data-from>${settingFrom(l, org)}</span>
        <span class="meta">${useWord}</span>
        ${scope.canSet ? html`<span class="act"><button class="small" data-edit ?disabled=${this._busy === key}
          @click=${() => this._open(key, Number(l.value) > 0 ? String(l.value) : '')}>${isSet ? 'Edit' : 'Set…'}</button></span>` : nothing}
      </div>
      ${this._edit === key ? this._editor(key, scope, { field, label: `${label}:`, back,
        now: org ? 'a lower limit ends no session: it refuses new ones' : `xbin’s default is ${def}; a lower limit ends no session` }) : nothing}
      ${this._err[key] && this._edit !== key ? html`<div class="err" role="alert"><bx-icon name="error"></bx-icon><span>${this._err[key]}</span></div>` : nothing}`;
  }

  _row(scope, row) {
    const sk = keyOf(scope), key = `${sk}|person|${row.user}`, l = row.limit ?? {}, src = source(l);
    const org = scope.scope === 'org', own = l.source === 'own', at = atLimit(row);
    const fallback = org && !(Number(l.value) > 0) ? row.workspace : null; // an org that sets none: the workspace's holds
    const fsrc = fallback ? source(fallback) : src;
    const backTo = org ? (Number(scope.perPerson?.value) > 0 ? `the org’s ${scope.perPerson.value}` : 'none here') : `the default, ${scope.perPerson?.value ?? ''}`;
    return html`
      <tr class="row" data-person=${row.user || 'owner'}>
        <td class="who"><span class="mono">${personName(row)}</span>${row.name ? html`<span class="meta">${row.name}</span>` : nothing}${row.gone ? html`<span class="meta">account deleted</span>` : nothing}</td>
        <td class="n" data-l="open now" data-open>${row.open ?? 0}</td>
        <td class="n" data-l="limit" data-limit>${applies(row) || '—'}</td>
        <td data-l="from"><span class="from"><span class="word" data-source>${fallback ? 'workspace' : src.word}</span>${fsrc.detail ? html`<span class="meta">${fsrc.detail}</span>` : nothing}</span></td>
        <td data-l=${at ? 'state' : ''} class=${at ? '' : 'blank'}>${at ? html`<span class="badge warn" data-at><bx-icon name="warning"></bx-icon> at limit</span>` : nothing}</td>
        <td class="acts">${scope.canSet && row.user ? html`
          <button class="small" data-edit ?disabled=${this._busy === key} @click=${() => this._open(key, own ? String(l.value) : '')}>${own ? 'Edit' : 'Set own…'}</button>
          ${own ? html`<button class="small quiet" data-back ?disabled=${this._busy === key} title=${`back to ${backTo}`}
            @click=${() => this._put(key, personPath(row.user), personBody(scope, null))}>Back to the default</button>` : nothing}` : nothing}</td>
      </tr>
      ${this._edit === key ? html`<tr class="sub"><td colspan="6">${this._editor(key, scope, { user: row.user, label: `${row.user}’s own limit${org ? ` on ${orgName(scope)}’s tiles` : ''}:`,
        back: own ? 'Back to the default' : '', now: `${row.open ?? 0} open now; a lower limit ends none of them` })}</td></tr>` : nothing}
      ${this._err[key] && this._edit !== key ? html`<tr class="sub"><td colspan="6"><div class="err" role="alert"><bx-icon name="error"></bx-icon><span>${this._err[key]}</span></div></td></tr>` : nothing}`;
  }

  _addLine(scope) {
    const sk = keyOf(scope), a = this._add[sk] ?? { open: false, user: '', text: '' }, key = `${sk}|add`, busy = this._busy === key;
    const set = (patch) => { this._add = { ...this._add, [sk]: { ...a, ...patch } }; this._err = { ...this._err, [key]: '' }; };
    const listId = `cands-${sk.replace(/[^a-z0-9]/gi, '-')}`;
    const go = async () => {
      const p = parseLimit(a.text, this._bounds());
      if (!a.user.trim()) { this._err = { ...this._err, [key]: 'name the person (their account id)' }; return; }
      if (p.error || p.clear) { this._err = { ...this._err, [key]: p.error || 'type a limit' }; return; }
      if (await this._put(key, personPath(a.user.trim()), personBody(scope, p.value))) this._add = { ...this._add, [sk]: { open: false, user: '', text: '' } };
    };
    if (!a.open) {
      return html`<div class="add"><button class="small quiet" data-add-open @click=${() => set({ open: true })}>Give a person a limit of their own${scope.scope === 'org' ? ' here' : ''}…</button></div>`;
    }
    return html`<div class="add" data-add=${sk}>
      <span class="meta">Give a person a limit of their own${scope.scope === 'org' ? ' here' : ''}:</span>
      <input class="user mono" list=${listId} aria-label="account id" placeholder="account id" .value=${a.user} @input=${(e) => set({ user: e.target.value })}>
      <datalist id=${listId}>${(scope.candidates ?? []).map((c) => html`<option value=${c.user}>${c.name || ''}</option>`)}</datalist>
      <input class="n" inputmode="numeric" aria-label="limit" placeholder=${`${this._bounds().min}–${this._bounds().max}`} .value=${a.text}
        @input=${(e) => set({ text: e.target.value })} @keydown=${(e) => { if (e.key === 'Enter') go(); }}>
      <button class="small" data-add-save ?disabled=${busy} @click=${go}>Set limit</button>
      <button class="small quiet" @click=${() => set({ open: false })}>Cancel</button>
      ${this._err[key] ? html`<span class="err" role="alert"><bx-icon name="error"></bx-icon>${this._err[key]}</span>` : nothing}
    </div>`;
  }

  _scope(scope) {
    const warn = scope.scope === 'workspace' ? totalWarning(scope) : '';
    const people = scope.people ?? [], sk = keyOf(scope), l = scope.perPerson ?? {};
    const badge = scope.scope === 'org' ? html`<span class="badge">org ${scope.org}</span>` : nothing;
    // an org that sets nothing and where no one has a session: one line
    if (scope.scope === 'org' && !people.length && !(Number(l.value) > 0) && this._edit !== `${sk}|perPerson` && !this._add[sk]?.open && !this._err[`${sk}|perPerson`]) {
      return html`<div class="scope compact" data-scope=${sk}><div class="sh" data-setting=${`${sk}|perPerson`}>
        <span class="title">${scopeTitle(scope)}</span>${badge}
        <span class="meta" data-value>no limit here: the workspace’s holds</span><span class="meta">no one has a session open here</span>
        ${scope.canSet ? html`<span class="act"><button class="small" data-edit @click=${() => this._open(`${sk}|perPerson`, '')}>Set…</button></span>` : nothing}
      </div></div>`;
    }
    return html`<div class="scope" data-scope=${sk}>
      <div class="sh"><span class="title">${scopeTitle(scope)}</span>${badge}
        ${scope.canSet ? nothing : html`<span class="meta">read only</span>`}</div>
      ${this._setting(scope, 'perPerson')}
      ${scope.total ? this._setting(scope, 'total') : nothing}
      ${warn ? html`<div class="alert warn" role="note" data-warn><bx-icon name="warning"></bx-icon><span>${warn}</span></div>` : nothing}
      ${people.length ? html`<table>
        <thead><tr><th>person</th><th>open now</th><th>limit</th><th>from</th><th>state</th><th></th></tr></thead>
        <tbody>${people.map((r) => this._row(scope, r))}</tbody></table>`
        : html`<div class="empty">No one has a session open ${scope.scope === 'org' ? 'on these tiles' : 'now'}, or a limit of their own here.</div>`}
      ${scope.canSet ? this._addLine(scope) : nothing}
    </div>`;
  }

  _mine(mine) {
    const lines = mineLines(mine);
    return html`<div class="mine" data-mine>${lines.map((x) => html`
      <span class="k">${x.label}</span>
      <span class="n" data-mine-line=${x.key}>${x.open} of ${x.limit}</span>
      <span class="meta d">${x.from}${x.detail ? `, ${x.detail}` : ''}</span>`)}</div>`;
  }

  render() {
    if (this._absent) return nothing;
    if (this._loadErr && !this._data) return html`<div class="err" role="alert"><bx-icon name="error"></bx-icon><span>${this._loadErr}</span></div>`;
    if (!this._data) return html`<div class="empty">…</div>`;
    const d = this._data, scopes = scopesOf(d);
    return html`
      <div class="head">
        <h3>Sessions</h3>
        <span class="meta">terminals and agent sessions, one pool, counted per person</span>
        <span class="grow"></span>
        ${this._readAt ? html`<span class="meta">counts at ${clock(this._readAt)}</span>` : nothing}
        <button class="small quiet" data-refresh @click=${() => this._load()}>Refresh</button>
      </div>
      ${d.unreadable ? html`<div class="alert error" role="alert" data-unreadable><bx-icon name="error"></bx-icon><span><b>Session limits can’t be read.</b> ${d.unreadable}</span></div>` : nothing}
      ${scopes.length ? scopes.map((s) => this._scope(s)) : this._mine(d.mine)}`;
  }

  testApi() {
    const s = this;
    return {
      get data() { return s._data; },
      get error() { return s._loadErr || Object.values(s._err).find(Boolean) || ''; },
      reload: () => s._load(),
      edit: (key, text = '') => s._open(key, text),
    };
  }
}
customElements.define('bx-session-limits', BxSessionLimits);
