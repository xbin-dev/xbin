// native/connect.js — the connection: what it needs to work, step by step,
// the first that is missing with its button; the platform and its
// credentials; your own chat account; what is written down; the activity.
import { repeat } from '/vendor/xb-native.js';
import * as B from '../model/bridge.js';
import { s, set, act, said, post, load, agentCall, loadLinks, reconnect, banner, blank, can, mayWrite, html, nothing } from './ui.js';

const sheet = (kind, more = {}) => () => set({ sheet: { kind, ...more }, err: '' });
const copyBtn = (text) => html`<actions menu="press"><button icon="copy" copy=${text}>Copy the command</button></actions>`;

const step = (x) => html`
  <row title=${x.title} subtitle=${x.text || nothing} mono=${x.copy && !x.done ? 'subtitle' : nothing} icon=${x.done ? 'check-circle' : x.going ? 'waiting' : x.off ? 'pause' : x.id === 'connect' ? 'error' : 'circle'}
      tone=${x.done ? 'ok' : x.off || x.going || x.id === 'platform' ? 'muted' : x.id === 'connect' ? 'danger' : 'warn'} live=${x.going ? 'work' : nothing} nav=${x.id === 'platform' && !x.done}
      action=${x.copy && !x.done ? { copy: x.copy } : nothing} @tap=${x.id === 'platform' && !x.done ? sheet('add', { name: 'Slack' }) : x.id === 'secrets' && mayWrite() ? sheet('secrets', { v: {} }) : nothing}>
    ${x.copy && !x.done ? copyBtn(x.copy) : nothing}</row>
  ${x.net ? html`<row title="Its network, if it is not bound" subtitle=${x.net} mono="subtitle" icon="globe" action=${{ copy: x.net }}>${copyBtn(x.net)}</row>` : nothing}`;

async function unlink(l) {
  await act('link', async () => { await agentCall(`/adapter/links/${l.channelId}/${encodeURIComponent(l.peerId)}`, { method: 'DELETE' }); said('No longer linked', 'link'); await loadLinks(); });
}
async function keep(on) {
  if (await act('keep', async () => { await post('/config', { keep: on }, 'PUT'); await load(); })) said(on ? 'Channels are kept' : 'Nothing is written down', 'check');
}

export function connectScreen() {
  const st = s.st;
  if (!st) return html`<screen title="Connection" style="form"><section><stack gap="xl">${[0, 1, 2].map(() => html`<skeleton kind="row"/>`)}</stack></section></screen>`;
  const p = st.state || {}, names = st.platforms || [];
  const secrets = st.info?.secrets || [];
  const w = mayWrite();
  return html`<screen title="Connection" subtitle=${B.phaseOf(p.phase).word} style="form" refreshable @refresh=${load}>
    ${w ? html`<toolbar><button icon="plug" ?busy=${s.busy === 'reconnect'} @tap=${reconnect}>Reconnect</button></toolbar>` : nothing}
    ${s.err ? html`<section>${banner()}</section>` : nothing}
    ${p.phase === 'connected' ? html`<section>
        <row title="Connected" subtitle=${st.info?.title || p.platform} icon="check-circle" tone="ok" detailAt=${p.since ? p.since * 1000 : nothing}/>
        ${repeat(B.steps(st, xbin.self).filter((x) => x.id.startsWith('claim:') || !x.done), (x) => x.id, step)}</section>`
      : html`<section title="To work it needs">${repeat(B.steps(st, xbin.self), (x) => x.id, step)}</section>`}
    ${w && (names.length > 1 || secrets.length) ? html`<section title="Platform">
      ${names.length > 1 ? html`<picker label="Speaks" value=${p.platform} options=${names.map((n) => ({ value: n, label: n === 'console' ? 'The console, to try it' : n }))} @change=${(e) => act('platform', async () => { await post('/config', { platform: e.value }, 'PUT'); await load(); })}/>` : nothing}
      ${secrets.length ? html`<button icon="key" @tap=${sheet('secrets', { v: {} })}>Change the credentials</button>` : nothing}
      ${(st.info?.setup || []).map((t, i) => html`<row title=${t} detail=${String(i + 1)} tone="muted"/>`)}</section>` : nothing}
    ${st.agent ? html`<section title="Your chat account">
      ${repeat(s.links || [], (l) => `${l.channelId}:${l.peerId}`, (l) => html`<row title=${l.name || l.peerId} subtitle=${[l.platform, l.account].filter(Boolean).join(', ')} avatar=${{ name: l.name || l.peerId }}>
        <actions full menu="press"><button icon="xmark" role="destructive" confirm=${{ title: `Unlink ${l.name || l.peerId}?`, message: 'What it writes is a stranger\'s again.', label: 'Unlink', destructive: true }} @tap=${() => unlink(l)}>Unlink</button></actions></row>`)}
      <button icon="link" @tap=${sheet('link', { code: '' })}>Link one with a code</button></section>` : nothing}
    <section title="Kept here">
      <toggle label="Keep channels for a week" ?disabled=${!w} value=${!!st.keep} @change=${(e) => keep(e.value)} tip=${{ text: 'The last 200 messages. A direct message is never written down: only who and when.' }}/>
      <row title="Activity" icon="history" nav @tap=${() => set({ screen: 'log' })}/></section>
  </screen>`;
}

