// A GitHub for the scm-github view that is made up: it answers the tile's own
// API (the template's API.md §10) from memory, and what the view does — a
// comment, a review, a merge, a rerun — changes what it answers next.
// globalThis.GH_STUB (set before this loads) picks another state for pictures.
const set = globalThis.GH_STUB ?? {};
const H = 3600e3, D = 24 * H;
const now = () => Date.now();
const t0 = now();
const ME = 'nora-lind';
const sha = (c) => c.repeat(40);

const PATCH = `@@ -18,9 +18,14 @@ func (s *Schedule) Rename(id BerthID, name string) error {
 	b, ok := s.berths[id]
 	if !ok {
 		return ErrNoBerth
 	}
-	delete(s.berths, id)
-	s.berths[NewID(name)] = &Berth{Name: name}
+	b.Name = name
+	for i := range s.lifts {
+		if s.lifts[i].Berth == id {
+			s.lifts[i].Changed = s.now()
+		}
+	}
 	return s.save()
 }
 
@@ -61,3 +66,3 @@ func (s *Schedule) next(b *Berth) (Lift, bool) {
-	sort.Slice(l, func(i, j int) bool { return l[i].At < l[j].At })
+	slices.SortFunc(l, func(a, b Lift) int { return cmp.Compare(a.At, b.At) })
 	return l[0], true`;
const files = () => [
  { path: 'internal/schedule/schedule.go', status: 'modified', add: 8, del: 3, patch: PATCH },
  { path: 'internal/schedule/schedule_test.go', status: 'modified', add: 41, del: 0, patch: `@@ -88,3 +88,9 @@ func TestNext(t *testing.T) {\n }\n+\n+// A renamed berth keeps its lifts.\n+func TestRenameKeepsLifts(t *testing.T) {\n+	s := seeded(t)\n+	must(t, s.Rename("b4", "North 4"))\n+}\n` },
  { path: 'docs/schedule.md', status: 'modified', add: 6, del: 2, patch: '@@ -1,4 +1,4 @@\n # The schedule\n \n-A renamed berth starts empty.\n+A renamed berth keeps its lifts.' },
  { path: 'web/berths/north-4-plan.png', status: 'added', add: 0, del: 0, none: true },
  { path: 'web/berths/rename-dialog.js', was: 'web/rename.js', status: 'renamed', add: 0, del: 0 },
];
const ok = (name, i, group = 'ci') => ({ id: `k${i}`, name, group, state: 'ok', started: t0 - 2 * H, completed: t0 - 2 * H + 41e3 + i * 7e3, job: `j${i}`, url: 'https://github.com/northlight/harbour/actions' });
const GREEN = () => ['build', 'lint', 'test (go 1.26)', 'test (go 1.25)', 'web tests', 'licences'].map((n, i) => ok(n, i));
const FAILED = { id: 'k20', name: 'e2e (webkit)', group: 'ci', state: 'failed', words: '2 of 118 failed', started: t0 - 3 * H, completed: t0 - 3 * H + 6 * 60e3, job: 'j20', annotations: 2, url: 'https://github.com/northlight/harbour/actions' };
const RUNNING = { id: 'k21', name: 'e2e (chromium)', group: 'ci', state: 'running', started: t0 - 70e3, job: 'j21', url: 'https://github.com/northlight/harbour/actions' };
const checksOf = (list) => {
  const good = list.filter((k) => k.state === 'ok' || k.state === 'skipped').length;
  return { state: !list.length ? 'none' : list.some((k) => k.state === 'running') ? 'pending' : list.some((k) => k.state === 'failed') ? 'failure' : 'success', ok: good, total: list.length, list };
};
const BODY = `Renaming a berth made a new one, so its lifts stayed with the old name and the day's plan showed an empty quay.

- the berth keeps its id, only the name changes
- lifts on it are marked as changed, so the crane sees it
- [x] tested with the December plan
- [ ] the printed plan still shows the old name until midnight

\`\`\`go
must(t, s.Rename("b4", "North 4"))
\`\`\`

Fixes #198.`;

