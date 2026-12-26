// native/main.js — public HTTPS in the app: how it is as a whole, then the
// sites, what fails first; a site with its certificate, whose tile it is and
// what went wrong in full. The settings are a sheet. The words are
// ../model.js's, the calls API.md's.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { selfApi as api, cachedApi, peekCached, jbody } from '/vendor/bx-kit.js';
import * as M from '../model.js';

const self = xbin.self;
let st = null, err = '', refreshing = false, query = '', open = '', front = '';
let set = null;                      // the settings sheet: {mode, email, busy, error}

async function load() {
  try { st = (await cachedApi('/state')).data; err = ''; native.ready(); } catch (e) { err = String(e.message ?? e); }
  refreshing = false; paint();
}
const settings = () => { set = { mode: M.mode(st.settings), email: st.settings?.email || '', busy: false, error: '' }; paint(); };
async function save() {
  set.busy = true; set.error = ''; paint();
  try {
    await api('/settings', jbody(M.settingsOf(set.mode, set.email), 'POST'));
    set = null; native.haptic('success');
    if (native.supports('toast')) native.toast({ text: 'Saved', icon: 'check' });
    setTimeout(load, 700);          // it starts again with them
  } catch (e) { set.busy = false; set.error = String(e.message ?? e); }
  paint();
}
function go(host) { open = host; try { native.saveState({ open }); } catch { /* no app */ } paint(); }
function linked() {
  const h = location.hash.slice(1);
  const host = new URLSearchParams(h).get('host');
  if (host) go(host);
  return !!host;
}
const dirty = () => set.mode !== M.mode(st.settings) || set.email.trim() !== (st.settings?.email || '');

const row = (r) => html`
  <row icon=${r.state.icon} tone=${r.state.tone} title=${r.host} titleLines="1" subtitle=${r.trouble ? M.why(r.trouble.text) : r.tile} subtitleLines="1"
       detail=${r.state.ok && r.cert ? M.left(r) : nothing} detailPlace="title" chips=${r.state.word ? [{ text: r.state.word, tone: r.state.tone }] : nothing} ?selected=${front === r.host} @tap=${() => go(r.host)}>
    <actions edge="leading" full menu="press"><button icon="copy" tone="accent" copy=${`https://${r.host}`}>Copy address</button></actions>
    <actions menu="press"><button icon="share" @tap=${() => native.share({ url: `https://${r.host}` })}>Share</button></actions>
  </row>`;

function list() {
  const title = 'Public HTTPS';
  if (!st) {
    return err ? html`<screen title=${title} style="list" large>
        <empty icon="cloud" title="Not loaded" text=${err}><button role="primary" icon="refresh" @tap=${load}>Try again</button></empty></screen>`
      : html`<screen title=${title} style="scroll" large><stack gap="l">${Array.from({ length: 8 }, () => html`<skeleton kind="row"/>`)}</stack></screen>`;
  }
  const all = M.routes(st), rs = all.filter((r) => M.matches(r, query)), o = M.overall(st), extra = query ? [] : M.loose(st);
  const whole = o.ok ? html`<row icon=${o.icon} tone=${o.tone} title=${o.title} subtitle=${o.text || nothing}/>`
    : html`<notice tone=${o.tone} title=${o.title} text=${o.text || nothing}>${o.fix && st.mayChange ? html`<button icon="mail" @tap=${settings}>Set the email</button>` : nothing}</notice>`;
  return html`
    <screen title=${title} style="list" large refreshable refreshing=${refreshing} @refresh=${() => { refreshing = true; paint(); load(); }}
        search=${all.length > 7 || query ? query : nothing} searchPlaceholder="Site or tile" @search=${(e) => { query = e.value; paint(); }}>
      ${st.mayChange ? html`<toolbar><button icon="gear" @tap=${settings}>Settings</button></toolbar>` : nothing}
      ${!rs.length && !extra.length ? html`${query || o.ok ? nothing : whole}
        <empty icon=${query ? 'search' : 'globe'} title=${query ? 'Nothing found' : 'No site yet'}>${query ? nothing : html`<button icon="copy" copy=${`bx expose <tile> web=${self} --host www.example.com`}>Copy command</button>`}</empty>` : html`
      <list style="plain">
        ${err ? html`<notice tone="danger" title="Not up to date" text=${err}><button @tap=${load}>Try again</button></notice>` : nothing}
        ${query ? nothing : whole}
        ${rs.length ? html`<section title="Sites" badge=${String(rs.length)}>${repeat(rs, (r) => r.host, row)}</section>` : nothing}
        ${extra.length ? html`<section title="Errors">${extra.map((t, i) => html`<row key=${i} icon="error" tone="danger" title=${M.why(t.text) === 'It failed' ? t.text : M.why(t.text)} titleLines="3"
            subtitle=${t.host || nothing} detailAt=${t.at} detailPlace="title" badge=${t.count > 1 ? `${t.count} times` : nothing} badgeTone="danger"/>`)}</section>` : nothing}
      </list>`}
    </screen>`;
}

function site(host) {
  const r = st && M.routes(st).find((x) => x.host === host);
  if (!r) return html`<screen title=${host}>${st ? html`<empty icon="globe" title="No longer published"/>` : html`<skeleton lines="6"/>`}</screen>`;
  const url = `${st.settings?.noTls ? 'http' : 'https'}://${host}`, c = r.cert;
  return html`
    <screen title=${host} style="form">
      <toolbar><button icon="share" @tap=${() => native.share({ url })}>Share</button></toolbar>
      <section>
        <row icon=${r.state.icon} tone=${r.state.tone} title=${r.state.word || (c ? 'Certificate is good' : 'Served over plain HTTP')} subtitle=${r.trouble ? M.why(r.trouble.text) : nothing}/>
        ${c ? html`<row title="Until" detailAt=${c.until} detailFormat="date"/><row title="From" detailAt=${c.from} detailFormat="date"/><row title="Issued by" detail=${c.issuer}/>` : nothing}
      </section>
      ${r.trouble ? html`<section title="What went wrong" badge=${r.trouble.count > 1 ? `${r.trouble.count} times` : nothing}>
        <row title="Last" detailAt=${r.trouble.at}/><code text=${r.trouble.text} wrap copy/></section>` : nothing}
      <section>
        <kv rows=${[{ label: 'Address', value: url, action: { copy: url } }, { label: 'Tile', value: r.tile, mono: true, action: { copy: r.tile } }, { label: 'Served as', value: r.slot, mono: true },
          r.zone && { label: 'Zone', value: r.zone }].filter(Boolean)}/>
      </section>
    </screen>`;
}

