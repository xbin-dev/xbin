// model/inbox.js — the person's GitHub inbox in words: which item stands
// where, what it waits for, how its checks read. Plain functions of what the
// backend answers (GET /api/inbox, API.md §10), no DOM, no fetch: held by
// hack/scm-github-native.test.mjs.

// The addresses of the view: #pulls, #signin, #pr=<owner>/<repo>/<n>, #issue=<owner>/<repo>/<n>.
export const itemRoute = (it) => `${it.kind === 'issue' ? 'issue' : 'pr'}=${it.repo}/${it.number}`;
export function parseRoute(hash) {
  const r = String(hash ?? '').replace(/^#/, '');
  const m = /^(pr|issue)=([A-Za-z0-9-]+\/[A-Za-z0-9._-]+)\/(\d{1,9})$/.exec(r);
  if (m) return { kind: m[1] === 'pr' ? 'pull' : 'issue', repo: m[2], number: Number(m[3]) };
  return { kind: r === 'signin' ? 'signin' : 'list' };
}
export const itemKey = (it) => `${it.repo}#${it.number}`;

// The filters: one that would show nothing isn't there, but for the one chosen.
export const FILTERS = [
  { id: 'all', label: 'All', of: () => true },
  { id: 'waits', label: 'Waits for you', of: (it) => !!it.waits, count: true },
  { id: 'mine', label: 'Yours', of: (it) => it.kind === 'pull' && it.mine },
  { id: 'reviews', label: 'Reviews', of: (it) => it.kind === 'pull' && !it.mine },
  { id: 'issues', label: 'Issues', of: (it) => it.kind === 'issue' },
];
export function filters(items, chosen) {
  return FILTERS.map((f) => ({ ...f, n: items.filter(f.of).length }))
    .filter((f) => f.id === 'all' || f.id === chosen || f.n > 0)
    .map((f) => ({ value: f.id, label: f.label, ...(f.count && f.n ? { badge: String(f.n) } : {}) }));
}

const text = (it) => `${it.title} ${it.repo} #${it.number} ${it.author ?? ''} ${(it.labels ?? []).join(' ')}`.toLowerCase();
// shown(items, {filter, query, repos}) → {waiting, rest}: what waits for the person first, under its own header.
export function shown(items, { filter = 'all', query = '', repos = [] } = {}) {
  const f = FILTERS.find((x) => x.id === filter) ?? FILTERS[0];
  const words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const list = items.filter((it) => f.of(it) && (!repos.length || repos.includes(it.repo)) && words.every((w) => text(it).includes(w)));
  return { waiting: list.filter((it) => it.waits), rest: list.filter((it) => !it.waits) };
}

// repos(items, query): the repositories a search may be narrowed to.
export function repoSuggestions(items, query, chosen = []) {
  const q = query.trim().toLowerCase();
  if (!q) return [];
  return [...new Set(items.map((it) => it.repo))].filter((r) => !chosen.includes(r) && r.toLowerCase().includes(q)).slice(0, 4);
}

const count = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
export { count };

// checks(c) → {text, tone, icon, running}: a pull request's checks in a few words.
export function checks(c) {
  if (!c || c.state === 'none' || !c.total) return { text: '', tone: 'muted', icon: 'minus', running: false };
  const failing = c.failing ?? [];
  if (c.state === 'failure') return { text: failing.length === 1 ? `${failing[0]} failed` : `${count(failing.length || 1, 'check')} failed`, tone: 'danger', icon: 'error', running: false };
  if (c.state === 'pending') return { text: `${c.passed} of ${count(c.total, 'check')} done`, tone: 'warn', icon: 'clock', running: true };
  return { text: `${count(c.total, 'check')} passed`, tone: 'ok', icon: 'check', running: false };
}

// line(it, short) → {icon, tone, words, live}: a row's mark and the one line under
// its title, by what a person decides by: which one, then what it waits for or
// how it stands. What is as it should be (its checks passed) is said only where
// there is nothing else to say.
export function line(it, short = false) {
  const which = `${short ? it.repo.split('/')[1] : it.repo} #${it.number}`;
  const by = it.mine || !it.author ? '' : it.author;
  const say = (icon, tone, ...words) => ({ icon, tone, words: [which, ...words].filter(Boolean).join(', ') });
  if (it.kind === 'issue') return say('circle', it.assigned ? 'ok' : 'muted', it.assigned ? 'assigned to you' : by, it.comments ? count(it.comments, 'comment') : '');
  const c = checks(it.checks), live = c.running ? { live: 'work' } : {};
  const loud = c.running || c.tone === 'danger' ? c.text : '';
  switch (it.waits) {
    case 'review': return { ...say('eye', 'accent', by ? `${by} asks for your review` : 'your review is asked', loud), ...live };
    case 'changes': return { ...say('pencil', 'warn', 'changes asked', loud), ...live };
    case 'failing': return say('error', 'danger', c.text || 'checks failed');
    case 'conflict': return { ...say('warning', 'warn', 'conflicts with its base', loud), ...live };
    case 'merge': return say('check-circle', 'ok', 'ready to merge');
    default:
  }
  const review = { approved: 'approved', changes: 'changes asked', required: 'waits for a review' }[it.review] ?? '';
  if (it.draft) return { ...say('pencil', 'muted', by, 'draft', loud), ...live };
  if (c.running) return { ...say('clock', 'warn', by, c.text), ...live };
  if (c.tone === 'danger') return say('error', 'danger', by, c.text);
  return say('branch', it.review === 'approved' ? 'ok' : 'muted', by, review || c.text);
}
// oneOwner(items): the owner needn't be said on each row.
export const oneOwner = (items) => new Set(items.map((it) => it.repo.split('/')[0])).size <= 1;
