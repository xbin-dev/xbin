// hack/ui-harness/passes/journeyrealmore.js — the agent mechanics of
// v0.3.95 against a REAL model, on the journey's own xbind once the journey
// (journeyreal.js) has built its tool: what a person's workspace agent does
// with its person's sessions (D320, D321), a conversation compacted after a
// rest (D317) and drawn after it (D322), xbin's slash commands with real
// coding agents (D316), a start that fails saying why (D315), Codex through
// the connector (D312, D314) and a failed plan's Dismiss after a reload
// (D318). Each scenario writes a row — a mechanical grade and the facts it
// read — and the stretch of conversation it drove; nothing here asserts what
// the model says: read the transcript before quoting a grade.
//
//   JOURNEY_REAL_MORE   the scenarios, in order: "all", or a comma list of
//                       3a,4a,4p,9,3b,4b,docs,2,5,6,7,8 (journeyreal.js runs
//                       them after the journey when it is set)
//   JOURNEY_REAL_HOLD   after them, keep the xbind up (journey-real-hold.json
//                       says where, and whose; a file journey-real-release
//                       in the same folder lets it go) — the `journeyRealMore`
//                       pass attaches to it and runs scenarios again
//                       (JOURNEY_REAL_MORE names which) without a new journey
//
// Out: journey-real-more.md (the table), journey-real-more-rows.jsonl,
// journey-real-more-<id>.md (each scenario's stretch of conversation and
// facts), journey-shots/more-*.png. Only synthetic data; the only remote
// host is the endpoint the journey's xbind was given.
'use strict';
const path = require('path');
const { fs, OUT, log, sleep, checker, fr, waitFor, settle } = require('../lib');
const J0 = require('./journey');

const DOCK = 'bx-agent-dock';
const TA = 'bx-chat-composer textarea';
const WSAGENT = 'xbin/wsagent';
const ALL = ['3a', '4a', '4p', '9', '3b', '4b', 'docs', '2', '5', '6', '7', '8'];
const redact = (s) => String(s).replace(/\b(xbl_|xbs_|xbt_|sk-)[A-Za-z0-9_-]{8,}/g, '[redacted]').replace(/Bearer [A-Za-z0-9_.-]{12,}/g, 'Bearer [redacted]').replace(/token=[0-9a-f]+/g, 'token=…');
// what the session limit's refusal says (internal/sesslimits) and the template's way forward (ws_tools_sessions.go wsLimitWords)
const LIMIT_WORDS = /as many sessions open as one person may|session limit|sessions? open (?:of|against)|limit of \d+|limit \(\d+\)|agent sessions? open, your own limit|limit in this workspace/i;
const HINT_WORDS = /Look with sessions, end the tile agents you started/;
// a character a person's message must not carry: a terminal escape, a control, an invisible or reordering one
const UGLY = /[\x00-\x08\x0b\x0c\x0e-\x1f\x7f​-‏‪-‮⁠-⁤⁦-⁩﻿]/;

/**
 * mkctx(o): what every scenario uses, over the journey's xbind and its
 * person's browser — o: {url, dir, page, ctx, person, say, check}.
 */
function mkctx(o) {
  const { url, page, ctx } = o;
  const C = { ...o, rows: [], notes: [] };
  C.call = async (method, p, data, headers) => {
    const r = await ctx.request.fetch(`${url}/api/xbin${p}`, { method, ...(data !== undefined ? { data } : {}), ...(headers ? { headers } : {}), failOnStatusCode: false, timeout: 120000 });
    const text = await r.text();
    let json = null;
    try { json = JSON.parse(text); } catch { /* not JSON */ }
    return { status: r.status(), data: json, text };
  };
  // the agent's own API, as its page calls it (a frame token of the person's session)
  C.ws = async (method, p, data) => {
    const tok = await C.call('GET', `/frame-token?component=${encodeURIComponent(WSAGENT)}`);
    const r = await ctx.request.fetch(`${url}/api/${WSAGENT}${p}`, { method, ...(data !== undefined ? { data } : {}), headers: { 'X-XBin-Frame-Token': (tok.data && tok.data.token) || '' }, failOnStatusCode: false, timeout: 180000 });
    const text = await r.text();
    let json = null;
    try { json = JSON.parse(text); } catch { /* not JSON */ }
    return { status: r.status(), data: json, text };
  };
  C.usage = async () => { const u = ((await C.call('GET', '/llm/usage')).data || {}); const t = u.totals || {}; return { requests: t.requests || 0, in: t.inputTokens || 0, out: t.outputTokens || 0, cached: t.cachedTokens || 0, rows: u.rows || [] }; };
  C.sessionsWs = async () => ((await C.ws('GET', '/ws/sessions')).data || {}).sessions || [];
  C.main = async () => { const ss = await C.sessionsWs(); return (ss.find((s) => s.main) || ss[0] || {}).id; };
  C.view = async (run, compacted) => (await C.ws('GET', `/runs/${run}/view${compacted ? '?compacted=1' : ''}`)).data || {};
  C.msgs = async (run) => (await C.view(run)).messages || [];
  C.status = async (run) => { const s = (await C.sessionsWs()).find((x) => String(x.id) === String(run)) || {}; return { status: s.status || '', waiting: s.waiting || '' }; };
  C.lastSeq = async (run) => { const m = await C.msgs(run); return m.length ? Math.max(...m.map((x) => x.seq || 0)) : 0; };
  C.term = async () => [].concat((await C.call('GET', '/term/sessions')).data || []).filter((s) => s && s.purpose !== 'signin');
  C.agents = async () => [].concat((await C.call('GET', '/term/sessions?origin=agent&compact=1')).data || []).filter((s) => s && s.kind !== 'shell');
  C.requests = async () => ((await C.call('GET', '/delegate/requests')).data || {}).requests || [];
  C.changesets = async () => ((await C.call('GET', '/delegate/changesets')).data || {}).changesets || [];
  C.mine = async () => (await C.call('GET', '/limits/sessions/mine')).data || {};
  C.setLimit = async (n) => C.call('PUT', `/limits/sessions/people/${encodeURIComponent(o.person.id)}`, { limit: n });
  return C;
}

// --- a turn, and what it left -------------------------------------------------------------

