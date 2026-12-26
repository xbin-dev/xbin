// native/main.js — sandbox-terminal in the app: the sandboxes shared with
// the tile, what runs first; one with its ssh command and its terminals, each
// opened on the whole screen; the person's SSH keys. A terminal is a page of
// the tile (../term.html) that dials the sandbox's manager with the tile's
// frame token, as the web page does, so the manager checks the person
// themselves and nothing is relayed. The words are ../sbxterm.js's (the
// page's too) and ../model.js's, the calls API.md's.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { api, selfApi, cachedApi, peekCached, jbody } from '/vendor/bx-kit.js';
import * as T from '../sbxterm.js';
import * as M from '../model.js';

const self = xbin.self;
const eps = xbin.iface?.('sandboxes')?.endpoints || [];
const link = T.browserURL(document.querySelector('meta[name="xbin-ws-origin"]')?.getAttribute('content') || '', globalThis.location && location.href);

let me = null, list = null, keys = null, err = '', refreshing = false, query = '';
let sessions = [], everyone = null, whose = 'mine';   // the keys screen's: live SSH sessions; everyone's keys (a manager)
let stack = [];                       // what is open over the list: {kind: 'box' | 'term' | 'keys', id, eid, n}
let adding = null, addr = null, shells = 0, front = '';
const execs = {};                     // sandbox key → what its manager says runs in it

const say = (text, icon, tone) => { if (native.supports('toast')) native.toast({ text, icon, tone }); };
const ro = () => !!me?.viewedBy;
async function load() {
  try {
    const [m, l, k] = await Promise.all([cachedApi('/me'), cachedApi('/sandboxes'), selfApi('/keys')]);
    me = m.data; list = l.data; keys = k.keys || []; err = '';
    native.ready();
  } catch (e) { err = String(e.message ?? e); }
  refreshing = false; paint();
  if (stack.some((s) => s.kind === 'keys')) readKeys();      // (whose keys there are to see depends on who one is)
  await Promise.all((list?.sandboxes || []).filter((s) => s.tty && s.state === 'running').map(readExecs));
  paint();
}
async function readExecs(s) {
  const ep = T.endpointOf(eps, s.provider);
  if (!ep) return;
  try { execs[T.keyOf(s)] = (await api(T.execsURL(ep, s.id)))?.execs || []; } catch { /* what was read stands */ }
}
async function act(fn, done, icon = 'check') {
  try { await fn(); native.haptic('success'); if (done) say(done, icon); return true; } catch (e) { native.haptic('error'); say(String(e.message ?? e), 'error', 'danger'); return false; } finally { paint(); }
}

// ── where one is ────────────────────────────────────────────────────────────
const keep = () => { try { native.saveState({ stack: stack.filter((s) => s.kind !== 'term' || s.eid) }); } catch { /* no app */ } };
const push = (s) => { stack = [...stack, s]; keep(); paint(); if (s.kind === 'keys' && me) readKeys(); };
function popTo(n) {
  const left = stack.slice(n);
  stack = stack.slice(0, n); keep(); paint();
  if (left.some((s) => s.kind === 'term')) load();       // its shell runs on: the list says so
}
function linked() {
  const h = location.hash.slice(1), s = new URLSearchParams(h).get('s');
  if (h === 'keys') { stack = []; push({ kind: 'keys', id: '' }); } else if (s) stack = [{ kind: 'box', id: s }]; else return false;
  paint();
  return true;
}
async function openBrowser() {
  if (link && await native.open(link).then((r) => r !== false, () => false)) return;
  if (link && await native.copy(link).catch(() => false)) say('Address copied', 'copy');
}

