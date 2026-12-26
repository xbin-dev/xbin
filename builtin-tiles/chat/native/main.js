// native/main.js — the chat tile in the app: opened, one writes; a step back
// are the chats before, kept on the phone (../chats.js). An answer is its
// words, the work behind it a line that opens (thinking, each tool call).
// The engine is the page's own (../chat-core.js): models from every "llm"
// binding, tools from every "mcp" one. The words are ../model.js's.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { Chat } from '../chat-core.js';
import * as M from '../model.js';
import * as C from '../chats.js';

const self = xbin.self;
const chat = new Chat({ llm: xbin.iface('llm'), mcp: xbin.iface('mcp') });
let id = newId(), list = [], front = true;       // this chat; the kept ones; front: on a phone, the chat and not the list
let draft = '', caret = 1, query = '', queued = [], sheet = '', find = '', loading = true;
const open = new Set();                          // what the person unfolded
const gone = new Map();                          // deleted chats that can still come back: id → timer

function newId() { return `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`; }
const say = (text, icon, undo) => { if (native.supports('toast')) native.toast({ text, icon, undo }); };
const fold = (key) => (e) => { if (e.open) open.add(key); else open.delete(key); paint(); };

// ── chats ───────────────────────────────────────────────────────────────────
async function keep() { if (chat.history.length) { list = await C.write(list, id, chat.dump()); paint(); } }
const state = () => { try { native.saveState({ id, front, draft, model: chat.model, at: Date.now() }); } catch { /* no app */ } };
// settle: a turn that runs is stopped and has said so before another chat takes its place
async function settle() { queued = []; if (chat.busy) { chat.abort(); await chat.running; } if (chat.history.length) await keep(); }
async function fresh() {
  await settle();
  chat.reset(); id = newId(); draft = ''; queued = []; open.clear(); front = true; caret++;
  state(); paint();
}
async function show(to) {
  if (to !== id) {
    await settle();
    const d = await C.read(to);
    if (!d) { list = await C.remove(list, to); return paint(); }
    chat.load(d); id = to; draft = ''; queued = []; open.clear();
  }
  front = true; state(); paint();
}
async function drop(c) {
  if (c.id === id) await settle();
  const was = list;
  list = await C.remove(list, c.id);
  if (c.id === id) { chat.reset(); id = newId(); caret++; }
  native.haptic('light'); paint();
  gone.set(c.id, setTimeout(() => { gone.delete(c.id); C.forget(c.id); }, 60000));
  say('Chat deleted', 'trash', async () => { clearTimeout(gone.get(c.id)); gone.delete(c.id); list = was; await native.store.set('chats', was); paint(); });
}

// ── asking ──────────────────────────────────────────────────────────────────
function ask(text) {
  const t = text.trim();
  if (!t) return;
  if (chat.busy) queued = [...queued, t]; else if (!chat.send(t)) return;
  draft = ''; state(); paint();
}
chat.addEventListener('busy', (e) => {
  if (e.detail.busy) return;
  keep();
  const failed = chat.history.at(-1)?.error;
  if (document.visibilityState === 'visible') native.haptic(failed ? 'warning' : 'light');
  if (queued.length && !failed) { const [next, ...rest] = queued; queued = rest; queueMicrotask(() => ask(next)); }
});
chat.addEventListener('model', () => native.store.set('model', chat.model).catch(() => {}));
chat.addEventListener('change', () => paint());
function edit(t) {
  const b = chat.back(t.id);
  if (!b) return;
  draft = b.text; caret++; paint();
  say('Taken back to edit', 'pencil', () => { chat.load(b.was); draft = ''; paint(); });
}
const quote = (text) => { draft = M.quoted(text, draft); caret++; paint(); };
const share = () => native.share({ text: M.markdown(chat.history) });