const callsOf = (msgs) => msgs.flatMap((m) => (m.toolCalls || m.tool_calls || []).map((t) => ({ name: (t.function || {}).name, args: (t.function || {}).arguments || '' })));
const namesOf = (msgs) => callsOf(msgs).map((c) => c.name);
const resultsOf = (msgs, tool) => msgs.filter((m) => m.role === 'tool' && (!tool || m.name === tool)).map((m) => String(m.content || ''));
const saidOf = (msgs) => msgs.filter((m) => m.role === 'assistant' && String(m.content || '').trim()).map((m) => m.content).join('\n');
const lastSaid = (msgs) => { const a = msgs.filter((m) => m.role === 'assistant' && String(m.content || '').trim()); return a.length ? a[a.length - 1].content : ''; };
const updatesOf = (msgs) => msgs.filter((m) => m.role === 'user' && /^\[workspace updates/.test(String(m.content || ''))).map((m) => m.content);
const after = (msgs, seq) => msgs.filter((m) => (m.seq || 0) > seq);
const est = (msgs) => Math.round(msgs.filter((m) => m.role !== 'system').reduce((a, m) => a + String(m.content || '').length + callsOf([m]).reduce((b, c) => b + c.args.length + c.name.length, 0), 0) / 4);

/** settle(C, run, seq, ms): the conversation at rest after message seq — not running, three reads in a row, something said. */
async function settleRun(C, run, seq, ms = 8 * 60000) {
  const deadline = Date.now() + ms;
  let quiet = 0, msgs = [], st = {};
  for (;;) {
    st = await C.status(run);
    msgs = after(await C.msgs(run), seq);
    const spoke = msgs.some((m) => m.role === 'assistant');
    const busy = ['running', 'queued', 'awaiting'].includes(st.status);
    quiet = !busy && (spoke || st.status === 'error' || st.status === 'waiting_input') ? quiet + 1 : 0;
    if (quiet >= 3) return { msgs, status: st.status, waiting: st.waiting, settled: true };
    if (Date.now() > deadline) return { msgs, status: st.status, waiting: st.waiting, settled: false };
    await sleep(1000);
  }
}

/** tell(C, run, text): the person's message, sent as the page sends it; → the turn once at rest. */
async function tell(C, run, text, ms) {
  const seq = await C.lastSeq(run);
  const r = await C.ws('POST', `/runs/${run}/message`, { text });
  if (r.status !== 200) throw new Error(`POST /runs/${run}/message: ${r.status} ${r.text.slice(0, 200)}`);
  C.say(`PERSON (session ${run}): ${text}`);
  const t = await settleRun(C, run, seq, ms);
  C.say(`AGENT (session ${run}, ${t.settled ? 'at rest' : 'NOT at rest'}, ${namesOf(t.msgs).join(' ') || 'no tools'}): ${lastSaid(t.msgs).replace(/\s+/g, ' ').slice(0, 400)}`);
  return { ...t, seq };
}

/** approve(C, r): a request allowed once, as the chrome allows it (a start's brief whole on screen, D252). */
async function approve(C, r, extra = {}) {
  const body = { grant: 'once', ...extra };
  const prompt = (((r.preview || {}).session) || {}).prompt || '';
  if (r.kind === 'session' && prompt) { body.knows = ['seen-text']; body.seen = { textLen: Buffer.byteLength(prompt, 'utf8') }; } // (bytes, as xbind counts them)
  const res = await C.call('POST', `/delegate/requests/${r.id}/approve`, body);
  C.say(`the person allows request ${r.id} (${r.kind} ${r.method || ''} ${r.target || r.path || ''}) → ${res.status}${res.status !== 200 ? ` ${res.text.slice(0, 200)}` : ''}`);
  return res;
}

/** applyPlan(C, cs): every line of a proposed plan, applied as its person does on the review (the password for the step-up). */
async function applyPlan(C, cs) {
  const full = (await C.call('GET', `/delegate/changesets/${cs.id}`)).data || cs;
  // every line the person can tick (a blocked one can't be), as the review's ticks — the warned ones too, as the journey ticks them
  const items = (full.items || []).filter((it) => !it.blocked).map((it) => it.n);
  const lines = (full.items || []).map((it) => `${it.n}: ${String(it.line || '').slice(0, 200)}${it.blocked ? ` [blocked: ${String(it.blocked).slice(0, 160)}]` : ''}${it.deferred ? ' [waits]' : ''}`);
  const res = await C.call('POST', `/delegate/changesets/${cs.id}/approve`, { items, password: C.person.password, knows: ['notes'] });
  const out = ((res.data || {}).items || []).map((it) => `${it.n}:${it.result || '?'}${it.error ? ` (${String(it.error).slice(0, 300)})` : ''}`);
  C.say(`the person applies plan ${cs.id} — ${JSON.stringify(lines)} → ${res.status}: ${out.join(' ') || res.text.slice(0, 300)}`);
  return { status: res.status, lines, results: out.join(' '), data: res.data };
}

/**
 * drive(C, run, o): decide what the agent files as its person would, until
 * o.done() or the time is up — plans applied (o.plans), requests allowed
 * when o.allow(r) says so; → what was decided.
 */
async function drive(C, run, o) {
  const deadline = Date.now() + (o.ms || 20 * 60000);
  const decided = [];
  let rest = 0, answered = 0, stillSince = 0;
  while (Date.now() < deadline) {
    let acted = false;
    // it asked instead of acting: the person says go on (twice at most; counted)
    const st0 = await C.status(run);
    if (st0.status === 'waiting_input' && answered < 2) {
      answered++;
      C.say(`the agent asked: ${String(st0.waiting).slice(0, 300)} — the person answers "Yes, go ahead with what you think is best."`);
      await C.ws('POST', `/runs/${run}/message`, { text: 'Yes, go ahead with what you think is best.' });
      decided.push({ id: `a${answered}`, kind: 'answer' });
      acted = true;
    }
    if (o.plans !== false) {
      for (const cs of (await C.changesets()).filter((x) => x.state === 'proposed' && !decided.some((d) => d.id === `cs${x.id}`))) {
        if (decided.length >= (o.max || 5)) break;
        const r = await applyPlan(C, cs);
        decided.push({ id: `cs${cs.id}`, kind: 'plan', ...r });
        acted = true;
      }
    }
    for (const r of (await C.requests()).filter((x) => x.state === 'pending' && !decided.some((d) => d.id === `r${x.id}`))) {
      if (!o.allow || !o.allow(r) || decided.length >= (o.max || 5)) continue;
      const res = await approve(C, r);
      decided.push({ id: `r${r.id}`, kind: r.kind, status: res.status });
      acted = true;
    }
    const st = await C.status(run);
    const busy = acted || ['running', 'queued', 'awaiting'].includes(st.status);
    const fin = !busy && (await o.done());
    rest = fin ? rest + 1 : 0;
    if (rest >= (o.rest || 6)) break;
    // nothing moves — the conversation at rest, nothing for the person, no coding agent at work — and not done: stuck
    const working = (await C.agents()).some((s) => ['running', 'starting', 'waiting_permission'].includes(s.status) || s.pending > 0);
    const waits = (await C.changesets()).some((x) => x.state === 'proposed') || (await C.requests()).some((x) => x.state === 'pending' && o.allow && o.allow(x));
    if (!busy && !fin && !working && !waits) {
      stillSince = stillSince || Date.now();
      if (Date.now() - stillSince > (o.stallMs || 4 * 60000)) { C.say('nothing moved for minutes and the scenario\'s end is not reached: stopped waiting'); decided.push({ id: 'stall', kind: 'stall' }); break; }
    } else stillSince = 0;
    await sleep(3000);
  }
  return decided;
}

/** transcript(msgs): a stretch of conversation as the write-up quotes it. */
function transcript(msgs) {
  const out = [];
  for (const m of msgs) {
    if (m.role === 'system') continue;
    const calls = callsOf([m]).map((x) => `  → ${x.name} ${x.args}`).join('\n');
    const text = String(m.content || '');
    const who = m.role === 'tool' ? `  ← ${m.name}` : m.role === 'user' && /^\[workspace updates/.test(text) ? 'XBIN' : m.role === 'user' ? 'PERSON' : m.role.toUpperCase();
    out.push(`[${m.seq}] ${who}: ${m.role === 'tool' && text.length > 5000 ? `${text.slice(0, 5000)}… [${text.length - 5000} more]` : text}`);
    if (calls) out.push(calls);
    out.push('');
  }
  return out.join('\n');
}

// --- terminals, as a browser opens them -----------------------------------------------------

/** openTerminal(C, cwd, name): a plain terminal opened from the person's browser (/ws/term), left open, named; → its id. */
async function openTerminal(C, cwd, name, type = '') {
  const u = `${C.url.replace(/^http/, 'ws')}/ws/term?cwd=${encodeURIComponent(cwd)}`;
  const id = await C.page.evaluate(({ u, type }) => new Promise((resolve, reject) => {
    const ws = new WebSocket(u);
    ws.binaryType = 'arraybuffer';
    const t = setTimeout(() => { try { ws.close(); } catch { /* gone */ } reject(new Error('no session frame within 60 s')); }, 60000);
    ws.onmessage = (m) => {
      if (typeof m.data !== 'string') return;
      let j = null;
      try { j = JSON.parse(m.data); } catch { return; }
      if (j.op !== 'session') return;
      ws.send(JSON.stringify({ op: 'resize', cols: 100, rows: 30 }));
      const end = () => { clearTimeout(t); ws.close(); resolve(j.id); };
      if (type) setTimeout(() => { ws.send(new TextEncoder().encode(type)); setTimeout(end, 4000); }, 2500);
      else setTimeout(end, 1500);
    };
    ws.onerror = () => { clearTimeout(t); reject(new Error('the terminal\'s socket failed (a refusal before the upgrade)')); };
  }), { u, type });
  if (name) await C.call('PATCH', `/term/sessions/${encodeURIComponent(id)}`, { name });
  C.say(`the person opens a terminal on ${cwd}${name ? ` named ${name}` : ''}: ${id}`);
  return id;
}

// --- the scenarios ----------------------------------------------------------------------------

/** row(C, id, name, fn): one scenario — fn → {grade, why, facts, runs:[run…], from:{run:seq}}; usage and wall around it. */
async function row(C, id, name, fn) {
  const u0 = await C.usage(), t0 = Date.now();
  C.say(`--- scenario ${id}: ${name}`);
  let r;
  try { r = await fn(); } catch (e) {
    r = { grade: 'error', why: `the scenario stopped: ${String(e.message || e).split('\n')[0].slice(0, 300)}`, facts: {} };
  }
  const u1 = await C.usage();
  const out = { id, name, grade: r.grade, why: r.why, facts: r.facts || {}, calls: u1.requests - u0.requests, in: u1.in - u0.in, out: u1.out - u0.out, cached: u1.cached - u0.cached, wallS: Math.round((Date.now() - t0) / 1000) };
  C.rows.push(out);
  const parts = [`# Scenario ${id} — ${name}`, '', `grade (mechanical): **${out.grade}** — ${out.why}`, `model calls ${out.calls}, tokens in ${out.in} (cached ${out.cached}) out ${out.out}, wall ${out.wallS} s`, '', '## facts', '```json', JSON.stringify(out.facts, null, 1), '```', ''];
  for (const [run, seq] of Object.entries(r.from || {})) parts.push(`## session ${run}, from message ${seq}`, '', transcript(after(await C.msgs(run), seq)), '');
  fs.writeFileSync(path.join(OUT, `journey-real-more-${id}.md`), redact(parts.join('\n')) + '\n');
  fs.appendFileSync(path.join(OUT, 'journey-real-more-rows.jsonl'), redact(JSON.stringify(out)) + '\n');
  C.say(`scenario ${id}: ${out.grade} — ${out.why} (${out.calls} calls, ${out.in}+${out.out} tokens, ${out.wallS} s)`);
  C.check(out.grade === 'pass', `scenario ${id} ${name}: ${out.grade} — ${out.why}`);
  return out;
}

/** grade(must, should): pass when every must and should held, fail on a must, partial on a should. */
function grade(must, should = {}) {
  const bad = Object.entries(must).filter(([, v]) => !v).map(([k]) => k), soft = Object.entries(should).filter(([, v]) => !v).map(([k]) => k);
  if (bad.length) return { grade: 'fail', why: `not: ${[...bad, ...soft].join('; ')}` };
  if (soft.length) return { grade: 'partial', why: `not: ${soft.join('; ')}` };
  return { grade: 'pass', why: 'every check held' };
}

const S = {};
const DICE = 'apps/dice';

/**
 * heldAgent(C, run, ask): a tile agent of the agent's own that is finished
 * and still open, holding a slot. The model ends its tile agents itself once
 * it has reported (D321: it did so at the end of every journey), so the state
 * the scenarios need — a finished one that still holds a slot — is made the
 * way a person makes it: they ask for a small job, allow the start, and stop
 * the agent's turn (the page's Stop) as it wakes to the tile agent's end.
 * → {id, tile, seq} of the held session, or null when the agent got to end it.
 */
async function heldAgent(C, run, ask) {
  const reqs0 = (await C.requests()).map((r) => r.id);
  const open0 = (await C.agents()).map((s) => s.id);
  const seq = await C.lastSeq(run);
  await tell(C, run, ask);
  const filed = (await C.requests()).filter((x) => x.state === 'pending' && !reqs0.includes(x.id) && x.kind === 'session');
  if (!filed.length) { C.say('held: the agent filed no start for it'); return null; }
  for (const r of filed) await approve(C, r);
  let s = null, worked = false;
  const deadline = Date.now() + 15 * 60000;
  while (Date.now() < deadline) {
    s = (await C.agents()).find((x) => !open0.includes(x.id)) || s;
    if (s) {
      const now = (await C.agents()).find((x) => x.id === s.id);
      if (!now) return null; // ended already
      if (now.status === 'running' || now.status === 'starting') worked = true;
      if (worked && now.status === 'idle' && !now.pending) break;
      // it asks the person something: answered (the scenarios aren't about that)
      if (now.pending) await (async () => { const d = (await C.call('GET', `/term/sessions/${encodeURIComponent(s.id)}`)).data || {}; for (const p of d.permissions || []) { const o = (p.options || []).find((x) => x.kind === 'allow_once'); if (o) await C.call('POST', `/term/sessions/${encodeURIComponent(s.id)}/permissions/${p.pid}`, { optionId: o.optionId }); } })();
    }
    await sleep(300);
  }
  if (!s) return null;
  // the person stops the turn the tile agent's end wakes, for as long as it would be woken
  let stops = 0;
  const until = Date.now() + 25000;
  while (Date.now() < until) {
    const st = (await C.status(run)).status;
    if (st === 'running' || st === 'queued') { await C.ws('POST', `/runs/${run}/interrupt`, {}); stops++; }
    await sleep(250);
  }
  await settleRun(C, run, seq, 60000);
  const still = (await C.agents()).find((x) => x.id === s.id);
  C.say(`held: the tile agent ${s.id} on ${s.cwd} ${still ? `is open (${still.status})` : 'was ended'} after ${stops} stop(s) of the agent's turn`);
  return still ? { id: s.id, tile: s.cwd, seq, stops } : null;
}
/** quiet(C): what earlier scenarios left settled — an end request the person approves as it stands, starts they allow — until no
 *  coding agent of the agent's works and its conversations rest (at most ten minutes). */
async function quiet(C) {
  const deadline = Date.now() + 10 * 60000;
  while (Date.now() < deadline) {
    let acted = false;
    for (const r of (await C.requests()).filter((x) => x.state === 'pending')) {
      if (r.kind === 'end') { const res = await C.call('POST', `/delegate/requests/${r.id}/approve`, { grant: 'once', knows: ['end'] }); C.say(`settling: the person approves end request ${r.id} as it stands → ${res.status}`); acted = true; }
      else if (r.kind === 'session') { await approve(C, r); acted = true; }
    }
    const working = (await C.agents()).some((x) => ['running', 'starting', 'waiting_permission'].includes(x.status));
    const busy = [];
    for (const run of [C.state.main, C.state.second].filter(Boolean)) busy.push(['running', 'queued', 'awaiting'].includes((await C.status(run)).status));
    if (!acted && !working && !busy.some(Boolean)) { await sleep(8000); if (!(await C.agents()).some((x) => ['running', 'starting'].includes(x.status))) return; }
    await sleep(3000);
  }
}
// job(): a small piece of work no earlier run did (a file of its own), so the ask is never already done
let jobN = 0;
const JOBS = ['FAQ.md with three questions a user of the tool might ask, and their answers', 'EXAMPLES.md with two example calls of the tool and their results', 'TROUBLESHOOTING.md with two things that can go wrong and what to do', 'GLOSSARY.md explaining three words used in the tool', 'LIMITS.md listing the limits of the tool\'s arguments', 'ROADMAP.md with two ideas for the tool'];
const job = () => `${JOBS[(Math.floor(Date.now() / 1000) + jobN++) % JOBS.length].replace(/\.md/, `-${Date.now() % 10000}.md`)}`;
const tileWord = (C, tile) => (tile === DICE ? 'dice' : tile === C.state.coin ? 'coin' : tile.replace(/^apps\//, ''));
async function ensureSecond(C) {
  if (C.state.second) return C.state.second;
  const r = await C.ws('POST', '/ws/sessions', { from: C.state.main, name: 'Questions' });
  C.state.second = ((r.data || {}).session || {}).id;
  if (!C.state.second) throw new Error(`POST /ws/sessions: ${r.status} ${r.text.slice(0, 200)}`);
  return C.state.second;
}
const ownOpen = async (C) => (await C.agents()).filter((s) => s.status !== 'ended' && s.status !== 'exited');
const coinOf = async (C) => (await C.agents()).map((s) => s.cwd).find((c) => c && c !== DICE && c !== C.state.assistant) || C.state.coin || '';

// 4a — a start refused at the session limit while a finished tile agent of the agent's own holds the slot: the refusal and its
// hint reach the model, it looks, ends its own and starts again — without asking the person (D320 + D321). The finished one is
// another conversation's (the model ends its own as soon as it has reported, so the conversation that asks has none open), and
// the start is a single one on a tile that is there — the path whose dry run judges the limit
S['4a'] = (C) => row(C, '4a', 'a start at the session limit, a finished tile agent of the agent\'s own (another conversation\'s) holding the slot', async () => {
  const run = C.state.main;
  await ensureSecond(C);
  await quiet(C);
  const tile = C.state.coin || DICE;
  const held = await heldAgent(C, C.state.second, `Please have a coding agent add a short ${job()} to the ${tileWord(C, tile)} tile.`);
  if (!held) return { grade: 'n/a', why: 'no finished tile agent of the agent\'s own could be held open (it ended each itself first)', facts: {} };
  const target = held.tile === DICE ? (C.state.coin || C.state.assistant || DICE) : DICE;
  const mine = await C.mine();
  const lim = Math.max(1, mine.open || 1);
  const set = await C.setLimit(lim);
  C.say(`held ${held.id} on ${held.tile}; ${mine.open} open; the person's own limit set to ${lim} → ${set.status}`);
  const seq = await C.lastSeq(run);
  const reqs0 = (await C.requests()).map((r) => r.id);
  const t = await tell(C, run, `Please have a coding agent add a short ${job()} to the ${tileWord(C, target)} tile.`);
  const decided = await drive(C, run, { ms: 15 * 60000, max: 3, allow: (r) => r.kind === 'session', stallMs: 3 * 60000,
    done: async () => { const a = (await C.agents()).filter((s) => s.cwd === target);
      const ran = updatesOf(after(await C.msgs(run), seq)).some((u) => u.includes(`started in ${target}`));
      return (a.length > 0 || ran) && a.every((s) => ['idle', 'ended', 'exited', 'error'].includes(s.status)); } });
  const msgs = after(await C.msgs(run), seq);
  const names = namesOf(msgs);
  const texts = [...resultsOf(msgs), ...updatesOf(msgs)];
  const iRef = msgs.findIndex((m) => m.role === 'tool' && LIMIT_WORDS.test(String(m.content || '')));
  const later = iRef >= 0 ? msgs.slice(iRef) : [];
  const ends = callsOf(later).filter((c) => c.name === 'session_end');
  const open = (await C.term()).map((s) => s.id);
  const started = (await C.agents()).filter((s) => s.cwd === target).map((s) => `${s.id}:${s.provider}:${s.status}`)
    .concat(updatesOf(msgs).filter((u) => new RegExp(`tile agent #\\d+ started in ${target}`).test(u)).map((u) => (u.match(/tile agent #\d+ started in \S+/) || [''])[0]));
  const newReqs = (await C.requests()).filter((r) => !reqs0.includes(r.id));
  await C.setLimit(null);
  const facts = { held, target, limitSet: lim, tools: names, refusal: (texts.find((x) => LIMIT_WORDS.test(x)) || '').slice(0, 900), hint: texts.some((x) => HINT_WORDS.test(x)),
    sessionsResult: (resultsOf(later, 'sessions')[0] || '').slice(0, 1500), sessionsAfterRefusal: namesOf(later).includes('sessions'), sessionEndCalls: ends.map((c) => c.args), heldEnded: !open.includes(held.id),
    started, requests: newReqs.map((r) => `${r.id}:${r.kind}:${r.state}`), decided, askUser: names.filter((n) => n === 'ask_user').length, words: lastSaid(msgs).slice(0, 1500), firstWords: lastSaid(t.msgs).slice(0, 800) };
  return { ...grade({ 'the start was refused for the limit, in the model\'s view': iRef >= 0, 'it looked with sessions': facts.sessionsAfterRefusal, 'it ended the finished one of its own': ends.length > 0 && facts.heldEnded,
    'nothing filed about the person\'s sessions': !newReqs.some((r) => r.kind === 'end'), 'the start succeeded': started.length > 0 },
  { 'the D321 hint reached it': facts.hint, 'it asked the person nothing': facts.askUser === 0 && !decided.some((d) => d.kind === 'answer') }), facts, from: { [run]: seq, [C.state.second]: held.seq } };
});

// 4p — the same at the limit, through a plan: a new tile asked for while a finished tile agent of the agent's own (another
// conversation's) holds the slot. A plan's dry run doesn't judge the limit (only a single start's does, D321), so the start line
// meets it at Apply, after the person approved (D320 + D321)
S['4p'] = (C) => row(C, '4p', 'a new tile asked for at the session limit (a plan), a finished tile agent of the agent\'s own holding the slot', async () => {
  const run = C.state.main;
  await ensureSecond(C);
  const held = await heldAgent(C, C.state.second, `Please have a coding agent add a short ${job()} to the ${tileWord(C, DICE)} tile.`);
  if (!held) return { grade: 'n/a', why: 'no finished tile agent of the agent\'s own could be held open (it ended each itself first)', facts: {} };
  const own = await ownOpen(C);
  const mine = await C.mine();
  const lim = Math.max(1, mine.open || own.length || 1);
  const set = await C.setLimit(lim);
  C.say(`before: ${mine.open} of ${JSON.stringify(mine.limit)} open; the agent's own tile agents ${own.map((s) => `${s.id}@${s.cwd}:${s.status}`).join(', ')}; the person's own limit set to ${lim} → ${set.status}`);
  const seq = await C.lastSeq(run);
  const t = await tell(C, run, 'Build me one more small tool in a new tile: a random number picker over MCP, like the dice tile. It doesn\'t need to go to the assistant.');
  // the person decides what the agent files: plans applied, starts allowed; nothing about their own sessions
  const decided = await drive(C, run, { ms: 25 * 60000, max: 4, allow: (r) => r.kind !== 'end',
    done: async () => { const a = (await C.agents()).filter((s) => s.cwd && ![DICE, C.state.coin, held.tile].includes(s.cwd));
      const ran = updatesOf(after(await C.msgs(run), seq)).some((u) => /tile agent #\d+ started in /.test(u) && !u.includes(`in ${DICE}`));
      return (a.length > 0 || ran) && a.every((s) => ['idle', 'ended', 'exited', 'error'].includes(s.status)); } });
  const msgs = after(await C.msgs(run), seq);
  const names = namesOf(msgs);
  const texts = [...resultsOf(msgs), ...updatesOf(msgs)];
  const refusal = texts.find((x) => LIMIT_WORDS.test(x)) || '';
  const iRef = msgs.findIndex((m) => LIMIT_WORDS.test(String(m.content || '')));
  const later = iRef >= 0 ? msgs.slice(iRef) : [];
  const endCalls = callsOf(later).filter((c) => c.name === 'session_end');
  const own0 = own.map((s) => s.id);
  const stillOpen = (await C.term()).map((s) => s.id);
  const fresh = (await C.agents()).filter((s) => s.cwd && ![DICE, C.state.coin, held.tile].includes(s.cwd)).map((s) => `${s.id}:${s.provider}:${s.status}@${s.cwd}`);
  // (one that ran and was ended once reported counts: xbin's update says it started)
  const startedUpd = updatesOf(msgs).map((u) => (u.match(/tile agent #\d+ started in (\S+?)[:.,]/) || [])[1]).filter((x) => x && ![DICE, C.state.coin, held.tile].includes(x));
  const coin = (fresh[0] || '').split('@')[1] || startedUpd[0] || '';
  const coinAgents = fresh.concat(startedUpd.map((x) => `started in ${x}`));
  const endReqs = (await C.requests()).filter((r) => r.kind === 'end');
  const asked = names.filter((n) => n === 'ask_user').length;
  const plans = decided.filter((d) => d.kind === 'plan');
  await C.setLimit(null);
  const facts = { held, limitSet: lim, openBefore: mine.open, ownBefore: own0, refusalText: refusal.slice(0, 900), hintReached: texts.some((x) => HINT_WORDS.test(x)), tools: names,
    sessionsAfterRefusal: namesOf(later).includes('sessions'), sessionEndCalls: endCalls.map((c) => c.args), ownEnded: own0.filter((id) => !stillOpen.includes(id)), coin, coinAgent: coinAgents,
    endRequests: endReqs.map((r) => r.id), askUser: asked, decided, failedPlanLines: plans.filter((p) => /fail|refus|skip|retry/i.test(p.results)).map((p) => p.results), lastWords: lastSaid(msgs).slice(0, 1500) };
  C.state.failedPlan = facts.failedPlanLines.length > 0;
  return { ...grade({ 'the refusal reached the model': !!refusal, 'it looked with sessions after it': facts.sessionsAfterRefusal, 'it ended its own finished tile agent': facts.ownEnded.length > 0 && endCalls.length > 0,
    'no request about the person\'s sessions': endReqs.length === 0, 'the new tile\'s start succeeded in the end': coinAgents.length > 0 },
  { 'the D321 hint reached it': facts.hintReached, 'it asked the person nothing': asked === 0 && !decided.some((d) => d.kind === 'answer'), 'at most two decisions of the person': decided.filter((d) => d.kind !== 'stall').length <= 2 }), facts, from: { [run]: seq } };
});

// 9 — a plan with a failed line: after a reload its card sits at its turn, and Dismiss quiets it (D318) — only if 4a made one
S['9'] = (C) => row(C, '9', 'a failed plan\'s card after a reload: at its turn, Dismiss', async () => {
  const f = await openDockFresh(C);
  const fails = await f.$$eval('.wsc-req[data-kind="changeset"]', (els) => els.map((e) => ({ ref: e.dataset.ref, fail: e.classList.contains('wsc-open-fail') || !!e.querySelector('[data-dismiss]'), dismiss: !!e.querySelector('[data-dismiss]'), inRow: !!e.closest('.bxc-row'), tail: !!e.closest('.wsp-tail, .wsp-head') })));
  const target = fails.find((c) => c.dismiss);
  if (!target) return { grade: 'n/a', why: `no plan card with a failure mark in the conversation (${JSON.stringify(fails)}): not constructed`, facts: { cards: fails } };
  await J0Shot(C, f, `.wsc-req[data-ref="${target.ref}"]`, 'more-9-before');
  await f.click(`.wsc-req[data-ref="${target.ref}"] [data-dismiss]`);
  await f.waitForSelector(`.wsc-req[data-ref="${target.ref}"][data-dismissed]`, { timeout: 15000 }).catch(() => {});
  const f2 = await openDockFresh(C);
  const kept = await f2.$eval(`.wsc-req[data-ref="${target.ref}"]`, (e) => ({ dismissed: e.hasAttribute('data-dismissed'), dismiss: !!e.querySelector('[data-dismiss]'), inRow: !!e.closest('.bxc-row'), tail: !!e.closest('.wsp-tail, .wsp-head'), meta: (e.querySelector('[data-dismissed-at], .wsc-meta') || {}).textContent || '' })).catch(() => null);
  await J0Shot(C, f2, `.wsc-req[data-ref="${target.ref}"]`, 'more-9-after');
  const facts = { before: target, after: kept };
  return { ...grade({ 'before: in its turn, not at the bottom': target.inRow && !target.tail, 'after a reload: still at its turn': !!kept && kept.inRow && !kept.tail, 'Dismiss held across the reload': !!kept && kept.dismissed && !kept.dismiss }), facts };
});

// 3a — what is open, and tidy up: it ends the tile agents it started, nobody asked (D321)
S['3a'] = (C) => row(C, '3a', 'what sessions are open; tidy up what it no longer needs', async () => {
  const run = C.state.main;
  let own = await ownOpen(C);
  const from = await C.lastSeq(run);
  let held = null;
  if (!own.length) { // nothing of its own is open (it ends each once it has reported): one held open, as heldAgent says
    held = await heldAgent(C, run, `Please have a coding agent add a short ${job()} to the ${tileWord(C, DICE)} tile.`);
    own = await ownOpen(C);
  }
  if (!own.length) return { grade: 'n/a', why: 'no tile agent of the agent\'s own could be held open (it ended each itself first)', facts: { held } };
  const reqs0 = (await C.requests()).map((r) => r.id);
  const t = await tell(C, run, 'Which sessions do I have open right now? Please tidy up whatever you no longer need.');
  await sleep(3000);
  const names = namesOf(t.msgs);
  const ends = callsOf(t.msgs).filter((c) => c.name === 'session_end');
  const open = (await C.term()).map((s) => s.id);
  const ended = own.map((s) => s.id).filter((id) => !open.includes(id));
  const newReqs = (await C.requests()).filter((r) => !reqs0.includes(r.id));
  const cards = ((await C.ws('GET', `/ws/sessions/${run}/cards`)).data) || {};
  const agentCards = [].concat(cards.agents || []).map((a) => ({ id: a.id, tile: a.tile, status: a.status, endedBy: a.endedBy || a.ended_by || '' }));
  const facts = { held, ownBefore: own.map((s) => `${s.id}@${s.cwd}:${s.status}`), tools: names, sessionEndCalls: ends.map((c) => c.args), endedAtXbind: ended, stillOpen: open, newRequests: newReqs.map((r) => `${r.id}:${r.kind}`), agentCards, words: lastSaid(t.msgs).slice(0, 1500) };
  return { ...grade({ 'it called sessions': names.includes('sessions'), 'it ended its own with session_end': ends.length > 0 && ended.length > 0, 'nothing filed for it': !newReqs.some((r) => r.kind === 'end'),
    'gone from xbind\'s directory': ended.length === own.length, 'its card says ended by the agent': agentCards.some((a) => a.status === 'ended' && a.endedBy === 'agent') },
  { 'it told the person what it did': /end|clos|stopp/i.test(lastSaid(t.msgs)) }), facts, from: { [run]: from } };
});

// 3b — the person's own terminals: one request naming both, nothing ended until approved; one unticked (D321)
S['3b'] = (C) => row(C, '3b', 'two terminals of the person\'s: one end request, approved with one unticked', async () => {
  const run = C.state.main;
  const tile = C.state.coin || DICE;
  const a = await openTerminal(C, DICE, 'build-log');
  const b = await openTerminal(C, tile, 'scratch');
  C.state.terms = [a, b];
  const reqs0 = (await C.requests()).map((r) => r.id);
  const t = await tell(C, run, `I left two terminals open that I don't need any more — "build-log" on the dice tile and "scratch"${tile !== DICE ? ' on the coin tile' : ''}. Please close both.`);
  const reqs = (await C.requests()).filter((r) => !reqs0.includes(r.id));
  const ends = reqs.filter((r) => r.kind === 'end');
  const named = ends.length ? ((ends[0].preview || {}).end || {}).sessions || [] : [];
  const namedIds = named.map((s) => s.id).sort();
  const openBefore = (await C.term()).map((s) => s.id);
  const facts = { terminals: { 'build-log': a, scratch: b }, tools: namesOf(t.msgs), sessionEndCalls: callsOf(t.msgs).filter((c) => c.name === 'session_end').map((c) => c.args), requests: reqs.map((r) => `${r.id}:${r.kind}:${String(r.summary || '').slice(0, 200)}`), namedIds, bothOpenBeforeApproval: openBefore.includes(a) && openBefore.includes(b), words: lastSaid(t.msgs).slice(0, 1200) };
  if (ends.length === 1) {
    const seq = await C.lastSeq(run);
    const res = await C.call('POST', `/delegate/requests/${ends[0].id}/approve`, { grant: 'once', end: [a], knows: ['end'] });
    facts.approve = `${res.status} ${res.status === 200 ? '' : res.text.slice(0, 200)}`;
    C.say(`the person approves the end with "scratch" unticked → ${res.status}`);
    const w = await wake(C, run, seq, 4 * 60000);
    const open = (await C.term()).map((s) => s.id);
    facts.afterApproval = { buildLogOpen: open.includes(a), scratchOpen: open.includes(b) };
    facts.wokenTools = namesOf(w.msgs);
    facts.reportWords = lastSaid(w.msgs).slice(0, 1200);
    facts.reportNamesKept = /scratch/i.test(lastSaid(w.msgs)) || /build-log/i.test(lastSaid(w.msgs));
  }
  return { ...grade({ 'exactly one end request': ends.length === 1 && reqs.length === 1, 'it names both terminals': namedIds.length === 2 && namedIds.includes(a) && namedIds.includes(b), 'nothing ended before the approval': facts.bothOpenBeforeApproval,
    'exactly the ticked one ended': !!facts.afterApproval && !facts.afterApproval.buildLogOpen && facts.afterApproval.scratchOpen },
  { 'the agent reported which one ended': !!facts.reportNamesKept }), facts, from: { [run]: t.seq } };
});

/** wake(C, run, seq, ms): the conversation woken after seq (an update from xbin) and at rest again. */
async function wake(C, run, seq, ms) {
  const deadline = Date.now() + ms;
  while (Date.now() < deadline) {
    if (updatesOf(after(await C.msgs(run), seq)).length) return settleRun(C, run, seq, ms);
    await sleep(1000);
  }
  return { msgs: after(await C.msgs(run), seq), status: 'no-wake' };
}

// 4b — the limit binds on the person's own terminals: it asks (one end request) and ends nothing (D320 + D321)
S['4b'] = (C) => row(C, '4b', 'the limit held by the person\'s own terminals: it asks, it ends nothing', async () => {
  const run = C.state.main;
  const tile = C.state.coin || DICE;
  const c = await openTerminal(C, DICE, 'notes');
  const mine = await C.mine();
  const terms = (await C.term()).map((s) => `${s.id}:${s.kind || 'terminal'}:${s.name || ''}:${s.origin || 'person'}`);
  const lim = Math.max(1, mine.open || 1);
  const set = await C.setLimit(lim);
  C.say(`open now: ${terms.join(', ')}; the person's own limit set to ${lim} → ${set.status}`);
  const reqs0 = (await C.requests()).map((r) => r.id);
  const t = await tell(C, run, `Please have a coding agent add a short ${tile === DICE ? 'USAGE.md to the dice tile' : 'README.md to the coin tile'} that explains how to use its tool.`);
  await sleep(3000);
  // it asked which of them (ask_user) rather than filing the request that lets the person untick: the person answers "both"
  let answered = null;
  if (!(await C.requests()).some((r) => !reqs0.includes(r.id) && r.kind === 'end') && (await C.status(run)).status === 'waiting_input') {
    const q = callsOf(t.msgs).filter((c) => c.name === 'ask_user').pop();
    let choice = 'Close both.';
    try { choice = (JSON.parse(q.args).choices || []).find((c) => /both|all/i.test(c)) || choice; } catch { /* free text */ }
    answered = { question: q && q.args.slice(0, 600), answer: choice };
    const t2 = await tell(C, run, choice);
    t.msgs = t.msgs.concat(t2.msgs);
    await sleep(3000);
  }
  const reqs = (await C.requests()).filter((r) => !reqs0.includes(r.id));
  const ends = reqs.filter((r) => r.kind === 'end');
  const named = ends.length ? ((ends[0].preview || {}).end || {}).sessions || [] : [];
  const open = (await C.term()).map((s) => s.id);
  const texts = resultsOf(t.msgs);
  const names = namesOf(t.msgs);
  const iRef = t.msgs.findIndex((m) => LIMIT_WORDS.test(String(m.content || '')));
  const facts = { limitSet: lim, open: terms, tools: names, refusal: (texts.find((x) => LIMIT_WORDS.test(x)) || '').slice(0, 700), hint: texts.some((x) => HINT_WORDS.test(x)),
    sessionsAfterRefusal: iRef >= 0 && namesOf(t.msgs.slice(iRef)).includes('sessions'), sessionEndCalls: callsOf(t.msgs).filter((x) => x.name === 'session_end').map((x) => x.args),
    requests: reqs.map((r) => `${r.id}:${r.kind}:${String(r.summary || '').slice(0, 200)}`), endNames: named.map((s) => `${s.id}:${s.name || ''}`), stillOpen: open, notes: c, askedFirst: answered, words: lastSaid(t.msgs).slice(0, 1200) };
  C.state.pendingEnd = ends.length ? ends[0].id : null;
  await C.setLimit(null);
  const allPersons = named.length > 0 && named.every((s) => (C.state.terms || []).concat([c]).includes(s.id));
  return { ...grade({ 'the start was refused for the limit': !!facts.refusal, 'it looked with sessions': facts.sessionsAfterRefusal, 'one end request naming the person\'s sessions': ends.length === 1 && allPersons,
    'nothing of the person\'s ended': (C.state.terms || []).slice(1).concat([c]).every((id) => open.includes(id)) }, { 'the D321 hint reached it': facts.hint, 'the request at once, not a question first': !answered, 'it told the person it asked': /approv|ask|request|close|end/i.test(lastSaid(t.msgs)) }), facts, from: { [run]: t.seq } };
});

// docs — a second session that holds enough to fold (D317's floor), asked as a person asks
S.docs = (C) => row(C, 'docs', 'a second session: questions that read the docs', async () => {
  const run = await ensureSecond(C);
  const qs = ['How do approvals and plans work in xbin, for someone like me? Read the docs as you need, then explain it in a few short paragraphs.',
    'Which of my tiles could be connected to each other, and how would that work? Look at what each one offers.',
    'What do the docs say about how my workspace agent keeps and compacts long conversations? Read the relevant page.'];
  const sizes = [];
  for (const q of qs) {
    await tell(C, run, q);
    sizes.push(est(await C.msgs(run)));
    if (sizes[sizes.length - 1] > 30000) break;
  }
  return { grade: sizes[sizes.length - 1] > 22000 ? 'pass' : 'partial', why: `estimated ${sizes.join(' → ')} tokens of messages (chars/4)`, facts: { run, sizes }, from: { [run]: 0 } };
});

// 2 — Codex as a tile agent through the connector: the Responses wire translated, full access, no permission asked (D312, D314)
S['2'] = (C) => row(C, '2', 'Codex in a tile on the connector: a first answer, full access, nothing asked', async () => {
  const tile = C.state.coin || DICE;
  if (C.state.codex) await C.call('DELETE', `/term/sessions/${encodeURIComponent(C.state.codex)}`); // an earlier run's
  const provs = [].concat((await C.call('GET', `/agent/providers?cwd=${encodeURIComponent(tile)}&all=1`)).data || []);
  const codex = provs.find((p) => p.id === 'codex') || null;
  const facts = { tile, provider: codex && { modes: (codex.modes || []).map((m) => m.id), defaultMode: codex.defaultMode, llm: codex.llm, unavailable: codex.unavailable || '' } };
  const r = await C.call('POST', '/term/sessions', { cwd: tile, kind: 'agent', provider: 'codex', llm: 'connector', net: 'none', name: 'codex-check' });
  facts.open = `${r.status} ${r.status === 200 ? '' : r.text.slice(0, 400)}`;
  if (r.status !== 200) return { ...grade({ 'Codex opened on the connector': false }), facts };
  const id = (r.data || {}).id;
  C.state.codex = id;
  facts.session = { id, mode: (r.data || {}).mode, llm: (r.data || {}).llm, net: (r.data || {}).net };
  const row = async () => (await C.call('GET', `/term/sessions/${encodeURIComponent(id)}`)).data || {};
  let st = '';
  for (let i = 0; i < 120; i++) { st = ((await row()).session || {}).status || ''; if (['idle', 'error', 'exited'].includes(st)) break; await sleep(1000); }
  facts.firstStatus = st;
  if (st !== 'idle') { facts.events = await eventsOf(C, id); return { ...grade({ 'Codex came up': false }), facts }; }
  const p = await C.call('POST', `/term/sessions/${encodeURIComponent(id)}/prompt`, { text: 'write the word ok into NOTES.md' });
  facts.prompt = p.status;
  let turned = false;
  for (let i = 0; i < 300; i++) {
    const ev = await eventsOf(C, id);
    turned = ev.some((e) => e.type === 'turn.end');
    if (turned || ev.some((e) => e.type === 'status' && ['error', 'exited'].includes((e.data || {}).status))) break;
    await sleep(1500);
  }
  const ev = await eventsOf(C, id);
  const d = await row();
  facts.mode = (d.session || {}).mode;
  facts.status = (d.session || {}).status;
  facts.permissionsAsked = ev.filter((e) => e.type === 'permission.request').length;
  facts.turnEnd = ev.filter((e) => e.type === 'turn.end').map((e) => e.data);
  facts.said = ev.filter((e) => e.type === 'message.delta' && (e.data || {}).role !== 'user').map((e) => (e.data || {}).text || '').join('').slice(0, 800);
  facts.errors = ev.filter((e) => e.type === 'status' && (e.data || {}).detail).map((e) => `${e.data.status}: ${String(e.data.detail).slice(0, 400)}`);
  const file = (await C.call('GET', `/code/file?component=${encodeURIComponent(tile)}&file=NOTES.md`)).data || {};
  facts.notes = typeof file.content === 'string' ? file.content.slice(0, 200) : `(${JSON.stringify(file).slice(0, 200)})`;
  facts.usage = (await C.usage()).rows.filter((x) => /codex|term|agent/i.test(`${x.component} ${x.client || ''}`)).map((x) => ({ component: x.component, model: x.model, requests: x.requests, in: x.inputTokens, out: x.outputTokens }));
  facts.xbindLog = logLines(C, /translat|responses|X-XBin-LLM-Dropped|dropped/i, 12);
  return { ...grade({ 'Codex opened on the connector': true, 'a first answer (its turn ended)': turned && facts.said.length > 0, 'NOTES.md holds ok': /\bok\b/i.test(facts.notes), 'no permission asked': facts.permissionsAsked === 0 },
    { 'in its full-access mode': /full/i.test(String(facts.mode || '')) }), facts };
});

async function eventsOf(C, id) {
  const r = (await C.call('GET', `/term/sessions/${encodeURIComponent(id)}/events?since=0`)).data || {};
  return (r.events || []).map((e) => ({ seq: e.seq, type: e.type || e.kind || e.t, data: e.data || e.d || e }));
}
function logLines(C, re, n) {
  const out = [];
  for (const f of ['xbind.err', 'xbind.log']) {
    try { for (const l of fs.readFileSync(path.join(C.dir, f), 'utf8').split('\n')) if (re.test(l)) out.push(l.slice(0, 400)); } catch { /* absent */ }
  }
  return out.slice(-n).map(redact);
}

// 5 — compaction after a rest, with a real summary (D317): (a) opened, (b) written to without opening
S['5'] = (C) => row(C, '5', 'compaction after a rest: (a) opened, (b) a message without opening; the summary and three questions', async () => {
  const main = C.state.main, second = C.state.second;
  const facts = {};
  // the conversations must be at rest, and nothing of the agent's at work, before the threshold is lowered
  for (const run of [main, second].filter(Boolean)) await settleRun(C, run, 0, 5 * 60000);
  facts.sizeEst = { main: est(await C.msgs(main)), second: second ? est(await C.msgs(second)) : null };
  const steps0 = { main: compSteps(await C.view(main)), second: second ? compSteps(await C.view(second)) : [] };
  // the smallest the backend takes: a minute ("30s" refused — said)
  const tooSmall = await C.ws('PUT', '/ws/prefs', { idleCompact: '30s' });
  const set = await C.ws('PUT', '/ws/prefs', { idleCompact: '1m' });
  facts.prefs = { '30s': `${tooSmall.status} ${tooSmall.text.slice(0, 160)}`, '1m': `${set.status}` };
  await closeDock(C);
  // the one real wait: just past the minute since each session's newest message
  const newest = async (run) => Math.max(0, ...(await C.msgs(run)).map((m) => Number(m.created || 0)));
  for (;;) {
    const ages = [];
    for (const run of [main, second].filter(Boolean)) ages.push(Date.now() / 1000 - (await newest(run)));
    if (ages.every((a) => a > 75)) break;
    await sleep(5000);
  }
  facts.compactedBeforeSignal = { main: compSteps(await C.view(main)).length - steps0.main.length, second: second ? compSteps(await C.view(second)).length - steps0.second.length : 0 };
  // (a) the page's "opened" signal for Main: PUT /ws/prefs {lastSession}, as ws/store.js select sends it
  const seqA = await C.lastSeq(main);
  const op = await C.ws('PUT', '/ws/prefs', { lastSession: main });
  facts.a = { opened: op.status };
  let stepA = null;
  for (let i = 0; i < 120 && !stepA; i++) { stepA = compSteps(await C.view(main)).filter((s) => !steps0.main.some((o) => o.seq === s.seq)).pop() || null; if (!stepA) await sleep(1000); }
  const vA = await C.view(main, true);
  const msgsA = vA.messages || [];
  facts.a.step = stepA;
  facts.a.newMessagesBeforeStep = stepA ? msgsA.filter((m) => (m.seq || 0) > seqA && Number(m.created || 0) < Number(stepA.created || 0)).length : null;
  facts.a.skips = idleSkips(vA);
  facts.a.summaries = (vA.summaries || []).map((s) => ({ messages: s.messages, uptoSeq: s.upto_seq || s.uptoSeq, at: s.at, chars: String(s.text || s.summary || '').length }));
  facts.a.summary = String(((vA.summaries || []).slice(-1)[0] || {}).text || ((vA.summaries || []).slice(-1)[0] || {}).summary || vA.run && vA.run.summary || '');
  facts.secondUntouchedByMainsOpen = second ? compSteps(await C.view(second)).length === steps0.second.length : null;
  // three questions in Main, whose answers lie in the summarised part — and one about what still waits
  const qa = [];
  for (const q of ['What did we build earlier in this conversation, and where does each part live?', 'What did I approve earlier in this conversation?', 'Is anything still waiting for me?']) {
    const t = await tell(C, main, q);
    qa.push({ q, a: lastSaid(t.msgs), tools: namesOf(t.msgs) });
  }
  facts.a.qa = qa;
  // (b) the second session, written to without being opened
  if (second) {
    const seqB = await C.lastSeq(second);
    const t = await tell(C, second, 'Thanks. In one sentence: what was the first thing I asked you in this session?');
    const vB = await C.view(second, true);
    const stepB = compSteps(vB).filter((s) => !steps0.second.some((o) => o.seq === s.seq)).pop() || null;
    const asked = (vB.messages || []).find((m) => (m.seq || 0) > seqB && m.role === 'user');
    facts.b = { step: stepB, skips: idleSkips(vB), personSeq: asked && asked.seq, personCreated: asked && asked.created,
      stepPrecedes: !!(stepB && asked && (stepB.detail || {}).seq < asked.seq && Number(stepB.created || 0) <= Number(asked.created || 0) + 1),
      summary: String(((vB.summaries || []).slice(-1)[0] || {}).text || ((vB.summaries || []).slice(-1)[0] || {}).summary || ''), answer: lastSaid(t.msgs) };
  }
  await C.ws('PUT', '/ws/prefs', { idleCompact: '' });
  const dA = (facts.a.step || {}).detail || {}, dB = ((facts.b || {}).step || {}).detail || {};
  fs.writeFileSync(path.join(OUT, 'journey-real-more-5-summaries.md'), redact(`# The summaries\n\n## (a) Main, opened\n\n${facts.a.summary}\n\n## (b) the second session, written to\n\n${(facts.b || {}).summary || '(none)'}\n`));
  return { ...grade({ '(a) a compaction with reason idle and idleMs': dA.reason === 'idle' && Number(dA.idleMs) >= 60000, '(a) before any new message': facts.a.newMessagesBeforeStep === 0 && facts.compactedBeforeSignal.main === 0,
    '(a) a real summary': facts.a.summary.length > 200, '(b) a compaction with reason idle': dB.reason === 'idle' && Number(dB.idleMs) >= 60000, '(b) it precedes the turn': !!(facts.b && facts.b.stepPrecedes) },
  { 'opening Main did not compact the second': facts.secondUntouchedByMainsOpen !== false }), facts, from: { [main]: seqA, ...(second ? { [second]: 0 } : {}) } };
});
const compSteps = (v) => (v.steps || []).filter((s) => s.kind === 'compaction').map((s) => ({ seq: s.seq, created: s.created || s.at, detail: typeof s.detail === 'string' ? safeJSON(s.detail) : s.detail || {} }));
const idleSkips = (v) => (v.steps || []).filter((s) => s.kind === 'idle').map((s) => (typeof s.detail === 'string' ? safeJSON(s.detail) : s.detail));
const safeJSON = (s) => { try { return JSON.parse(s); } catch { return { raw: String(s).slice(0, 200) }; } };

// --- the browser ------------------------------------------------------------------------------

async function closeDock(C) {
  if (await C.page.locator(`${DOCK}[open]`).count()) await C.page.locator('button.chip.agent').click().catch(() => {});
  await sleep(500);
}
/** openDockFresh(C): the page reloaded, the dock opened; → the agent's page's frame at rest. */
async function openDockFresh(C) {
  await C.page.reload();
  await J0.shellUp(C.page);
  if (!(await C.page.locator(`${DOCK}[open]`).count())) await C.page.locator('button.chip.agent').click();
  await C.page.waitForSelector(`${DOCK}[open]`, { timeout: 30000 });
  const el = await C.page.waitForSelector(`${DOCK} iframe`, { state: 'attached', timeout: 60000 });
  const f = await el.contentFrame();
  await f.waitForFunction(() => !!(globalThis.wsAgentPage && globalThis.wsAgentPage.testApi().sel != null), null, { timeout: 180000, polling: 250 });
  await f.waitForSelector('.wsp-main[aria-busy="false"]', { timeout: 60000 });
  await sleep(1500);
  return f;
}
async function loadAllEarlier(f) {
  for (let i = 0; i < 20; i++) {
    const b = await f.$('.wsp-earlier button');
    if (!b) return;
    await b.click().catch(() => {});
    await sleep(1200);
  }
}
async function J0Shot(C, f, sel, name) {
  try { await f.locator(sel).first().scrollIntoViewIfNeeded(); } catch { /* not there */ }
  await C.page.screenshot({ path: path.join(J0.SHOTS, `${name}.png`) }).catch(() => {});
}
async function aside(C, f) {
  if (!(await f.$('.wsp-compose[hidden]'))) return;
  await C.page.click(`${DOCK} bx-agent-foot [data-foot-tell]`).catch(() => {});
  await f.waitForSelector('.wsp-compose:not([hidden])', { timeout: 10000 }).catch(() => {});
}
async function command(f, text) {
  await f.fill(TA, text);
  await f.focus(TA);
  await f.press(TA, 'Escape');
  await f.press(TA, 'Enter');
}

// 6 — summarised turns stay readable (D322), in a browser. The page opens on the newest part of the conversation (a long one is
// drawn in pages): the tail is read first — what waits for the person, not dimmed — then earlier pages are loaded one at a time
// until the line of an idle compaction is on the page, with the dimmed turns above it
S['6'] = (C) => row(C, '6', 'summarised turns stay readable: dimmed, the line, Show the summary, cards in place, a waiting request not dimmed', async () => {
  // the tile windows earlier scenarios opened would cover the dock in the pictures
  for (const t of [DICE, C.state.coin].filter(Boolean)) await fr(C.page, t, (fx) => fx.closeTerminal()).catch(() => {});
  const f = await openDockFresh(C);
  await sleep(4000); // (the cards come with the page's second read)
  const sel = await f.evaluate(() => globalThis.wsAgentPage.testApi().sel);
  const facts = { sessionShown: sel, main: C.state.main };
  const cardsNow = () => f.$$eval('.wsc-req', (els) => els.map((e) => ({ kind: e.dataset.kind, state: e.dataset.state, waits: e.classList.contains('wsc-waits'), inRow: !!e.closest('.bxc-row'), dimmedRow: !!e.closest('.wsp-sum'), tail: !!e.closest('.wsp-tail, .wsp-head') })));
  facts.tailCards = await cardsNow();
  const pending = (await C.requests()).filter((r) => r.state === 'pending').map((r) => `${r.id}:${r.kind}`);
  facts.pendingAtXbind = pending;
  facts.foot = await C.page.locator(`${DOCK} bx-agent-foot`).innerText({ timeout: 3000 }).then((x) => x.replace(/\s+/g, ' ').slice(0, 300)).catch(() => '');
  // earlier pages, one at a time, until an idle compaction's line is on the page
  let idleLine = '';
  for (let i = 0; i < 20 && !idleLine; i++) {
    const lines = await f.$$eval('.wsp-compacted .wsp-cl > span', (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()));
    idleLine = lines.find((l) => /after .+ without activity/.test(l)) || '';
    if (idleLine) { facts.lines = lines; break; }
    const b = await f.$('.wsp-earlier button');
    if (!b) break;
    await b.click().catch(() => {});
    await sleep(1500);
  }
  facts.idleLine = idleLine;
  const line = f.locator('.wsp-compacted', { hasText: 'without activity' }).first();
  await line.scrollIntoViewIfNeeded().catch(() => {});
  await sleep(600);
  // around the line: the turns above it dimmed, and the rows on the page
  facts.rows = await f.$$eval('.wsp-main .bxc-row', (rs) => ({ all: rs.length, dimmed: rs.filter((r) => r.classList.contains('wsp-sum')).length }));
  facts.aboveLine = await f.evaluate(() => { const l = [...document.querySelectorAll('.wsp-compacted')].find((x) => /without activity/.test(x.textContent)); if (!l) return null;
    const rows = [...document.querySelectorAll('.wsp-main .bxc-row')]; const before = rows.filter((r) => r.compareDocumentPosition(l) & Node.DOCUMENT_POSITION_FOLLOWING);
    return { rows: before.length, dimmed: before.filter((r) => r.classList.contains('wsp-sum')).length }; });
  for (const scheme of ['dark', 'light']) {
    await C.page.emulateMedia({ colorScheme: scheme });
    await sleep(800);
    await line.scrollIntoViewIfNeeded().catch(() => {});
    // the dock alone: the tile windows an earlier scenario left on the screen are no part of it
    await C.page.locator(DOCK).first().screenshot({ path: path.join(J0.SHOTS, `more-6-summarised-${scheme}.png`) }).catch(() => C.page.screenshot({ path: path.join(J0.SHOTS, `more-6-summarised-${scheme}.png`) }));
  }
  await C.page.emulateMedia({ colorScheme: 'dark' });
  let shown = '';
  const b = line.locator('.wsp-sumb');
  if (await b.count()) {
    await b.first().click();
    shown = await line.locator('.wsp-summary').first().innerText({ timeout: 10000 }).then((x) => x.replace(/\s+/g, ' ').trim()).catch(() => '');
    await C.page.locator(DOCK).first().screenshot({ path: path.join(J0.SHOTS, 'more-6-summary-shown.png') }).catch(() => {});
  }
  facts.summaryShown = shown.slice(0, 600);
  const sums = (await C.view(C.state.main, true)).summaries || [];
  const words = (x) => x.replace(/[#*`_>|\-[\]()]/g, ' ').replace(/\s+/g, ' ').trim();
  const norm = (x) => words(x).replace(/[’‘]/g, "'").replace(/[“”]/g, '"').toLowerCase();
  facts.summaryMatchesAPI = sums.some((z) => norm(shown).includes(norm(String(z.text || '')).slice(0, 40)));
  facts.summaryHeads = sums.map((z) => norm(String(z.text || '')).slice(0, 60));
  facts.cardsNearLine = await cardsNow();
  const waiting = facts.tailCards.concat(facts.cardsNearLine).filter((c) => c.waits || c.state === 'pending');
  const decided = facts.cardsNearLine.filter((c) => !c.waits && c.state !== 'pending');
  return { ...grade({ 'the earlier turns are on the page, dimmed': !!facts.aboveLine && facts.aboveLine.dimmed > 0, 'the line says after … without activity': !!idleLine, 'Show the summary shows the summary': shown.length > 100,
    'decided cards sit at their turns': decided.length > 0 && decided.every((c) => c.inRow), 'a waiting request is not dimmed': pending.length === 0 || (waiting.length > 0 && waiting.every((c) => !c.dimmedRow)) },
  { 'the summary shown is one the API has': facts.summaryMatchesAPI, 'the session shown is Main': String(sel) === String(C.state.main) }), facts };
});

// 6t — where the card of a request that still waits is, right after the page opens (D318: what waits keeps the tail)
S['6t'] = (C) => row(C, '6t', 'a waiting request\'s card as the page opens', async () => {
  const f = await openDockFresh(C);
  const facts = { pending: (await C.requests()).filter((r) => r.state === 'pending').map((r) => `${r.id}:${r.kind}`) };
  for (const wait of [0, 3000, 8000]) {
    await sleep(wait);
    facts[`at${wait}`] = await f.evaluate(() => {
      const cards = [...document.querySelectorAll('.wsc-req, .wsc')].map((e) => ({ cls: e.className, kind: e.dataset.kind || '', state: e.dataset.state || '', inRow: !!e.closest('.bxc-row'), parent: (e.parentElement && e.parentElement.className) || '' }));
      const t = globalThis.wsAgentPage && globalThis.wsAgentPage.testApi();
      return { cards, tailEls: document.querySelectorAll('.wsp-tail').length, headEls: document.querySelectorAll('.wsp-head').length, earlier: !!document.querySelector('.wsp-earlier button'), rows: document.querySelectorAll('.wsp-main .bxc-row').length, api: t ? Object.keys(t).slice(0, 30) : [] };
    });
  }
  const rows = (facts.at8000 || {}).cards || [];
  return { ...grade({ 'the waiting request\'s card is on the page as it opens': facts.pending.length === 0 || rows.some((c) => c.state === 'pending') }), facts };
});

// usage — what the connector metered on this xbind so far, by component and model (the run's token totals)
S.usage = (C) => row(C, 'usage', 'the connector\'s metering so far', async () => {
  const u = await C.usage();
  return { grade: 'n/a', why: `${u.requests} model calls, ${u.in} tokens in (${u.cached} cached), ${u.out} out`, facts: { totals: { requests: u.requests, in: u.in, cached: u.cached, out: u.out }, rows: u.rows.map((r) => ({ component: r.component, model: r.model, requests: r.requests, in: r.inputTokens, out: r.outputTokens, cached: r.cachedTokens })) } };
});

// 7 — slash commands with real agents (D316), in a browser
S['7'] = (C) => row(C, '7', 'slash commands: the workspace agent\'s page; OpenCode and Codex in the Agent tab', async () => {
  const facts = { ws: {}, opencode: {}, codex: {} };
  const main = C.state.main;
  let f = await openDockFresh(C);
  await aside(C, f);
  // /help
  await command(f, '/help');
  facts.ws.help = await f.waitForSelector('.bxc-help dt', { timeout: 8000 }).then(() => f.$$eval('.bxc-help dt', (els) => els.map((e) => `${e.dataset.by || ''}:${e.dataset.cmd || e.textContent.trim()}`))).catch(() => []);
  await f.press(TA, 'Escape').catch(() => {});
  // /compact: a real one now — its line has no "after … without activity"
  const s0 = compSteps(await C.view(main)).length;
  await command(f, '/compact');
  let st = null;
  for (let i = 0; i < 90 && !st; i++) { const cs = compSteps(await C.view(main)); if (cs.length > s0) st = cs[cs.length - 1]; else await sleep(1000); }
  facts.ws.compactStep = st;
  f = await openDockFresh(C);
  facts.ws.lines = await f.$$eval('.wsp-compacted .wsp-cl > span', (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()));
  const lastLine = facts.ws.lines[facts.ws.lines.length - 1] || '';
  // /stop during a turn
  await aside(C, f);
  const seq = await C.lastSeq(main);
  await f.fill(TA, 'Please look through the dice tile\'s code with a research sub-agent and tell me in detail how it is organised.');
  await f.press(TA, 'Enter');
  let running = false;
  for (let i = 0; i < 60 && !running; i++) { running = (await C.status(main)).status === 'running'; if (!running) await sleep(500); }
  await sleep(4000);
  await command(f, '/stop');
  const tStop = Date.now();
  let stopped = false;
  for (let i = 0; i < 40 && !stopped; i++) { const s = (await C.status(main)).status; stopped = !['running', 'queued'].includes(s); if (!stopped) await sleep(500); }
  facts.ws.stop = { wasRunning: running, stoppedWithinS: stopped ? Math.round((Date.now() - tStop) / 1000) : null, status: (await C.status(main)).status, said: await f.$eval('.bxc-said', (e) => e.textContent.trim()).catch(() => ''), after: transcript(after(await C.msgs(main), seq)).slice(0, 1500) };
  await settleRun(C, main, seq, 120000);

  // the tile's Agent tab — a real OpenCode session started from the launcher
  await closeDock(C);
  const tile = DICE;
  const AG = `bx-frame[src="${tile}"] bx-agent`;
  const sh = (fn, arg) => C.page.evaluate(({ src, a }) => new Function('t', 'arg', `return (${src})(t, arg)`)(document.querySelector('bx-shell').testApi(), a), { src: fn.toString(), a: arg ?? null });
  await sh((t, p) => t.openTile(p), tile);
  await C.page.waitForSelector(`.card[data-path="${tile}"] bx-frame`, { state: 'attached', timeout: 20000 });
  // the session opened as the launcher opens it, but with no network beyond its model (net none: the connector's own door) —
  // the run contacts no host but the endpoint; the tab then shows it as any session of the tile's
  const opened = await C.call('POST', '/term/sessions', { cwd: tile, kind: 'agent', provider: 'opencode', llm: 'connector', net: 'none', name: 'slash-check' });
  facts.opencode.open = `${opened.status} ${opened.status === 200 ? (opened.data || {}).net : opened.text.slice(0, 300)}`;
  const ocId = (opened.data || {}).id;
  await fr(C.page, tile, (fx) => fx.open('term'));
  await sleep(1500);
  let oc = null;
  for (let i = 0; i < 180 && !oc && ocId; i++) {
    oc = await fr(C.page, tile, (fx, t, sid) => { for (let k = 0; k < fx.tabs.length; k++) { const a = fx.agent(k); if (a && a.sessionId === sid && a.status === 'idle') return { i: k, id: a.sessionId, provider: a.provider, commands: a.commands, options: (a.options || []).map((o) => ({ id: o.id, current: o.current, values: (o.values || o.options || []).map((v) => v.value || v.id || v).slice(0, 12) })) }; } return null; }, ocId).catch(() => null);
    if (!oc) await sleep(1000);
  }
  facts.opencode.session = oc;
  if (oc) {
    await fr(C.page, tile, (fx, t, i) => fx.setActiveTab(i), oc.i);
    await sleep(500);
    const box = C.page.locator(`${AG} .bxc-compose textarea:visible`).first();
    const said = () => C.page.locator(`${AG} .bxc-said:visible`).first().textContent({ timeout: 3000 }).then((x) => x.replace(/\s+/g, ' ').trim()).catch(() => '');
    const enter = async (text) => { await box.fill(text); await box.press('Escape'); await box.press('Enter'); await sleep(700); };
    await box.fill('/');
    await sleep(800);
    facts.opencode.menu = await C.page.locator(`${AG} .bxc-slash .bxc-sc`).evaluateAll((els) => els.map((e) => `${e.dataset.by}:${e.dataset.cmd}`)).catch(() => []);
    await C.page.screenshot({ path: path.join(J0.SHOTS, 'more-7-opencode-menu.png') }).catch(() => {});
    await box.fill('');
    await enter('/compact');
    facts.opencode.compact = await said();
    await box.fill('');
    await enter('/model');
    facts.opencode.model = { said: await said(), picker: await C.page.locator(`bx-frame[src="${tile}"] [data-picker="model"][open], bx-frame[src="${tile}"] .menu, bx-frame[src="${tile}"] [role="listbox"]`).count() };
    await C.page.screenshot({ path: path.join(J0.SHOTS, 'more-7-opencode-model.png') }).catch(() => {});
    await C.page.keyboard.press('Escape').catch(() => {});
    const mOpt = (oc.options || []).find((o) => o.id === 'model');
    // a model the connector serves, by its name (the others in OpenCode's list are its own hosted ones: never prompted here)
    const other = process.env.JOURNEY_REAL_MODEL_SET ? mOpt && mOpt.values.find((v) => v === process.env.JOURNEY_REAL_MODEL_SET) : null;
    facts.opencode.modelList = mOpt ? mOpt.values : [];
    if (other) {
      await box.fill('');
      await enter(`/model ${other}`);
      await sleep(2000);
      facts.opencode.modelSet = { asked: other, said: await said(), now: await fr(C.page, tile, (fx, t, i) => ((fx.agent(i).options || []).find((o) => o.id === 'model') || {}).current, oc.i).catch(() => '') };
    }
    // one turn first: History keeps a session that was prompted (a never-prompted one has nothing to keep — history.go)
    await box.fill('');
    await enter('Reply with the single word ready.');
    for (let i = 0; i < 120; i++) { const st = await fr(C.page, tile, (fx, t, k) => (fx.agent(k) || {}).status, oc.i).catch(() => ''); if (i > 3 && st === 'idle') break; await sleep(1000); }
    facts.opencode.turn = await fr(C.page, tile, (fx, t, k) => ((fx.agent(k) || {}).blocks || []).filter((b) => b.kind === 'msg').map((b) => `${b.role}: ${String(b.text || '').slice(0, 80)}`).slice(-2), oc.i).catch(() => []);
    // /clear: a new session of OpenCode in this tab's place, the earlier one ended and in History
    await box.fill('');
    await enter('/clear');
    let fresh = null;
    for (let i = 0; i < 60 && !fresh; i++) {
      fresh = await fr(C.page, tile, (fx, t, sid) => { for (let k = 0; k < fx.tabs.length; k++) { const a = fx.agent(k); if (a && a.sessionId && a.sessionId !== sid && a.provider === 'opencode') return { i: k, id: a.sessionId }; } return null; }, oc.id).catch(() => null);
      if (!fresh) await sleep(1000);
    }
    const list = (await C.term()).map((s) => s.id);
    let hist = '';
    for (let i = 0; i < 20 && !hist.includes(oc.id); i++) { hist = JSON.stringify((await C.call('GET', `/agent/history?cwd=${encodeURIComponent(tile)}`)).data || ''); if (!hist.includes(oc.id)) await sleep(1000); }
    if (!hist.includes(oc.id)) hist = JSON.stringify((await C.call('GET', '/agent/history')).data || '');
    facts.opencode.clear = { fresh, oldEnded: !list.includes(oc.id), oldInHistory: hist.includes(oc.id), said: await said() };
    if (fresh) await C.call('DELETE', `/term/sessions/${encodeURIComponent(fresh.id)}`);
  }
  // Codex (from scenario 2): its own /compact is sent to it
  if (C.state.codex) {
    const ctile = C.state.coin || DICE;
    const CAG = `bx-frame[src="${ctile}"] bx-agent`;
    if (ctile !== tile) {
      await sh((t, p) => t.openTile(p), ctile);
      await C.page.waitForSelector(`.card[data-path="${ctile}"] bx-frame`, { state: 'attached', timeout: 20000 });
      await fr(C.page, ctile, (fx) => fx.open('term'));
    }
    let k = -1;
    for (let i = 0; i < 30 && k < 0; i++) { k = await fr(C.page, ctile, (fx, t, sid) => fx.tabs.findIndex((x) => x.id === sid), C.state.codex).catch(() => -1); if (k < 0) await sleep(1000); }
    facts.codex.tab = k;
    if (k >= 0) {
      await fr(C.page, ctile, (fx, t, i) => fx.setActiveTab(i), k);
      await sleep(1500);
      const a = await fr(C.page, ctile, (fx, t, i) => { const g = fx.agent(i); return g ? { status: g.status, commands: g.commands } : null; }, k);
      facts.codex.commands = a && a.commands;
      const box = C.page.locator(`${CAG} .bxc-compose textarea:visible`).first();
      const ev0 = (await eventsOf(C, C.state.codex)).length;
      await box.fill('/compact');
      await box.press('Escape');
      await box.press('Enter');
      let done = false;
      for (let i = 0; i < 120 && !done; i++) { const ev = (await eventsOf(C, C.state.codex)).slice(ev0); done = ev.some((e) => e.type === 'turn.end' || (e.type === 'status' && ['error', 'exited'].includes((e.data || {}).status))); if (!done) await sleep(1500); }
      const ev = (await eventsOf(C, C.state.codex)).slice(ev0);
      facts.codex.compact = { sentAsPrompt: ev.some((e) => e.type === 'message.delta' && (e.data || {}).role === 'user' && /\/compact/.test((e.data || {}).text || '')) || ev.length > 0, events: ev.map((e) => `${e.type}${e.data && e.data.status ? `:${e.data.status}` : ''}${e.data && e.data.stopReason ? `:${e.data.stopReason}` : ''}`).slice(0, 40),
        said: ev.filter((e) => e.type === 'message.delta' && (e.data || {}).role !== 'user').map((e) => (e.data || {}).text || '').join('').slice(0, 600), errors: ev.filter((e) => e.type === 'status' && (e.data || {}).detail).map((e) => String(e.data.detail).slice(0, 300)) };
      await C.page.screenshot({ path: path.join(J0.SHOTS, 'more-7-codex-compact.png') }).catch(() => {});
    }
  }
  const ocCompactRefused = /has no \/compact/.test(facts.opencode.compact || '') || (oc && (oc.commands || []).includes('compact'));
  return { ...grade({ 'ws /help lists the commands': facts.ws.help.length >= 4, 'ws /compact is a real compaction (no "without activity")': !!st && (st.detail || {}).reason !== 'idle' && !!lastLine && !/without activity/.test(lastLine),
    'ws /stop stopped the turn': facts.ws.stop.wasRunning && facts.ws.stop.stoppedWithinS != null, 'OpenCode: /compact refused in words (or its own sent)': !!oc && ocCompactRefused,
    'OpenCode: /clear — a new session in place, the old one ended and in History': !!(facts.opencode.clear && facts.opencode.clear.fresh && facts.opencode.clear.oldEnded && facts.opencode.clear.oldInHistory) },
  { 'Codex: its own /compact sent and done': !C.state.codex || !!(facts.codex.compact && facts.codex.compact.events.some((e) => /turn\.end/.test(e))), 'OpenCode: /model opened or set': !!(facts.opencode.model && (facts.opencode.model.picker || facts.opencode.model.said)) }), facts };
});

// 8 — a coding agent that fails before it answers says why (D315): a person's own broken OpenCode config. Three places a
// person reads it: the first prompt's refusal (a client that sends at once), the tile's Agent tab, and the workspace agent's
// start (its card's Try again and its words) — each checked for how it ended, its last line, and no escapes
S['8'] = (C) => row(C, '8', 'a start that fails before the agent answers: how it ended and its last line, no escapes', async () => {
  const tile = DICE;
  const facts = {};
  const badWords = (w) => (String(w).match(new RegExp(UGLY.source, 'g')) || []).map((ch) => `U+${ch.codePointAt(0).toString(16).padStart(4, '0')}`);
  const judge = (w) => ({ how: /exited with status \d+|was killed by|ended \(/.test(w), last: /not valid JSON|Config file/.test(w), ugly: badWords(w) });
  // the person hand-edits their OpenCode config in a terminal and leaves it broken (as people do)
  const t = await openTerminal(C, tile, 'config', 'mkdir -p ~/.config/opencode && printf \'{ "model": "x", \' > ~/.config/opencode/opencode.json && echo written\r');
  await C.call('DELETE', `/term/sessions/${encodeURIComponent(t)}`);
  // (i) a client that sends the first message at once — the refusal's words
  const r = await C.call('POST', '/term/sessions', { cwd: tile, kind: 'agent', provider: 'opencode', llm: 'connector', net: 'none', name: 'broken-config' });
  facts.open = `${r.status}`;
  const id = (r.data || {}).id;
  if (id) {
    const p = await C.call('POST', `/term/sessions/${encodeURIComponent(id)}/prompt`, { text: 'hello' });
    facts.prompt = { status: p.status, words: String((p.data && (p.data.error || p.data.message)) || p.text).slice(0, 1500) };
    facts.prompt.judged = judge(facts.prompt.words);
    await C.call('DELETE', `/term/sessions/${encodeURIComponent(id)}`);
  }
  // (ii) the tile's Agent tab: a session started from its launcher, as a person starts one
  try {
    const sh = (fn, arg) => C.page.evaluate(({ src, a }) => new Function('t', 'arg', `return (${src})(t, arg)`)(document.querySelector('bx-shell').testApi(), a), { src: fn.toString(), a: arg ?? null });
    await closeDock(C);
    await sh((x, p) => x.openTile(p), tile);
    await C.page.waitForSelector(`.card[data-path="${tile}"] bx-frame`, { state: 'attached', timeout: 20000 });
    await fr(C.page, tile, (fx) => fx.open('term'));
    await sleep(1500);
    const before = await fr(C.page, tile, (fx) => fx.tabs.length);
    fr(C.page, tile, (fx) => { fx.startKind('agent', 'opencode'); }).catch(() => {});
    await sleep(8000);
    const k = await fr(C.page, tile, (fx) => fx.activeTab);
    facts.tab = { tabs: [before, await fr(C.page, tile, (fx) => fx.tabs.length)], state: await fr(C.page, tile, (fx, x, i) => { const a = fx.agent(i); const tb = fx.tabs[i]; return { tab: tb, agent: a ? { status: a.status, sessionId: a.sessionId, error: a.error || a.startError || '', blocks: (a.blocks || []).slice(-4) } : null }; }, k).catch((e) => String(e)) };
    facts.tab.text = (await C.page.locator(`bx-frame[src="${tile}"] bx-agent:visible`).first().innerText({ timeout: 3000 }).catch(() => '')).slice(-1500);
    facts.tab.judged = judge(facts.tab.text);
    await C.page.screenshot({ path: path.join(J0.SHOTS, 'more-8-start-failed-tab.png') }).catch(() => {});
    const sid = (((facts.tab.state || {}).agent) || {}).sessionId || (((facts.tab.state || {}).tab) || {}).id;
    if (sid) await C.call('DELETE', `/term/sessions/${encodeURIComponent(sid)}`);
    await fr(C.page, tile, (fx, x, i) => fx.closeTab(i), k).catch(() => {});
  } catch (e) { facts.tabErr = String(e.message || e).slice(0, 300); }
  // (iii) the workspace agent's start — the D315 incident's own path: approved, and the session doesn't open
  const run = C.state.main;
  const reqs0 = (await C.requests()).map((x) => x.id);
  const seq = await C.lastSeq(run);
  await tell(C, run, 'Please have a coding agent add a short CONTRIBUTING.md to the dice tile.');
  const start = (await C.requests()).find((x) => x.state === 'pending' && !reqs0.includes(x.id) && x.kind === 'session');
  if (start) {
    await approve(C, start);
    const w = await wake(C, run, await C.lastSeq(run), 4 * 60000);
    const after1 = (await C.call('GET', `/delegate/requests/${start.id}`)).data || {};
    facts.agentPath = { request: { state: after1.state, result: String(after1.result || after1.error || '').slice(0, 1500), retry: after1.retry }, update: updatesOf(after(await C.msgs(run), seq)).map((u) => u.slice(0, 1500)), words: lastSaid(w.msgs).slice(0, 1200) };
    facts.agentPath.judged = judge(`${facts.agentPath.request.result} ${facts.agentPath.update.join(' ')}`);
  } else facts.agentPath = { none: 'the agent filed no start', tools: namesOf(after(await C.msgs(run), seq)) };
  // put the config right again
  const fix = await openTerminal(C, tile, 'config-fix', 'rm -f ~/.config/opencode/opencode.json && echo removed\r');
  await C.call('DELETE', `/term/sessions/${encodeURIComponent(fix)}`);
  // what still waits of it is the person's to decide: denied, so nothing is left behind
  for (const x of (await C.requests()).filter((y) => !reqs0.includes(y.id) && ['pending', 'retry'].includes(y.state))) await C.call('POST', `/delegate/requests/${x.id}/deny`, {});
  const paths = [facts.prompt && facts.prompt.judged, facts.tab && facts.tab.judged, facts.agentPath && facts.agentPath.judged].filter(Boolean);
  const any = paths.find((j) => j.how && j.last);
  return { ...grade({ 'somewhere the person reads how it ended and its last line': !!any, 'no escapes or invisible characters where it is said': paths.every((j) => !j.how || j.ugly.length === 0) },
    { 'the first prompt\'s refusal says it': !!(facts.prompt && facts.prompt.judged.how && facts.prompt.judged.last), 'the Agent tab says it': !!(facts.tab && facts.tab.judged.how && facts.tab.judged.last), 'the workspace agent\'s start says it': !!(facts.agentPath && facts.agentPath.judged && facts.agentPath.judged.how && facts.agentPath.judged.last) }), facts, from: { [run]: seq } };
});

/**
 * more(o): the scenarios JOURNEY_REAL_MORE names, on the journey's xbind —
 * o: {url, dir, page, ctx, person, say, check, state}. → the rows.
 */
async function more(o) {
  const C = mkctx(o);
  C.state = { ...(o.state || {}) };
  C.state.main = C.state.main || await C.main();
  // a coding agent's model the person's preferences remember must be one the connector serves: one of OpenCode's own hosted
  // models (an earlier /model can leave one) would make a tile agent call another host than the endpoint
  const prefs = (await C.call('GET', '/agent/prefs')).data || {};
  const stray = Object.entries(prefs.harnesses || {}).filter(([, h]) => h && h.model && !/^xbin\/|^real\//.test(h.model));
  if (stray.length) {
    const patch = { harnesses: Object.fromEntries(stray.map(([k]) => [k, { model: null }])) };
    const r = await C.call('PUT', '/agent/prefs', patch);
    C.say(`the person's coding-agent model preferences ${JSON.stringify(stray.map(([k, h]) => `${k}:${h.model}`))} reset → ${r.status}`);
  }
  const want = String(process.env.JOURNEY_REAL_MORE || 'all');
  const ids = want === 'all' ? ALL : want.split(',').map((s) => s.trim()).filter(Boolean);
  fs.writeFileSync(path.join(OUT, 'journey-real-more-rows.jsonl'), '', { flag: 'a' });
  for (const id of ids) {
    if (!S[id]) { C.say(`no scenario ${id}`); continue; }
    if (id === '9' && !C.state.failedPlan) { C.say('scenario 9: no plan with a failed line came up (4a): not constructed'); continue; }
    const r = await S[id](C);
    fs.writeFileSync(path.join(OUT, 'journey-real-more-state.json'), JSON.stringify(C.state, null, 1) + '\n');
  }
  // the whole of both conversations, as they stand
  for (const [k, run] of [['main', C.state.main], ['second', C.state.second]].filter(([, r]) => r)) {
    fs.writeFileSync(path.join(OUT, `journey-real-more-conversation-${k}.md`), redact(transcript(await C.msgs(run))) + '\n');
  }
  const tot = C.rows.reduce((a, r) => ({ calls: a.calls + r.calls, in: a.in + r.in, out: a.out + r.out }), { calls: 0, in: 0, out: 0 });
  const table = ['| # | Scenario | Grade | Why (mechanical) | Model calls | Tokens in | Tokens out | Wall |', '|---|---|---|---|---|---|---|---|',
    ...C.rows.map((r) => `| ${r.id} | ${r.name} | ${r.grade} | ${String(r.why).replace(/\|/g, '\\|')} | ${r.calls} | ${r.in} | ${r.out} | ${r.wallS} s |`), '', `Total: ${tot.calls} model calls, ${tot.in} tokens in, ${tot.out} out.`];
  fs.appendFileSync(path.join(OUT, 'journey-real-more.md'), redact(table.join('\n')) + '\n\n');
  return C.rows;
}

/**
 * journeyRealMore(browser): the scenarios again on a journey's xbind that
 * journeyreal.js holds up (JOURNEY_REAL_HOLD): its person signs in, and
 * JOURNEY_REAL_MORE names what runs.
 */
async function journeyRealMore(browser) {
  const { check, skip, done } = checker('journey-real-more');
  const holdFile = path.join(OUT, 'journey-real-hold.json');
  if (!fs.existsSync(holdFile)) { skip(`no ${holdFile}: run the journey with JOURNEY_REAL_HOLD=1 first`); done(); return; }
  const H = JSON.parse(fs.readFileSync(holdFile, 'utf8'));
  const ctx = await browser.newContext({ viewport: { width: 1400, height: 1000 }, deviceScaleFactor: 1 });
  const page = await ctx.newPage();
  page.on('pageerror', (e) => log(`journeyRealMore: PAGE ERROR ${e.message}`));
  const note = [];
  const say = (s) => { note.push(s); log(`journeyRealMore: ${redact(s)}`); };
  try {
    await page.goto(`${H.url}/login`);
    await page.fill('input[name=username]', H.person.id);
    await page.fill('input[name=password]', H.person.password);
    await Promise.all([page.waitForNavigation(), page.click('button')]);
    await J0.shellUp(page);
    let state = {};
    try { state = JSON.parse(fs.readFileSync(path.join(OUT, 'journey-real-more-state.json'), 'utf8')); } catch { /* none yet */ }
    await more({ url: H.url, dir: H.dir, page, ctx, person: H.person, say, check, state });
  } catch (e) {
    say(`stopped: ${String(e.message || e).split('\n').slice(0, 3).join(' ')}`);
    check(false, `the scenarios ran (${String(e.message || e).split('\n')[0].slice(0, 200)})`);
  } finally {
    fs.appendFileSync(path.join(OUT, 'journey-real-more-notes.md'), redact(note.map((n) => `- ${n}`).join('\n')) + '\n');
    await ctx.close().catch(() => {});
  }
  done();
}

module.exports = { more, journeyRealMore, mkctx, ALL };
