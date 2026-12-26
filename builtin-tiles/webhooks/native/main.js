// native/main.js — the webhooks tile in the app. One list: the endpoints,
// then what came in, newest first; a delivery with what was sent, and Send
// again; an endpoint with its address, what runs on it and a test. The words
// are ../model.js's, the calls API.md's. What was seen last is drawn at once
// (peekCached) and brought up to date; the backend says when something came
// in (xbin.TileChanged), so nothing polls.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { selfApi as api, cachedApi, peekCached, jbody } from '/vendor/bx-kit.js';
import * as M from '../model.js';

const self = xbin.self;
let st = null, err = '', triggers = null, refreshing = false;
let filter = 'all', stack = [];                 // what is open over the list: {kind: 'delivery' | 'hook', id}
const ones = {};                                // delivery id → GET /deliveries/{id}, or {error}
let busy = '', front = '';                      // the id of what is being sent; of what is open beside the list
let creating = null, secret = null;             // the New endpoint sheet; a secret, this once: {hook, secret, copied}

const say = (text, icon, tone) => (native.supports('toast') ? native.toast({ text, icon, tone }) : undefined);
const enc = encodeURIComponent;
const hookOf = (id) => (st?.hooks || []).find((h) => h.id === id);
const may = () => st?.mayChange !== false;

async function load() {
  try { st = (await cachedApi('/hooks')).data; err = ''; native.ready(); } catch (e) { err = String(e.message ?? e); }
  refreshing = false;
  paint();
}
async function loadTriggers() { try { triggers = await api('/agent-triggers'); } catch { triggers = {}; } paint(); }
async function act(fn, failed) {
  try { return await fn(); } catch (e) { native.haptic('error'); say(`${failed}: ${e.message ?? e}`, 'error', 'danger'); return null; } finally { load(); }
}

// ── where one is ────────────────────────────────────────────────────────────
const push = (kind, id) => { stack = [...stack, { kind, id }]; opened(); };
const popTo = (n) => { stack = stack.slice(0, n); keep(); paint(); };
const keep = () => { try { native.saveState({ stack, filter }); } catch { /* no app */ } };
function opened() {
  const s = stack.at(-1);
  if (s?.kind === 'hook') loadTriggers();
  keep(); paint();
}
async function read(id) {
  if (ones[id]?.headers !== undefined || ones[id]?.loading) return;
  ones[id] = { loading: true };
  try { ones[id] = await api(`/deliveries/${enc(id)}`); } catch (e) { ones[id] = { error: String(e.message ?? e) }; }
  paint();
}
function linked() {
  const q = new URLSearchParams(location.hash.slice(1));
  if (q.has('new')) { creating = blank(); stack = []; }
  else if (q.get('d')) stack = [{ kind: 'delivery', id: q.get('d') }];
  else if (q.get('h')) stack = [{ kind: 'hook', id: q.get('h') }];
  else return false;
  opened();
  return true;
}

// ── what is done ────────────────────────────────────────────────────────────
async function sendAgain(d) {
  busy = d.id; paint();
  const r = await act(() => api(`/deliveries/${enc(d.id)}/again`, { method: 'POST' }), 'Not sent');
  busy = '';
  if (r) came(r.delivery);
  paint();
}
async function test(h) {
  busy = h.id; paint();
  const r = await act(() => api(`/hooks/${h.id}/test`, jbody({}, 'POST')), 'Not sent');
  busy = '';
  if (r) came(r.delivery);
  paint();
}
function came(d) {
  const s = M.state(d);
  native.haptic(s.ok ? 'success' : 'warning');
  say(s.text, s.icon, s.tone);
}
const toggle = (h, enabled) => {
  h.enabled = enabled; paint();
  return act(async () => {
    await api(`/hooks/${h.id}`, jbody({ enabled }, 'PUT'));
    if (native.supports('toast')) native.toast({ text: enabled ? `${h.name} is on` : `${h.name} is off`, undo: () => toggle(hookOf(h.id) || h, !enabled) });
  }, 'Not changed');
};
// what senders send, written down by the tile or not: off erases it, so that is asked first
async function setKeep(on) {
  if (!on && await native.choose({ title: 'Erase what is kept?', options: [{ id: 'yes', label: 'Erase and stop keeping', role: 'destructive' }] }) !== 'yes') { paint(); return; }
  busy = 'keep'; paint();
  const r = await act(() => api('/config', jbody({ keep: on }, 'PUT')), 'Not changed');
  busy = '';
  if (r) {
    st.keep = r.keep;
    if (!on) for (const id of Object.keys(ones)) delete ones[id];
    native.haptic('success');
    say(on ? 'Kept from now on, for 7 days' : 'Nothing is kept', 'check', 'ok');
  }
  paint();
}
const rotate = (h) => act(async () => { const r = await api(`/hooks/${h.id}/rotate`, { method: 'POST' }); secret = { hook: h, secret: r.secret, copied: false }; }, 'No new secret');
const remove = (h) => act(async () => { await api(`/hooks/${h.id}`, { method: 'DELETE' }); stack = []; keep(); native.haptic('success'); }, 'Not removed');

