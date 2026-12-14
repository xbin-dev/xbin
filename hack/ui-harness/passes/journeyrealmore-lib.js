// hack/ui-harness/passes/journeyrealmore-lib.js — what the scenarios of
// journeyrealmore.js share: a person's calls of the journey's xbind and of
// their workspace agent, a turn told and settled, what the person decides
// (requests allowed, plans applied), a stretch of conversation as the
// write-up quotes it, and a terminal opened from the browser.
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
const UGLY = /[\x00-\x08\x0b\x0c\x0e-\x1f\x7f\u200b-\u200f\u202a-\u202e\u2060-\u2064\u2066-\u2069\ufeff]/;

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


module.exports = { J0, DOCK, TA, WSAGENT, ALL, redact, LIMIT_WORDS, HINT_WORDS, UGLY, mkctx, callsOf, namesOf, resultsOf, saidOf, lastSaid, updatesOf, after, est, settleRun, tell, approve, applyPlan, drive, transcript, openTerminal };
