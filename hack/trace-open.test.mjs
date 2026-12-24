// hack/trace-open.test.mjs — what opens "Diagnose context" (D355): the deep
// links of /xbin/trace (web/trace/open.js parseLink, linkHash, atOf), its
// shortcut, and xbind's host wiring (web/trace/hosts/xbind.js): a read's
// route and query, a refusal as kit.js types it, and which source a session
// gets — its trace routes, or its event log where xbind serves no trace —
// with a stand-in fetch. Run by `make js-test`. The overlay itself (its grey
// layout, Esc, the focus going back) is driven by hack/ui-harness
// (traceTile).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseLink, linkHash, linkFor, atOf, isTraceKey, shortcutWord, WORDS } from '../web/trace/open.js';
import { queryOf, pathOf, httpSource, sessionSource, traceBase, refusal, TraceRefused, TRUTH_WORDS, logMeta } from '../web/trace/hosts/xbind.js';
import { readFileSync } from 'node:fs';
import { validate } from '../web/trace/model/validate.js';

const H = 'a'.repeat(64);

test('a session link: its id and what it shows first, in the grammar\'s order', () => {
  const st = parseLink(`#s=sess-1&call=12&part=${H}&range=3-40&view=graph`);
  assert.deepEqual(st, { kind: 'session', id: 'sess-1', call: 12, part: H, range: [3, 40], at: null, view: 'graph' });
  assert.equal(linkHash(st), `s=sess-1&call=12&part=${H}&range=3-40&view=graph`);
  assert.equal(linkFor(st), `/xbin/trace#s=sess-1&call=12&part=${H}&range=3-40&view=graph`);
  assert.equal(atOf(st), 'call:12');
  const m = parseLink('#s=s1&at=msg%3A42&view=inspector');
  assert.equal(m.at, 'msg:42');
  assert.equal(atOf(m), 'msg:42', 'a node named outright comes first');
  assert.equal(linkHash(m), 's=s1&at=msg%3A42&view=inspector');
  assert.equal(parseLink('#s=s1&at=nope:1').at, null, 'a node of no kind the protocol has');
});

test('a past session\'s link, alone or with fields; a trailing slash a redirect left is not part of it', () => {
  assert.deepEqual(parseLink('#h=h-claude1'), { kind: 'history', id: 'h-claude1', call: null, part: null, range: null, at: null, view: null });
  assert.deepEqual(parseLink(`h=h1&part=${H}/`), { kind: 'history', id: 'h1', call: null, part: H, range: null, at: null, view: null });
  assert.equal(atOf(parseLink(`#h=h1&part=${H}`)), `part:${H}`);
  assert.equal(linkHash({ kind: 'history', id: 'h1' }), 'h=h1');
});

test('what doesn\'t parse is dropped, never guessed; no session, no link', () => {
  assert.equal(parseLink(''), null);
  assert.equal(parseLink('#call=3'), null);
  assert.equal(parseLink('#s=a b'), null, 'an id with a space');
  assert.equal(parseLink('#s=' + 'x'.repeat(129)), null, 'an id past 128');
  const st = parseLink('#s=s1&call=0&part=xyz&range=9-3&view=Graph!');
  assert.deepEqual(st, { kind: 'session', id: 's1', call: null, part: null, range: null, at: null, view: null });
  assert.equal(parseLink(`#s=s1&range=1-2`).range, null, 'a range without its part');
  assert.equal(parseLink(`#s=s1&part=${H}&range=5-2`).range, null, 'a range backwards');
  assert.equal(parseLink(`#s=s1&part=${H.toUpperCase()}`).part, H, 'a hash in capitals is the same hash');
  assert.equal(atOf(null), '');
});

test('an id with characters a URL escapes comes back the same', () => {
  const st = { kind: 'session', id: 'a:b.c_d-e' };
  assert.equal(parseLink('#' + linkHash(st)).id, 'a:b.c_d-e');
});

test('the shortcut is Ctrl/⌘+Shift+D and nothing else held', () => {
  assert.ok(isTraceKey({ key: 'D', shiftKey: true, ctrlKey: true }));
  assert.ok(isTraceKey({ key: 'D', shiftKey: true, metaKey: true }));
  assert.ok(isTraceKey({ key: 'Ð', code: 'KeyD', shiftKey: true, ctrlKey: true }), 'a layout whose D is another letter');
  assert.ok(!isTraceKey({ key: 'D', shiftKey: true, ctrlKey: true, altKey: true }));
  assert.ok(!isTraceKey({ key: 'd', ctrlKey: true }), 'without Shift: the browser\'s bookmark');
  assert.ok(!isTraceKey({ key: 'D', shiftKey: true }));
  assert.ok(!isTraceKey(null));
  assert.equal(shortcutWord(true), '⌘⇧D');
  assert.equal(shortcutWord(false), 'Ctrl+Shift+D');
  assert.equal(WORDS.item, 'Diagnose context');
});

