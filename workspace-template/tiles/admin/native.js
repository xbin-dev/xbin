// tiles/admin/native.js — the admin console in the xbin app: what an admin does with a phone in hand. What waits for
// a decision (a person asking for a tile, a tile asking for a grant), what is down and why, who is here, what has an
// update. Everything else is the console's page (index.html), a tap away in the ⋯.
//
// It reads and writes xbind's own routes as the page does, with this tile's xbin:admin grant: nothing here can do
// what the page can't. Its words are native/model.js. Addresses: #now, #tiles[=<path>], #people[=<id>], #updates.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { xbinApi, jbody } from '/vendor/bx-kit.js';
import { heavy, grantWords, requestWords, LEVELS, waiting, tiles, personWords, PEOPLE, alertWords, bytes, spell, ms, TABS } from './native/model.js';
import './card.js';

const KEPT = 'native';
let d = null;                          // {requests, pending, alerts, components, backends, users, updates}
let failed = '', busy = '';
let { view = 'now' } = native.state ?? {};
let open = null;                       // {kind: 'grant'|'request'|'tile'|'person', id}
let query = '', who = 'all', log = null, level = '', elsewhere = '', invite = null;

const VIEWS = { now: 'Waiting', tiles: 'Tiles', people: 'People', updates: 'Updates' };
const soft = (p, none) => xbinApi(p).catch(() => none); // a route an older xbind lacks, or one that is slow to answer
async function load() {
  try {
    const [ov, rt, req, al, us, up] = await Promise.all([xbinApi('/auth-overview'), soft('/runtime', {}), soft('/access-requests', {}), soft('/alerts', {}), soft('/users', {}), soft('/builtins/updates', [])]);
    const comps = await soft('/components', []);
    d = { pending: ov.pending ?? [], components: comps.length ? comps : ov.components ?? [], backends: rt.backends ?? [], requests: req.requests ?? [], alerts: al.alerts ?? [],
      users: us.users ?? [], updates: Array.isArray(up) ? up : up.updates ?? [] };
    failed = '';
    native.store.set(KEPT, d).catch(() => {});
  } catch (e) { failed = String(e.message ?? e); }
  paint();
}
// act: one write, what it says when it is done, and how it is taken back
async function act(id, fn, text, undo) {
  busy = id; paint();
  try {
    await fn();
    native.haptic('success');
    if (text) native.toast({ text, ...(undo ? { undo: () => act(id, undo) } : {}) }).catch(() => {});
    if (open && open.id === id && open.kind !== 'tile' && open.kind !== 'person') open = null;
  } catch (e) { failed = String(e.message ?? e); busy = ''; paint(); return; }
  busy = '';
  await load();
}
const show = (o) => { open = o; log = null; failed = ''; level = ''; paint(); if (o?.kind === 'tile') readLog(o.id); };
async function readLog(path) {
  try { const t = await xbinApi(`/logs?component=${encodeURIComponent(path)}&tail=6000`); log = typeof t === 'string' ? t : JSON.stringify(t ?? ''); } catch { log = ''; } // (one line of JSON comes back read)
  paint();
}

const grant = (g) => ({ from: g.from, target: g.target, role: g.role });
const approve = (w) => (w.kind === 'grant'
  ? act(w.id, () => xbinApi('/grants', jbody(grant(w), 'POST')), 'Approved', () => xbinApi('/grants', jbody(grant(w), 'DELETE')))
  : act(w.id, () => xbinApi('/access-requests/approve', jbody({ user: w.user, tile: w.tile, level: level || w.level }, 'POST')), `${w.user} can use ${w.tile}`));
const dismiss = (w) => act(w.id, () => xbinApi('/access-requests', jbody({ user: w.user, tile: w.tile }, 'DELETE')), 'Dismissed');
const power = (t, state) => act(t.path, () => xbinApi('/lifecycle', jbody({ component: t.path, state }, 'POST')), state === 'enabled' ? 'Switched on' : 'Switched off',
  () => xbinApi('/lifecycle', jbody({ component: t.path, state: state === 'enabled' ? t.state : 'enabled' }, 'POST')));

// ── the lists ─────────────────────────────────────────────────────────────
const waitRow = (w) => html`
  <row key=${w.id} live="needs" ?selected=${open?.id === w.id} titleLines="1" subtitleLines="2" detailPlace="title" nav @tap=${() => show({ kind: w.kind, id: w.id })}
      icon=${w.kind === 'grant' ? 'key' : nothing} avatar=${w.kind === 'request' ? { name: w.user } : nothing} title=${w.kind === 'grant' ? w.from : w.user}
      subtitle=${w.kind === 'grant' ? grantWords(w) : requestWords(w)} text=${w.note || nothing} detailAt=${w.at || nothing}>
    ${heavy({ target: '', ...w }) ? nothing : html`<actions edge="leading" full menu="press"><button icon="check" tone="ok" @tap=${() => approve(w)}>Approve</button></actions>`}
    ${w.kind === 'request' ? html`<actions menu="press"><button icon="xmark" @tap=${() => dismiss(w)}>Dismiss</button></actions>` : nothing}
  </row>`;
