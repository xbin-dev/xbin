/**
 * <bx-organisations> — the delegated management surface (docs/auth.md §Ownership,
 * D24–D28). Raw fetch = the signed-in USER's cookie principal, so the server's
 * ownership/org-admin gates decide per person; sections render by capability
 * and 403s degrade to friendly notes.
 *
 *   everyone      my orgs (role), my tiles (owned, D24) with sharing (ACL),
 *                 my tiles' pending requests with who-can-approve (D33),
 *                 where to create org tiles (the Tile Manager's Owner picker)
 *   org admins    members (role knobs), org tiles (ACL + transfer), the
 *                 pending grants/bindings they may approve — one-click
 *                 approve (D26/D33), consumers of their tiles (revocable),
 *                 with the resolved allowance shown read-only
 *
 * Live: subscribes to the events hub (users + grants) and re-loads, so an
 * open tile shows new requests/membership changes without a reload.
 */
import { LitElement, html, css, nothing } from 'lit';
import { scrollCss } from '/vendor/scroll-css.js';
import { ruleLabel, orgNetLabel, SCOPE_ICON, scopeIcon, scopeLabel } from '/vendor/bx-netrules.js';
import { capInfo } from '/vendor/bx-allow.js';
import { grantArrow } from '/vendor/bx-grant-row.js';
import { hasIcon } from '/vendor/bx-icons.js'; // <bx-icon name>: drawn glyphs (D184)

// glyph(name): a view model's icon (bx-netrules' scope icons are glyph
// names, D184) drawn before its words; nothing for an older module's emoji.
const glyph = (name) => (name && hasIcon(name) ? html`<bx-icon name=${name}></bx-icon>` : nothing);

import { xbinApi as api, jbody } from '/vendor/bx-kit.js';
import { agentsView } from './agents.js'; // an org's constraints on agents (D229)
// a tile named with its icon (D369): xbind's element — an older xbind has none, and nothing is drawn
import('/vendor/bx-tile-icon.js').catch(() => {});
const tileIcon = (t) => html`<bx-tile-icon class="tic" tile=${t} size="16"></bx-tile-icon>`;

export class BxOrganisations extends LitElement {
  static properties = {
    _showHidden: { state: true }, // reveal hidden org tiles (D42)
    _who: { state: true },      // whoami (orgs, owned)
    _orgs: { state: true },     // manageable orgs (org admins; [] for members)
    _dir: { state: true },      // users-directory (org admins)
    _grants: { state: true },   // scoped {grants, pending, scope} (D26/D33)
    _binds: { state: true },    // scoped {bindings, pending, inert} (D26/D33/D54)
    _netCustom: { state: true }, // pending net slot (comp\0slot) whose `custom…` input is open
    _reqs: { state: true },     // human access requests, scoped mine/manage (D36)
    _acl: { state: true },      // per-tile expanded ACL {tile, owner, entries}
    _xfer: { state: true },     // transfer-in-progress {tile, to} (inline confirm)
    _policies: { state: true }, // org → ceiling rows (read-only; ws-admin-set)
    _overrides: { state: true },// exact per-user entries on org tiles (clamp/exclude view)
    _screens: { state: true },  // org screens (D37/D55): [{id,org,name,edit,rev,updatedBy,updatedAt,canEdit}]
    _folders: { state: true },  // shared sidebar folder sets (D55): {scope: {folders,rev,updatedBy,updatedAt,canEdit}}
    _invite: { state: true },   // reset-by-link result {id, link} (copy field)
    _err: { state: true },
    _note: { state: true },
  };

  // Base Two (D184): theme.css's tokens only (the page links it and opts in),
  // so the tile is right in light and dark: 2px corners, controls as the
  // product's (28px; .go the primary, .rm the danger outline; a table row's
  // other actions quiet), status as an icon, a word and its colour.
  static styles = [scrollCss, css`
    bx-tile-icon:not(:defined) { display: contents; } /* an older xbind: no icon, the row as it was (D369) */
    :host { display: block; font: var(--bx-font); letter-spacing: var(--bx-tracking-ui); color: var(--bx-text); padding: var(--bx-pad) var(--bx-pad) 24px; }
    button, input, select, textarea { font: inherit; letter-spacing: inherit; }
    ::placeholder { color: var(--bx-subtle); opacity: 1; }
    :focus-visible { outline: var(--bx-focus-outline); outline-offset: var(--bx-focus-offset); box-shadow: var(--bx-focus-halo); }
    h3 { font: var(--bx-font-title); letter-spacing: var(--bx-tracking-ui); margin: 16px 0 8px; }
    h3:first-of-type { margin-top: 2px; }
    .muted { color: var(--bx-muted); }
    .hint { font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
    .mono { font-family: var(--bx-mono); letter-spacing: var(--bx-tracking-code); font-size: var(--bx-mono-size, 13px); }
    code { font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); }
    /* a tag: square, 20px, a 1px border */
    .pill { box-sizing: border-box; display: inline-flex; align-items: center; gap: 4px; height: 20px; padding: 0 6px;
      vertical-align: middle; border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius);
      font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); margin: 1px 2px; white-space: nowrap; }
    .pill.on { font-weight: 600; }   /* an org you administer: its key and name say so; an ink border is the active window's */
    .pill.bad { color: var(--bx-danger); border-color: var(--bx-danger); }
    /* (a refusal's tag carries its reason, a sentence: it wraps inside its box rather than run out of the row) */
    .pill.bad { white-space: normal; height: auto; min-height: 20px; }
    .pill.warn { color: var(--bx-warn); border-color: var(--bx-warn); }
    .card { border: 1px solid var(--bx-border); border-radius: var(--bx-radius);
      padding: 8px 12px; margin: 8px 0; background: var(--bx-panel); }
    .card.ok { border-color: var(--bx-ok); background: var(--bx-ok-bg); }
    .card.sel { border-color: var(--bx-border-strong); }
    table { border-collapse: collapse; width: 100%; font-variant-numeric: tabular-nums; }
    th { text-align: left; font: var(--bx-font-micro); letter-spacing: var(--bx-tracking-micro); text-transform: uppercase;
      color: var(--bx-muted); padding: 4px 8px; border-bottom: 2px solid var(--bx-text); }
    td { box-sizing: border-box; height: var(--bx-row); padding: 3px 8px; border-top: 1px solid var(--bx-border); }
    button { box-sizing: border-box; min-height: var(--bx-control-h); display: inline-flex; align-items: center; gap: 6px;
      border: 1px solid var(--bx-border-strong); background: var(--bx-panel); color: var(--bx-text);
      border-radius: var(--bx-radius); padding: 4px 11px; font-weight: 600; cursor: pointer; vertical-align: middle; }
    button:hover { background: var(--bx-hover); }
    button:disabled { opacity: .5; cursor: default; }
    button.go { background: var(--bx-accent); border-color: var(--bx-accent); color: var(--bx-accent-ink); }
    button.go:hover { background: var(--bx-accent-hover); border-color: var(--bx-accent-hover); }
    button.rm { color: var(--bx-danger); border-color: var(--bx-danger); }
    /* a table row's actions (but its primary) are quiet: text only, the accent on hover */
    td button:not(.go) { min-height: 20px; padding: 0 4px; background: transparent; border-color: transparent; }
    td button:not(.go):hover { background: transparent; color: var(--bx-accent); }
    button.icon { padding: 0; min-width: var(--bx-control-h); justify-content: center; }
    select, input { box-sizing: border-box; min-height: var(--bx-control-h); padding: 4px 8px;
      border: 1px solid var(--bx-border-strong); border-radius: var(--bx-radius);
      background: var(--bx-panel); color: var(--bx-text); }
    select:not([multiple], [size]) { padding-top: 0; padding-bottom: 0; }   /* as tall as the input beside it */
    input[type=checkbox], input[type=radio] { min-height: 0; padding: 0; }
    .err, .note { display: flex; gap: 6px; align-items: baseline; margin: 8px 0; }
    .err { color: var(--bx-danger); }
    .note { color: var(--bx-ok); }
    .warn-line { color: var(--bx-warn); }
    .row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
    /* (a select as wide as its longest option fits the row: its words show whole when it opens) */
    .row select { min-width: 0; max-width: 100%; padding-right: 24px; }   /* (its own words stop before its arrow) */
  `];