test('a read\'s route and query: arrays comma-separated, hashes as h, the number in the path', () => {
  assert.equal(pathOf('head'), '/head');
  assert.equal(pathOf('calls', { from: 1, limit: 500, fields: ['n', 'in'] }), '/calls?from=1&limit=500&fields=n,in');
  assert.equal(pathOf('call', { n: 12, from: 4096 }), '/call/12?from=4096');
  assert.equal(pathOf('body', { n: 3, offset: 0, limit: 1024, wire: 'upstream' }), '/body/3?offset=0&limit=1024&wire=upstream');
  assert.equal(pathOf('parts', { hashes: [H, 'b'.repeat(64)], offset: 10 }), `/parts?h=${H},${'b'.repeat(64)}&offset=10`);
  assert.equal(pathOf('search', { q: 'a & b', kinds: ['tool.def'] }), '/search?q=a%20%26%20b&kinds=tool.def');
  assert.equal(pathOf('analysis', { id: 'an/1' }), '/analyses/an%2F1');
  assert.equal(pathOf('analyse', { kind: 'why' }), '/analyses');
  assert.equal(queryOf({ a: null, b: undefined }), '');
  assert.equal(traceBase({ kind: 'session', id: 's 1' }), '/api/xbin/term/sessions/s%201/trace');
  assert.equal(traceBase({ kind: 'history', id: 'h1' }), '/api/xbin/agent/history/h1/trace');
});

// a fetch answering from a table: path → [status, body]
function stand(table, log = []) {
  return async (u, o) => {
    log.push([o && o.method || 'GET', u, o && o.body]);
    const hit = table[u] ?? table[u.split('?')[0]];
    const [status, body] = hit || [404, null];
    return { ok: status >= 200 && status < 300, status, json: async () => { if (body == null) throw new Error('not JSON'); return body; } };
  };
}

const HEAD = { v: 1, id: 's1', kind: 'session', source: 'engine', rev: 3, caps: { exact: true, body: true, search: true, findings: true, analyse: true, watch: true } };

test('a session xbind serves a trace for: its routes, its caps from the head, analyse posted as JSON', async () => {
  const log = [];
  const f = stand({ '/api/xbin/term/sessions/s1/trace/head': [200, HEAD], '/api/xbin/term/sessions/s1/trace/analyses': [200, { id: 'a1', status: 'queued' }] }, log);
  const got = await sessionSource({ kind: 'session', id: 's1' }, f, () => { throw new Error('the log is not read'); });
  assert.equal(got.kind, 'engine');
  assert.deepEqual(got.source.caps, HEAD.caps);
  assert.deepEqual(await got.source.analyse({ kind: 'why', target: { msg: 'm1' }, question: 'why?' }), { id: 'a1', status: 'queued' });
  const post = log.find((x) => x[0] === 'POST');
  assert.equal(post[1], '/api/xbin/term/sessions/s1/trace/analyses');
  assert.deepEqual(JSON.parse(post[2]), { kind: 'why', target: { msg: 'm1' }, question: 'why?' });
  assert.equal(TRUTH_WORDS[got.kind][0], 'Exact: the requests as sent');
});

test('a refused read rejects with the TraceError as its body, and its status', async () => {
  const err = { error: 'no call 9', code: 'not_found' };
  const src = httpSource('/x/trace', { fetch: stand({ '/x/trace/call/9': [404, err] }) });
  await assert.rejects(src.call({ n: 9 }), (e) => e instanceof TraceRefused && e.status === 404 && e.body.code === 'not_found' && e.message === 'no call 9');
  const plain = httpSource('/x/trace', { fetch: stand({}) });
  await assert.rejects(plain.head(), (e) => e.status === 404 && e.body === null);
});

