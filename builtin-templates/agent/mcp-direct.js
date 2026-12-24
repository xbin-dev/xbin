// mcp-direct.js — Settings → MCP's servers connected by URL on the web
// (API.md "Direct MCP servers"): a person's own (only you) and the global
// ones (everyone), a line each with its state and tools, Sign in (the
// server's authorization page, opened as a real link: the tile's frame may
// not open windows after a request), Sign out, Refresh and Remove; and the
// form that adds one: its address, a name, for whom (everyone only for a
// manager), and a token for a server that takes one instead of a sign-in. A
// sign-in finishes in another tab (mcp-callback.html): the list is read again
// while one is waiting, and when the page comes back into view.
//
// What it says and where each call goes is model/mcp-direct.js.
import { html, render, nothing } from '/vendor/lit-all.min.js';
import { listDirect, addDirect, removeDirect, signinDirect, signoutDirect, refreshDirect, stateOf, scopeWords, SIGNIN_WATCH_MS } from './model/mcp-direct.js';
import { groupTpl } from './settings-ui.js';

const links = new Map(); // server id → its authorization page, once Sign in asked for it
const form = { url: '', name: '', scope: '', token: '' }; // what is typed, kept until it is added
let err = '';
let busy = '';           // what is under way: a server's id, or 'add'
let watchUntil = 0;
let watchT = null;
let current = null;      // the mounted section
let held = null;         // the list last read

/** mountDirectMcp(bd): the section, appended to the MCP page's body. */
export async function mountDirectMcp(bd) {
  const sec = document.createElement('div');
  sec.className = 'sg';
  sec.id = 'mcpd';
  bd.append(sec);
  current = sec;
  form.token = ''; // a secret isn't kept while the page is closed
  if (held) draw(sec);
  await paint(sec);
}

addEventListener('focus', () => { if (current && current.isConnected) paint(current); });

async function paint(sec) {
  let list;
  try { list = await listDirect(); } catch (e) { list = { servers: [], errors: [e.message] }; }
  if (!sec.isConnected) return;
  held = list;
  const waiting = list.servers.some((s) => links.has(s.id) && s.state === 'signin');
  for (const s of list.servers) if (s.state !== 'signin') links.delete(s.id);
  draw(sec);
  clearTimeout(watchT);
  if (waiting && Date.now() < watchUntil) watchT = setTimeout(() => paint(sec), 3000);
}

const host = (u) => { try { return new URL(u).host; } catch { return u; } };

function rowTpl(sec, s) {
  const st = stateOf(s), link = links.get(s.id), oauth = s.auth === 'oauth', off = busy === s.id;
  const btn = (what, label, cls = 'ghost', icon = '') => html`<button class="btn ${cls} btnsm ${icon ? 'icon' : ''}" data-act=${what} ?disabled=${off} aria-label=${icon ? label : nothing} data-tip=${icon ? label : nothing}
    @click=${() => act(sec, s, what)}>${icon ? html`<bx-icon name=${icon}></bx-icon>` : label}</button>`;
  return html`<div class="srow mcpd-row" data-id=${s.id} data-state=${s.state}>
    <span class="nm mono">${s.name}</span><span class="badge" data-tip=${s.scope === 'global' ? 'Everyone’s conversations may use it.' : 'Only your conversations may use it.'}>${scopeWords(s)}</span>
    <span class="grow mono" data-tip=${[s.title, s.url].filter(Boolean).join('. ')}>${s.url}</span>
    <span class="st ${st.tone}" data-role="state" data-tip=${(s.tools || []).join(', ') || nothing} data-tip-title="Tools">${st.parts.map((p) => html`<span class="fact">${p}</span>`)}</span>
    ${link && s.state === 'signin' ? html`<a class="btn btnsm" id=${`mcpd-open-${s.id}`} href=${link} target="_blank" rel="noopener noreferrer" data-tip="It finishes in that tab, then come back here.">Open ${host(link)}<bx-icon name="popout"></bx-icon></a>`
      : s.canEdit && oauth ? (s.state === 'signin' ? btn('signin', s.signedIn ? 'Sign in again' : 'Sign in', '') : btn('signin', 'Sign in again', 'ghost', 'key')) : nothing}
    ${s.canEdit && oauth && s.signedIn ? btn('signout', 'Sign out') : nothing}
    ${s.state !== 'signin' ? btn('refresh', 'List its tools again', 'ghost', 'refresh') : nothing}
    ${s.canEdit ? btn('remove', 'Remove', 'ghost dng') : nothing}</div>`;
}

