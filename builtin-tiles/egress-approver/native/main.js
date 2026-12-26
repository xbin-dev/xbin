// native/main.js — the egress approver in the app. What waits is first, each
// with its answers under it: Allow, For an hour, Block, by a tap or a swipe,
// and Undo after. Then the rules, to look through and to take back. The
// words are ../model.js's, the calls API.md's. The backend says when
// something new asks (xbin.TileChanged); while the view is open it also
// reads the traffic every few seconds.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { selfApi, cachedApi, peekCached, jbody } from '/vendor/bx-kit.js';
import { norm } from '../fmt.js';
import * as M from '../model.js';

const self = xbin.self;
let st = null, err = '', refreshing = false, query = '', show = 'all';
let open = '', front = '';           // the address whose screen is open; whose stands beside the list (an iPad)
let offered = false;                 // "Be asked on your phone" was answered here
const owners = {};                   // ip → GET /detail
const may = () => !!st?.mayDecide;   // …answer: who may only open the tile looks on
let acts = 0;                        // decisions on their way: a read from before one is not shown

async function load() {
  const n = acts;
  try {
    const d = norm((await cachedApi('/state')).data);
    if (n === acts) st = d;
    err = ''; native.ready();
  } catch (e) { err = String(e.message ?? e); }
  refreshing = false;
  paint();
}

// ── answers ─────────────────────────────────────────────────────────────────
const DID = { approve: 'Allowed', deny: 'Blocked', forget: 'Rule removed' };
const ICON = { approve: 'check', deny: 'xmark', forget: 'trash' };
const TO = { approve: 'approved', deny: 'denied', forget: 'pending' };
async function send(cmd, ip, seconds) {
  acts++;
  st = M.moved(st, ip, TO[cmd], seconds ? Date.now() + seconds * 1000 : 0);
  if (cmd === 'forget' && !M.find(st, ip)?.v.lastSeen) st.pending = st.pending.filter((v) => v.ip !== ip);   // it waits only if it was seen
  paint();
  try { await selfApi(`/${cmd}`, jbody(seconds ? { ip, seconds } : { ip }, 'POST')); return true; } catch (e) {
    native.haptic('error');
    if (native.supports('toast')) native.toast({ text: `Not done: ${e.message ?? e}`, icon: 'error', tone: 'danger' });
    return false;
  } finally { acts++; load(); }
}
async function decide(cmd, v, last) {
  const was = M.find(st, v.ip), name = M.title(v);
  const back = () => {
    const left = was?.v.until ? Math.round((was.v.until - Date.now()) / 1000) : 0;
    return was?.kind === 'approved' ? send('approve', v.ip, Math.max(0, left)) : send(was?.kind === 'denied' ? 'deny' : 'forget', v.ip);
  };
  if (open === v.ip) go('');
  native.haptic(cmd === 'deny' ? 'warning' : 'success');
  const ok = await send(cmd, v.ip, last?.seconds);
  if (ok && native.supports('toast')) native.toast({ text: `${DID[cmd]}${last ? ` ${last.label.toLowerCase()}` : ''}: ${name}`, icon: ICON[cmd], undo: back });
}
async function tell(on) {
  st = { ...st, tell: on }; paint();
  try {
    await selfApi('/tell', jbody({ on }, 'PUT'));
    if (native.supports('toast')) native.toast({ text: on ? 'You are asked on your phone' : 'No longer asked on your phone', icon: on ? 'bell' : 'bell-off' });
  } catch (e) {
    st = { ...st, tell: !on };
    if (native.supports('toast')) native.toast({ text: String(e.message ?? e), icon: 'error', tone: 'danger' });
  }
  answeredOffer();
}
function answeredOffer() { offered = true; native.store.set('offered', true).catch(() => {}); paint(); }

// ── where one is ────────────────────────────────────────────────────────────
function go(ip) {
  open = ip;
  try { native.saveState({ open, show }); } catch { /* no app */ }
  if (ip && !owners[ip]) look(ip);
  paint();
}
async function look(ip) {
  owners[ip] = { loading: true };
  try { owners[ip] = await selfApi(`/detail?ip=${encodeURIComponent(ip)}`); } catch (e) { owners[ip] = { rdap: { error: String(e.message ?? e) } }; }
  paint();
}
function linked() {
  const ip = new URLSearchParams(location.hash.slice(1)).get('ip');
  if (ip) go(ip);
  return !!ip;
}