function sheet() {
  if (!set) return html`<sheet open=${false} title="Settings"/>`;
  return html`
    <sheet open title="Settings" detents="fit" ?hold=${dirty()} @dismiss=${() => { set = null; paint(); }}
        @attempt=${async () => { if (await native.choose({ title: 'Discard the changes?', options: [{ id: 'yes', label: 'Discard', role: 'destructive' }] }) === 'yes') { set = null; paint(); } }}>
      <toolbar><button role="primary" ?busy=${set.busy} ?disabled=${!dirty() || !M.emailOK(set.mode, set.email)} @tap=${save}>Save</button></toolbar>
      ${set.error ? html`<notice tone="danger" text=${set.error}/>` : nothing}
      <section>
        <picker label="Certificates" style="inline" value=${set.mode} @change=${(e) => { set.mode = e.value; paint(); }} options=${[
          { value: 'https', label: 'Let\'s Encrypt' }, { value: 'staging', label: 'Test certificates', detail: 'Browsers refuse them; no limit on how many' },
          { value: 'plain', label: 'None', detail: 'HTTPS ends in front of this tile' }]}/>
        ${set.mode === 'plain' ? nothing : html`<field label="Email" kind="email" autofill="email" value=${set.email} focus=${st.settings?.email ? nothing : 'email'} @input=${(e) => { set.email = e.value; paint(); }}
          tip=${{ text: 'Let\'s Encrypt writes to it when a certificate is about to end and wasn\'t renewed.' }}/>`}
      </section>
    </sheet>`;
}

function paint() {
  const wide = native.width === 'regular', shown = open || (wide && st ? M.routes(st)[0]?.host : '') || '';
  front = wide ? shown : '';
  render(html`
    <split detail=${!!open} @close=${() => go('')}>
      ${list()}
      ${shown ? site(shown) : html`<screen title=""><empty icon="globe" title="Nothing open"/></screen>`}
    </split>
    ${sheet()}`);
  const bad = st ? M.routes(st).filter((r) => !r.state.ok).length : 0;
  native.meta({ badge: bad ? String(bad) : null });
}

if (native.state?.open) open = native.state.open;
if (!linked()) paint();
window.addEventListener('hashchange', linked);
native.on('width', paint);
native.on('changed', load);
peekCached('/state').then((k) => { if (k && !st) { st = k.data; paint(); } });
(function loop() { load().finally(() => setTimeout(loop, document.visibilityState === 'visible' ? 10000 : 120000)); })();   // a certificate comes without a word