test('xbind serves this session no trace (501, or no trace routes at all): the event log, as xbind saw it over ACP', async () => {
  const events = [{ seq: 1, type: 'prompt' }, { seq: 2, type: 'message' }, { seq: 3, type: 'idle' }];
  for (const head of [[501, { error: 'only its event log', code: 'unsupported' }], [404, null]]) {
    const log = [];
    const f = stand({
      '/api/xbin/term/sessions/s1/trace/head': head,
      '/api/xbin/term/sessions/s1/events': [200, null], // replaced below by the paging stand-in
    }, log);
    let page = 0;
    const paged = async (u, o) => {
      if (u.startsWith('/api/xbin/term/sessions/s1/events?since=')) {
        log.push(['GET', u]);
        assert.match(u, /&images=ref$/, 'a log\'s pictures by reference: the debugger reads none');
        const since = +/since=(\d+)/.exec(u)[1];
        const got = page++ === 0 ? events.slice(0, 2) : since === 2 ? events.slice(2) : [];
        return { ok: true, status: 200, json: async () => ({ events: got, next: since + got.length }) };
      }
      return f(u, o);
    };
    let given = null;
    const model = async () => ({ fromAcpLog: (evs, meta) => { given = { evs, meta }; return { caps: { exact: false }, head: () => ({ v: 1, source: 'acp' }), calls: () => ({ total: 0 }) }; } });
    const got = await sessionSource({ kind: 'session', id: 's1' }, paged, model);
    assert.equal(got.kind, 'acp');
    assert.deepEqual(given.evs.map((e) => e.seq), [1, 2, 3], `every event, a page at a time (${head[0]})`);
    assert.deepEqual(given.meta, { id: 's1', kind: 'session' }, 'the reducer\'s own meta shape: flat, never nested');
    assert.deepEqual(await got.source.head(), { v: 1, source: 'acp' }, 'a model that answers at once is a source of promises');
    assert.ok(got.source.calls() instanceof Promise);
    assert.equal(TRUTH_WORDS.acp[0], 'As xbind saw it over ACP');
  }
});

test('a past session\'s log comes in one answer, with its meta', async () => {
  const f = stand({ '/api/xbin/agent/history/h1/trace/head': [501, { error: 'x', code: 'unsupported' }], '/api/xbin/agent/history/h1/events': [200, { meta: { provider: 'claude' }, events: [{ seq: 1 }] }] });
  let given = null;
  await sessionSource({ kind: 'history', id: 'h1' }, f, async () => ({ fromAcpLog: (evs, meta) => { given = meta; return { head: () => ({}) }; } }));
  assert.deepEqual(given, { id: 'h1', kind: 'history', provider: 'claude' }, 'a history entry\'s facts, flat');
});