const blank = () => ({ name: '', sender: '', auth: 'token', agent: '', error: '', busy: false });
async function create() {
  const c = creating, p = M.SENDERS[c.sender];
  c.busy = true; c.error = ''; paint();
  try {
    const r = await api('/hooks', jbody({ name: c.name.trim(), auth: p.auth || c.auth, agent: c.agent, eventIdFrom: p.eventIdFrom, topicFrom: p.topicFrom }, 'POST'));
    creating = null;
    secret = { hook: r.hook, secret: r.secret, copied: false };
    stack = [{ kind: 'hook', id: r.hook.id }];
    native.haptic('success');
    await load();
    opened();
  } catch (e) { c.error = String(e.message ?? e); c.busy = false; paint(); }
}
async function closeSecret() {
  if (secret && !secret.copied && native.supports('choose')) {
    const ok = await native.choose({ title: 'This secret isn\'t shown again', options: [{ id: 'close', label: 'Close without copying', role: 'destructive' }] });
    if (ok !== 'close') return;
  }
  secret = null; paint();
}

// ── the list ────────────────────────────────────────────────────────────────
const deliveryRow = (r, inHook = false) => html`
  <row icon=${r.state.icon} tone=${r.state.tone} title=${inHook && !r.what && !r.d.test ? 'Event' : r.title} titleLines="1" detailAt=${r.at} detailPlace="title"
       subtitle=${r.text || nothing} subtitleLines="2" ?selected=${front === r.id}
       badge=${inHook || filter === r.d.hook || (st.hooks || []).length < 2 || r.title === r.name ? nothing : r.name} badgeTone="muted"
       chips=${r.state.ok ? nothing : [{ text: r.d.count > 1 ? `${r.state.word} ${r.d.count} times` : r.state.word, tone: r.state.tone }]}
       marks=${[r.d.again && { icon: 'redo', label: 'sent again' }, r.d.test && r.what && { icon: 'play', label: 'a test' }].filter(Boolean)}
       @tap=${() => (inHook ? push('delivery', r.id) : (stack = [], push('delivery', r.id)))}>
    ${r.d.kept && may() && r.hook ? html`<actions edge="leading" full menu="press"><button icon="redo" tone="accent" @tap=${() => sendAgain(r.d)}>Send again</button></actions>` : nothing}
  </row>`;

const hookRow = (h) => {
  const url = M.address(st, h), last = M.lastOf(st, h.id);
  return html`
    <row icon="link" title=${h.name} titleLines="1" subtitle=${M.about(h)} subtitleLines="1" detailAt=${last ? last.at * 1000 : nothing} detailPlace="title"
         badge=${h.enabled ? nothing : 'Off'} badgeTone="muted" ?selected=${front === h.id} @tap=${() => { stack = []; push('hook', h.id); }}>
      ${url ? html`<actions edge="leading" full menu="press"><button icon="copy" tone="accent" copy=${url}>Copy address</button></actions>` : nothing}
      ${may() ? html`<actions menu="press">
        <button icon=${h.enabled ? 'pause' : 'play'} tone=${h.enabled ? 'warn' : 'ok'} @tap=${() => toggle(h, !h.enabled)}>${h.enabled ? 'Turn off' : 'Turn on'}</button>
        ${url ? html`<button place="menu" icon="share" @tap=${() => native.share({ url })}>Share address</button>` : nothing}
        <button place="menu" icon="play" @tap=${() => test(h)}>Send a test</button>
      </actions>` : nothing}
    </row>`;
};