// ── the list ────────────────────────────────────────────────────────────────
const lasting = (v) => M.LASTS.map((l) => html`<button place="menu" icon="clock" @tap=${() => decide('approve', v, l)}>${`Allow ${l.label.toLowerCase()}`}</button>`);
const pendingRow = (v) => html`
  <row title=${M.title(v)} titleLines="2" detailAt=${v.lastSeen} detailPlace="title" subtitle=${M.asks(v)} subtitleLines="2" live=${may() ? 'needs' : nothing}
       text=${M.often(v) || nothing} textLines="1" ?selected=${front === v.ip} @tap=${() => go(v.ip)}>
    ${may() ? html`<stack axis="h" gap="s">
      <button style="filled" size="s" icon="check" @tap=${() => decide('approve', v)}>Allow</button>
      <button style="tinted" size="s" @tap=${() => decide('approve', v, M.LASTS[0])}>For an hour</button>
      <button style="tinted" size="s" tone="danger" @tap=${() => decide('deny', v)}>Block</button>
    </stack>
    <actions edge="leading" full menu="press"><button icon="check" tone="ok" @tap=${() => decide('approve', v)}>Allow</button>${lasting(v)}</actions>` : nothing}
    <actions full menu="press">${may() ? html`<button icon="xmark" tone="danger" @tap=${() => decide('deny', v)}>Block</button>` : nothing}
      <button place="menu" icon="copy" copy=${v.ip}>Copy address</button></actions>
  </row>`;
const ruleRow = (kind) => (v) => html`
  <row title=${M.title(v)} titleLines="1" subtitle=${v.name ? v.ip : M.claims(v) || nothing} subtitleLines="1" detailPlace="title"
       detailAt=${v.until || v.lastSeen || nothing} chips=${v.until ? [{ text: 'For a while', tone: 'accent' }] : nothing}
       ?selected=${front === v.ip} @tap=${() => go(v.ip)}>
    ${may() ? html`<actions edge="leading" full menu="press">${kind === 'approved'
      ? html`<button icon="xmark" tone="danger" @tap=${() => decide('deny', v)}>Block</button>`
      : html`<button icon="check" tone="ok" @tap=${() => decide('approve', v)}>Allow</button>`}</actions>` : nothing}
    <actions full menu="press">${may() ? html`<button icon="trash" tone="muted" @tap=${() => decide('forget', v)}>Remove rule</button>` : nothing}
      <button place="menu" icon="copy" copy=${v.ip}>Copy address</button></actions>
  </row>`;

function list() {
  if (!st) {
    return err ? html`<screen title="Egress" style="list" large>
        <empty icon="cloud" title="Not loaded" text=${err}><button role="primary" icon="refresh" @tap=${load}>Try again</button></empty></screen>`
      : html`<screen title="Egress" style="scroll" large><stack gap="l">${Array.from({ length: 9 }, () => html`<skeleton kind="row"/>`)}</stack></screen>`;
  }
  const chips = query ? [] : M.chips(st);
  const l = M.lists(st, { query, show: chips.length ? show : 'all' });
  const any = st.pending.length + st.approved.length + st.denied.length, found = l.pending.length + l.approved.length + l.denied.length;
  return html`
    <screen title="Egress" subtitle=${may() ? nothing : 'View only'} style="list" large refreshable refreshing=${refreshing} @refresh=${() => { refreshing = true; paint(); load(); }}
        search=${any > 6 || query ? query : nothing} searchPlaceholder="Name, address or port" @search=${(e) => { query = e.value; paint(); }}>
      ${may() ? html`<toolbar><button icon=${st.tell ? 'bell' : 'bell-off'} @tap=${() => tell(!st.tell)}>${st.tell ? 'Stop asking on my phone' : 'Ask me on my phone'}</button></toolbar>` : nothing}
      ${!any ? (st.clients ? html`<empty icon="shield" title="Nothing asks"/>`
          : html`<empty icon="network" title="No tile goes through here"><button icon="copy" copy=${`bx bind <tile> net=${self}`}>Copy command</button></empty>`)
        : !found ? html`<empty icon="search" title="Nothing found"/>` : html`
      ${chips.length && !l.pending.length ? picker(chips) : nothing}
      <list style="plain">
        ${err ? html`<notice tone="danger" title="Not up to date" text=${err}><button @tap=${load}>Try again</button></notice>` : nothing}
        ${!st.egressReady ? html`<notice tone="warn" title="No way out yet" text="What is allowed is still stopped here">${may() ? html`<button icon="copy" copy=${`bx bind ${self} net=internet`}>Copy command</button>` : nothing}</notice>` : nothing}
        ${may() && !st.tell && !offered && !query ? html`<notice tone="info" title="Be asked on your phone" @dismiss=${answeredOffer}><button @tap=${() => tell(true)}>Turn on</button></notice>` : nothing}
        ${l.pending.length ? html`<section title="Asking" badge=${String(l.pending.length)}>${repeat(l.pending, (v) => v.ip, pendingRow)}</section>` : nothing}
        ${l.approved.length ? html`<section title="Allowed" badge=${String(l.approved.length)}>${repeat(l.approved, (v) => v.ip, ruleRow('approved'))}</section>` : nothing}
        ${l.denied.length ? html`<section title="Blocked" badge=${String(l.denied.length)}>${repeat(l.denied, (v) => v.ip, ruleRow('denied'))}</section>` : nothing}
      </list>`}
    </screen>`;
}
const picker = (chips) => html`<picker style="chips" value=${show} options=${chips} @change=${(e) => { show = e.value; paint(); }}/>`;