// a pull request, as GET /api/pull answers it, with what the list says of it (waits, asked)
const pull = (o) => ({
  kind: 'pull', repo: 'northlight/harbour', state: 'open', author: { login: ME }, body: '', head: { ref: 'berth-rename', sha: sha('a') }, base: { ref: 'main', sha: sha('0') },
  add: 55, del: 5, files: 5, commits: 3, created: t0 - 2 * D, people: [], thread: [], checks: checksOf(GREEN()), labels: [],
  merge: { state: 'blocked', can: false, methods: ['merge', 'squash', 'rebase'], default: 'squash' }, can: { ready: true, close: true }, ...o,
});
const CLEAN = { state: 'clean', can: true, methods: ['merge', 'squash', 'rebase'], default: 'squash' };
const items = [
  pull({ number: 231, title: 'Keep the lift schedule when a berth is renamed', author: { login: 'ada-okafor' }, asked: true, updated: t0 - 34 * 60e3, unread: true, body: BODY, labels: ['schedule'],
    can: { review: true }, people: [{ login: 'bram-dewit', state: 'commented', at: t0 - H }, { login: ME, state: 'asked' }],
    thread: [
      { id: 'rc:1', kind: 'review-comment', author: { login: 'bram-dewit' }, body: 'Do we want the crane to see this at once, or with the next plan?', path: 'internal/schedule/schedule.go', line: 27, at: t0 - H },
      { id: 'c:2', kind: 'comment', author: { login: 'ada-okafor' }, body: 'At once: the driver looks at the tablet, not at the plan. `Changed` is what the tablet listens to.', at: t0 - 34 * 60e3 }] }),
  pull({ number: 228, title: 'Lift plan: two boats on one cradle', updated: t0 - 2 * H, unread: true, head: { ref: 'two-on-one', sha: sha('b') }, checks: checksOf([FAILED, ...GREEN()]), can: { ready: true, close: true, rerun: true },
    body: 'Small boats share a cradle when both are under 4 t.', people: [{ login: 'ada-okafor', state: 'approved', at: t0 - 5 * H }] }),
  pull({ number: 77, repo: 'northlight/lamps', title: 'Dim the quay lights between midnight and five', updated: t0 - 5 * H, head: { ref: 'dim-at-night', sha: sha('c') }, merge: CLEAN, files: 3, commits: 2, add: 31, del: 9,
    people: [{ login: 'dmitri-volkov', state: 'approved', at: t0 - 5 * H }], thread: [{ id: 'r:9', kind: 'review', state: 'approved', author: { login: 'dmitri-volkov' }, body: 'Looks good on the test pole.', at: t0 - 5 * H }] }),
  pull({ number: 225, title: 'Print the plan in landscape, with the tide at the foot of each day and the crane driver’s name beside it', updated: t0 - 60e3, head: { ref: 'print-plan', sha: sha('d') }, checks: checksOf([RUNNING, ...GREEN()]),
    people: [{ login: 'chiara-conti', state: 'asked' }] }),
  pull({ number: 80, repo: 'northlight/lamps', title: 'Lamp samples over Bluetooth', draft: true, updated: t0 - D, head: { ref: 'ble', sha: sha('e') }, checks: checksOf([]), merge: { ...CLEAN, state: 'draft', can: false } }),
  pull({ number: 12, repo: 'northlight/site', title: 'Winter opening hours', author: { login: 'chiara-conti' }, updated: t0 - 3 * D, head: { ref: 'winter', sha: sha('f') }, can: { review: true }, people: [{ login: 'elena-marsh', state: 'approved', at: t0 - 3 * D }] }),
  { kind: 'issue', repo: 'northlight/harbour', number: 198, title: 'A renamed berth loses its lifts', author: { login: 'bram-dewit' }, assigned: true, state: 'open', updated: t0 - 26 * H, labels: ['bug', 'schedule'], can: { close: true },
    body: 'Rename **North 4** on the berth page, then open today’s plan: the berth is empty.\n\nThe lifts are still there under the old name.', thread: [{ id: 'c:4', kind: 'comment', author: { login: ME }, mine: true, body: 'I can see it with the December plan. Ada is on it.', at: t0 - 25 * H }] },
  { kind: 'issue', repo: 'northlight/site', number: 9, title: 'Tide table in the reader’s own time zone', author: { login: ME }, state: 'open', updated: t0 - 6 * D, labels: [], can: { close: true }, body: 'It is always UTC.', thread: [] },
];
if (set.many) for (let i = 0; i < 40; i++) items.push(pull({ number: 100 + i, title: `Tidy the crane driver’s page, part ${i + 1}`, updated: t0 - (4 + i) * D, head: { ref: `tidy-${i}`, sha: sha('9') } }));