const ICON = { in: 'arrow-down', out: 'arrow-up', error: 'error', note: 'info' };
export function logScreen() {
  const ev = [...(s.st?.events || [])].reverse();
  return html`<screen title="Activity" style="list" refreshable @refresh=${load}><list style="plain" density="compact">
    ${ev.length ? ev.map((e) => html`<row title=${e.text || e.kind} titleLines="3" subtitle=${[e.where, e.who, e.verdict].filter(Boolean).join(', ') || nothing} icon=${ICON[e.kind] || 'info'} tone=${e.kind === 'error' ? 'danger' : 'muted'} detailAt=${e.at * 1000} detailPlace="title"/>`)
      : blank('history', 'Nothing since it started')}</list></screen>`;
}

// --- sheets ------------------------------------------------------------------------

const close = () => set({ sheet: null, err: '' });
const frame = (title, does, ready, busy, go, body, dirty = false) => html`<sheet open title=${title} detents=${can.fit()} ?hold=${dirty} @attempt=${close} @dismiss=${close}>
  <toolbar><button role="plain" @tap=${close}>Cancel</button><button role="primary" style="filled" ?disabled=${!ready} ?busy=${busy} @tap=${go}>${does}</button></toolbar>
  ${s.err ? html`<section>${banner()}</section>` : nothing}${body}</sheet>`;

function secretsSheet(sh) {
  const st = s.st || {}, fields = st.info?.secrets || [], v = sh.v;
  const typed = fields.filter((f) => (v[f.name] || '').trim());
  const wrong = fields.some((f) => B.secretError(f, v[f.name]));
  const enough = fields.every((f) => (v[f.name] || '').trim() || st.secretsSet?.[f.name]);
  const go = async () => {
    if (!typed.length || wrong) return;
    if (await act('sheet', () => post('/config/secrets', Object.fromEntries(typed.map((f) => [f.name, v[f.name].trim()])), 'PUT'))) { close(); said('Saved in the vault', 'key'); load(); } // (back to where it was asked: either screen says how it connects)
  };
  return frame(st.info?.title || 'Credentials', enough ? 'Connect' : 'Save', typed.length > 0 && !wrong, s.busy === 'sheet', go, html`${fields.map((f, i) => html`<section>
    <field kind="secure" label=${f.label} value=${v[f.name] || ''} placeholder=${st.secretsSet?.[f.name] ? 'Set; paste another to replace it' : f.prefix ? `${f.prefix}…` : nothing} hint=${f.hint || nothing} error=${B.secretError(f, v[f.name]) || nothing} autofill="none" capitalize="none" correct=${false}
      focus=${i === 0 ? 'secret' : nothing} submit=${i === fields.length - 1 ? 'go' : 'next'} @input=${(e) => { v[f.name] = e.value; set({}); }} @submit=${go}/></section>`)}`, typed.length > 0);
}

function linkSheet(sh) {
  const code = sh.code.trim();
  const go = async () => {
    if (!code) return;
    if (await act('sheet', () => agentCall('/adapter/link', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code }) }))) { close(); said('Linked to you', 'link'); loadLinks(); }
  };
  return frame('Link your chat account', 'Link', code.length > 0, s.busy === 'sheet', go, html`<section>
    <field label="Code" inline value=${sh.code} capitalize="characters" correct=${false} autofill="none" focus="code" submit="go" hint="Write /link to the bot: it answers with a code." @input=${(e) => { sh.code = e.value; set({}); }} @submit=${go}/></section>`);
}

function addSheet(sh) {
  const text = B.addPrompt(sh.name);
  return html`<sheet open title="Add a chat platform" detents=${can.fit()} @dismiss=${close}>
    <toolbar><button role="plain" @tap=${close}>Close</button><button role="primary" style="filled" copy=${text}>Copy</button></toolbar>
    <section><field label="Platform" inline value=${sh.name} placeholder="Slack" focus="add" caret="all" correct=${false} @input=${(e) => { sh.name = e.value; set({}); }}/></section>
    <section title="Ask a coding agent on this tile"><code wrap text=${text}/></section></sheet>`;
}

const SHEETS = { secrets: secretsSheet, link: linkSheet, add: addSheet };
export const sheetTpl = () => (s.sheet ? SHEETS[s.sheet.kind](s.sheet) : html`<sheet open=${false} title=""/>`);