  connectedCallback() {
    super.connectedCallback();
    this._load();
    // Live refresh: org mutations publish `users`, approvals AND newly
    // surfaced requests publish `grants` — debounce bursts into one reload.
    this._offEvents = window.xbin?.events.on((e) => {
      if (e.type !== 'users' && e.type !== 'grants') return;
      clearTimeout(this._reloadT);
      this._reloadT = setTimeout(() => this._load(), 300);
    });
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    this._offEvents?.();
    clearTimeout(this._reloadT);
  }

  async _setLifecycle(tile, state) {
    await this._do(() => api('/lifecycle', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ component: tile, state }),
    }));
    this._load();
  }

  async _load() {
    try {
      this._who = await api('/whoami');
      this._err = '';
    } catch (e) { this._err = String(e.message ?? e); return; }
    // Admin-plane extras degrade independently (403 → absent section);
    // grants/bindings return a scoped view for EVERY signed-in user now
    // (approver rows for org admins, "mine" rows for requesters, D33).
    this._orgs = (await api('/orgs').catch(() => ({ orgs: [] }))).orgs ?? [];
    this._grants = await api('/grants').catch(() => null);
    this._binds = await api('/bindings').catch(() => null);
    this._reqs = (await api('/access-requests').catch(() => ({ requests: [] }))).requests ?? [];
    const shared = await api('/screens').catch(() => ({ org: [], folders: {} }));
    this._screens = shared.org ?? [];
    this._folders = shared.folders ?? {}; // shared sidebar folder sets per scope (D55)
    // Lifecycle states for the org-tiles list (hidden badges/toggle, D42).
    const comps = await api('/components').catch(() => []);
    this._compState = Object.fromEntries((comps ?? []).map((c) => [c.path, c.state || 'enabled']));
    if (this._adminOrgIds().length || this._who?.admin) {
      this._dir = (await api('/users-directory').catch(() => ({ users: [] }))).users ?? [];
      await this._loadAdminDepth();
    }
  }

  // Org-admin depth (D31/D33 legibility): the ceilings this org's approvals
  // can trip on, and the exact per-user entries sitting on its tiles — the
  // clamp/exclude picture that otherwise only doctor sees.
  async _loadAdminDepth() {
    const rank = { read: 1, write: 2, terminal: 3 };
    const pol = {}; const ov = [];
    for (const o of this._orgs ?? []) {
      pol[o.id] = (await api('/orgs/' + encodeURIComponent(o.id) + '/policy').catch(() => ({ policy: [] }))).policy ?? [];
      const lvl = {};
      for (const m of o.members ?? []) if (!m.suspended) lvl[m.id] = m.admin ? 'terminal' : m.level;
      for (const t of o.ownedTiles ?? []) {
        const a = await api('/access?tile=' + encodeURIComponent(t)).catch(() => null);
        for (const e of a?.entries ?? []) {
          if (e.kind !== 'user' || e.source !== 'exact') continue;
          ov.push({ org: o.id, tile: t, user: e.id, level: e.level,
            excluded: e.level === 'none',
            clamps: e.level !== 'none' && (rank[lvl[e.id]] ?? 0) > (rank[e.level] ?? 0) });
        }
      }
    }
    this._policies = pol; this._overrides = ov;
  }

  _adminOrgIds() {
    return (this._who?.orgs ?? []).filter((o) => o.admin).map((o) => o.id);
  }

  async _do(fn, okNote) {
    try {
      await fn();
      this._err = ''; this._note = okNote ?? '';
      setTimeout(() => { this._note = ''; }, 2500);
    } catch (e) { this._err = String(e.message ?? e); this._note = ''; }
    await this._load();
    if (this._acl) this._openAcl(this._acl.tile); // keep the open editor fresh
  }

  // ---- per-tile ACL editor (owner right, D24) ----
  async _openAcl(tile) {
    try { this._acl = await api('/access?tile=' + encodeURIComponent(tile)); this._err = ''; }
    catch (e) { this._err = String(e.message ?? e); }
  }

  _aclEditor() {
    const a = this._acl;
    if (!a) return nothing;
    const myOrgs = (this._who?.orgs ?? []).map((o) => o.id);
    return html`<div class="card">
      <div class="row"><b class="mono">${a.tile}</b>
        <span class="pill">owner: ${a.owner || 'workspace'}</span>
        <span style="flex:1"></span>
        <button title="transfer ownership" @click=${() => this._transfer(a.tile)}>Transfer…</button>
        <button @click=${() => { this._acl = null; }}>Close</button></div>
      <table>
        ${(a.entries ?? []).length ? html`<tr><th>kind</th><th>who</th><th>level</th><th>source</th><th></th></tr>` : nothing}
        ${(a.entries ?? []).map((e) => html`<tr>
          <td>${e.kind}</td><td class="mono">${e.id}</td>
          <td>${e.source === 'exact' ? html`<select @change=${(ev) =>
              this._do(() => api('/access', jbody({ tile: a.tile, kind: e.kind, id: e.id, level: ev.target.value }, 'PUT')), 'updated')}>
              ${(e.kind === 'user' ? ['read', 'write', 'terminal', 'none'] : ['read', 'write', 'terminal'])
                .map((l) => html`<option value=${l} ?selected=${e.level === l}>${l === 'none' ? 'None (exclude)' : l}</option>`)}
            </select>` : e.level}</td>
          <td class="muted">${e.source}</td>
          <td>${e.source === 'exact' ? html`<button class="rm" @click=${() =>
              this._do(() => api('/access', jbody({ tile: a.tile, kind: e.kind, id: e.id, level: '' }, 'PUT')), 'removed')} aria-label="remove" title="remove"><bx-icon name="xmark"></bx-icon></button>` : nothing}</td>
        </tr>`)}
      </table>
      <div class="row" style="margin-top:6px">
        <select id="acl-kind">
          <option value="user">User</option>
          <option value="org">Org</option>
        </select>
        <input id="acl-id" size="14" placeholder="who" list="acl-people">
        <datalist id="acl-people">
          ${(this._dir ?? []).map((u) => html`<option value=${u.id}></option>`)}
          ${myOrgs.map((o) => html`<option value=${o}></option>`)}
        </datalist>
        <select id="acl-level">${['read', 'write', 'terminal', 'none'].map((l) => html`<option value=${l}>${l === 'none' ? 'None (exclude)' : l}</option>`)}</select>
        <button class="go" @click=${() => {
          const g = (id) => this.renderRoot.getElementById(id).value;
          if (!g('acl-id')) return;
          this._do(() => api('/access', jbody({
            tile: a.tile, kind: g('acl-kind'), id: g('acl-id'), level: g('acl-level') }, 'PUT')), 'shared');
        }}>Share</button>
        <span class="muted hint">read = see it, write = use/edit, terminal = shell on it;
          an exact user entry is authoritative (none = exclude, D31)</span>
      </div>
    </div>`;
  }

  // Transfer runs preview-first (D39, docs/auth.md §Ownership): pick a target →
  // the impact report (your access after, bindings that will be UNBOUND,
  // grants going inert) renders in the confirm → transfer. The static
  // consequence line stays as the fallback when preview isn't available.
  _transfer(tile) { this._xfer = { tile, to: '', rep: null, perr: null }; }

  _xferReport(rep) {
    if (!rep) return nothing;
    const lv = rep.callerLevel;
    return html`<div class="hint" style="margin-top:5px">
      ${lv && lv.before !== lv.after ? html`<div>your access will drop: <b>${lv.before || 'none'}</b> → <b>${lv.after || 'none'}</b></div>` : nothing}
      ${(rep.deadBindings ?? []).map((b) => html`<div class="err" style="margin:2px 0"><bx-icon name="error"></bx-icon>
        binding <span class="mono">${b.slot}</span> will be <b>UNBOUND</b>: ${b.reason}</div>`)}
      ${(rep.deadGrants ?? []).map((g) => html`<div class="err" style="margin:2px 0"><bx-icon name="error"></bx-icon>
        grant <span class="mono">${g.target}:${g.role}</span> becomes inert: ${g.reason}</div>`)}
      ${(rep.planeChanges ?? []).map((s) => html`<div class="muted">${s}</div>`)}
    </div>`;
  }

  _transferCard() {
    const x = this._xfer;
    if (!x) return nothing;
    // Suggest only orgs the D39 receive rule accepts: Create or admin.
    const myOrgs = (this._who?.orgs ?? []).filter((o) => o.create || o.admin).map((o) => o.id);
    const to = x.to.trim() === 'workspace' ? '' : x.to.trim();
    return html`<div class="card sel">
      <div class="row"><b>Transfer</b> <span class="mono">${x.tile}</span></div>
      <div class="row" style="margin:6px 0">
        <input size="18" placeholder="user:&lt;id&gt;, org:&lt;id&gt;, workspace" .value=${x.to}
          list="xfer-targets" @input=${(e) => { this._xfer = { ...x, to: e.target.value, rep: null, perr: null }; }}>
        <datalist id="xfer-targets">
          ${myOrgs.map((o) => html`<option value=${'org:' + o}></option>`)}
          <option value="workspace"></option>
        </datalist>
        ${!x.rep ? html`<button class="go" ?disabled=${!x.to.trim()} @click=${async () => {
          try {
            const rep = await api(`/owner/preview?tile=${encodeURIComponent(x.tile)}&to=${encodeURIComponent(to)}`);
            if (rep.allowed === false) { this._xfer = { ...x, rep: null, perr: rep.error || 'not allowed' }; return; }
            this._xfer = { ...x, rep, perr: null };
          } catch (e) { this._xfer = { ...x, rep: null, perr: String(e.message ?? e) }; }
        }}>Preview…</button>` : html`<button class="go" @click=${() => {
          this._xfer = null;
          this._do(() => api('/owner', jbody({ tile: x.tile, to }, 'POST')), 'transferred');
        }}>Confirm transfer</button>`}
        <button @click=${() => { this._xfer = null; }}>Cancel</button>
      </div>
      ${x.perr ? html`<div class="err"><bx-icon name="error"></bx-icon><span>${x.perr}</span></div>` : nothing}
      ${this._xferReport(x.rep)}
      <p class="muted hint" style="margin:2px 0 0">
        Transferring to an org gives <b>every admin of that org</b> full control
        of the tile — terminal, lifecycle, sharing. Secrets stay backend-only:
        vault values are never readable from terminals (D30).
      </p>
    </div>`;
  }

  // ---- org admin: member management ----
  _memberEditor(o) {
    const save = (members, note) => this._do(() =>
      api('/orgs/' + encodeURIComponent(o.id), jbody({ members }, 'PATCH')), note);
    const memberIds = new Set((o.members ?? []).map((m) => m.id));
    const addable = (this._dir ?? []).filter((u) => !memberIds.has(u.id));
    return html`
      <table>
        <tr><th>member</th><th>preset</th><th>level</th><th>create</th><th>admin</th><th>suspended</th><th></th></tr>
        ${(o.members ?? []).map((m) => html`<tr style=${m.suspended ? 'opacity:.55' : ''}>
          <td class="mono">${m.id}${m.suspended ? html` <span class="pill">suspended</span>` : nothing}</td>
          <td><select title="apply a role preset (sets the three knobs at once)"
            @change=${(e) => { const p = e.target.value; e.target.value = ''; if (!p) return;
              const knobs = p === 'admin' ? { level: 'terminal', create: true, admin: true }
                : p === 'developer' ? { level: 'terminal', create: true, admin: false }
                : { level: 'read', create: false, admin: false };
              save((o.members ?? []).map((x) => x.id === m.id ? { ...x, ...knobs } : x), p + ' preset applied'); }}>
            <option value="">Preset…</option>
            <option value="admin">Admin</option>
            <option value="developer">Developer</option>
            <option value="viewer">Viewer</option>
          </select></td>
          <td><select @change=${(e) => save((o.members ?? []).map((x) => x.id === m.id ? { ...x, level: e.target.value } : x), 'updated')}>
            ${['read', 'write', 'terminal'].map((l) => html`<option ?selected=${m.level === l}>${l}</option>`)}
          </select></td>
          <td><input type="checkbox" .checked=${!!m.create} title="may create org-owned tiles"
            @change=${(e) => save((o.members ?? []).map((x) => x.id === m.id ? { ...x, create: e.target.checked } : x), 'updated')}></td>
          <td><input type="checkbox" .checked=${!!m.admin} title="org management + allowance approvals"
            @change=${(e) => save((o.members ?? []).map((x) => x.id === m.id ? { ...x, admin: e.target.checked } : x), 'updated')}></td>
          <td><input type="checkbox" .checked=${!!m.suspended}
            title="pause this membership — it confers nothing while suspended, but keeps its knobs for reinstatement (D34)"
            @change=${(e) => save((o.members ?? []).map((x) => x.id === m.id ? { ...x, suspended: e.target.checked } : x),
              e.target.checked ? 'suspended' : 'reinstated')}></td>
          <td style="white-space:nowrap">
            <button title="mint a single-use password-reset link (D38; refuses for admin accounts)"
              @click=${() => this._resetByLink(m.id)}>Reset link</button>
            <button class="rm" @click=${() => save((o.members ?? []).filter((x) => x.id !== m.id), 'removed')}>Remove</button></td>
        </tr>`)}
      </table>
      <div class="row" style="margin-top:5px">
        <select id="add-${o.id}">
          <option value="">Add member…</option>
          ${addable.map((u) => html`<option value=${u.id}>${u.id}${u.name && u.name !== u.id ? ` — ${u.name}` : ''}</option>`)}
        </select>
        <button class="go" @click=${(e) => {
          const sel = e.target.previousElementSibling;
          if (!sel.value) return;
          save([...(o.members ?? []), { id: sel.value, level: 'terminal', create: true }], 'added');
        }}>Add as developer</button>
        <span class="muted hint">New people are invited by a workspace admin.</span>
      </div>`;
  }

  async _resetByLink(id) {
    try {
      const d = await api('/users/' + encodeURIComponent(id) + '/invite', { method: 'POST' });
      this._invite = { id, link: d.inviteLink || location.origin + d.inviteUrl };
      this._err = '';
    } catch (e) { this._err = String(e.message ?? e); }
  }

  _inviteBox() {
    const inv = this._invite;
    if (!inv) return nothing;
    return html`<div class="card ok">
      <div class="row"><b>Reset link for ${inv.id}</b>
        <input class="mono" size="42" readonly .value=${inv.link} @focus=${(e) => e.target.select()}>
        <button @click=${() => navigator.clipboard?.writeText(inv.link)}>Copy</button>
        <span class="muted hint">single-use, expires in 72h; their current password
          works until they redeem it</span>
        <button class="icon" aria-label="dismiss" title="dismiss" @click=${() => { this._invite = null; }}><bx-icon name="xmark"></bx-icon></button></div>
    </div>`;
  }

  // Ceilings (read-only): the policy rows this org's approvals still run
  // under — visible so a refused approval isn't a mystery (D20/D33).
  _ceilingsView(o) {
    const rows = this._policies?.[o.id] ?? [];
    if (!rows.length) return nothing;
    return html`<div class="card">
      <b>Ceilings</b>
      <span class="muted hint">(set by a workspace admin — approvals can't cross these)</span>
      ${rows.map((r) => html`<div class="row" style="margin:2px 0">
        <span class="pill mono">${r.tiles}</span>
        ${(r.deny ?? []).map((d) => html`<span class="pill bad"><bx-icon name="error"></bx-icon>deny ${d}</span>`)}
        ${(r.mayCall ?? []).length ? html`<span class="muted hint">may call only:
          ${r.mayCall.map((m) => html`<span class="pill mono">${m}</span>`)}</span>` : nothing}
      </div>`)}
    </div>`;
  }

  // Exact-entry overrides on org tiles: authoritative rows (D31) that clamp
  // or exclude — the "why is sam still read-only" answer, in prose.
  _overridesView(o) {
    const rows = (this._overrides ?? []).filter((x) => x.org === o.id);
    if (!rows.length) return nothing;
    return html`<div class="card">
      <b>Per-user overrides on org tiles</b>
      ${rows.map((x) => html`<div class="row" style="margin:2px 0">
        <span class="mono">${x.user}</span> on <span class="mono">${x.tile}</span>
        <span class="pill">${x.level}</span>
        ${x.excluded ? html`<span class="pill bad" title="an exact none entry — deliberate exclusion (D31)"><bx-icon name="error"></bx-icon>excluded</span>` : nothing}
        ${x.clamps ? html`<span class="pill warn"
          title="this exact entry is BELOW the member's org level and overrides it (D31) — remove it in the tile's sharing editor to follow the org">clamps org level</span>` : nothing}
      </div>`)}
    </div>`;
  }

  // Org screens (D37/D55): shared layouts for every member; the edit knob
  // picks who may rearrange. Created from the shell ("share this screen to
  // org…"), edited there through explicit "Save and update for everyone".
  // Knob/rename here are meta-only writes: they never touch the tiles or the
  // revision, so they can't clobber a member's draft.
  _screensView(o) {
    const rows = (this._screens ?? []).filter((x) => x.org === o.id);
    const fs = this._folders?.['org:' + o.id];
    if (!rows.length && !(fs?.folders ?? []).length) return nothing;
    const ago = (iso) => {
      if (!iso) return '';
      const s = (Date.now() - Date.parse(iso)) / 1000;
      return s < 60 ? 'just now' : s < 3600 ? `${Math.floor(s / 60)} min ago` : s < 86400 ? `${Math.floor(s / 3600)} h ago` : `${Math.floor(s / 86400)} d ago`;
    };
    const rename = (x) => {
      const name = prompt('Org screen name:', x.name);
      if (name == null || !name.trim() || name.trim() === x.name) return;
      this._do(() => api('/screens/org', jbody({ id: x.id, org: x.org, name: name.trim() }, 'PUT')), 'renamed');
    };
    return html`<div class="card">
      <b>Org screens</b>
      ${rows.map((x) => html`<div class="row" style="margin:2px 0; flex-wrap:wrap">
        <span class="mono">${x.name}</span>
        <button class="icon" title="rename (members see the new name at once)" aria-label="rename" @click=${() => rename(x)}><bx-icon name="pencil"></bx-icon></button>
        <span class="muted hint">editable by</span>
        <select @change=${(e) => this._do(() => api('/screens/org',
            jbody({ id: x.id, org: x.org, edit: e.target.value }, 'PUT')), 'updated')}>
          ${['admins', 'write', 'members'].map((v) => html`<option value=${v} ?selected=${x.edit === v}>${v === 'write' ? 'Write-level members' : v === 'members' ? 'All members' : 'Org admins'}</option>`)}
        </select>
        <span class="muted hint" title=${x.updatedAt ?? ''}>rev ${x.rev ?? 1}</span>
        ${x.updatedBy ? html`<span class="muted hint" title=${x.updatedAt ?? ''}>saved by ${x.updatedBy} ${ago(x.updatedAt)}</span>` : nothing}
        <span style="flex:1"></span>
        <button class="rm" @click=${() => this._do(() =>
          api('/screens/org', jbody({ id: x.id, org: x.org }, 'DELETE')), 'deleted')}>Delete</button>
      </div>`)}
      ${!rows.length ? html`<p class="muted hint" style="margin:2px 0">no org screens — share one from the shell's settings menu ("share screen to org")</p>` : nothing}
      <p class="muted hint" style="margin:6px 0 0">
        shared sidebar folders: ${(fs?.folders ?? []).length}${fs?.rev ? ` (rev ${fs.rev}, saved by ${fs.updatedBy} ${ago(fs.updatedAt)})` : ''}
        — curated in the shell sidebar (the org section's edit control); members see them read-only.</p>
    </div>`;
  }

  // askWho: "org:data admins or workspace admin" from the server's hints (D33):
  // any one of them can approve.
  _askWho(p) {
    return (p.approvers ?? []).map((a) =>
      a === 'workspace-admin' ? 'workspace admin' : `${a} admins`).join(' or ') || 'a workspace admin';
  }

  // ---- pending approvals (D26/D33) + my waiting requests ----
  _approvalsView() {
    const all = this._grants?.pending ?? [];
    const pending = all.filter((p) => p.approvable);
    const mine = all.filter((p) => !p.approvable && p.direction === 'mine');
    const held = all.filter((p) => !p.approvable && p.direction !== 'mine');
    if (!pending.length && !mine.length && !held.length) return nothing;
    const dir = (p) => p.direction ? html`<span class="pill" title="your relation: consumer = your org's tile asking; provider = targeting your org's property">${p.direction}</span>` : nothing;
    return html`
      <h3>Pending approvals</h3>
      ${pending.length ? html`<div class="card">
        ${pending.map((p) => html`<div class="row" style="margin:3px 0">
          <span class="mono">${grantArrow(p)}</span>
          ${capInfo(p.target) ? html`<span class="muted hint">${capInfo(p.target).label}</span>` : nothing}
          <span class="pill">${p.role}</span> ${dir(p)}
          <span style="flex:1"></span>
          <button class="go" @click=${() => this._do(() =>
            api('/grants', jbody({ from: p.from, target: p.target, role: p.role }, 'POST')), 'approved')}>Approve</button>
        </div>
        ${p.warning ? html`<div class="warn-line hint" style="margin:0 0 4px"
          data-grant-warning=${p.from + ' ' + p.target}><bx-icon name="warning"></bx-icon> ${p.warning}</div>` : nothing}`)}
      </div>` : nothing}
      ${mine.length ? html`<div class="card">
        ${mine.map((p) => html`<div class="row" style="margin:3px 0">
          <span class="mono">${grantArrow(p)}</span>
          <span class="pill">${p.role}</span>
          <span class="muted hint">waiting for: ${this._askWho(p)}</span>
        </div>`)}
        <p class="muted hint" style="margin:2px 0 0">Your tiles' requests — ask the named admins to approve.</p>
      </div>` : nothing}
      ${held.length ? html`<p class="muted hint">
        ${held.length} more pending request(s) can't be approved here —
        ${[...new Set(held.map((p) => this._askWho(p)))].join('; ')}.</p>` : nothing}`;
  }

  // ---- wiring & ingress (D26/D41): the org admin's bindings surface ----
  // Pending slots for org tiles get the picker — and, for EXPOSED endpoints,
  // the route editor the bind call requires (http: host or zone; stream: an
  // optional listen). A published endpoint takes more routes (D79: another
  // hostname or host port — an "add" row). Existing bindings unbind here too,
  // one route at a time (always allowed for org admins).
  _wiringView() {
    // Only slots this org admin may wire (their orgs' tiles — the server's
    // approvable flag); a personal tile in their view is not theirs to bind.
    // (/bindings.exposes is absent on an older xbind: no add rows then.)
    const addRows = (this._binds?.exposes ?? []).filter((x) => x.approvable !== false && (x.routes ?? []).length)
      .map((x) => ({ ...x, expose: true, add: true }));
    const bindPending = [...(this._binds?.pending ?? []).filter((p) => p.approvable !== false), ...addRows];
    const orgTiles = new Set((this._orgs ?? []).flatMap((o) => o.ownedTiles ?? []));
    const bound = [];
    for (const [comp, slots] of Object.entries(this._binds?.bindings ?? {})) {
      if (!orgTiles.has(comp)) continue;
      for (const [slot, refs] of Object.entries(slots ?? {})) {
        for (const ref of [].concat(refs ?? [])) {
          const o = (ref && typeof ref === 'object') ? ref : { ref };
          const route = o.host ?? o.zone ?? o.listen ?? '';
          bound.push({ comp, slot, ref: o.ref ?? '', route, o });
        }
      }
    }
    if (!bindPending.length && !bound.length) return nothing;
    const routeId = (p, f) => `bp-${p.component}-${p.slot}-${f}`;
    const orgOf = (comp) => (this._orgs ?? []).find((o) => (o.ownedTiles ?? []).includes(comp)) ?? null;
    const inertOf = (comp, slot) => this._binds?.inert?.[comp]?.[slot];
    const ck = (p) => `${p.component}\0${p.slot}`;
    // A net slot with a server `default` (org, D54) is already satisfied: the
    // picker preselects it and says so; binding is still offered for the
    // covered alternatives (and `custom…` for lan:/internet: forms).
    const optLabel = (p, op) => (p.default && op.id === p.default ? `default: ${op.label}` : op.label);
    return html`
      <h3>Wiring &amp; ingress</h3>
      ${bindPending.length ? html`<div class="card">
        ${bindPending.map((p) => html`<div class="row" style="margin:3px 0; flex-wrap:wrap">
          <span class="mono">${p.component}</span> <span class="pill">${p.slot}</span>
          <span class="muted">${p.add ? `another ${p.kind === 'http' ? 'hostname' : 'host port'}` : p.expose ? `publish ${p.kind}` : p.service ? `${p.kind}:${p.service}` : p.kind}</span>
          ${(p.options ?? []).length ? html`
            <select id="bp-${p.component}-${p.slot}" @change=${(e) => {
              if (e.target.value === '__custom') this._netCustom = ck(p);
              else if (this._netCustom === ck(p)) this._netCustom = null;
            }}>
              ${p.options.map((op) => html`<option value=${op.id} title=${op.blocked ? 'refused by your org\'s network sets' : (op.desc ?? '')} ?selected=${op.id === p.default} ?disabled=${!!op.blocked}>${optLabel(p, op)}</option>`)}
              ${p.kind === 'net' && !p.expose ? html`<option value="__custom">Custom…</option>` : nothing}
            </select>
            ${this._netCustom === ck(p) ? html`
              <input id=${routeId(p, 'custom')} size="26" placeholder="lan:10.0.0.0/8 or internet:api.example.com:443"
                title="filtered egress: lan:<ip|cidr>[:port] or internet:<host|ip|cidr>[:port][,…] — must sit inside your org's network sets">` : nothing}
            ${p.expose && p.kind === 'http' ? html`
              <select id=${routeId(p, 'mode')} title="exact hostname, or a delegated wildcard zone">
                <option value="host">Host</option><option value="zone">Zone</option>
              </select>
              <input id=${routeId(p, 'val')} size="22" placeholder="app.example.com or *.zone…">` : nothing}
            ${p.expose && p.kind !== 'http' ? html`
              <input id=${routeId(p, 'listen')} size="10" placeholder=":8443 (opt)">` : nothing}
            <button class="go" @click=${() => {
              const get = (f) => this.renderRoot.getElementById(routeId(p, f))?.value?.trim() ?? '';
              const sel = this.renderRoot.getElementById(`bp-${p.component}-${p.slot}`);
              const body = { component: p.component, slot: p.slot, provider: sel.value, add: !!p.add };
              if (sel.value === '__custom') {
                body.provider = get('custom');
                if (!body.provider) { this._err = 'type a lan:<cidr> or internet:<host|cidr>[:port] ref'; return; }
              }
              if (p.expose && p.kind === 'http') {
                const v = get('val');
                if (!v) { this._err = 'an http publish needs a hostname (host) or wildcard zone'; return; }
                if (get('mode') === 'zone') body.zone = v; else body.host = v;
              } else if (p.expose && get('listen')) {
                body.listen = get('listen');
              }
              this._do(() => api('/bindings', jbody(body, 'POST')), p.add ? 'route added' : p.expose ? 'published' : 'bound');
            }}>${p.add ? 'Add' : p.expose ? 'Publish' : 'Bind'}</button>` : html`<span class="muted">no provider available</span>`}
        </div>`)}
      </div>` : nothing}
      ${bound.length ? html`<div class="card">
        <b>Active bindings on org tiles</b>
        ${bound.map((b) => html`<div class="row" style="margin:2px 0">
          <span class="mono">${b.comp}</span> <span class="pill">${b.slot}</span>
          <span class="muted">→ ${b.ref === 'org'
            ? html`<span title=${(orgOf(b.comp)?.resolvedNet ?? []).map(ruleLabel).join('\n')}>${glyph(SCOPE_ICON.org)} ${orgNetLabel(orgOf(b.comp))}</span>`
            : b.ref === 'none' ? html`${glyph(SCOPE_ICON.none)} none — explicitly offline`
            : String(b.ref).startsWith('set:') ? html`${glyph(scopeIcon(b.ref))} ${scopeLabel(b.ref)} (bound by a workspace admin)` : b.ref}${b.route ? ` (${b.route})` : ''}</span>
          ${inertOf(b.comp, b.slot) ? html`<span class="pill bad" title=${inertOf(b.comp, b.slot)}><bx-icon name="error"></bx-icon>inert — ${inertOf(b.comp, b.slot)}</span>` : nothing}
          <span style="flex:1"></span>
          <button class="rm" title=${b.route ? 'remove this route — the endpoint\'s others stay' : 'unbind'} @click=${() => this._do(() =>
            api('/bindings', jbody({ component: b.comp, slot: b.slot, provider: b.ref,
              ...(b.o.host ? { host: b.o.host } : {}), ...(b.o.zone ? { zone: b.o.zone } : {}), ...(b.o.listen ? { listen: b.o.listen } : {}) }, 'DELETE')),
            b.route ? 'route removed' : 'unbound')}>${b.route ? 'Remove' : 'Unbind'}</button>
        </div>`)}
      </div>` : nothing}
      <p class="muted hint" style="margin:2px 0 0">
        Publishing through your org's own terminator needs no allowance (D41);
        host ports and the builtin listener do. Net bindings inside your org's
        network sets need no allowance either; an uncovered ref is refused (or, if a
        set is later narrowed, goes inert) until a workspace admin widens the set (D54).
        Binding one named set (<span class="mono">set:&lt;name&gt;</span>) is a workspace admin's
        act; in a terminal's scope menu you may pick any set attached to your org (D65).</p>`;
  }

  // Read-only network line for an org you administer (D54): the sets are a
  // workspace-admin call; this shows what they mean for the org's tiles.
  _orgNetLine(o) {
    const sets = o.netSets ?? [];
    const rules = (o.resolvedNet ?? []).filter((r) => r !== 'host');
    if (!sets.length) {
      return html`<p class="muted hint">no network sets — this org's tiles get egress
        only when a workspace admin binds their <span class="mono">net</span> slot; terminals on them
        follow term-net.</p>`;
    }
    // what the org's tiles reach: the rules' tags, then host networking's
    // (the sentence's period follows the last tag)
    const reach = [...rules.map((r) => html`<span class="pill mono" title=${r}>${ruleLabel(r)}</span>`),
      ...(o.netHost ? [html` <span class="pill warn" title="org-bound tiles and terminals share the host's network stack — no relay, no filtering, no metering"><bx-icon name="warning"></bx-icon>host networking</span>`] : [])];
    return html`<p class="muted hint">
      network: <b>${sets.join(' + ')}</b> <span class="muted">(set by a workspace admin)</span> —
      org tiles reach ${reach.length ? reach : html`<span>nothing (the sets carry no rules)</span>`}.
      Org tiles bind <span class="mono">net=org</span> by default; terminals on them get this reach.</p>`;
  }

  // ---- human access requests (D36) ----
  _requestsView() {
    const all = this._reqs ?? [];
    const manage = all.filter((q) => q.manage);
    const mine = all.filter((q) => q.mine && !q.manage);
    if (!manage.length && !mine.length) return nothing;
    return html`
      <h3>Access requests</h3>
      ${manage.length ? html`<div class="card">
        ${manage.map((q) => html`<div class="row" style="margin:3px 0">
          <span class="mono">${q.user}</span> wants
          <select id="rq-${q.user}-${q.tile}">
            ${['read', 'write', 'terminal'].map((l) => html`<option value=${l} ?selected=${q.level === l}>${l}</option>`)}
          </select>
          on <span class="mono">${q.tile}</span>
          ${q.note ? html`<span class="muted hint">— ${q.note}</span>` : nothing}
          <span style="flex:1"></span>
          <button class="go" @click=${() => {
            const sel = this.renderRoot.getElementById(`rq-${q.user}-${q.tile}`);
            this._do(() => api('/access-requests/approve',
              jbody({ user: q.user, tile: q.tile, level: sel?.value || q.level }, 'POST')), 'granted');
          }}>Approve</button>
          <button class="rm" @click=${() => this._do(() =>
            api('/access-requests', jbody({ user: q.user, tile: q.tile }, 'DELETE')), 'dismissed')}>Dismiss</button>
        </div>`)}
        <p class="muted hint" style="margin:2px 0 0">
          Approving writes an exact entry at the chosen level (authoritative, D31).</p>
      </div>` : nothing}
      ${mine.length ? html`<div class="card">
        ${mine.map((q) => html`<div class="row" style="margin:3px 0">
          <span class="muted hint">your request:</span>
          <span class="pill">${q.level}</span> on <span class="mono">${q.tile}</span>
          <span class="muted hint">— pending with the tile's owner/org admins</span>
          <span style="flex:1"></span>
          <button @click=${() => this._do(() =>
            api('/access-requests', jbody({ tile: q.tile }, 'DELETE')), 'withdrawn')}>Withdraw</button>
        </div>`)}
      </div>` : nothing}`;
  }

  // ---- provider view (D33): who consumes YOUR tiles ----
  _consumersView() {
    const rows = (this._grants?.grants ?? []).filter((g) =>
      g.direction === 'provider' || g.direction === 'both');
    // Binding rows wired INTO my orgs' provider tiles: the server includes
    // them in the scoped view; pick the ones whose refs point at my tiles.
    const myTiles = new Set([
      ...(this._who?.owned ?? []),
      ...(this._orgs ?? []).flatMap((o) => o.ownedTiles ?? []),
    ]);
    const refName = (v) => (typeof v === 'string' ? v : v?.ref ?? '').split('#')[0];
    const boundIn = [];
    for (const [comp, slots] of Object.entries(this._binds?.bindings ?? {})) {
      if (myTiles.has(comp)) continue;
      for (const [slot, b] of Object.entries(slots ?? {})) {
        for (const ref of [].concat(b ?? [])) {
          const prov = refName(ref);
          const route = typeof ref === 'object' ? (ref?.host ?? ref?.zone ?? ref?.listen ?? '') : '';
          if (myTiles.has(prov)) boundIn.push({ comp, slot, prov, route });
        }
      }
    }
    if (!rows.length && !boundIn.length) return nothing;
    return html`
      <h3>Consumers of your tiles</h3>
      <p class="muted hint">Other tiles granted access to your
        org's tiles — you can approve requests targeting your tiles and
        withdraw access (D33).</p>
      ${rows.length ? html`<div class="card">
        ${rows.map((g) => html`<div class="row" style="margin:3px 0">
          <span class="mono">${grantArrow(g)}</span>
          <span class="pill">${g.role}</span>
          ${g.approvedBy ? html`<span class="muted hint">approved by ${g.approvedBy}</span>` : nothing}
          <span style="flex:1"></span>
          <button class="rm" @click=${() => this._do(() =>
            api('/grants', jbody({ from: g.from, target: g.target, role: g.role }, 'DELETE')), 'revoked')}>Revoke</button>
        </div>`)}
      </div>` : nothing}
      ${boundIn.length ? html`<div class="card">
        ${boundIn.map((b) => html`<div class="row" style="margin:3px 0">
          <span class="mono">${b.comp}</span> <span class="pill">${b.slot}</span>
          <span class="muted hint">bound to your <span class="mono">${b.prov}</span>${b.route ? html` for <span class="mono">${b.route}</span>` : nothing}</span>
        </div>`)}
      </div>` : nothing}`;
  }

  render() {
    const who = this._who;
    if (!who) return html`${this._err ? html`<div class="err"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : html`<p class="muted">loading…</p>`}`;
    if (who.kind !== 'user' && !who.admin) {
      return html`<p class="muted">Sign in as a workspace user to see your organisations.</p>`;
    }
    const myOrgs = who.orgs ?? [];
    const owned = who.owned ?? [];
    const adminOrgs = (this._orgs ?? []).filter((o) =>
      who.admin || myOrgs.some((m) => m.id === o.id && m.admin));
    return html`
      ${this._err ? html`<div class="err"><bx-icon name="error"></bx-icon><span>${this._err}</span></div>` : nothing}
      ${this._note ? html`<div class="note"><bx-icon name="ok"></bx-icon><span>${this._note}</span></div>` : nothing}

      <h3>My organisations</h3>
      ${myOrgs.length ? myOrgs.map((o) => o.suspended
        ? html`<span class="pill" style="opacity:.6" title="this membership is paused — it confers nothing until an org admin reinstates it (D34)">
            ${o.id} (membership suspended)</span>`
        : html`<span class="pill ${o.admin ? 'on' : ''}" title="level ${o.level}${o.create ? ', may create org tiles' : ''}${o.admin ? ', org admin' : ''}">
          ${o.admin ? html`<bx-icon name="key" label="org admin"></bx-icon>` : ''}<span>${o.id}</span><span class="muted">${o.level}${o.create ? ' +create' : ''}</span></span>`)
        : who.admin
          ? html`<p class="muted">No organisations exist yet — create them in the
              admin console (user management → organisations).</p>`
          : html`<p class="muted">You're in no organisation yet — an org admin or workspace admin adds you.</p>`}
      ${myOrgs.some((o) => o.create || o.admin) ? html`<p class="muted hint">
        Create org-owned tiles from the <b>Tile Manager</b> — pick the org in its <i>Owner</i> field.</p>` : nothing}

      ${owned.length ? html`
        <h3>My tiles</h3>
        <p class="muted hint">Tiles you own (D24) — sharing them is your call.</p>
        ${owned.map((t) => html`<div class="row" style="margin:2px 0">
          ${tileIcon(t)}<span class="mono">${t}</span>
          <button @click=${() => this._openAcl(t)}>Sharing…</button>
          <button @click=${() => this._transfer(t)}>Transfer…</button>
        </div>`)}` : nothing}

      ${this._approvalsView()}
      ${this._wiringView()}
      ${this._requestsView()}
      ${this._consumersView()}
      ${this._transferCard()}
      ${this._inviteBox()}

      ${adminOrgs.map((o) => html`
        <h3>Org ${o.id} <span class="muted" style="font-weight:400">${o.name !== o.id ? o.name : ''}</span></h3>
        ${(o.resolvedAllow ?? []).length ? html`<p class="muted hint">
          may self-approve: ${o.resolvedAllow.map((a) => html`<span class="pill mono">${a}</span>`)}
          <span class="muted">(set by a workspace admin)</span></p>`
          : html`<p class="muted hint">no allowances — grants/bindings for this
            org's tiles go through a workspace admin.</p>`}
        ${this._orgNetLine(o)}
        <div class="card">${this._memberEditor(o)}</div>
        ${this._ceilingsView(o)}
        ${agentsView(o, () => this._load())}
        ${this._overridesView(o)}
        ${this._screensView(o)}
        ${(o.ownedTiles ?? []).length ? html`<div class="card">
          <b>Org tiles</b>
          ${(() => {
            const hid = (t) => this._compState?.[t] === 'hidden';
            const hiddenN = o.ownedTiles.filter(hid).length;
            const shown = o.ownedTiles.filter((t) => this._showHidden || !hid(t));
            return html`
              ${hiddenN ? html`<label class="muted hint" style="display:inline-flex;gap:5px;align-items:center">
                <input type="checkbox" .checked=${!!this._showHidden}
                  @change=${(e) => { this._showHidden = e.target.checked; }}> Show hidden (${hiddenN})</label>` : nothing}
              ${shown.map((t) => html`<div class="row" style="margin:2px 0${hid(t) ? ';opacity:.55' : ''}">
                ${tileIcon(t)}<span class="mono">${t}</span>
                ${hid(t) ? html`<span class="pill">hidden</span>` : nothing}
                <button @click=${() => this._openAcl(t)}>Sharing…</button>
                <button @click=${() => this._transfer(t)}>Transfer…</button>
                ${hid(t)
                  ? html`<button title="re-enable and return to sidebars" @click=${() => this._setLifecycle(t, 'enabled')}>Unhide</button>`
                  : html`<button title="disable + remove from sidebars until unhidden (D42)" @click=${() => this._setLifecycle(t, 'hidden')}>Hide</button>`}
              </div>`)}`;
          })()}
        </div>` : nothing}`)}

      ${this._aclEditor()}

      ${!myOrgs.length && !owned.length && !adminOrgs.length && !who.admin ? html`
        <p class="muted" style="margin-top:10px">Nothing to manage yet. When you own tiles or join an
          organisation, this is where you'll share tiles, manage members, and approve requests.</p>` : nothing}
    `;
  }
}
customElements.define('bx-organisations', BxOrganisations);
