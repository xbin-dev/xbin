// model/waits.js — what waits for the person in an open conversation, the
// newest first, and how what stopped it can go on: what the app docks over
// the composer (D425, D428). Its own park and its subagents', whatever is
// open or folded.
//
//   waitsOf(v, blocks, {held, flows}) → [{key, kind, run, park, who, since, ps, r}]
//     kind: approval (the engine's), permission | question (a coding
//     agent's), login
//   askOf(calls, max) → {title, icon, text, code}: the calls an approval is
//     about, in words, and all of what would run as code
//   endOf(v, {unfinished}) → {key, tone, title, text, acts} | null: a turn that ended
//     before its end — acts: 'retry' | 'go-on' | 'dismiss'
//
// Pure: node-tested in hack/agent-template-waits.test.mjs.
import { parseArgs, headline, family } from './tool-heads.js';
import { inflect, shortPath } from './step-words.js';
import { nameOf } from './harness.js';

const KIND = (ps) => (ps.harness ? { approval: 'permission', question: 'question', login: 'login' }[ps.kind] || '' : ps.kind === 'approval' ? 'approval' : '');
const parkOf = (r) => (r && r.status === 'waiting_input' && r.pendingState && KIND(r.pendingState) ? r.pendingState : null);

/** waitsOf: see above. held: run id → its newest summary (Session.runs); flows: the workflows held (waits(run) → its summary when it waits). */
export function waitsOf(v, blocks, { held = null, flows = null } = {}) {
  const out = [], seen = new Set();
  const see = (r, who) => {
    const ps = parkOf(r);
    if (!ps || seen.has(r.id)) return;
    seen.add(r.id);
    out.push({ key: `${r.id}:${ps.park || ps.kind}`, kind: KIND(ps), run: r.id, park: ps.park || '', who, since: Number(ps.since) || 0, ps, r });
  };
  if (v && v.run) see(v.run, '');
  const walk = (list) => {
    for (const b of list || []) {
      if (b.k === 'agent') {
        const now = b.childId ? { ...(b.child || {}), ...((held && held.get(b.childId)) || {}), id: b.childId } : null;
        if (now) see(now, (b.link && b.link.label) || now.title || b.headline || 'A subagent');
        walk(b.blocks);
      } else if (b.workflow && flows) {
        for (const p of b.workflow.phases || []) for (const a of p.agents || []) { const r = a.run && a.state !== 'done' ? flows.waits(a.run) : null; if (r) see(r, a.label || r.title || 'An agent of the workflow'); }
      }
      if (b.kids) walk(b.kids);
    }
  };
  walk(blocks);
  // the newest first; the conversation's own before a subagent's of the same moment
  return out.map((w, i) => [w, i]).sort(([a, i], [b, j]) => b.since - a.since || i - j).map(([w]) => w);
}

// --- an approval's words -------------------------------------------------------------------

const ICON = { net: 'network', web: 'globe', file: 'file', code: 'code', mcp: 'plug', box: 'terminal', agent: 'branch', time: 'clock', mem: 'database', notify: 'bell' };
const json = (v) => (typeof v === 'string' ? v : JSON.stringify(v, null, 2));
const cap = (s) => s.charAt(0).toUpperCase() + s.slice(1);