const days = (rows) => {
  const out = [];
  for (const r of rows) {
    if (r.day !== out.at(-1)?.day) out.push({ id: `day-${r.day}`, day: r.day });
    out.push(r);
  }
  return out;
};

function list() {
  if (!st) {
    return err ? html`<screen title="Webhooks" style="list" large>
        <empty icon="cloud" title="Not loaded" text=${err}><button role="primary" icon="refresh" @tap=${load}>Try again</button></empty></screen>`
      : html`<screen title="Webhooks" style="scroll" large><stack gap="l">${Array.from({ length: 9 }, () => html`<skeleton kind="row"/>`)}</stack></screen>`;
  }
  const hooks = st.hooks || [], rows = M.rows(st, filter), chips = M.chips(st), all = filter === 'all';
  if (!all && !chips.some((c) => c.value === filter)) { filter = 'all'; return list(); }
  return html`
    <screen title="Webhooks" style="list" large refreshable refreshing=${refreshing} @refresh=${() => { refreshing = true; paint(); load(); }}>
      ${may() ? html`<toolbar><button icon="plus" shortcut="cmd+n" @tap=${() => { creating = blank(); paint(); }}>New endpoint</button>
        <menu icon="ellipsis" label="More"><toggle label="Keep what comes in" value=${!!st.keep} @change=${(e) => setKeep(e.value)}/></menu></toolbar>` : nothing}
      ${!hooks.length && !rows.length ? html`<empty icon="link" title="No endpoints yet">
        ${may() ? html`<button role="primary" icon="plus" @tap=${() => { creating = blank(); paint(); }}>New endpoint</button>` : nothing}</empty>` : html`
      ${chips.length ? html`<picker style="chips" value=${filter} options=${chips} @change=${(e) => { filter = e.value; keep(); paint(); }}/>` : nothing}
      <list style="plain">
        ${err ? html`<notice tone="danger" title="Not up to date" text=${err}><button @tap=${load}>Try again</button></notice>` : nothing}
        ${all && hooks.length ? M.setup(st, self).map((s) => html`<notice tone="warn" title=${s.title} text=${s.text}><button icon="copy" copy=${s.cmd}>Copy command</button></notice>`) : nothing}
        ${all && hooks.length ? html`<section title="Endpoints">${repeat(hooks, (h) => h.id, hookRow)}</section>` : nothing}
        ${rows.length ? html`<section title=${all ? 'Deliveries' : nothing}>${repeat(days(rows), (r) => r.id, (r) => (r.state ? deliveryRow(r) : html`<separator at=${r.day}/>`))}</section>`
          : (st.agents || []).length && may() && hooks.some((h) => h.enabled) ? html`<section title="Deliveries">
              <button icon="play" ?busy=${!!busy} @tap=${() => test(hooks.find((h) => h.enabled))}>Send a test</button></section>` : nothing}
      </list>`}
    </screen>`;
}

