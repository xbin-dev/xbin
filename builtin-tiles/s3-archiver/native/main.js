// native/main.js — the S3 archiver in the app: what failed first, then each
// tile with its newest backup, how many there are and how often they come; a
// tile with its versions. The bucket and its keys are the settings screen;
// saving asks the bucket, as on the page. Backing up now and the schedules
// are xbind's, for an admin: no tile may ask for them. The words are
// ../model.js's, the calls API.md's.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { selfApi, cachedApi, peekCached, jbody } from '/vendor/bx-kit.js';
import * as M from '../model.js';

const self = xbin.self;
let o = null, err = '', refreshing = false, query = '', open = '', front = '', all = false;   // open: a tile's key, or 'settings'
const lists = {};                     // key → {versions} | {error} | {loading}
let form = null;                      // {values, was, hasCreds, accessKey, secretKey, busy, result}

async function load(fresh = false) {
  try {
    o = fresh ? await selfApi('/overview?fresh=1') : (await cachedApi('/overview')).data;
    err = o.error || ''; native.ready();
  } catch (e) { err = String(e.message ?? e); }
  refreshing = false;
  if (o && !o.configured && !open) go('settings'); else paint();
}

// ── where one is ────────────────────────────────────────────────────────────
function go(to) {
  open = to; all = false;
  try { native.saveState({ open }); } catch { /* no app */ }
  if (to === 'settings') { if (!form) readForm(); } else form = null;
  paint();
}
async function readVersions(key) {
  lists[key] = { loading: true };
  try { lists[key] = await selfApi(`/archive/${encodeURIComponent(key)}/versions`); } catch (e) { lists[key] = { error: String(e.message ?? e) }; }
  paint();
}
function linked() {
  const h = location.hash.slice(1), key = new URLSearchParams(h).get('t');
  if (h === 'settings') go('settings'); else if (key) go(key); else return false;
  return true;
}

// ── the settings ────────────────────────────────────────────────────────────
async function readForm() {
  form = { values: null, busy: '', result: null, accessKey: '', secretKey: '' };
  try {
    const d = await selfApi('/config'), values = {};
    for (const k of M.FIELDS) values[k] = d.config?.[k] || '';
    if (form) Object.assign(form, { values, was: { ...values }, hasCreds: !!d.hasCreds });
  } catch (e) { if (form) form.error = String(e.message ?? e); }
  paint();
}
const setSecret = (key, value) => xbin.fetch(`/api/xbin/vault/${self}/${key}`, jbody({ value }, 'PUT')).then((r) => { if (!r.ok) throw new Error('The key couldn\'t be put in the vault'); });
const dirty = () => !!form?.values && (!!form.accessKey.trim() || !!form.secretKey || M.FIELDS.some((k) => form.values[k].trim() !== form.was[k]));
async function check() {
  form.busy = form.busy || 'check'; form.result = null; paint();
  try {
    const d = await selfApi('/check', { method: 'POST' });
    form.result = { ok: true, text: `${d.bucket} answers` };
    native.haptic('success');
  } catch (e) { form.result = { ok: false, text: String(e.message ?? e) }; native.haptic('error'); }
  form.busy = ''; paint();
}
async function save() {
  form.busy = 'save'; form.result = null; paint();
  try {
    const config = Object.fromEntries(M.FIELDS.map((k) => [k, form.values[k].trim()]));
    await selfApi('/config', jbody(config, 'PUT'));
    if (form.accessKey.trim()) await setSecret('accessKey', form.accessKey.trim());
    if (form.secretKey) await setSecret('secretKey', form.secretKey);
    Object.assign(form, { was: config, values: { ...config }, accessKey: '', secretKey: '', hasCreds: form.hasCreds || !!form.accessKey.trim() });
    await check();                    // saving always asks the bucket
    await load(true);
  } catch (e) { form.busy = ''; form.result = { ok: false, text: String(e.message ?? e) }; native.haptic('error'); paint(); }
}

// ── the list ────────────────────────────────────────────────────────────────
const tileRow = (k) => {
  const late = M.late(k);
  return html`
    <row title=${M.name(k)} titleLines="1" subtitle=${M.about(k)} subtitleLines="1" detailAt=${k.last} detailPlace="title" ?selected=${front === M.id(k)}
         chips=${late ? [{ text: 'Late', tone: 'warn' }] : nothing} @tap=${k.key ? () => go(k.key) : nothing}>
      <actions menu="press"><button icon="copy" copy=${k.tile || k.key}>Copy name</button></actions>
    </row>`;
};
const failRow = (f) => html`
  <row icon="error" tone="danger" title=${f.tile || f.key} titleLines="1" subtitle=${M.why(f.error)} subtitleLines="2" detailAt=${f.at} detailPlace="title"
       badge=${f.count > 1 ? `${f.count} times` : nothing} badgeTone="danger" @tap=${() => go(f.key)}/>`;