// ── what is done ────────────────────────────────────────────────────────────
const end = (r, x) => act(async () => {
  const ep = T.endpointOf(eps, r.provider);
  try { await api(T.execURL(ep, r.id, x.id), { method: 'DELETE' }); } catch (e) { if (!/no such|error 40[49]/i.test(e.message)) throw e; }
  await readExecs(r);
}, `Ended terminal ${x.n}`, 'stop');
async function readKeys() {
  try {
    sessions = (await selfApi('/sessions')).sessions || [];
    if (me?.manager && !ro()) everyone = (await selfApi('/keys?all=1')).keys || [];
  } catch { /* the screen has its keys */ }
  paint();
}
const removeKey = (k) => act(async () => {
  await selfApi(`/keys/${encodeURIComponent(k.id)}`, { method: 'DELETE' });
  keys = keys.filter((x) => x.id !== k.id);
  if (everyone) everyone = everyone.filter((x) => x.id !== k.id);
}, `Removed ${k.name}`, 'trash');
async function addKey() {
  adding.error = T.keyCheck(adding.key);
  if (adding.error) return paint();
  adding.busy = true; paint();
  try {
    const k = await selfApi('/keys', jbody({ publicKey: adding.key.trim(), name: adding.name.trim() }, 'POST'));
    keys = (await selfApi('/keys')).keys || [];
    adding = null; native.haptic('success'); say(`Added ${k.name || k.type}`, 'key');
  } catch (e) { adding.busy = false; adding.error = String(e.message ?? e); }
  paint();
}
const saveAddr = () => act(async () => { await selfApi('/settings', jbody({ sshAddress: addr.trim() }, 'PUT')); me = await selfApi('/me'); addr = null; }, 'Saved');

// ── the list ────────────────────────────────────────────────────────────────
const groups = () => T.withSSH(T.groups(list, { eps, me, execs }), me?.ssh);
const boxOf = (id) => groups().flatMap((g) => g.rows).find((r) => r.key === id) || null;
const openShell = (r, eid = '') => push({ kind: 'term', id: r.key, eid, n: eid ? 0 : ++shells });

const boxRow = (r) => {
  const w = M.row(r);
  return html`
    <row icon=${w.icon} tone=${w.tone} title=${r.name} titleLines="1" subtitle=${w.state} subtitleLines="1" detail=${w.whose || nothing} detailPlace="title"
         live=${r.busy ? 'work' : nothing} ?selected=${front === r.key} @tap=${() => { stack = []; push({ kind: 'box', id: r.key }); }}>
      ${r.open.ok ? html`<actions edge="leading" full menu="press"><button icon="terminal" tone="accent" @tap=${() => { stack = [{ kind: 'box', id: r.key }]; openShell(r); }}>Terminal</button></actions>` : nothing}
      ${r.ssh ? html`<actions menu="press"><button icon="copy" copy=${r.ssh}>Copy ssh command</button></actions>` : nothing}
    </row>`;
};
function home() {
  const title = 'Sandboxes';
  if (!list) {
    return err ? html`<screen title=${title} style="list" large><empty icon="cloud" title="Not loaded" text=${err}><button role="primary" icon="refresh" @tap=${load}>Try again</button></empty></screen>`
      : html`<screen title=${title} style="scroll" large><stack gap="l">${Array.from({ length: 7 }, () => html`<skeleton kind="row"/>`)}</stack></screen>`;
  }
  const gs = groups(), many = gs.length > 1, none = M.empty(list, self), all = gs.reduce((a, g) => a + g.rows.length, 0);
  return html`
    <screen title=${title} style="list" large refreshable refreshing=${refreshing} @refresh=${() => { refreshing = true; paint(); load(); }}
        search=${all > 7 || query ? query : nothing} searchPlaceholder="Search sandboxes" @search=${(e) => { query = e.value; paint(); }}>
      <toolbar><button icon="key" @tap=${() => { stack = []; push({ kind: 'keys', id: '' }); }}>SSH keys</button></toolbar>
      ${none ? html`<empty icon="box" title=${none.title} text=${none.text || nothing}>
          ${none.cmd ? html`<button icon="copy" copy=${none.cmd}>Copy command</button>` : html`<button icon="refresh" @tap=${load}>Try again</button>`}</empty>
          ${none.failed ? gs.map((g) => html`<notice key=${g.provider} tone="danger" title=${g.title} text=${g.error}/>`) : nothing}` : html`
      <list style="plain">
        ${err ? html`<notice tone="danger" title="Not up to date" text=${err}><button @tap=${load}>Try again</button></notice>` : nothing}
        ${gs.map((g) => {
          const rows = M.order(g.rows).filter((r) => M.matches(r, query));
          return g.error ? html`<notice key=${g.provider} tone="warn" title=${`${g.title} doesn't answer`} text=${g.error}/>`
            : rows.length ? html`<section key=${g.provider} title=${many ? g.title : nothing}>${repeat(rows, (r) => r.key, boxRow)}</section>` : nothing;
        })}
      </list>`}
    </screen>`;
}