// ── a conversation ──────────────────────────────────────────────────────────
const MENU = [{ id: 'quote', label: 'Quote', icon: 'quote' }];
const step = (t) => {
  if (t.role !== 'tool') return html`<thinking text=${t.think} ?live=${t.thinking} seconds=${t.thinkSecs || nothing} open=${open.has(`h${t.id}`)} @toggle=${fold(`h${t.id}`)}/>`;
  const a = M.args(t.args), r = t.result == null ? '' : M.result(t.result);
  return html`
    <toolcard style="line" icon="wrench" title=${M.tool(t)} detail=${M.took(t.ms || 0) || nothing} state=${t.state} chips=${t.via ? [{ text: t.via }] : nothing}
              open=${open.has(`c${t.id}`)} @toggle=${fold(`c${t.id}`)}>
      ${a ? html`<code text=${a} copy/>` : nothing}
      ${r ? html`<code text=${r.length > 20000 ? `${r.slice(0, 20000)}\n…` : r} wrap copy/>` : nothing}
    </toolcard>`;
};
const block = (b) => {
  if (b.kind === 'user') {
    return html`<message role="user" text=${b.turn.text} selectionMenu=${MENU} @selection=${(e) => quote(e.text)}>
      <actions menu="press"><button icon="copy" copy=${b.turn.text}>Copy</button>
        ${chat.busy ? nothing : html`<button icon="pencil" @tap=${() => edit(b.turn)}>Edit and ask again</button>`}</actions></message>`;
  }
  if (b.kind === 'work') {
    const w = M.work(b);
    return html`<steps title=${w.title} detail=${w.detail || nothing} live=${b.live ? 'work' : nothing} at=${b.live ? b.at : nothing} tone=${b.failed && !b.live ? 'danger' : nothing} peek=${0}
      open=${open.has(b.id)} @toggle=${fold(b.id)}>${repeat(b.items, (t) => t.id, step)}</steps>`;
  }
  if (b.kind === 'text') {
    const t = b.turn;
    return html`<message role="assistant" markdown text=${t.text} ?streaming=${b.live} meta=${b.last ? M.took(b.ms) || nothing : nothing} selectionMenu=${MENU} @selection=${(e) => quote(e.text)} @link=${(e) => native.open(e.href).catch(() => {})}>
      ${b.live ? nothing : html`<actions menu=${b.last ? 'foot' : 'press'}>
        <button icon="copy" copy=${t.text} copyFormat="markdown">Copy</button>
        <button icon="share" @tap=${() => native.share({ text: t.text })}>Share</button>
        ${b.last && t === chat.history.at(-1) ? html`<button icon="refresh" @tap=${() => chat.again()}>Answer again</button>` : nothing}
      </actions>`}</message>`;
  }
  const h = M.how(b.turn), newest = b.turn === chat.history.at(-1) && !chat.busy;
  return html`<notice tone=${h.tone} title=${h.title} text=${h.text || nothing}>${newest ? html`<button icon=${h.act === 'on' ? 'forward' : 'refresh'}
    @tap=${() => (h.act === 'on' ? ask('Go on') : chat.again())}>${h.act === 'on' ? 'Go on' : 'Try again'}</button>` : nothing}</notice>`;
};

function conversation() {
  const none = !chat.models.length, s = M.summary(chat.history), empty = !chat.history.length;
  const m = chat.models.map(M.model).find((x) => x.value === chat.model), tools = chat.tools.length, bad = chat.toolErrors.length;
  return html`
    <screen title=${s ? s.title : 'New chat'} style="scroll">
      <toolbar>
        ${empty ? nothing : html`<menu icon="ellipsis" label="More">
          <button icon="share" @tap=${share}>Share chat</button>
          <button icon="copy" copy=${M.markdown(chat.history)} copyFormat="markdown">Copy chat</button>
          <divider/>
          <button icon="trash" role="destructive" @tap=${() => drop({ id })}>Delete chat</button>
        </menu>
        <button icon="compose" shortcut="cmd+n" @tap=${fresh}>New chat</button>`}
      </toolbar>
      ${none && !loading ? (chat.endpoints.length
        ? html`<empty icon="cpu" title="No model answers" text=${chat.note.replace(/^No models — /, '')}><button role="primary" icon="refresh" @tap=${loadModels}>Try again</button></empty>`
        : html`<empty icon="cpu" title="No model yet"><button icon="copy" copy=${`bx bind ${self} llm=apps/llm-gw`}>Copy command</button></empty>`)
        : html`
      <transcript follow empty=${{ title: 'What is it about?', suggestionsTitle: 'Asked before', suggestions: M.asked(list).map((text) => ({ id: text, text })) }}
                  @suggestion=${(e) => { draft = e.id; caret++; paint(); }}>
        ${repeat(M.blocks(chat.history, chat.busy), (b) => b.id, block)}
      </transcript>
      <composer style="box" dictate value=${draft} placeholder=${empty ? 'Ask' : 'Follow up'} ?busy=${chat.busy} ?disabled=${none} focus=${`w${caret}`}
                @input=${(e) => { draft = e.value; state(); paint(); }} @send=${(e) => ask(e.value)} @stop=${() => { queued = []; chat.abort(); }}>
        <toolbar>
          ${m ? html`<button @tap=${() => { sheet = 'model'; find = ''; paint(); }} spoken=${`Model: ${m.name}`}>${m.name}</button>` : nothing}
          ${chat.mcpEndpoints.length ? html`<button icon="wrench" tone=${bad ? 'warn' : nothing} spoken=${`${tools} tools${bad ? ', one server failed' : ''}`} @tap=${() => { sheet = 'tools'; paint(); }}>${String(tools)}</button>` : nothing}
        </toolbar>
        ${queued.map((q, i) => html`<button key=${i} icon="clock" @tap=${() => { queued = queued.filter((_, k) => k !== i); draft ||= q; paint(); }}>${q.length > 40 ? `${q.slice(0, 40)}…` : q}</button>`)}
      </composer>`}
    </screen>`;
}