const trouble = () => html`<notice tone="danger" title=${M.why(err)} text=${err}>
  ${M.offline(err) ? html`<button icon="copy" copy=${`bx bind ${self} net=internet`}>Copy command</button>` : nothing}<button @tap=${() => load(true)}>Try again</button></notice>`;

function list() {
  const title = 'Backups';
  if (!o) {
    return err ? html`<screen title=${title} style="list" large>
        <empty icon="cloud" title="Not loaded" text=${err}><button role="primary" icon="refresh" @tap=${() => load()}>Try again</button></empty></screen>`
      : html`<screen title=${title} style="scroll" large><stack gap="l"><grid columns="2"><skeleton kind="stat"/><skeleton kind="stat"/></grid>${Array.from({ length: 7 }, () => html`<skeleton kind="row"/>`)}</stack></screen>`;
  }
  const gear = o.mayChange ? html`<toolbar><button icon="gear" @tap=${() => go('settings')}>Settings</button></toolbar>` : nothing;
  if (!o.configured) {
    return html`<screen title=${title} style="list" large>${gear}<empty icon="archive" title="No bucket yet">${o.mayChange ? html`<button role="primary" @tap=${() => go('settings')}>Set it up</button>` : nothing}</empty></screen>`;
  }
  if (!o.mayChange) return html`<screen title=${title} style="list" large><empty icon="lock" title=${o.bucket} text="Shown to people who manage this tile"/></screen>`;
  const tiles = (o.tiles || []).filter((k) => M.matches(k, query)), fails = query ? [] : o.failures || [];
  return html`
    <screen title=${title} style="list" large refreshable refreshing=${refreshing} @refresh=${() => { refreshing = true; paint(); load(true); }}
        search=${(o.tiles || []).length > 7 || query ? query : nothing} searchPlaceholder="Search tiles" @search=${(e) => { query = e.value; paint(); }}>
      ${gear}
      ${!tiles.length && !fails.length ? html`
        ${err ? trouble() : nothing}
        ${query ? html`<empty icon="search" title="Nothing found"/>` : err ? nothing : html`<empty icon="archive" title="Nothing backed up yet"><button icon="copy" copy=${`bx bind '*' @archive=${self}`}>Copy command</button></empty>`}` : html`
      <list style="plain">
        ${err ? trouble() : nothing}
        ${query ? nothing : html`<section><row icon="archive" title=${M.size(o.bytes)} subtitle=${`${tiles.length} ${tiles.length === 1 ? 'tile' : 'tiles'} in ${o.bucket}`} detailAt=${M.newest(o) || nothing}/></section>`}
        ${fails.length ? html`<section title="Failed" badge=${String(fails.length)}>${repeat(fails, (f) => f.key, failRow)}</section>` : nothing}
        ${tiles.length ? html`<section title="Tiles">${repeat(tiles, M.id, tileRow)}</section>` : nothing}
      </list>`}
    </screen>`;
}

// ── a tile ──────────────────────────────────────────────────────────────────
function tileScreen(key) {
  const k = (o?.tiles || []).find((x) => x.key === key), f = (o?.failures || []).find((x) => x.key === key), l = lists[key];
  const title = k ? M.name(k) : f?.tile || key;
  if (!o) return html`<screen title=${title}><skeleton lines="6"/></screen>`;
  if (k && !l) readVersions(key);
  const vs = M.versions(l?.versions), shown = all ? vs : vs.slice(0, 30);
  return html`
    <screen title=${title} style="form" refreshable @refresh=${() => { readVersions(key); load(true); }}>
      ${f ? html`<section title="Last failure" badge=${f.count > 1 ? `${f.count} times` : nothing}>
        <row icon="error" tone="danger" title=${M.why(f.error)} detailAt=${f.at}/><code text=${f.error} wrap copy/></section>` : nothing}
      ${k ? html`<section>
        <row title="Newest" detailAt=${k.last} badge=${M.late(k) ? 'Late' : nothing} badgeTone="warn"/>
        ${k.every ? html`<row title="They come" detail=${M.often(k.every).toLowerCase()}/>` : nothing}
        <row title="Kept" detail=${M.about(k)}/>
        ${k.people ? html`<row title="People's own data" detail=${String(k.people)}/>` : nothing}
      </section>` : nothing}
      ${!k ? (f ? nothing : html`<empty icon="archive" title="Nothing kept of it"/>`) : l?.error ? html`<notice tone="danger" title="Not loaded" text=${l.error}><button @tap=${() => readVersions(key)}>Try again</button></notice>`
        : html`<section title="Versions" badge=${vs.length ? String(vs.length) : nothing}>
          ${!l || l.loading ? [1, 2, 3, 4].map(() => html`<skeleton kind="text" lines="1"/>`) : repeat(shown, (v) => v.id, (v) => html`
            <row titleAt=${v.at} titleFormat="datetime" title="{time}" titleLines="1" detail=${v.size} subtitle=${v.delta || nothing}/>`)}
          ${vs.length > shown.length ? html`<button @tap=${() => { all = true; paint(); }}>${`All ${vs.length}`}</button>` : nothing}
        </section>`}
    </screen>`;
}