// ── a sandbox, its terminal ─────────────────────────────────────────────────
function boxScreen(id) {
  const r = list && boxOf(id);
  if (!r) return html`<screen title=${id.split('|')[1] || 'Sandbox'}>${list ? html`<empty icon="box" title="No longer shared with you"/>` : html`<skeleton lines="6"/>`}</screen>`;
  const w = M.row(r), why = M.closed(r);
  return html`
    <screen title=${r.name} style="form" refreshable @refresh=${load}>
      <section>
        <row icon=${w.icon} tone=${w.tone} title=${w.state} subtitle=${why && r.state === 'archived' ? why : nothing} live=${r.busy ? 'work' : nothing}/>
        ${r.open.ok ? html`<button role="primary" icon="terminal" @tap=${() => openShell(r)}>${r.state === 'stopped' ? 'Start it and open a terminal' : 'New terminal'}</button>`
          : why && r.state !== 'archived' ? html`<row icon="lock" title=${why}/>` : nothing}
      </section>
      ${r.running.length ? html`<section title="Open terminals">${repeat(r.running, (x) => x.id, (x) => html`
        <row icon="terminal" title=${`Terminal ${x.n}`} subtitle=${x.cwd ? T.shortPath(x.cwd) : nothing} detailAt=${x.started || nothing} detailPlace="title" nav @tap=${r.open.ok ? () => openShell(r, x.id) : nothing}>
          ${ro() ? nothing : html`<actions menu="press"><button role="destructive" icon="stop"
            confirm=${{ title: `End terminal ${x.n}?`, message: 'What runs in it stops.', label: 'End', destructive: true }} @tap=${() => end(r, x)}>End</button></actions>`}
        </row>`)}</section>` : nothing}
      ${r.ssh && r.state !== 'archived' ? html`<section title="From a computer"><code text=${r.ssh} wrap copy/></section>` : nothing}
      <section><kv rows=${M.facts(r)}/></section>
      ${link ? html`<section><button icon="external" @tap=${openBrowser}>Open in the browser</button></section>` : nothing}
    </screen>`;
}
function termScreen(s) {
  const r = list && boxOf(s.id), x = r?.running.find((y) => y.id === s.eid);
  return html`
    <screen title=${x ? `Terminal ${x.n}` : r ? 'New terminal' : 'Terminal'} style="scroll">
      ${x && !ro() ? html`<toolbar><button role="destructive" confirm=${{ title: 'End this terminal?', message: 'What runs in it stops.', label: 'End', destructive: true }}
        @tap=${async () => { if (await end(r, x)) popTo(stack.length - 1); }}>End</button></toolbar>` : nothing}
      <canvas src=${T.termPage(s.id, s.eid, s.n)} fill height="xl"/>
    </screen>`;
}

