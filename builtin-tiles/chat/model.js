// model.js — what the chat tile's native view and card say, as pure
// functions of the engine's history (chat-core.js): no DOM, no calls.
// hack/tile-views.test.mjs pins them.
import { SEP } from './chat-core.js';

// blocks(history): the conversation as it is drawn: a person's words, what
// was said, and between two texts the work that was done, as one:
//   {id, kind: 'user', turn}
//   {id, kind: 'work', items: [turn…], live, at, ms, failed}   thinking and calls
//   {id, kind: 'text', turn, last, live, ms}   last: the answer's last words, the turn over
//   {id, kind: 'end', turn, last}   it was stopped, cut off or failed
// Where something is drawn never changes as it streams: a text is a text from
// its first letter, and the work after it is a line of its own.
export function blocks(history, busy = false) {
  const out = [];
  let work = null, began = 0;
  const shut = () => { work = null; };
  history.forEach((t, i) => {
    const newest = i === history.length - 1;
    if (t.role === 'user') { shut(); began = t.at || 0; out.push({ id: `u${t.id}`, kind: 'user', turn: t }); return; }
    const running = busy && newest && (t.role === 'tool' ? t.state === 'running' : t.streaming);
    if (t.role === 'tool' || t.think || (running && !t.text)) {
      if (!work) { work = { id: `w${t.id}`, kind: 'work', items: [], live: false, at: t.at || 0, ms: 0, failed: false }; out.push(work); }
      if (t.role === 'tool' || t.think) work.items.push(t);
      work.live = running && !t.text;
      work.ms += t.role === 'tool' ? t.ms || 0 : t.text ? (t.thinkSecs || 0) * 1000 : t.ms || 0;
      if (t.state === 'error') work.failed = true;
    }
    if (t.role === 'tool') return;
    if (t.text) { shut(); out.push({ id: `t${t.id}`, kind: 'text', turn: t, last: false, live: running, ms: 0 }); }
    if (t.error) { shut(); out.push({ id: `e${t.id}`, kind: 'end', turn: t, last: false }); }
    const said = out.at(-1), over = newest ? !busy : history[i + 1].role === 'user';
    if (over && said.kind !== 'user') {
      said.last = true;
      const text = said.kind === 'text' ? said : null;
      if (text && began) text.ms = Math.max(0, (t.at || 0) + (t.ms || 0) - began);
    }
  });
  // a call just ended and the next round hasn't begun, or a model that says nothing yet
  if (busy && out.at(-1)?.kind === 'work') out.at(-1).live = true;
  return out;
}

export function took(ms) {
  const s = Math.round(ms / 1000);
  if (s < 1) return '';
  return s < 60 ? `${s} s` : s < 3600 ? `${Math.floor(s / 60)} min${s % 60 ? ` ${s % 60} s` : ''}` : `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min`;
}
export const tool = (t) => { const w = String(t.label || t.name || '').replace(/[_-]+/g, ' ').trim(); return w ? w[0].toUpperCase() + w.slice(1) : 'A tool'; };

// work(block): its line: what it is at while it goes on, what it was after.
export function work(b) {
  const calls = b.items.filter((t) => t.role === 'tool'), t = took(b.ms);
  if (b.live) { const now = b.items.at(-1); return { title: now?.role === 'tool' && now.state === 'running' ? tool(now) : 'Thinking', detail: '' }; }
  if (!calls.length) return { title: t ? `Thought for ${t}` : 'Thought about it', detail: '' };
  const names = [...new Set(calls.map(tool))];
  return { title: names.length === 1 ? names[0] : `${names[0]} and ${names.length - 1} more`, detail: calls.length > 1 ? `${calls.length} calls` : t };
}
// args('{"q":"bug"}') → pretty JSON, '' for nothing to show; as it is when it isn't JSON.
export function args(s) {
  try { const v = JSON.parse(s || '{}'); return v && typeof v === 'object' && !Object.keys(v).length ? '' : JSON.stringify(v, null, 2); } catch { return String(s); }
}
export function result(s) {
  const t = String(s ?? '');
  if (/^\s*[[{]/.test(t) && t.length < 200000) { try { return JSON.stringify(JSON.parse(t), null, 2); } catch { /* as it came */ } }
  return t;
}

// how(end): what an 'end' block says and offers: {tone, title, text, act: 'again' | 'on'}.
export function how(t) {
  if (t.errorKind === 'stopped') return { tone: 'muted', title: 'Stopped', text: '', act: 'again' };
  if (t.errorKind === 'truncated') return { tone: 'warn', title: 'Cut off at the model\'s limit', text: '', act: 'on' };
  const e = String(t.error || '').replace(/^Error:\s*/, '');
  const code = +(/^(\d{3}):/.exec(e)?.[1] || 0);
  let said = e.replace(/^\d{3}:\s*/, '');
  try { const j = JSON.parse(said); said = j.error?.message || (typeof j.error === 'string' && j.error) || said; } catch { /* words already */ }
  const title = code === 429 ? 'The model is over its limit' : code === 401 || code === 403 ? 'The model\'s key is refused' : code >= 500 ? 'The provider had an error' : code ? 'The model didn\'t take it' : 'The answer didn\'t come';
  return { tone: 'danger', title, text: said.slice(0, 400), act: 'again' };
}

// ── models ──────────────────────────────────────────────────────────────────
// model({value, label}) → {value, id, name, from}: the id without its provider
// path for the box, the whole for the list.
export function model(m) {
  const id = String(m.value).split(SEP).slice(1).join(SEP), alias = / → (.*?)(?: — .*)?$/.exec(m.label)?.[1] || '';
  return { value: m.value, id, name: id.split('/').pop(), alias, from: / — (.*)$/.exec(m.label)?.[1] || '' };
}
export function models(list, q = '') {
  const w = q.toLowerCase().trim().split(/\s+/).filter(Boolean), by = new Map();
  for (const m of list.map(model)) {
    if (!w.every((x) => `${m.id} ${m.alias} ${m.from}`.toLowerCase().includes(x))) continue;
    if (!by.has(m.from)) by.set(m.from, []);
    by.get(m.from).push(m);
  }
  return [...by].map(([from, rows]) => ({ from, rows }));
}

// ── chats ───────────────────────────────────────────────────────────────────
const flat = (s) => String(s || '').replace(/```[\s\S]*?```/g, ' ').replace(/[*_`#>|]+/g, '').replace(/\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/\s+/g, ' ').trim();
// summary(history): a chat on its line: {title, last, at}, null with nothing asked.
export function summary(history) {
  const first = history.find((t) => t.role === 'user');
  if (!first) return null;
  const said = history.findLast((t) => t.role === 'assistant' && (t.text || t.error)), t = said || history.at(-1);
  return { title: flat(first.text).slice(0, 120), last: said ? flat(said.text || said.error).slice(0, 200) : '', at: (t.at || 0) + (t.ms || 0) };
}
// markdown(history): the conversation to take away.
export const markdown = (history) => history.filter((t) => t.role === 'user' || (t.role === 'assistant' && t.text))
  .map((t) => (t.role === 'user' ? `**${t.text.replace(/\n+/g, ' ')}**` : t.text)).join('\n\n');
// asked(chats, n): the last different questions.
export const asked = (chats, n = 3) => [...new Set(chats.map((c) => c.title))].filter((t) => t.length > 8).slice(0, n);
// quoted(text, draft): the words as a quote before what is being written.
export const quoted = (text, draft) => `${draft ? `${draft.trimEnd()}\n\n` : ''}${text.trim().split('\n').map((l) => `> ${l}`).join('\n')}\n\n`;