const tileRow = (t) => html`
  <row key=${t.path} title=${t.title || t.path} titleLines="1" ?selected=${open?.id === t.path} subtitle=${t.down && t.error ? `${t.words}: ${t.error}` : t.words} subtitleLines="2"
      icon=${t.down ? 'error' : t.off ? 'power' : 'box'} tone=${t.down ? 'danger' : t.off ? 'muted' : nothing} live=${t.live ? 'work' : nothing} text=${t.title ? t.path : nothing} textLines="1"
      detail=${t.mem ? bytes(t.mem) : nothing} detailPlace="title" nav @tap=${() => show({ kind: 'tile', id: t.path })}>
    <actions menu="press"><button icon="power" @tap=${() => power(t, t.off ? 'enabled' : 'disabled')}>${t.off ? 'Switch on' : 'Switch off'}</button></actions>
  </row>`;
const personRow = (u) => html`
  <row key=${u.id} avatar=${{ name: u.name || u.id }} title=${u.name || u.id} titleLines="1" ?selected=${open?.id === u.id} subtitle=${personWords(u)} text=${u.name ? u.id : nothing} textLines="1"
    detailAt=${u.lastLogin ? ms(u.lastLogin) : nothing} detailPlace="title" nav @tap=${() => show({ kind: 'person', id: u.id })}/>`;

function now() {
  const wait = waiting(d), down = tiles(d.components, d.backends).filter((t) => t.down);
  if (!wait.length && !down.length && !d.alerts.length) return html`<empty icon="check-circle" title="Nothing waits, nothing is down"/>`;
  return html`<list style="plain">
    ${wait.length ? html`<section title="Waiting for you">${wait.map(waitRow)}</section>` : nothing}
    ${down.length ? html`<section title="Down">${down.map(tileRow)}</section>` : nothing}
    ${d.alerts.length ? html`<section title="Alerts">${d.alerts.map((a) => html`
      <row icon=${a.level === 'info' ? 'info' : a.level === 'warn' ? 'warning' : 'error'} tone=${a.level === 'info' ? 'muted' : a.level === 'warn' ? 'warn' : 'danger'} title=${alertWords(a)}>
        ${a.dismiss ? html`<actions menu="press"><button icon="xmark" @tap=${() => act('alert', () => xbinApi(a.dismiss, { method: 'POST' }), 'Dismissed')}>Dismiss</button></actions>` : nothing}
      </row>`)}</section>` : nothing}
  </list>`;
}
const found = (...words) => words.join(' ').toLowerCase().includes(query.trim().toLowerCase());
const LISTS = {
  now,
  tiles: () => html`<list style="plain">${tiles(d.components, d.backends).filter((t) => found(t.path, t.title)).map(tileRow)}</list>`,
  people: () => html`
    <list style="plain">
      ${(d.users ?? []).filter(PEOPLE[who]).filter((u) => found(u.id, u.name ?? '')).map(personRow)}
    </list>`,
  updates: () => (!d.updates.length ? html`<empty icon="check-circle" title="Everything is up to date"/>` : html`<list style="plain">${d.updates.map((u) => html`
    <row key=${u.id} icon="download" title=${u.installPath || u.id} titleLines="1" subtitle=${u.clean ? `${u.files?.length ?? 0} files` : `${u.conflicts || 1} of its files changed here too`}
        detail=${u.toVersion ? String(u.toVersion).slice(0, 12) : nothing} detailPlace="title">
      <button style="tinted" size="s" ?busy=${busy === u.id} @tap=${() => act(u.id, () => xbinApi('/builtins/update', jbody({ id: u.id, mode: 'safe' }, 'POST')), u.clean ? 'Updated' : 'Proposed')}>${u.clean ? 'Update' : 'Propose'}</button>
    </row>`)}</list>`),
};
const shapes = () => html`<section><stack gap="l">${[1, 2, 3, 4].map(() => html`<skeleton kind="row"/>`)}</stack></section>`;

const consoleMenu = () => html`<menu icon="ellipsis" label="More">
  ${view === 'people' ? html`<button icon="person-plus" @tap=${() => { invite = { id: '', name: '' }; paint(); }}>Invite someone</button><divider/>` : nothing}
  <button icon="external" action=${{ web: '' }}>The whole console</button>
  <menu label="Open in the console">${['deleted', 'backup', 'orgs', 'vault', 'limits', 'nativeapp', 'settings'].map((t) => html`<button action=${{ web: `#${t}` }}>${TABS[t]}</button>`)}</menu>
</menu>`;