const wire = (it) => ({ mine: it.author.login === ME, url: `https://github.com/${it.repo}/${it.kind === 'issue' ? 'issues' : 'pull'}/${it.number}`, ...it });
const review = (it) => { const r = it.people.map((x) => x.state); return r.includes('changes_requested') ? 'changes' : r.includes('approved') ? 'approved' : 'required'; };
const waits = (it) => {
  if (it.kind !== 'pull' || it.state !== 'open') return '';
  if (it.asked) return 'review';
  if (it.author.login !== ME || it.draft) return '';
  return it.checks.state === 'failure' ? 'failing' : review(it) === 'changes' ? 'changes' : it.merge.can && review(it) === 'approved' ? 'merge' : '';
};
const listed = (it) => ({ kind: it.kind, repo: it.repo, number: it.number, title: it.title, url: wire(it).url, author: it.author.login, updated: it.updated, unread: !!it.unread, mine: it.author.login === ME,
  ...(it.thread.length ? { comments: it.thread.length } : {}),
  ...(it.kind === 'issue' ? { assigned: !!it.assigned, labels: it.labels }
    : { draft: !!it.draft, asked: !!it.asked, review: review(it), waits: waits(it), add: it.add, del: it.del, files: it.files,
      checks: { state: it.checks.state, passed: it.checks.ok, total: it.checks.total, failing: it.checks.list.filter((k) => k.state === 'failed').map((k) => k.name) } }) });

const st = {
  signin: set.signin ?? 'done', configured: set.configured ?? true, webhooks: set.webhooks ?? 'active',
  tell: set.tell ?? { reviews: false, mine: false, comments: false },
};
const inbox = () => {
  const list = st.signin === 'done' ? items.filter((it) => it.state === 'open').map(listed) : [];
  list.sort((a, b) => (!!b.waits - !!a.waits) || b.updated - a.updated);
  return { configured: st.configured, signin: st.signin, ...(st.signin === 'done' ? { login: ME } : {}), items: set.empty ? [] : list, waiting: set.empty ? 0 : list.filter((x) => x.waits).length, total: set.empty ? 0 : list.length, rerun: true };
};
const card = () => { const v = inbox(); const pulls = v.items.filter((x) => x.kind === 'pull'); return { mode: 'user', configured: st.configured, app: 'northlight-xbin', webhooks: st.webhooks, healthy: true, manager: false, signin: st.signin, login: v.login, pulls: pulls.slice(0, 8), open: pulls.length, waiting: v.waiting }; };
const page = () => ({ mode: 'user', configured: st.configured, manager: !!set.manager, app: { slug: 'northlight-xbin', installUrl: 'https://github.com/apps/northlight-xbin/installations/new', deviceFlow: 'on' }, events: { webhooks: st.webhooks, healthy: true } });
const code = { url: 'https://github.com/login/device', userCode: 'WDJB-MJHT', expiresAt: t0 + 14 * 60e3 + 12e3, pollId: 'p1', intervalMs: 5000 };