function settingsScreen() {
  const f = form, r = f?.result;
  if (!f?.values) return html`<screen title="Settings" style="form">${f?.error ? html`<notice tone="danger" text=${f.error}><button @tap=${readForm}>Try again</button></notice>` : html`<skeleton lines="8"/>`}</screen>`;
  const bad = M.problem(f.values), set = (k) => (e) => { f.values[k] = e.value; f.result = null; paint(); };
  const ready = f.values.endpoint.trim() && f.values.bucket.trim() && !bad.endpoint && !bad.bucket;
  return html`
    <screen title="Settings" style="form">
      <toolbar><button role="primary" ?busy=${f.busy === 'save'} ?disabled=${!dirty() || !ready || !!f.busy} @tap=${save}>Save</button></toolbar>
      ${r ? html`<notice tone=${r.ok ? 'ok' : 'danger'} title=${r.ok ? r.text : M.why(r.text)} text=${r.ok ? nothing : r.text}>
        ${!r.ok && M.offline(r.text) ? html`<button icon="copy" copy=${`bx bind ${self} net=internet`}>Copy command</button>` : nothing}</notice>` : nothing}
      <section title="Bucket">
        <field label="Address" kind="url" value=${f.values.endpoint} placeholder="https://s3.us-east-1.amazonaws.com" capitalize="none" correct=${false} submit="next"
               suggestions=${f.values.endpoint ? nothing : M.PROVIDERS} error=${bad.endpoint || nothing} @input=${set('endpoint')}/>
        <field label="Name" inline value=${f.values.bucket} placeholder="my-backups" capitalize="none" correct=${false} submit="next" error=${bad.bucket || nothing} @input=${set('bucket')}/>
        <field label="Region" inline value=${f.values.region} placeholder="us-east-1" capitalize="none" correct=${false} submit="next" @input=${set('region')}/>
        <field label="Folder" inline value=${f.values.prefix} placeholder="xbin/" capitalize="none" correct=${false} submit="next" @input=${set('prefix')}/>
      </section>
      <section title="Key" badge=${f.hasCreds ? 'Set' : 'None'}>
        <field label="Access key" value=${f.accessKey} placeholder=${f.hasCreds ? 'Unchanged' : ''} capitalize="none" correct=${false} autofill="none" @input=${(e) => { f.accessKey = e.value; paint(); }}/>
        <field label="Secret key" kind="secure" value=${f.secretKey} placeholder=${f.hasCreds ? 'Unchanged' : ''} autofill="none" @input=${(e) => { f.secretKey = e.value; paint(); }}/>
      </section>
      <section><button icon="network" ?busy=${f.busy === 'check'} ?disabled=${!!f.busy || dirty() || !f.hasCreds} @tap=${check}>Test the connection</button></section>
    </screen>`;
}

function paint() {
  const wide = native.width === 'regular', shown = open || (wide && o?.tiles?.find((k) => k.key)?.key) || '';
  front = wide ? shown : '';
  render(html`
    <split detail=${!!open} @close=${() => go('')}>
      ${list()}
      ${shown === 'settings' ? settingsScreen() : shown ? tileScreen(shown) : html`<screen title=""><empty icon="archive" title="Nothing open"/></screen>`}
    </split>`);
  const bad = (o?.failures || []).length;
  native.meta({ badge: bad ? String(bad) : null });
}

if (native.state?.open) open = native.state.open;
if (!linked()) go(open);
window.addEventListener('hashchange', linked);
native.on('width', paint);
native.on('changed', () => load());
peekCached('/overview').then((k) => { if (k && !o) { o = k.data; err = o.error || ''; paint(); } });
load();