function root() {
  const n = d ? { now: waiting(d).length + tiles(d.components, d.backends).filter((t) => t.down).length, updates: d.updates.length } : {};
  return html`
    <screen title="Workspace" style="list" refreshable @refresh=${load} search=${view === 'tiles' || view === 'people' ? query : nothing} searchPlaceholder=${`Search ${VIEWS[view].toLowerCase()}`} @search=${(e) => { query = e.value; paint(); }}>
      <toolbar>${consoleMenu()}</toolbar>
      <picker style="chips" value=${view} options=${Object.entries(VIEWS).map(([value, label]) => ({ value, label, badge: n[value] ? String(n[value]) : undefined }))}
        @change=${(e) => { view = e.value; query = ''; native.saveState({ view }); paint(); }}/>
      ${view === 'people' && d ? html`<picker style="segmented" value=${who} options=${[{ value: 'all', label: 'All' }, { value: 'admins', label: 'Admins' }, { value: 'invited', label: 'Invited' }, { value: 'off', label: 'Off' }]}
        @change=${(e) => { who = e.value; paint(); }}/>` : nothing}
      ${elsewhere ? html`<notice tone="info" title=${`${TABS[elsewhere]} is on the console's page`} @dismiss=${() => { elsewhere = ''; paint(); }}><button action=${{ web: `#${elsewhere}` }}>Open it</button></notice>` : nothing}
      ${problem()}
      ${d ? LISTS[view]() : failed ? nothing : shapes()}
    </screen>`;
}
const problem = () => (failed ? html`<notice tone="danger" text=${failed}><button @tap=${load}>Try again</button></notice>` : nothing);

// ── one of them ───────────────────────────────────────────────────────────
function detail() {
  const w = open && d ? waiting(d).find((x) => x.id === open.id) : null;
  const t = open?.kind === 'tile' && d ? tiles(d.components, d.backends).find((x) => x.path === open.id) : null;
  const u = open?.kind === 'person' && d ? d.users.find((x) => x.id === open.id) : null;
  if (w?.kind === 'grant') return grantScreen(w);
  if (w) return requestScreen(w);
  if (t) return tileScreen(t);
  if (u) return personScreen(u);
  return html`<screen title="">${open && d ? html`<empty icon="check-circle" title="Already decided"/>` : html`<empty icon="shield" title="Nothing open"/>`}</screen>`;
}
const grantScreen = (g) => html`
  <screen title=${g.from} style="form" large=${false}>
    <toolbar place="bottom"><button style="filled" ?busy=${busy === g.id} @tap=${() => approve(g)}
      confirm=${heavy(g) ? { title: `Let ${g.from} do this?`, message: grantWords(g), label: 'Approve' } : nothing}>Approve</button></toolbar>
    ${problem()}
    ${heavy(g) ? html`<notice tone="warn" title=${grantWords(g)} text=${g.target === 'xbin' ? 'Its code then acts with your rights over the whole workspace.' : nothing}/>` : nothing}
    <section><stack><kv rows=${[{ label: 'Tile', value: g.from, mono: true }, { label: 'May', value: grantWords(g) }, { label: 'Of', value: g.target, mono: true }, { label: 'As', value: g.role, mono: true }]}/></stack></section>
  </screen>`;
const requestScreen = (q) => html`
  <screen title=${q.user} style="form" large=${false}>
    <toolbar place="bottom"><button @tap=${() => dismiss(q)}>Dismiss</button><button style="filled" ?busy=${busy === q.id} @tap=${() => approve(q)}>Approve</button></toolbar>
    ${problem()}
    <section><row avatar=${{ name: q.user }} title=${q.user} subtitle=${requestWords(q)} text=${q.note || nothing} textLines="4" detailAt=${q.at || nothing} detailPlace="title"/></section>
    <section><picker style="inline" label="They may" value=${level || q.level} options=${LEVELS} @change=${(e) => { level = e.value; paint(); }}/></section>
  </screen>`;