function draw(sec) {
  const list = held;
  const scopes = [list.personal && ['personal', 'Only you'], list.canGlobal && ['global', 'Everyone']].filter(Boolean);
  const set = (k) => (e) => { form[k] = e.target.value; };
  render(groupTpl('Connected by URL', html`${(list.errors || []).map((e) => html`<div class="err" role="alert">${e}</div>`)}
    <div id="mcpd-list">${list.servers.length ? list.servers.map((s) => rowTpl(sec, s)) : html`<div class="snone" id="mcpd-none">None yet.</div>`}</div>
    ${scopes.length ? html`<form id="mcpd-form" class="mcpd-form" autocomplete="off" @submit=${(e) => { e.preventDefault(); add(sec); }}>
      <input id="mcpd-url" type="url" required aria-label="Address" placeholder="https://api.example.com/mcp" .value=${form.url} @input=${set('url')}>
      <input id="mcpd-name" aria-label="Name" data-tip="Its tools are mcp:name:tool. Empty: from its address." placeholder="name" pattern="[a-z][a-z0-9-]{0,31}" .value=${form.name} @input=${set('name')}>
      <input id="mcpd-token" type="password" autocomplete="off" aria-label="Token" data-tip="For a server that takes a token instead of a sign-in. Sent as Authorization: Bearer." placeholder="token, if it takes one" .value=${form.token} @input=${set('token')}>
      <select id="mcpd-scope" aria-label="For whom" @change=${set('scope')}>${scopes.map(([v, l]) => html`<option value=${v} .selected=${v === (form.scope || scopes[0][0])}>${l}</option>`)}</select>
      <button class="btn ghost btnsm" id="mcpd-add" type="submit" ?disabled=${busy === 'add'}>${busy === 'add' ? 'Connecting…' : 'Add server'}</button></form>` : nothing}
    ${err ? html`<div class="err" id="mcpd-err" role="alert">${err}</div>` : nothing}`, { doc: 'mcp',
    note: html`<span class="badge" data-tip="What a conversation sends one of these tools goes to that server.">outside the workspace</span>`,
    tip: 'Streamable HTTP servers, for classes with Internal systems. A sign-in’s tokens stay in the agent’s vault.' }), sec);
}

async function startSignin(s) {
  const r = await signinDirect(s);
  links.set(s.id, r.url);
  watchUntil = Date.now() + SIGNIN_WATCH_MS;
}

async function act(sec, s, what) {
  if (what === 'remove' && !confirm(`Remove the MCP server ${s.name}${s.scope === 'global' ? ' for everyone' : ''}? Its sign-in is forgotten.`)) return;
  err = '';
  busy = s.id;
  draw(sec);
  try {
    if (what === 'signin') await startSignin(s);
    else if (what === 'signout') await signoutDirect(s);
    else if (what === 'refresh') await refreshDirect(s);
    else if (what === 'remove') { await removeDirect(s); links.delete(s.id); }
  } catch (e) { err = e.message; }
  busy = '';
  await paint(sec);
}

async function add(sec) {
  const token = form.token.trim(), scope = sec.querySelector('#mcpd-scope').value;
  err = '';
  busy = 'add';
  draw(sec);
  try {
    const s = await addDirect({ url: form.url.trim(), name: form.name.trim(), scope, ...(token ? { token } : {}) });
    Object.assign(form, { url: '', name: '', token: '' });
    if (s.state === 'signin' && s.canEdit) await startSignin(s); // straight to its sign-in link
  } catch (e) { err = e.message; }
  busy = '';
  await paint(sec);
}

const style = document.createElement('style');
style.textContent = `
  #mcpd .mcpd-row .fact:not(:last-child) { margin-inline-end: 12px; }
  #mcpd .mcpd-form { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin: 8px 0 4px; }
  .bx #mcpd-url { flex: 3 1 16em; min-width: 0; } .bx #mcpd-name { flex: 0 1 9em; min-width: 0; } .bx #mcpd-token { flex: 1 1 11em; min-width: 0; }
`;
document.head.append(style);
