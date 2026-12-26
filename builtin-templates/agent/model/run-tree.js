// model/run-tree.js — the runs below a conversation as rows (GET
// /runs/{id}/tree), for the app (native/runs.js): each under the one that
// started it, how it stands, what it is at, how long it took and what it
// spent; what needs a look counted. The web's is workflow.js. Pure:
// hack/agent-template-run-tree.test.mjs.
//
//   treeRows(tree, {now, only, words}) → {rows, counts, spent, facts}
//     only: '' | 'work' | 'failed'; words: model/flows.js flowKit() or null
import { clock } from './run-words.js';

const LIVE = new Set(['running', 'queued', 'blocked']);
const TONE = { error: 'danger', cancelled: 'muted', done: 'ok', blocked: 'warn' };
const WHY = { slot: 'Waits for a free place', human: 'Waits for you', sleeping: 'Sleeps', cancelling: 'Stopping' };

const spentOf = (n) => (Number(n.promptTokens) || 0) + (Number(n.completionTokens) || 0);
const oneLine = (s, max = 160) => { const t = String(s || '').replace(/\s+/g, ' ').trim(); return t.length > max ? t.slice(0, max - 1) + '…' : t; };

// what a run is at, or came to
function lineOf(n, byId, words) {
  if (n.workflow && words) return words.countWords(n.workflow);
  if (n.blockReason === 'dep' && (n.blockedOn || []).length) return `Waits for ${n.blockedOn.map((id) => (byId.get(id) || {}).title || `#${id}`).join(', ')}`;
  if (n.blockReason) return WHY[n.blockReason] || n.blockReason;
  if (n.status === 'error') return oneLine(n.result) || 'Failed';
  if (n.status === 'cancelled') return 'Stopped';
  if (n.status === 'done') return oneLine(n.result);
  // (a backend that says what it is at, in words: `now`; before it, the journal's last line)
  const a = (n.harness && n.harness.activity) || {};
  return oneLine(n.harness ? (a.kind === 'tool' && a.title) || (a.kind === 'writing' ? 'Writing' : '') : n.now ?? n.lastStep) || 'Working';
}

const countWords = (c) => [c.work ? `${c.work} at work` : '', c.waits ? `${c.waits} waiting` : '', c.failed ? `${c.failed} failed` : '', c.done ? `${c.done} done` : ''].filter(Boolean).join(', ');

export function treeRows(t, { now = Date.now() / 1000, only = '', words = null } = {}) {
  const nodes = (t && t.nodes) || [], byId = new Map(nodes.map((n) => [n.id, n]));
  const kids = new Map();
  for (const n of nodes) { const k = n.id === t.root || !byId.has(n.parentId) ? 0 : n.parentId; if (!kids.has(k)) kids.set(k, []); kids.get(k).push(n); }
  const rows = [], counts = { all: nodes.length, work: 0, waits: 0, failed: 0, done: 0 };
  const walk = (list, depth) => {
    for (const n of [...(list || [])].sort((a, b) => (a.created || 0) - (b.created || 0) || a.id - b.id)) {
      const live = LIVE.has(n.status), waits = n.status === 'blocked' || n.status === 'queued', failed = n.status === 'error';
      if (failed) counts.failed++; else if (waits) counts.waits++; else if (live) counts.work++; else counts.done++;
      const started = n.created || 0, ended = live ? now : n.settledAt || n.updated || 0, took = n.id !== t.root && started && ended > started && !waits ? clock(ended - started) : '';
      if (!only || (only === 'work' && live) || (only === 'failed' && failed)) {
        rows.push({ id: n.id, level: only ? 0 : depth, title: oneLine(n.title, 120) || `Run ${n.id}`, line: lineOf(n, byId, words), took, tokens: spentOf(n), tone: TONE[n.status] || '',
          live: n.blockReason === 'human' ? 'needs' : live && !waits ? 'agent' : '', kind: n.engine === 'workflow' ? 'workflow' : n.harness ? 'coding' : n.id === t.root ? 'root' : 'agent', fork: !!n.fork });
      }
      walk(kids.get(n.id), depth + 1);
    }
  };
  walk(kids.get(0), 0);
  // what spent much of it all is said; on every row it would be noise
  const sum = nodes.reduce((n, x) => n + spentOf(x), 0);
  for (const r of rows) r.much = sum >= 100000 && nodes.length > 1 && r.tokens >= sum * 0.15;
  const tot = (t && t.totals) || {};
  return { rows, counts, words: countWords(counts) || 'Nothing has run', spent: { in: Number(tot.promptTokens) || 0, out: Number(tot.completionTokens) || 0, calls: Number(tot.llmCalls) || 0 },
    places: tot.limit ? { used: Number(tot.active) || 0, max: Number(tot.limit) } : null };
}