test('a refusal or a session gone is said, never answered from the log', async () => {
  const never = () => { throw new Error('the log must not be read'); };
  for (const [status, body, head] of [[403, { error: 'not yours', code: 'forbidden' }, /may not read/], [404, { error: 'gone', code: 'not_found' }, /gone/], [410, { error: 'gone', code: 'gone' }, /gone/]]) {
    // (xbind's routes are there: a past session's head is refused alike)
    const f = stand({ '/api/xbin/term/sessions/s1/trace/head': [status, body], '/api/xbin/agent/history/s1/trace/head': [status, body] });
    await assert.rejects(sessionSource({ kind: 'session', id: 's1' }, f, never), (e) => head.test(refusal(e)[0]), `${status} ${body.code}`);
  }
  assert.match(refusal(new Error('the debugger kit\'s views are not built yet: kit revision 1 holds its contract only'))[0], /isn't built/);
});

test('a live session that ended is read from its history, the same id', async () => {
  const f = stand({
    '/api/xbin/term/sessions/s1/trace/head': [404, { error: 'no such session', code: 'not_found' }],
    '/api/xbin/agent/history/s1/trace/head': [200, { ...HEAD, kind: 'history' }],
  });
  const got = await sessionSource({ kind: 'session', id: 's1' }, f, () => { throw new Error('no log'); });
  assert.deepEqual(got.st, { kind: 'history', id: 's1' });
  assert.equal(got.kind, 'engine');
  // with no trace routes at all: the live log is gone (404), the history's is read
  const g = stand({ '/api/xbin/agent/history/s1/events': [200, { meta: null, events: [{ seq: 1 }] }] });
  let seen = null;
  const got2 = await sessionSource({ kind: 'session', id: 's1' }, async (u, o) => (u.includes('/term/sessions/s1/events') ? { ok: false, status: 404, json: async () => null } : g(u, o)),
    async () => ({ fromAcpLog: (evs, meta) => { seen = meta; return { head: () => ({}) }; } }));
  assert.deepEqual(got2.st, { kind: 'history', id: 's1' });
  assert.equal(seen.kind, 'history');
});

// The pieces built apart meet: xbind's host hands a session's event log to
// the kit's REAL reducer (model/from-acp.js), and what comes back is a
// source in the contract's shapes that names the coding agent — for a live
// session from its own row, for a past one from its history entry.
test('the event-log path end to end: the real reducer, a live session\'s row and a history entry\'s facts', async () => {
  const fx = JSON.parse(readFileSync(new URL('../sdk/acp/testdata/transcripts/permission.json', import.meta.url), 'utf8'));
  const events = fx.events || fx;
  assert.ok(Array.isArray(events) && events.length > 0, 'the shared transcript has events');
  assert.deepEqual(logMeta({ kind: 'session', id: 's1' }, { id: 'other', kind: 'agent', provider: 'codex', name: 'Fix the build', cwd: 'apps/x', created: '2026-12-16T10:00:00Z', token: 'never passed on' }),
    { id: 's1', kind: 'session', provider: 'codex', name: 'Fix the build', created: '2026-12-16T10:00:00Z', tile: 'apps/x' }, 'the id and kind asked for; only the facts the reducer reads');
  assert.deepEqual(logMeta({ kind: 'history', id: 'h1' }, null), { id: 'h1', kind: 'history' });
  const real = () => import('../web/trace/model/from-acp.js');
  const answer = (v, status = 200) => ({ ok: status < 300, status, json: async () => v });
  // a live session: no trace routes (a plain 404), its log in one page, its row says which agent it is
  const live = async (u) => {
    if (u.endsWith('/trace/head')) return answer(null, 404);
    if (u.includes('/term/sessions/s1/events')) return answer(/since=0&/.test(u) ? { events, next: events.length } : { events: [], next: events.length });
    if (u === '/api/xbin/term/sessions/s1') return answer({ id: 's1', provider: 'codex', name: 'Fix the build', cwd: 'apps/x' });
    return answer(null, 404);
  };
  const got = await sessionSource({ kind: 'session', id: 's1' }, live, real);
  assert.equal(got.kind, 'acp');
  const head = await got.source.head();
  assert.deepEqual(validate('Head', head), [], 'the head is the contract\'s');
  assert.equal(head.id, 's1');
  assert.equal(head.source, 'acp');
  assert.equal(head.agent.provider, 'codex', 'the live session\'s row reached the reducer');
  assert.equal(head.title, 'Fix the build');
  const steps = await got.source.steps({ limit: 2000 });
  assert.deepEqual(validate('StepsPage', steps), []);
  assert.ok(steps.items.length > 0, 'the log became steps');
  // a past session: its history entry carries the facts
  const past = async (u) => {
    if (u.endsWith('/trace/head')) return answer({ error: 'x', code: 'unsupported' }, 501);
    if (u === '/api/xbin/agent/history/h1/events?images=ref') return answer({ meta: { id: 'h1', provider: 'claude', name: 'Yesterday', cwd: 'apps/y', created: '2026-12-15T10:00:00Z', ended: '2026-12-15T11:00:00Z' }, events });
    return answer(null, 404);
  };
  const old = await sessionSource({ kind: 'history', id: 'h1' }, past, real);
  const h2 = await old.source.head();
  assert.deepEqual(validate('Head', h2), []);
  assert.equal(h2.kind, 'history');
  assert.equal(h2.agent.provider, 'claude');
  assert.equal(h2.status, 'done', 'a history entry that ended is done');
});

// The Agent tab and the debugger name a message alike: for every agent
// message the tab's fold draws from a shared transcript, the ref the tab
// hands over (msgRef) names a message the kit's REAL reducer of the same
// log made — the right one: its text begins as the tab's bubble does.
test('an agent message of the Agent tab is a message of the event-log trajectory, by the same name', async () => {
  const { readdirSync } = await import('node:fs');
  const { Fold, blockOf } = await import('../web/agent-fold.js');
  const { msgRef } = await import('../web/trace/open.js');
  const { fromAcpLog } = await import('../web/trace/model/from-acp.js');
  const dir = new URL('../sdk/acp/testdata/transcripts/', import.meta.url);
  let named = 0;
  for (const f of readdirSync(dir).filter((x) => /^[a-z-]+\.json$/.test(x))) {
    const fx = JSON.parse(readFileSync(new URL(f, dir), 'utf8'));
    const events = fx.events;
    const src = fromAcpLog(events, { id: 's1', kind: 'session' });
    const steps = src.sync.steps({ limit: 2000 }).items;
    const byMsg = new Map(steps.filter((s) => s.msg).map((s) => [s.msg, s]));
    for (const b of new Fold(events).blocks) {
      if (b.kind !== 'msg' || b.role !== 'agent') continue;
      const ref = msgRef(blockOf(b));
      assert.match(ref, /^msg:.+/, `${f}: ${ref}`);
      const step = byMsg.get(ref.slice(4));
      assert.ok(step, `${f}: the tab names ${ref} (block ${b.key}); the trajectory has ${[...byMsg.keys()].join(' ')}`);
      named++;
    }
  }
  assert.ok(named >= 9, `agent messages named across the transcripts: ${named}`);
  assert.equal(msgRef({ k: 12 }), 'msg:m12');
  assert.equal(msgRef({ k: 12, mid: 'm-3-1' }), 'msg:m-3-1');
});