const tileScreen = (t) => html`
  <screen title=${t.title || t.path} subtitle=${t.title ? t.path : nothing} style="form" large=${false} refreshable @refresh=${() => { readLog(t.path); return load(); }}>
    <toolbar><button icon="power" ?busy=${busy === t.path} @tap=${() => power(t, t.off ? 'enabled' : 'disabled')}>${t.off ? 'Switch on' : 'Switch off'}</button></toolbar>
    ${problem()}
    ${t.down ? html`<notice tone="danger" title=${t.words} text=${t.error || nothing}/>` : nothing}
    <section><stack><kv rows=${[{ label: 'State', value: t.words, tone: t.tone === 'muted' ? undefined : t.tone }, ...(t.mem ? [{ label: 'Memory', value: bytes(t.mem) }] : []),
      ...(t.uptime ? [{ label: 'Running for', value: spell(t.uptime) }] : []), ...(t.restarts ? [{ label: 'Restarts', value: String(t.restarts), tone: 'warn' }] : [])]}/></stack></section>
    ${!t.hasBackend || log === '' ? nothing : html`<section title="Log">${log === null ? html`<stack><skeleton lines="4"/></stack>` : html`<code copy>${log.trim().split('\n').slice(-30).join('\n')}</code>`}</section>`}
  </screen>`;
function personScreen(u) {
  const name = u.name || u.id, at = `/users/${encodeURIComponent(u.id)}`;
  const patch = (o, text, undo) => act(u.id, () => xbinApi(at, jbody(o, 'PATCH')), text, () => xbinApi(at, jbody(undo, 'PATCH')));
  return html`
    <screen title=${name} style="form" large=${false}>
      ${problem()}
      <section><row avatar=${{ name }} title=${name} subtitle=${personWords(u)} text=${[u.name ? u.id : '', u.email].filter(Boolean).join(', ') || nothing} detailAt=${u.lastLogin ? ms(u.lastLogin) : nothing} detailPlace="title"/></section>
      <section>
        ${u.invitePending || u.lastLogin === 0 ? html`<button icon="share" ?busy=${busy === u.id} @tap=${() => act(u.id, () => shareInvite(u.id))}>Send the invitation again</button>` : nothing}
        <toggle label="May sign in" value=${!u.disabled} @change=${(e) => patch({ disabled: !e.value }, e.value ? 'May sign in again' : 'Switched off', { disabled: !!u.disabled })}/>
        <button icon="lock" role="destructive" ?busy=${busy === u.id} confirm=${{ title: `Sign out ${name} everywhere?`, message: 'Their browsers, apps and terminals end now.', label: 'Sign out', destructive: true }}
          @tap=${() => act(u.id, () => xbinApi(`${at}/sessions`, { method: 'DELETE' }), 'Signed out')}>Sign out everywhere</button>
      </section>
    </screen>`;
}
// (the link as xbind writes it, with the workspace's own address: this document's may be another)
async function shareInvite(id) {
  const r = await xbinApi(`/users/${encodeURIComponent(id)}/invite`, { method: 'POST' });
  await native.share({ text: r.inviteLink || new URL(r.inviteUrl, location.href).href });
}
const inviteForm = () => html`
  <sheet open=${!!invite} title="Invite someone" detents="fit" @dismiss=${() => { invite = null; paint(); }}>
    <toolbar><button role="primary" ?busy=${busy === 'invite'} ?disabled=${!/^[a-z0-9][a-z0-9._-]*$/.test(invite?.id ?? '')} @tap=${() => act('invite', async () => {
      const { id, name } = invite;
      await xbinApi('/users', jbody({ id, name: name.trim() || undefined }, 'POST'));
      invite = null; paint();
      await shareInvite(id);
    })}>Invite</button></toolbar>
    ${invite ? html`<section>
      <field label="Name" value=${invite.name} focus="invite" autofill="name" capitalize="words" submit="next" @input=${(e) => { invite.name = e.value; if (!invite.typed) invite.id = e.value.trim().toLowerCase().split(/\s+/)[0].replace(/[^a-z0-9._-]/g, ''); paint(); }}/>
      <field label="Signs in as" value=${invite.id} capitalize="none" correct=${false} @input=${(e) => { invite.id = e.value.trim().toLowerCase(); invite.typed = true; paint(); }}/>
    </section>` : nothing}
  </sheet>`;

const paint = () => render(html`<split ?detail=${!!open} @close=${() => show(null)}>${root()}${detail()}</split>${inviteForm()}`);

function route() {
  const [what, id = ''] = decodeURIComponent(location.hash.slice(1)).split(/[=/](.*)/s);
  const at = { components: 'tiles', users: 'people' }[what] ?? what;
  if (VIEWS[at]) { view = at; elsewhere = ''; } else elsewhere = TABS[what] ? what : '';
  show(id && at === 'tiles' ? { kind: 'tile', id } : id && at === 'people' ? { kind: 'person', id } : null);
}
addEventListener('hashchange', route);
window.xbin?.events?.on((e) => { if (['grants', 'users', 'reload', 'build-ok', 'build-error', 'status'].includes(e.type)) soon(); });
let timer = 0;
const soon = () => { clearTimeout(timer); timer = setTimeout(load, 300); }; // a burst of events is one read
d = await native.store.get(KEPT).catch(() => null);
route();
load();
