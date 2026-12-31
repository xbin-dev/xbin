// shared.js — helpers several admin tabs (and the router) render with:
// the tile-target and service datalists, the typed allow rows (permission
// sets and an org's extra entries), and the draft plumbing every editor
// uses. Pure functions over data the caller passes in — no element state.
import { html, nothing } from 'lit';
import { xbinApi as api, jbody } from '/vendor/bx-kit.js';
import { hasIcon } from '/vendor/bx-icons.js';
import { ALLOW_KINDS, ROLE_CAPS, KNOWN_CAPS, allowKind, fmtAllow, allowProblem, describeAllow } from '/vendor/bx-allow.js';
import { stateTitle } from './tabs/runtime-model.js';

// glyph(name): a view model's `icon` (a glyph name, D184 — the deploy, net
// rule and allow-kind modules carry one beside words without emoji) drawn
// before its words; nothing for no name, or for an older module's emoji.
export const glyph = (name) => (name && hasIcon(name) ? html`<bx-icon name=${name}></bx-icon>` : nothing);

// tileIcon(path): a tile named with its icon (D369, /docs/frontend-kit.md
// §A tile's icon), 16 px before its path. xbind's element, imported rather
// than required: an older xbind has none, and then nothing is drawn (base:
// an undefined bx-tile-icon is display: contents).
import('/vendor/bx-tile-icon.js').catch(() => {});
export const tileIcon = (path, size = 16) => html`<bx-tile-icon class="tic" tile=${path} size=${size}></bx-tile-icon>`;

// targetOptions(ov): every real component path (minus chrome), a pattern per
// top dir, and * — the row editors' <datalist> of tile targets.
export function targetOptions(ov) {
  const comps = (ov?.components ?? []).map((c) => c.path)
    .filter((p) => p !== 'root' && p !== 'shell');
  const pats = new Set(['*']);
  for (const p of comps) {
    const s = p.split('/');
    if (s.length > 1) pats.add(`${s[0]}/*`);
  }
  return [...comps.sort(), ...[...pats].sort()];
}
export const targetDatalist = (opts) => html`<datalist id="tile-targets">
    ${(opts ?? []).map((t) => html`<option value=${t}></option>`)}
  </datalist>`;

// serviceOptions(ifaces): the http services tiles provide or request — the
// "bind an interface" row's datalist. ifaces = the /bindings payload.
export function serviceOptions(ifaces) {
  const svcs = new Set();
  for (const c of ifaces?.components ?? []) {
    for (const p of Object.values(c.provides ?? {})) if (p.service) svcs.add(p.service);
    for (const p of Object.values(c.interfaces ?? {})) if (p.service) svcs.add(p.service);
  }
  return [...svcs].sort();
}
export const serviceDatalist = (svcs) => html`<datalist id="iface-services">${(svcs ?? []).map((s) => html`<option value=${s}></option>`)}</datalist>`;