// ── the chats before ────────────────────────────────────────────────────────
function chats() {
  const w = query.toLowerCase().trim(), rows = list.filter((c) => !w || `${c.title} ${c.last}`.toLowerCase().includes(w)), wide = native.width === 'regular';
  return html`
    <screen title="Chats" style="list" large search=${list.length > 7 || query ? query : nothing} searchPlaceholder="Search chats" @search=${(e) => { query = e.value; paint(); }}>
      <toolbar><button icon="compose" style="filled" @tap=${fresh}>New chat</button></toolbar>
      ${!rows.length ? html`<empty icon=${query ? 'search' : 'chat'} title=${query ? 'Nothing found' : 'No chats yet'}>${query ? nothing : html`<button role="primary" icon="compose" @tap=${fresh}>New chat</button>`}</empty>`
        : html`<list style="plain">${repeat(rows, (c) => c.id, (c) => html`
          <row title=${c.title} titleLines="1" detailAt=${c.at} detailPlace="title" subtitle=${c.last || nothing} subtitleLines="2" live=${c.id === id && chat.busy ? 'work' : nothing}
               ?selected=${wide && c.id === id} @tap=${() => show(c.id)}>
            <actions full menu="press"><button icon="trash" role="destructive" @tap=${() => drop(c)}>Delete</button></actions>
          </row>`)}</list>`}
    </screen>`;
}

// ── sheets ──────────────────────────────────────────────────────────────────
const shut = () => { sheet = ''; paint(); };
function modelSheet() {
  if (sheet !== 'model') return html`<sheet open=${false} title="Model"/>`;
  const groups = M.models(chat.models, find), many = groups.length > 1;
  return html`<sheet open title="Model" detents=${chat.models.length > 8 ? ['large'] : 'fit'} @dismiss=${shut}>
    ${chat.models.length > 8 ? html`<field kind="search" value=${find} placeholder="Search models" clear @input=${(e) => { find = e.value; paint(); }}/>` : nothing}
    ${groups.length ? groups.map((g) => html`<section key=${g.from} title=${many ? g.from : nothing}>${repeat(g.rows, (m) => m.value, (m) => html`
      <row title=${m.name} titleLines="2" subtitle=${m.alias || m.id.slice(0, -m.name.length - 1) || nothing} subtitleLines="1" ?selected=${m.value === chat.model} @tap=${() => { chat.setModel(m.value); native.haptic('selection'); shut(); }}/>`)}</section>`)
      : html`<empty icon="search" title="Nothing found"/>`}
  </sheet>`;
}
function toolSheet() {
  if (sheet !== 'tools') return html`<sheet open=${false} title="Tools"/>`;
  return html`<sheet open title="Tools" @dismiss=${shut}>
    ${chat.toolErrors.map((e) => html`<notice key=${e} tone="danger" title=${e.split(': ')[0]} text=${e.split(': ').slice(1).join(': ')}><button @tap=${() => chat.loadTools()}>Try again</button></notice>`)}
    ${chat.tools.length ? html`<section>${repeat(chat.tools, (t) => t.function.name, (t) => html`<row icon="wrench" title=${M.tool({ label: chat.route[t.function.name]?.name })}
      subtitle=${t.function.description.replace(/^\[[^\]]*\] /, '').slice(0, 200)} subtitleLines="2"/>`)}</section>` : chat.toolErrors.length ? nothing : html`<empty icon="wrench" title="No tools"/>`}
  </sheet>`;
}

function paint() {
  render(html`
    <split detail=${front} @close=${() => { front = false; state(); paint(); }}>
      ${chats()}
      ${conversation()}
    </split>
    ${modelSheet()}
    ${toolSheet()}`);
  native.meta({ live: chat.busy ? 'work' : null });
}

async function loadModels() { loading = true; paint(); await chat.loadModels(); loading = false; paint(); }
function linked() {
  const h = location.hash.slice(1), q = new URLSearchParams(h);
  if (h === 'new') fresh(); else if (q.get('c')) show(q.get('c')); else if (h === 'chats') { front = false; paint(); } else return false;
  return true;
}
window.addEventListener('hashchange', linked);
native.on('width', paint);
document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden') keep(); });
paint();
(async () => {
  list = await C.all();
  const was = native.state, model = was?.model || await native.store.get('model').catch(() => '');
  if (model) chat.model = model;
  if (!linked() && was?.id && Date.now() - (was.at || 0) < 1800e3) {   // left a moment ago: as it was; later one starts anew
    const d = await C.read(was.id);
    if (d) { chat.load(d); id = was.id; }
    draft = was.draft || ''; front = was.front !== false;
  }
  await Promise.all([loadModels(), chat.loadTools()]);
  paint();
})();