// ── one destination ─────────────────────────────────────────────────────────
function screenOf(ip) {
  const f = st && M.find(st, ip);
  if (!f) return html`<screen title=${ip}>${st ? html`<empty icon="network" title="No longer asking"/>` : html`<skeleton lines="6"/>`}</screen>`;
  const { v, kind } = f, o = owners[ip], own = M.owner(o), ports = M.ports(v);
  return html`
    <screen title=${M.title(v)} style="form">
      ${may() ? html`<toolbar place="bottom">
        ${kind === 'denied' ? html`<button @tap=${() => decide('forget', v)}>Remove rule</button>` : html`<button role="destructive" @tap=${() => decide('deny', v)}>Block</button>`}
        ${kind === 'approved' ? html`<button @tap=${() => decide('forget', v)}>Remove rule</button>`
          : html`<menu label="Allow" style="filled" @tap=${() => decide('approve', v)}>${M.LASTS.map((l) => html`<button icon="clock" @tap=${() => decide('approve', v, l)}>${l.label}</button>`)}</menu>`}
      </toolbar>` : nothing}
      <section>
        ${kind === 'pending' ? html`<row icon="hand" tone="warn" title="Waits for an answer" subtitle=${M.often(v) || nothing}/>`
          : html`<row icon=${kind === 'approved' ? 'check-circle' : 'xmark'} tone=${kind === 'approved' ? 'ok' : 'danger'} title=${kind === 'approved' ? 'Allowed' : 'Blocked'}
              subtitle=${v.by ? `By ${v.by}` : nothing} detailAt=${v.at || nothing} detailFormat="date"/>`}
        ${v.until ? html`<row title="Asks again" detailAt=${v.until}/>` : nothing}
      </section>
      <section>
        <kv rows=${[
          { label: 'Address', value: v.ip, mono: true, action: { copy: v.ip } },
          ports.length && { label: 'Asked for', value: ports.join(', ') },
          M.traffic(v) && { label: 'Traffic', value: M.traffic(v) }].filter(Boolean)}/>
        ${v.firstSeen ? html`<row title="First seen" detailAt=${v.firstSeen} detailFormat="datetime"/><row title="Last seen" detailAt=${v.lastSeen}/>` : nothing}
      </section>
      <section title="Whose it is">
        ${!o || o.loading ? html`<skeleton lines="4"/>` : own.rows.length ? html`<kv rows=${own.rows}/>` : html`<text tone="muted">${own.error || 'Not known'}</text>`}
      </section>
    </screen>`;
}

function paint() {
  const wide = native.width === 'regular', first = wide && st && !open ? (st.pending[0] || st.approved[0])?.ip : '';
  const shown = open || first || '';
  front = wide ? shown : '';
  if (first && !owners[first]) look(first);
  render(html`
    <split detail=${!!open} @close=${() => go('')}>
      ${list()}
      ${shown ? screenOf(shown) : html`<screen title=""><empty icon="shield" title="Nothing open"/></screen>`}
    </split>`);
  const n = may() ? st.pending.length : 0;
  native.meta({ badge: n ? String(n) : null, live: n ? 'needs' : null });
}

const was = native.state;
if (was) { open = was.open || ''; show = was.show || 'all'; }
if (!linked()) go(open);
window.addEventListener('hashchange', linked);
native.on('width', paint);
native.on('changed', load);
native.store.get('offered').then((x) => { offered = !!x; paint(); }, () => {});
peekCached('/state').then((kept) => { if (kept && !st) { st = norm(kept.data); paint(); } });
(function loop() {           // the traffic and how often they try: while someone looks
  load().finally(() => setTimeout(loop, document.visibilityState === 'visible' ? 4000 : 60000));
})();