// WithDrafts(Base): the click-through editors' draft plumbing, keyed by a
// context id ("netset:<name>", "permset:new", "user:bob:tiles", …), and the
// two row editors built on it (a pattern→level map, a pattern list). The
// element declares `_drafts: { state: true }` itself; `if (!this._err)` after
// a save is what keeps a refused write's draft open.
export const WithDrafts = (Base) => class extends Base {
  _draft(k) { return this._drafts?.[k]; }
  _setDraft(k, v) { this._drafts = { ...(this._drafts ?? {}), [k]: v }; }
  _dropDraft(k) { const d = { ...(this._drafts ?? {}) }; delete d[k]; this._drafts = d; }
  _toggleDraft(k, seed) { this._draft(k) ? this._dropDraft(k) : this._setDraft(k, seed()); }
  // _tilesEditor: rows of [target (datalist)] [level] [×] editing a
  // pattern→level map; save calls onSave(map).
  _tilesEditor(ctx, onSave) {
    const d = this._draft(ctx) ?? [];
    const upd = (i, patch) => this._setDraft(ctx, d.map((r, j) => (j === i ? { ...r, ...patch } : r)));
    return html`
      <div class="editor">
        ${d.map((r, i) => html`<div style="display:flex; gap:8px; align-items:center; margin-bottom:4px">
          <input list="tile-targets" size="26" placeholder="path, prefix/* or *" .value=${r.target}
            @input=${(e) => upd(i, { target: e.target.value })}>
          <select @change=${(e) => upd(i, { level: e.target.value })}>
            ${['read', 'write', 'terminal', 'none'].map((l) => html`<option value=${l} ?selected=${r.level === l}
              title=${l === 'none' ? 'authoritative: overrides org membership, patterns and defaults (D31)' : ''}>${l === 'none' ? 'None (exclude)' : l}</option>`)}
          </select>
          <button class="act quiet rm icon" title="remove entry" aria-label="remove entry"
            @click=${() => this._setDraft(ctx, d.filter((_, j) => j !== i))}><bx-icon name="xmark"></bx-icon></button>
        </div>`)}
        <div style="display:flex; gap:8px; align-items:center; flex-wrap:wrap">
          <button class="act" @click=${() => this._setDraft(ctx, [...d, { target: '', level: 'write' }])}>+ entry</button>
          <button class="act go" @click=${async () => {
            const tiles = {};
            for (const r of d) if (r.target.trim()) tiles[r.target.trim()] = r.level;
            await onSave(tiles);
            if (!this._err) this._dropDraft(ctx);
          }}>Save</button>
          <button class="act" @click=${() => this._dropDraft(ctx)}>Cancel</button>
          <span class="muted hint">read = see it, write = use/edit, terminal = root shell on it;
            exact entries are authoritative (none = exclude, D31)</span>
        </div>
      </div>`;
  }

  // the harness surface: read/write drafts by key
  draftApi() { const a = this; return { draft: (k) => a._draft(k), setDraft: (k, v) => a._setDraft(k, v), dropDraft: (k) => a._dropDraft(k) }; }
};