// ── a delivery ──────────────────────────────────────────────────────────────
function deliveryScreen(id) {
  const r = M.rows(st).find((x) => x.id === id);
  if (!r) return html`<screen title="Delivery"><empty icon="inbox" title="No longer kept"/></screen>`;
  if (r.d.kept && !ones[id]) read(id);
  const one = ones[id], b = M.body(one?.delivery ? one : null), h = r.hook, not = M.unkept(st, r);
  const kv = [
    r.d.from && { label: 'From', value: r.d.from, action: { copy: r.d.from } },
    r.d.size && { label: 'Size', value: M.size(r.d.size) },
    r.d.eventId && { label: 'Event id', value: r.d.eventId.replace(`${r.d.hook}:`, ''), mono: true, action: { copy: r.d.eventId } },
    one?.query && { label: 'Query', value: one.query, mono: true, action: { copy: one.query } },
  ].filter(Boolean);
  const again = r.d.kept && may() && h;
  return html`
    <screen title=${r.title} style="form">
      ${again ? html`<toolbar place="bottom">
        <button ?disabled=${!b.text} copy=${b.text}>Copy body</button>
        <button style="filled" ?busy=${busy === id} @tap=${() => sendAgain(r.d)}>Send again</button>
      </toolbar>` : nothing}
      <section>
        <row icon=${r.state.icon} tone=${r.state.tone} title=${r.state.text} subtitle=${r.text || nothing} subtitleLines="3" badge=${r.d.count > 1 ? `${r.d.count} times` : nothing}/>
        <row title="Received" detailAt=${r.at} detailFormat="datetime"/>
        ${h ? html`<row title="Endpoint" detail=${h.name} nav @tap=${() => push('hook', h.id)}/>` : html`<row title="Endpoint" detail="Removed"/>`}
      </section>
      ${kv.length ? html`<section><kv rows=${kv}/></section>` : nothing}
      ${not ? html`<section title="Body" footer=${not.offer ? M.KEPT : nothing}>
          <row icon="inbox" tone="muted" title="Not kept" subtitle=${not.why || nothing}/>
          ${not.offer ? html`<button icon="history" ?busy=${busy === 'keep'} @tap=${() => setKeep(true)}>Keep what comes in</button>` : nothing}</section>` : nothing}
      ${!r.d.kept ? nothing : one?.error ? html`<notice tone="danger" title="Not loaded" text=${one.error}><button @tap=${() => { delete ones[id]; paint(); }}>Try again</button></notice>`
        : !one?.delivery ? html`<section title="Body"><skeleton lines="8"/></section>`
          : html`
            <section title="Body" badge=${b.text ? b.kind : nothing}>${b.text ? html`<code text=${b.text} copy/>` : html`<text tone="muted">Empty</text>`}</section>
            ${one.headers?.length ? html`<section title="Headers" badge=${String(one.headers.length)} collapsible collapsed>
              <kv rows=${one.headers.map((x) => ({ label: x.name, value: x.value, mono: true, action: { copy: x.value } }))}/></section>` : nothing}`}
    </screen>`;
}

// ── an endpoint ─────────────────────────────────────────────────────────────
function hookScreen(id) {
  const h = hookOf(id);
  if (!h) return html`<screen title="Endpoint"><empty icon="link" title="Removed"/></screen>`;
  const url = M.address(st, h), runs = triggers && M.takers(triggers, h), recent = M.rows(st, h.id).slice(0, 5);
  return html`
    <screen title=${h.name} subtitle=${M.about(h)} style="form">
      ${url ? html`<toolbar><button icon="share" @tap=${() => native.share({ url })}>Share address</button></toolbar>` : nothing}
      <section title="Address">
        ${url ? html`<code text=${url} wrap copy/>` : html`<notice tone="warn" title="Not public yet"><button icon="copy" copy=${M.setup(st, self).find((s) => s.id === 'host')?.cmd}>Copy command</button></notice>`}
        <toggle label="Takes deliveries" value=${h.enabled} ?disabled=${!may()} @change=${(e) => toggle(h, e.value)}/>
      </section>
      <section title="Runs">
        ${!runs ? html`<skeleton kind="row"/>` : runs.length ? repeat(runs, (t) => t.id, (t) => html`
            <row icon="bolt" title=${t.name} subtitle=${t.only ? `Only ${t.only}` : nothing} detail=${M.short(t.agent)} badge=${t.on ? nothing : 'Off'} badgeTone="muted"/>`)
          : html`<row icon="warning" tone="warn" title="No trigger takes these"/>`}
        ${may() ? html`<button icon="play" ?busy=${busy === h.id} ?disabled=${!h.enabled} @tap=${() => test(h)}>Send a test</button>` : nothing}
      </section>
      ${recent.length ? html`<section title="Recent">${repeat(recent, (r) => r.id, (r) => deliveryRow(r, true))}</section>` : nothing}
      ${may() ? html`<section>
        <button icon="key" confirm=${{ title: 'Make a new secret?', message: 'The old one stops working at once.', label: 'New secret' }} @tap=${() => rotate(h)}>New secret</button>
        <button role="destructive" icon="trash" confirm=${{ title: `Remove ${h.name}?`, message: 'Its address stops working for good.', label: 'Remove', destructive: true }} @tap=${() => remove(h)}>Remove endpoint</button>
      </section>` : nothing}
    </screen>`;
}