// ── SSH keys ────────────────────────────────────────────────────────────────
function keysScreen() {
  const s = M.ssh(me, self), hk = me?.ssh?.hostKey, kh = T.knownHosts(me?.ssh), all = whose === 'all' && everyone;
  const rows = (all ? everyone : keys || []).map((k) => M.key(k));
  return html`
    <screen title="SSH keys" style="form" refreshable @refresh=${() => { load(); readKeys(); }}>
      ${ro() ? nothing : html`<toolbar><button icon="plus" @tap=${() => { adding = { key: '', name: '', error: '', busy: false }; paint(); }}>Add a key</button></toolbar>`}
      ${s.ready ? nothing : html`<notice tone=${s.tone} title=${s.title} text=${s.text || nothing}>${s.cmd ? html`<button icon="copy" copy=${s.cmd}>Copy command</button>` : nothing}</notice>`}
      ${everyone && everyone.some((k) => k.user !== me?.user) ? html`<picker style="segmented" value=${whose} options=${[{ value: 'mine', label: 'Mine' }, { value: 'all', label: 'Everyone\'s' }]}
        @change=${(e) => { whose = e.value; paint(); }}/>` : nothing}
      ${keys === null ? html`<section><skeleton lines="3"/></section>` : rows.length ? html`<section>${repeat(rows, (k) => k.id, (k) => html`
        <row icon="key" tone=${k.off ? 'warn' : nothing} title=${all ? k.user : k.name} titleLines="1" subtitle=${all ? `${k.name}, ${k.short}` : k.short} subtitleLines="1" mono=${all ? nothing : 'subtitle'}
             detailAt=${k.usedAt || nothing} detail=${k.usedAt ? nothing : 'Never used'} detailPlace="title" chips=${k.off ? [{ text: 'Lost access', tone: 'warn' }] : nothing}>
          ${ro() ? nothing : html`<actions menu="press"><button role="destructive" icon="trash"
            confirm=${{ title: `Remove ${all ? `${k.user}'s key ` : ''}${k.name}?`, message: 'Its SSH connections end now.', label: 'Remove', destructive: true }} @tap=${() => removeKey(k)}>Remove</button></actions>`}
        </row>`)}</section>`
        : html`<empty icon="key" title="No key yet">${ro() ? nothing : html`<button role="primary" icon="plus" @tap=${() => { adding = { key: '', name: '', error: '', busy: false }; paint(); }}>Add a key</button>`}</empty>`}
      ${sessions.length ? html`<section title="Connected now">${sessions.map((x) => html`<row key=${`${x.login}:${x.started}`} icon="terminal" title=${x.name || x.login} subtitle=${`From ${x.remote}`} detailAt=${x.started} detailPlace="title"/>`)}</section>` : nothing}
      ${me?.manager && !ro() ? html`<section title="Address people use">
        <field value=${addr ?? me.ssh?.address ?? ''} placeholder="sbx.example.com:2222" capitalize="none" correct=${false} submit="done" error=${addr !== null && !M.addressOK(addr) ? 'A host, or host:port' : nothing}
               @input=${(e) => { addr = e.value; paint(); }}/>
        ${addr !== null && addr.trim() !== (me.ssh?.address || '') ? html`<button role="primary" ?disabled=${!M.addressOK(addr)} @tap=${saveAddr}>Save</button>` : nothing}</section>` : nothing}
      ${hk ? html`<section title="Host key"><kv rows=${[{ label: hk.type, value: hk.fingerprint.replace(/^SHA256:/, ''), mono: true, action: { copy: hk.fingerprint } },
        kh && { label: 'For known_hosts', value: kh, mono: true, action: { copy: kh } }].filter(Boolean)}/></section>` : nothing}
    </screen>`;
}
function addSheet() {
  const a = adding;
  if (!a) return html`<sheet open=${false} title="Add a key"/>`;
  const set = (k) => (e) => { a[k] = e.value; a.error = ''; paint(); };
  return html`
    <sheet open title="Add a key" detents="fit" ?hold=${!!a.key.trim()} @dismiss=${() => { adding = null; paint(); }}
        @attempt=${async () => { if (await native.choose({ title: 'Discard this key?', options: [{ id: 'yes', label: 'Discard', role: 'destructive' }] }) === 'yes') { adding = null; paint(); } }}>
      <toolbar><button role="primary" ?busy=${a.busy} ?disabled=${!a.key.trim()} @tap=${addKey}>Add</button></toolbar>
      <section>
        <field label="Public key" kind="multiline" mono minLines="3" maxLines="6" value=${a.key} placeholder="ssh-ed25519 AAAA… you@laptop" focus="key" capitalize="none" correct=${false} error=${a.error || nothing} @input=${set('key')}/>
        <field label="Name" inline value=${a.name} placeholder="Laptop" @input=${set('name')}/>
      </section>
    </sheet>`;
}

const TPL = { box: (s) => boxScreen(s.id), term: termScreen, keys: keysScreen };
function paint() {
  const wide = native.width === 'regular', first = wide && !stack.length && list ? M.order(groups().flatMap((g) => g.rows))[0]?.key : '';
  const shown = stack.length ? stack : first ? [{ kind: 'box', id: first }] : [];
  front = wide && shown[0]?.kind === 'box' ? shown[0].id : '';
  render(html`
    <split detail=${stack.length > 0} @close=${() => popTo(0)}>
      ${home()}
      <nav @pop=${(e) => popTo(Math.max(1, Number(e.depth) || 1))}>
        ${shown.length ? repeat(shown, (s, i) => `${i}:${s.kind}:${s.id}:${s.eid || ''}${s.n || ''}`, (s) => TPL[s.kind](s)) : html`<screen title=""><empty icon="box" title="Nothing open"/></screen>`}
      </nav>
    </split>
    ${addSheet()}`);
}

if (Array.isArray(native.state?.stack)) stack = native.state.stack.filter((s) => TPL[s.kind]);
if (!linked()) paint();
window.addEventListener('hashchange', linked);
native.on('width', paint);
peekCached('/me').then((k) => { if (k && !me) { me = k.data; paint(); } });
peekCached('/sandboxes').then((k) => { if (k && !list) { list = k.data; paint(); } });
load();
document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') load(); });
