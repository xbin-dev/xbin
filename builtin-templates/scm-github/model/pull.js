// model/pull.js — one pull request in words and decisions: what its state is,
// what stands between it and a merge, and the one thing to do about it now.
// Plain functions of GET /api/pull and GET /api/pull/files (API.md §10): held
// by hack/scm-github-native.test.mjs.
import { count } from './inbox.js';

const STATE = { merged: ['Merged', 'accent'], closed: ['Closed', 'danger'], draft: ['Draft', 'muted'], open: ['Open', 'ok'] };
export function stateOf(p) {
  const [t, tone] = STATE[p.state === 'open' && p.draft ? 'draft' : p.state] ?? STATE.open;
  return { text: t, tone };
}

export const METHOD = {
  merge: { label: 'Create a merge commit', short: 'Merge', icon: 'branch' },
  squash: { label: 'Squash and merge', short: 'Squash and merge', icon: 'collapse' },
  rebase: { label: 'Rebase and merge', short: 'Rebase and merge', icon: 'arrow-up' },
};
const DOES = { merge: (n) => `${count(n, 'commit')} and a merge commit`, squash: (n) => (n === 1 ? '1 commit' : `${n} commits as one`), rebase: (n) => `${count(n, 'commit')} on top` };

// mergeAsk(p, method): the words a merge is confirmed with: which, where to, how.
export const mergeAsk = (p, method) => ({
  title: `Merge #${p.number} into ${p.base.ref}?`,
  message: `${p.title}\n${p.repo}: ${DOES[method](p.commits || 1)}.`,
});

// checksHead(c) → {title, tone, icon, badge, open}: the head of the checks,
// and whether they stand open (what failed or runs is worth the room).
export function checksHead(c) {
  const failed = c.list.filter((k) => k.state === 'failed').length;
  const running = c.list.filter((k) => k.state === 'running' || k.state === 'queued').length;
  if (!c.list.length) return null;
  if (failed) return { title: `${count(failed, 'check')} failed`, tone: 'danger', icon: 'error', open: true, live: running ? 'work' : undefined };
  if (running) return { title: `${count(running, 'check')} running`, tone: 'warn', icon: 'clock', open: true, live: 'work' };
  return { title: c.total === c.ok ? `${count(c.total, 'check')} passed` : `${c.ok} of ${count(c.total, 'check')} passed`, tone: 'ok', icon: 'check-circle', open: false };
}
export const CHECK = {
  failed: ['error', 'danger', 'Failed'], running: ['clock', 'warn', 'Running'], queued: ['clock', 'muted', 'Queued'],
  cancelled: ['minus', 'muted', 'Cancelled'], ok: ['check', 'ok', ''], skipped: ['minus', 'muted', 'Skipped'],
};
// took(k): how long a check ran ("48 s", "3 min"); '' while unknown.
export function took(k) {
  if (!k.started || !k.completed || k.completed < k.started) return '';
  const s = Math.round((k.completed - k.started) / 1000);
  return s < 90 ? `${s} s` : `${Math.round(s / 60)} min`;
}

export const REVIEW = { approved: ['Approved', 'ok'], changes_requested: ['Asked for changes', 'warn'], commented: ['Commented', 'muted'], dismissed: ['Dismissed', 'muted'], asked: ['Asked', 'muted'] };

// holds(p): what keeps an open pull request from being merged, in words ('' nothing does).
export function holds(p) {
  if (p.state !== 'open') return '';
  switch (p.merge.state) {
    case 'draft': return 'A draft';
    case 'dirty': return `Conflicts with ${p.base.ref}`;
    case 'behind': return `Behind ${p.base.ref}`;
    case 'blocked': return p.checks.state === 'failure' ? 'Its checks failed' : p.checks.state === 'pending' ? 'Waits for its checks' : p.review === 'approved' ? 'Held by a rule of the branch' : p.review === 'changes' ? 'Changes asked' : 'Needs an approval';
    case 'unknown': return 'GitHub is looking at it';
    default: return '';
  }
}

// nextAct(p, me) → {id, label} | null: the one filled button. What the
// person was asked for comes first, then what moves the thing on.
export function nextAct(p, me = '') {
  if (p.state !== 'open') return null;
  const said = p.people.find((r) => r.login.toLowerCase() === me.toLowerCase());
  if (p.can.review && said?.state !== 'approved') return { id: 'approve', label: 'Approve' };
  if (p.mine && p.draft && p.can.ready) return { id: 'ready', label: 'Ready for review' };
  if (p.can.rerun && p.checks.list.some((k) => k.state === 'failed')) return { id: 'rerun', label: 'Run again' };
  if (p.merge.can) return { id: 'merge', label: 'Merge' };
  return null;
}

// --- files -------------------------------------------------------------------------------
export const fileName = (path) => path.slice(path.lastIndexOf('/') + 1);
export const fileDir = (path) => (path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '');
export const delta = (f) => [f.add ? `+${f.add}` : '', f.del ? `−${f.del}` : ''].filter(Boolean).join(' ') || (f.status === 'renamed' ? 'moved' : f.none ? 'binary' : '');
export const FILE = { added: ['plus', 'ok'], removed: ['minus', 'danger'], renamed: ['arrow-right', 'muted'] };
export const fileMark = (f) => FILE[f.status] ?? ['doc', 'muted'];

// --- text people and CI wrote ------------------------------------------------------------
// readable(md): GitHub's markdown without what only a web page draws: comments
// a template left, tags (their words stay), a picture as a link to it.
export function readable(md) {
  let fence = false;
  return String(md ?? '').replace(/\r\n?/g, '\n').replace(/<!--[\s\S]*?(-->|$)/g, '').split('\n').map((l) => {
    if (/^\s*(```|~~~)/.test(l)) { fence = !fence; return l; }
    if (fence) return l;
    return l.replace(/<img\b[^>]*?\bsrc\s*=\s*["']?(https:\/\/[^"'\s>]+)[^>]*>/gi, '[Picture]($1)').replace(/!\[([^\]]*)\]\((https:\/\/[^)\s]+)[^)]*\)/g, (_, alt, u) => `[${alt || 'Picture'}](${u})`)
      .replace(/<summary\b[^>]*>(.*?)<\/summary>/gi, '**$1**').replace(/<\/?[a-zA-Z][^<>]*>/g, '');
  }).join('\n').replace(/\n{3,}/g, '\n\n').trim();
}
// quoted(text): somebody's words above an answer.
export const quoted = (t) => `${String(t).trim().split('\n').map((l) => `> ${l}`.trimEnd()).join('\n')}\n\n`;

// logTail(text, n): a log's last lines without the colours and the times each line starts with.
export function logTail(t, n = 200) {
  const lines = String(t ?? '').replace(/\u001b\[[0-9;?]*[A-Za-z]/g, '').replace(/\n+$/, '').split('\n')
    .map((l) => l.replace(/^\uFEFF?\d{4}-\d\d-\d\dT[\d:.]+Z ?/, '').replace(/^##\[(\w+)\]/, (_, w) => (w === 'error' ? 'Error: ' : '')));
  return lines.slice(-n).join('\n');
}