const refuse = (status, error) => ({ status, json: { error } });
function answer(method, path, q, b) {
  const it = items.find((x) => x.repo === (q.get('repo') ?? b?.repo) && x.number === Number(q.get('n') ?? b?.number));
  const touch = () => { it.updated = now(); it.unread = false; };
  if (set.fail && method === 'GET' && new RegExp(set.fail).test(path)) return refuse(502, 'GitHub is having trouble (502): Bad Gateway');
  switch (`${method} ${path}`) {
    case 'GET /api/inbox': return { json: inbox() };
    case 'GET /api/card': return { json: card() };
    case 'GET /api/page': return { json: page() };
    case 'GET /api/tell': return { json: st.tell };
    case 'PUT /api/tell': st.tell = b; return { json: b };
    case 'PUT /api/seen': it.unread = !!b.unread; return { json: { ok: true } };
    case 'GET /api/issue': case 'GET /api/pull': { it.unread = false; const { waits: _w, asked: _a, unread: _u, ...v } = wire(it); return { json: it.kind === 'pull' ? { ...v, review: review(it) } : v }; }
    case 'GET /api/pull/files': return { json: { files: files().slice(0, it.files), total: it.files } };
    case 'GET /api/checks/annotations': return { json: { items: [
      { path: 'web/berths/rename.spec.js', startLine: 41, level: 'failure', title: 'keeps the lifts of a renamed berth', message: 'expected 3 lifts, saw 0' },
      { path: 'web/berths/rename.spec.js', startLine: 77, level: 'warning', title: '', message: 'The dialog took 1.9 s to open.' }] } };
    case 'GET /api/checks/log': return { json: { text: '2026-12-26T09:14:02.1200000Z Running 118 tests with 4 workers\n2026-12-26T09:18:40.0000000Z   1) berths/rename.spec.js:41 keeps the lifts of a renamed berth\n2026-12-26T09:18:40.0000000Z      expected 3 lifts, saw 0\n2026-12-26T09:19:58.0000000Z   2 failed, 116 passed (5.6m)\n2026-12-26T09:19:58.0000000Z ##[error]Process completed with exit code 1.\n', complete: true } };
    case 'POST /api/comment': { const c = { id: `c:${now()}`, kind: 'comment', author: { login: ME }, mine: true, body: b.body ?? b.text, at: now() }; it.thread.push(c); touch(); return { status: 201, json: c }; }
    case 'POST /api/pull/review': {
      const state = { approve: 'approved', changes: 'changes_requested', comment: 'commented' }[b.event];
      it.people = [...it.people.filter((p) => p.login !== ME), { login: ME, state, at: now() }]; it.asked = false;
      if (state === 'approved') Object.assign(it, { merge: CLEAN });
      if (b.body || state !== 'commented') it.thread.push({ id: `r:${now()}`, kind: 'review', state, author: { login: ME }, mine: true, body: b.body ?? '', at: now() });
      touch(); return { json: { ok: true } };
    }
    case 'POST /api/pull/merge': if (!it.merge.can) return refuse(412, 'GitHub doesn’t merge it now: at least 1 approving review is required.'); Object.assign(it, { state: 'merged', mergedBy: ME, ended: now(), can: {}, merge: { state: 'unknown', can: false } }); touch(); return { json: { merged: true, method: b.method } };
    case 'POST /api/pull/draft': it.draft = b.draft; it.merge = { ...it.merge, state: b.draft ? 'draft' : 'blocked', can: false }; touch(); return { json: { draft: b.draft } };
    case 'POST /api/pull/rerun': it.checks = checksOf([{ ...RUNNING, name: 'e2e (webkit)', started: now() }, ...GREEN()]); it.can = { ...it.can, rerun: false }; touch(); return { status: 202, json: { runs: 1 } };
    case 'POST /api/state': it.state = b.state; it.can = b.state === 'open' ? { close: true, ready: true } : { reopen: true }; touch(); return { json: { state: b.state } };
    case 'GET /scm/signin': return { json: st.signin === 'pending' ? { state: 'pending', signin: code } : { state: st.signin, ...(st.signin === 'done' ? { identity: { kind: 'person', login: ME, id: 1 } } : {}) } };
    case 'POST /scm/signin': st.signin = 'pending'; return { json: { state: 'pending', signin: code } };
    case 'DELETE /scm/signin': st.signin = 'none'; return { status: 204, json: null };
    default: return path.startsWith('/scm/signin/') ? { json: { state: 'pending', signin: code } } : refuse(404, `no such route here: ${method} ${path}`);
  }
}

const real = window.xbin;
export const calls = [];
async function fetchStub(url, opts = {}) {
  const u = new URL(String(url), 'http://x');
  const own = `/api/${real.self}`;
  if (!u.pathname.startsWith(`${own}/`)) return real.fetch(url, opts);
  const method = (opts.method ?? 'GET').toUpperCase(), path = u.pathname.slice(own.length);
  if (set.slow && method === 'GET') await new Promise((r) => setTimeout(r, set.slow));
  let body = null;
  try { body = opts.body ? JSON.parse(opts.body) : null; } catch { /* none */ }
  calls.push({ method, path, body });
  const a = answer(method, path, u.searchParams, body);
  const status = a.status ?? 200;
  return new Response(status === 204 ? null : JSON.stringify(a.json), { status, headers: { 'Content-Type': 'application/json' } });
}
window.xbin = Object.freeze({ ...real, partition: set.partition ?? 'user:e2e', fetch: fetchStub });
globalThis.GH_CALLS = calls;