// ── sheets ──────────────────────────────────────────────────────────────────
function newSheet() {
  const c = creating;
  if (!c) return html`<sheet open=${false} title="New endpoint"/>`;
  const set = (k) => (e) => { c[k] = e.value; c.error = ''; paint(); };
  const problem = M.nameProblem(c.name, st?.hooks), agents = st?.agents || [];
  return html`
    <sheet open title="New endpoint" detents="fit" ?hold=${!!c.name.trim()} @dismiss=${() => { creating = null; paint(); }}
        @attempt=${async () => { if (await native.choose({ title: 'Discard this endpoint?', options: [{ id: 'yes', label: 'Discard', role: 'destructive' }] }) === 'yes') { creating = null; paint(); } }}>
      <toolbar><button role="primary" ?busy=${c.busy} ?disabled=${!c.name.trim() || !!problem} @tap=${create}>Create</button></toolbar>
      <section>
        <field label="Name" value=${c.name} placeholder="deploy" focus="new" capitalize="none" correct=${false} submit="done" error=${problem || c.error || nothing}
               @input=${set('name')} @submit=${() => { if (c.name.trim() && !problem) create(); }}/>
        <picker label="Sent by" style="segmented" value=${c.sender} options=${Object.entries(M.SENDERS).map(([value, s]) => ({ value, label: s.label }))} @change=${set('sender')}/>
        ${c.sender ? nothing : html`<picker label="Checked by" value=${c.auth} @change=${set('auth')}
          options=${[{ value: 'token', label: 'A token' }, { value: 'hmac', label: 'A signature' }]}
          tip=${{ text: 'A token is part of the address, or a Bearer header. A signature is an HMAC of the body in X-Hub-Signature-256.' }}/>`}
        ${agents.length > 1 ? html`<picker label="Goes to" value=${c.agent} @change=${set('agent')}
          options=${[{ value: '', label: 'Every agent' }, ...agents.map((a) => ({ value: a.provider, label: M.short(a.provider) }))]}/>` : nothing}
      </section>
    </sheet>`;
}
function secretSheet() {
  if (!secret) return html`<sheet open=${false} title="Secret"/>`;
  const { hook: h, secret: s } = secret, url = M.withToken(M.address(st, h), s), token = h.auth === 'token';
  const copied = () => { secret.copied = true; paint(); };
  const main = token && url ? { label: 'Address with its token', text: url } : { label: 'Secret', text: s };
  return html`
    <sheet open title=${h.name} detents="fit" ?hold=${!secret.copied} @attempt=${closeSecret} @dismiss=${() => { secret = null; paint(); }}>
      <toolbar><button @tap=${closeSecret}>Done</button></toolbar>
      <section title=${main.label} footer="Shown this once">
        <code text=${main.text} wrap/>
      </section>
      <section>
        <button role="primary" icon="copy" copy=${main.text} @tap=${copied}>${secret.copied ? 'Copied' : token && url ? 'Copy address' : 'Copy secret'}</button>
        <button icon="share" @tap=${async () => { if (await native.share({ text: main.text })) copied(); }}>Share…</button>
      </section>
    </sheet>`;
}

// ── the whole ───────────────────────────────────────────────────────────────
function paint() {
  // beside the list (an iPad) something is always open: the newest delivery, where nothing was chosen
  const first = native.width === 'regular' && st && M.rows(st, filter)[0];
  const shown = stack.length ? stack : first ? [{ kind: 'delivery', id: first.id }] : [];
  front = native.width === 'regular' ? shown[0]?.id ?? '' : '';
  render(html`
    <split detail=${stack.length > 0} @close=${() => popTo(0)}>
      ${list()}
      <nav @pop=${(e) => popTo(Math.max(1, Number(e.depth) || 1))}>
        ${shown.length ? repeat(shown, (s, i) => `${i}:${s.kind}:${s.id}`, (s) => (s.kind === 'hook' ? hookScreen(s.id) : deliveryScreen(s.id)))
          : html`<screen title=""><empty icon="link" title="Nothing open"/></screen>`}
      </nav>
    </split>
    ${newSheet()}
    ${secretSheet()}`);
  native.meta({ badge: null });
}

const was = native.state;
if (was && Array.isArray(was.stack)) { stack = was.stack; filter = was.filter || 'all'; }
if (!linked()) opened();
window.addEventListener('hashchange', linked);
native.on('width', paint);
native.on('changed', load);
peekCached('/hooks').then((kept) => { if (kept && !st) { st = kept.data; paint(); } });
load();