// allowRows(rows, onChange, {gotoTab}): [what ▾] [that kind's fields] → the
// entry in words + the exact string, or the problem. Shared by permission
// sets and an org's extra allow entries.
// The typed rows: [what ▾] [that kind's fields] → the entry in words + the
// exact string, or the problem. Shared by permission sets and an org's
// extra allow entries.
export function allowRows(rows, onChange, { gotoTab } = {}) {
  const upd = (i, patch) => onChange(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  const rm = (i) => onChange(rows.filter((_, j) => j !== i));
  const roleSel = (r, i) => {
    const custom = !!r.role && !ROLE_CAPS.includes(r.role);
    return html`<select name="role" title="cap the delegable role — a bare entry delegates ANY role, prefer the cap"
        @change=${(e) => upd(i, { role: e.target.value === '__custom' ? 'custom' : e.target.value })}>
      <option value="" ?selected=${!r.role}>Any role</option>
      ${ROLE_CAPS.map((x) => html`<option value=${x} ?selected=${r.role === x}>Up to ${x}</option>`)}
      <option value="__custom" ?selected=${custom}>Custom role…</option>
    </select>${custom ? html`<input name="rolename" size="10" placeholder="role name" .value=${r.role === 'custom' ? '' : r.role}
      @input=${(e) => upd(i, { role: e.target.value.trim() || 'custom' })}>` : nothing}`;
  };
  const val = (r, i, extra = {}) => html`<input name="value" size=${extra.size ?? 26} list=${extra.list ?? nothing}
    placeholder=${allowKind(r.kind).placeholder} title=${allowKind(r.kind).help} .value=${r.value ?? ''}
    @input=${(e) => upd(i, { value: e.target.value })}>`;
  const fields = (r, i) => {
    switch (r.kind) {
      case 'tile': return html`${val(r, i, { list: 'tile-targets', size: 28 })}${roleSel(r, i)}`;
      case 'res': return html`${val(r, i, { size: 28 })}${roleSel(r, i)}`;
      case 'iface': return html`${val(r, i, { list: 'iface-services', size: 14 })}
        <span class="muted">to</span>
        <input name="provider" list="tile-targets" size="24" placeholder="any provider tile" title="pin the provider tile (path or glob); empty = any provider of this service"
          .value=${r.provider ?? ''} @input=${(e) => upd(i, { provider: e.target.value })}>
        <input name="instance" size="10" placeholder="any instance" title="pin one provider instance (needs a provider tile)"
          .value=${r.instance ?? ''} @input=${(e) => upd(i, { instance: e.target.value })}>`;
      case 'cap': return html`${val(r, i, { list: 'cap-classes', size: 18 })}
        <datalist id="cap-classes">${KNOWN_CAPS.map((c) => html`<option value=${c}></option>`)}</datalist>`;
      case 'net': return html`${val(r, i, { list: 'tile-targets' })}
        <a class="link hint" @click=${() => gotoTab?.('netsets')}>prefer a network set</a>`;
      default: return val(r, i);
    }
  };
  return html`
    ${rows.map((r, i) => {
      const entry = fmtAllow(r), problem = allowProblem(r);
      return html`<div class="orow allowrow" data-kind=${r.kind}>
        <select name="kind" title=${allowKind(r.kind).help}
          @change=${(e) => upd(i, { kind: e.target.value, role: (e.target.value === 'tile' || e.target.value === 'res') ? (r.role ?? '') : '' })}>
          ${ALLOW_KINDS.map((k) => html`<option value=${k.id} ?selected=${k.id === r.kind} title=${k.help}>${k.label}</option>`)}
        </select>
        ${fields(r, i)}
        <button class="act quiet rm icon" title="remove this entry" aria-label="remove this entry" @click=${() => rm(i)}><bx-icon name="xmark"></bx-icon></button>
        ${problem ? html`<span class="err-pill"><bx-icon name="error"></bx-icon>${problem}</span>`
          : html`<span class="allow-desc muted">→ ${describeAllow(r)} <span class="mono">${entry}</span></span>`}
      </div>`;
    })}
    <div class="orow">
      <button class="act" data-add-entry @click=${() => onChange([...rows, { kind: 'tile', value: '', role: 'writer' }])}>+ entry</button>
      <span class="muted hint">${rows.length ? allowKind(rows[rows.length - 1].kind).help : 'pick what to allow, fill the fields — the entry is built for you'}</span>
    </div>`;
}


// stateBadge(state, retry): a backend's state as a status badge — its glyph
// and its word, in its colour — every one the same width (listsCss's
// .stbadge), so a column of them lines up (D323). A failed start's pending
// retry (D242) is said in the title and the accessible name ("failed,
// retrying in 6 s, try 3 of 3") and shown as a quiet glyph inside the
// badge's width; its words are the expanded row's. idle and static are
// badges too, muted, so the column keeps one width.
const STATE_ICON = { healthy: 'ok', failed: 'error', building: 'wait', starting: 'wait' };
export const stateBadge = (st, rt) => html`<span class="state stbadge ${st}" title=${stateTitle(st, rt)} aria-label=${stateTitle(st, rt)}
  >${STATE_ICON[st] ? html`<bx-icon name=${STATE_ICON[st]}></bx-icon>` : nothing}${st}${st === 'failed' && rt
  ? html`<bx-icon class="rt" name="refresh" data-retry-glyph></bx-icon>` : nothing}</span>`;

// fmtBytes / fmtDur: the compact units the runtime and backup tables use.
export function fmtBytes(n) {
  n = n || 0; const u = ['B', 'K', 'M', 'G', 'T']; let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return (i === 0 ? Math.round(n) : n.toFixed(1)) + u[i];
}
export function fmtDur(s) {
  s = Math.max(0, s | 0);
  if (s < 60) return s + 's';
  if (s < 3600) return (s / 60 | 0) + 'm' + (s % 60) + 's';
  if (s < 86400) return (s / 3600 | 0) + 'h' + ((s % 3600) / 60 | 0) + 'm';
  return (s / 86400 | 0) + 'd' + ((s % 86400) / 3600 | 0) + 'h';
}

// setLifecycle(path, state): the confirm + the API write. Resolves false
// when the person declined (the caller re-renders to revert its <select>),
// true when the state was sent; throws on refusal. Every state that stops
// the tile asks first, in the shell's words (its tile menu and popover ask
// the same); enabling doesn't. Re-enabling an offloaded tile restores it:
// what the restore couldn't bring back is said (notRestored).
export async function setLifecycle(path, state) {
  const ask = {
    disabled: `Disable ${path}? It stops now and leaves everyone's screens; it is enabled again here. Its terminals and agent sessions keep working.`,
    hidden: `Hide ${path}? It is disabled: it stops now and leaves everyone's screens until unhidden here. Its terminals and agent sessions keep working.`,
    // offload removes local bytes (after archiving)
    offloaded: `Offload ${path}? Its data will be archived, then removed locally.`,
    'offloaded-full': `Offload ${path}? Its data + source will be archived, then removed locally.`,
  }[state];
  if (ask && !confirm(ask)) return false;
  const d = await api('/lifecycle', jbody({ component: path, state }, 'POST'));
  if (notRestored(d)) alert(`${path}: ${notRestored(d)}`);
  return true;
}

// notRestored is what a restore's answer says it couldn't bring back: a sealed
// backup's erased or missing data, what couldn't be read when it was made. ''
// when everything is back.
export function notRestored(d) {
  return d?.dataErased || d?.dataMissing || (d?.unreadable ? `the backup lacks what couldn't be read when it was made: ${d.unreadable}` : '');
}

// WithFilter(Base): the list-view filter primitive (views scale to 1000s of
// tiles) — a query + optional category chips + a result count. The element
// declares `_q: { state: true }, _cats: { state: true }` and seeds
// `this._q = ''; this._cats = new Set()` in its constructor.
export const WithFilter = (Base) => class extends Base {
  // _match tests any of the given strings against the query (case-insensitive substring).
  _match(...parts) {
    const q = (this._q || '').trim().toLowerCase();
    if (!q) return true;
    return parts.some((p) => (p || '').toString().toLowerCase().includes(q));
  }
  _catActive(c) { return this._cats.size === 0 || this._cats.has(c); }
  _toggleCat(c) {
    const s = new Set(this._cats); s.has(c) ? s.delete(c) : s.add(c); this._cats = s;
  }
  _filterBar(placeholder, cats, shown, total) {
    return html`<div class="filterbar">
      <input class="q" type="search" placeholder=${placeholder} .value=${this._q}
             @input=${(e) => { this._q = e.target.value; }}>
      ${cats && cats.length ? html`<div class="chips">
        ${cats.map((c) => html`<span class="chip ${this._cats.has(c) ? 'on' : ''}"
          @click=${() => this._toggleCat(c)}>${c}</span>`)}
      </div>` : nothing}
      ${total != null ? html`<span class="count-note">${shown}/${total}</span>` : nothing}
    </div>`;
  }
  // The scope/org category a component path falls in (for chips): its org
  // (o/<org>), else its top-level segment ("apps", "lib", …).
  _catOf(path) {
    const s = (path || '').split('/');
    if (s[0] === 'o' && s[1]) return 'org:' + s[1];
    if (s[1] === 'o' && s[2]) return 'org:' + s[2];
    return s[0] || '—';
  }
};

// WithRouter(Base): how a tab element talks to the admin router — composed
// events for the global error/notice slots (bx-admin-err '' clears) and the
// shared-list reload (bx-admin-refresh), plus the one-write-then-reload
// helper the org, membership and permission-set editors are built on. The
// element declares `_err: { state: true }` itself.
export const WithRouter = (Base) => class extends Base {
  _emit(type, detail) { this.dispatchEvent(new CustomEvent(type, { detail, bubbles: true, composed: true })); }
  _fail(e) { this._err = String(e?.message ?? e); this._emit('bx-admin-err', this._err); }
  _ok() { this._err = ''; this._emit('bx-admin-err', ''); }
  async _orgAPI(method, path, body) {
    try { await api(path, body === undefined ? { method } : jbody(body, method)); this._ok(); }
    catch (e) { this._fail(e); }
    this._emit('bx-admin-refresh');
  }
  // Memberships are single-row PUT/DELETE on the org (D53).
  _setMembership(orgId, uid, patch) {
    return this._orgAPI('PUT', `/orgs/${encodeURIComponent(orgId)}/members/${encodeURIComponent(uid)}`, patch);
  }
  _dropMembership(orgId, uid) {
    return this._orgAPI('DELETE', `/orgs/${encodeURIComponent(orgId)}/members/${encodeURIComponent(uid)}`);
  }
  // End every session of a user (they can sign in again); the router
  // reloads the sessions list. Offered by the users and sessions tabs.
  // Enrolled app devices sign in again without a password, so when there
  // are any the admin is asked about them separately (?devices=1 removes).
  async _signOutUser(id) {
    let n = 0;
    try { n = (await api(`/users/${encodeURIComponent(id)}/devices`))?.devices?.length ?? 0; } catch { /* none listed */ }
    if (!confirm(`Sign out ${id} everywhere? All their browser and app sessions, terminal tokens and open tiles end now; they can sign in again.`)) return;
    const them = n === 1 ? 'it' : 'them';
    const rm = n > 0 && confirm(`${id} also has ${n} xbin app device${n === 1 ? '' : 's'} enrolled — ${n === 1 ? 'it signs' : 'they sign'} in again without a password.\n\nOK: remove ${them} too (a new enrollment code is needed)\nCancel: keep ${them}`);
    try {
      const d = await api(`/users/${encodeURIComponent(id)}/sessions${rm ? '?devices=1' : ''}`, { method: 'DELETE' });
      const dev = d.devicesRemoved ? `, ${d.devicesRemoved} device(s) removed` : d.devicesLeft ? `; ${d.devicesLeft} app device(s) still enrolled` : '';
      this._ok(); this._emit('bx-admin-notice', `signed out ${id} (${d.dropped} session${d.dropped === 1 ? '' : 's'}${dev})`);
    } catch (e) { this._fail(e); }
    this._emit('bx-admin-refresh');
  }
};

// Member presets (D25 UI): admin / developer / viewer over the three
// membership knobs; presetOf names the preset a membership (or an IdP-group
// rule) matches, 'custom' otherwise.
export const PRESETS = {
  admin: { level: 'terminal', create: true, admin: true },
  developer: { level: 'terminal', create: true, admin: false },
  viewer: { level: 'read', create: false, admin: false },
};
export function presetOf(m) {
  for (const [name, p] of Object.entries(PRESETS)) {
    if (m.level === p.level && !!m.create === p.create && !!m.admin === p.admin) return name;
  }
  return 'custom';
}

// groupsDatalist(known): the IdP groups seen at sign-ins, as the <datalist>
// the org rule editors and the SSO tab attach to.
export const groupsDatalist = (known) => html`<datalist id="idp-groups-seen">
  ${(known ?? []).map((g) => html`<option value=${g}></option>`)}
</datalist>`;

// ruleFor(orgs, group): the first org whose IdP-group rules name this group.
export function ruleFor(orgs, group) {
  const g = String(group).toLowerCase();
  return (orgs ?? []).find((o) => (o.ssoGroups ?? []).some((r) => r.group.toLowerCase() === g))?.id ?? null;
}

// agoCoarse(unixSec): "just now" / "5m ago" / "3h ago" / "12d ago" / "2mo ago".
export function agoCoarse(unixSec) {
  const s = Math.max(0, (Date.now() / 1000) - unixSec);
  if (s < 90) return 'just now';
  if (s < 3600) return `${Math.round(s / 60)}m ago`;
  if (s < 86400 * 2) return `${Math.round(s / 3600)}h ago`;
  if (s < 86400 * 60) return `${Math.round(s / 86400)}d ago`;
  return `${Math.round(s / (86400 * 30))}mo ago`;
}

// alertBar(alerts, done): the router's row per workspace alert (GET
// /alerts). One that can be dismissed (the Go build versions alert, D166)
// carries dismiss, the route a POST to which does it; done(err?) follows.
// One about a cap (D203: its `action` offers a raise) links the limits tab
// at its tile ("raise…": #limits/<tile>). The LLM connector's (D226): a
// quota reached, or cost quotas that miss unpriced calls (kind llm), links
// the LLM tab ("quotas…", "prices…"), and "no LLM is set up"
// (kind llm-setup) is drawn as the setup card — what it offers, Set up…
// (the LLM tab) and dismiss, which ends it for the workspace. Phone
// notifications off while phones are registered (kind push-off, D396) links
// workspace → xbin app, where the switch is ("turn on…"), and one about
// backups (backup-keys, -failed, -incomplete) the Backup tab ("backups…").
export function alertBar(alerts, done) {
  if (!alerts?.length) return nothing;
  const dismiss = (a) => api(a.dismiss, { method: 'POST' }).then(() => done(), (e) => done(e));
  const go = (ev, tab) => { ev.preventDefault(); ev.target.dispatchEvent(new CustomEvent('bx-admin-tab', { detail: tab, bubbles: true, composed: true })); };
  const setup = (a) => html`<div class="al setup" data-llm-setup>
    <bx-icon name="chat"></bx-icon><span><b>Set up an LLM for this workspace.</b> One provider setup for its agents, tiles and coding tools:
      the keys in one place, every call metered to the person it was made for, quotas where you want them. Nothing calls a model until you add a provider.</span>
    <button class="act go al-x" data-llm-open @click=${(ev) => go(ev, 'llm')}>Set up…</button>
    ${a.dismiss ? html`<button class="act quiet" data-llm-dismiss title="leave it off — the LLM tab stays under workspace" @click=${() => dismiss(a)}>Dismiss</button>` : nothing}</div>`;
  return html`<div class="alertbar">
    ${alerts.map((a) => (a.kind === 'llm-setup' ? setup(a) : html`<div class="al ${a.level}" data-kind=${a.kind ?? ''}>
      <bx-icon name=${a.level === 'crit' ? 'error' : 'warning'}></bx-icon><span>${a.message}</span>
      ${a.action?.tile ? html`<a class="link al-x" data-raise href=${`#limits/${a.action.tile}`} @click=${(ev) => go(ev, `limits/${a.action.tile}`)}>raise…</a>` : nothing}
      ${a.kind === 'llm-quota' || a.kind === 'llm' ? html`<a class="link al-x" data-llm-quotas href="#llm" @click=${(ev) => go(ev, 'llm')}>${a.kind === 'llm' ? 'prices…' : 'quotas…'}</a>` : nothing}
      ${a.kind === 'push-off' ? html`<a class="link al-x" data-push-on href="#nativeapp" @click=${(ev) => go(ev, 'nativeapp')}>turn on…</a>` : nothing}
      ${a.kind?.startsWith('backup-') ? html`<a class="link al-x" data-backups href="#backup" @click=${(ev) => go(ev, 'backup')}>backups…</a>` : nothing}
      ${a.dismiss ? html`<button class="act quiet ${a.action?.tile ? '' : 'al-x'}" @click=${() => dismiss(a)}>Dismiss</button>` : nothing}</div>`))}
  </div>`;
}

// The host kernel's patch state (docs/isolation.md, "Host kernel"): GET
// guardLines(p, isolate): what the kernel or the operator leaves out of the
// terminal guards (docs/isolation.md, Terminal isolation), a warning line
// each, under the host card. p is the runtime listings' protections. A
// kernel without Landlock has no read guard: sessions run on their frozen
// mount table alone, or — the operator's XBIN_REQUIRE_READ_GUARD — do not
// start. An xbind from before the mount table was frozen sends neither
// setting, and is told nothing it didn't say.
export function guardLines(p, isolate) {
  if (!isolate || !p) return nothing;
  const line = (kind, text) => html`<div class="warn-line" data-guard=${kind}><bx-icon name="warning"></bx-icon><span>${text}</span></div>`;
  const out = [];
  if (!p.landlock) {
    out.push(p.readGuardRequired
      ? line('no-terminals', html`tile terminals and agent sessions do not start: this kernel has no Landlock, and <span class="mono">XBIN_REQUIRE_READ_GUARD</span> is on`)
      : line('no-read-guard', 'wideSurface' in p
        ? 'tile terminals and agent sessions run without the read guard: this kernel has no Landlock, so their frozen mount table is the one layer over the workspace’s secrets. Linux 5.13 or later has it, with landlock among the kernel’s LSMs'
        : 'tile terminals and agent sessions run without the read guard: this kernel has no Landlock'));
  }
  if (p.wideSurface) {
    out.push(line('wide-surface', html`terminals keep io_uring and every socket family: <span class="mono">XBIN_TERMINAL_SURFACE=wide</span>`));
  }
  return out;
}

// /runtime's host.hostKernel and GET /sandboxes' health.isolation.hostKernel
// — the running release, a reboot state (required | no | unknown) and, when
// required, the reasons. xbind reads the host's installed files, never the
// package manager: "no" is "nothing installed says so", and updates not yet
// installed never show. An older xbind sends none: both draw nothing.
// rebootCell(hk): the host card's reboot cell.
export function rebootCell(hk) {
  if (!hk?.reboot) return nothing;
  const [val, title] = hk.reboot === 'required'
    ? [html`<bx-icon class="warn-ic" name="warning" label="warning"></bx-icon> pending`, 'what says so is listed under this card']
    : hk.reboot === 'no'
      ? ['none pending', "no newer kernel of the running one's kind is installed, and no /run/reboot-required. xbind reads the installed kernels only: updates not yet installed don't show"]
      : ['unknown', hk.note || ''];
  return html`<div class="kv" data-host-reboot=${hk.reboot} title=${title}><span>reboot</span> <b>${val}</b></div>`;
}
// rebootLines(hk): a warning line per reason a reboot is pending, with the
// packages /run/reboot-required.pkgs names (kernel packages first) as tags.
export function rebootLines(hk) {
  if (hk?.reboot !== 'required') return nothing;
  const mono = (s) => html`<span class="mono">${s}</span>`;
  const says = (r) => {
    switch (r.kind) {
      case 'reboot-required': return html`${mono(r.path)} ${r.kernel ? 'names a kernel package' : 'exists'}`;
      case 'newer-kernel': return html`kernel ${mono(r.release)} is installed, ${mono(hk.release)} is running`;
      case 'modules-gone': return html`the running kernel's modules are gone (${mono(r.path)}): it was upgraded in place, and loading a module fails until the reboot`;
      case 'booted-system': return html`${mono(r.path)} is not the kernel this host booted`;
      default: return html`${r.kind} (${mono(r.path)})`;
    }
  };
  const pkgs = (r) => {
    const all = r.packages || [];
    if (!all.length) return nothing;
    return html`<span class="chips">${all.slice(0, 6).map((p) => html`<span class="pill" data-reboot-pkg=${p}>${p}</span>`)}${all.length > 6 ? html`<span class="muted">+${all.length - 6} more</span>` : nothing}</span>`;
  };
  return (hk.reasons || []).map((r) => html`<div class="warn-line" data-host-reboot-reason=${r.kind} title=${r.path || ''}>
    <bx-icon name="warning"></bx-icon><span>reboot pending: ${says(r)}</span>${pkgs(r)}</div>`);
}