// what would run, whole: the command, the request with its body, a call's arguments a line each
function codeOf(name, a) {
  switch (name) {
    case 'bash': return `$ ${a.command || ''}`;
    case 'xbin_call': return [`${String(a.method || 'GET').toUpperCase()} ${a.path || ''}`, a.body == null || a.body === '' ? '' : json(a.body)].filter(Boolean).join('\n');
    case 'write': case 'file_write': return [a.path || a.name || '', String(a.content ?? '')].filter(Boolean).join('\n\n');
  }
  return Object.entries(a).filter(([k]) => k !== 'summary').map(([k, x]) => { const t = json(x); return `${k}: ${t.includes('\n') ? '\n' + t : t}`; }).join('\n');
}
// where it goes, when the title doesn't say it
function placeOf(name, a) {
  if (name === 'xbin_call') { const m = /^\/api\/((?:[^/]+\/)?[^/?]+)/.exec(a.path || ''); return m ? m[1] : ''; }
  if (String(name).startsWith('mcp:')) return String(name).split(':')[1] || '';
  return '';
}
// (_backend/needs_acts.go approvalTitle says the same on a notification: _backend/testdata/approval_words.json holds both)
function titleOf(name, a) {
  const said = typeof a.summary === 'string' && a.summary.trim();
  if (said) return said;
  switch (name) {
    case 'bash': return 'Run a command';
    case 'xbin_call': return `Call ${shortPath(placeOf(name, a)) || 'a tile'}`;
    case 'write': case 'file_write': return `Write ${shortPath(a.path || a.name) || 'a file'}`;
    case 'edit': return `Edit ${shortPath(a.path) || 'a file'}`;
  }
  if (String(name).startsWith('mcp:')) { const [, srv, tool] = String(name).split(':'); return cap(`${(tool || 'use').replace(/[_-]+/g, ' ')} with ${srv}`); }
  return headline(name, a);
}

/** askOf(calls): see above. */
export function askOf(calls) {
  const list = (calls || []).map((c) => { const f = (c && c.function) || {}; return { name: f.name || String(c || ''), a: parseArgs(f.arguments) }; });
  if (!list.length) return { title: 'Go on', icon: 'shield', text: '', code: '' };
  if (list.length === 1) {
    const [{ name, a }] = list;
    return { title: titleOf(name, a), icon: ICON[family(name)] || 'shield', text: '', code: codeOf(name, a) };
  }
  const of = [...new Set(list.map((x) => family(x.name)))];
  return { title: `${list.length} actions`, icon: (of.length === 1 && ICON[of[0]]) || 'shield', text: list.map((x) => titleOf(x.name, x.a)).join('\n'),
    code: list.map((x) => codeOf(x.name, x.a)).join('\n\n') };
}
/** doing(title): the ask as the live line says it once it is allowed ("Sending the reminder"). */
export const doing = (title) => inflect(title, true);

// --- what stopped ------------------------------------------------------------------------------

/** GO_ON: what the button of that name sends. */
export const GO_ON = 'Go on.';
const first = (s, n = 160) => { const t = String(s || '').split('\n').map((x) => x.trim()).find(Boolean) || ''; return t.length > n ? t.slice(0, n - 1) + '…' : t; };

/** endOf(v, {retry, unfinished, talk}): see above. retry: rules.topBar's; unfinished: the row's mark ({reason}). */
export function endOf(v, { retry = false, unfinished = null, talk = true } = {}) {
  const r = v && v.run;
  if (!r || !talk || r.engine === 'workflow' || ['running', 'awaiting', 'sleeping', 'waiting_input', 'queued', 'blocked'].includes(r.status)) return null;
  const h = r.engine === 'harness' ? r.harness || {} : null;
  if (h && (h.state === 'lost' || h.state === 'failed') && retry) {
    return { key: 'cut', tone: h.state === 'lost' ? 'warn' : 'danger', title: h.state === 'lost' ? `${nameOf(h)} was cut off` : `${nameOf(h)} couldn't start`, text: first(h.error), acts: ['retry'] };
  }
  if (r.status === 'error') return { key: 'error', tone: 'muted', title: 'Stopped by an error', text: '', acts: retry ? ['retry'] : [] };
  if (unfinished) return { key: 'unfinished', tone: 'warn', title: 'Stopped before the end', text: first(unfinished.reason), acts: ['go-on', 'dismiss'] };
  const m = /^stopped after (\d+) steps/.exec(r.result || '');
  if (m && r.status === 'idle') return { key: 'cap', tone: 'warn', title: 'Stopped before the end', text: '', acts: ['go-on'] };
  if (r.status === 'canceled' && retry) return { key: 'canceled', tone: 'warn', title: 'Stopped', text: '', acts: ['retry'] };
  return null;
}
/** wasStopped(v): the person stopped its last turn — going on is a reply away. */
export const wasStopped = (v) => !!(v && v.run && v.run.status === 'idle' && /^interrupted by the owner/.test(v.run.result || ''));
