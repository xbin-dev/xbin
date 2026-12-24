// ws/place.js — where the workspace agent's own cards sit in its
// transcript. The conversation is the template's run view, folded as ever
// (model/fold.js); what the agent started or asked for lives beside it, in
// the session's cards (GET /ws/sessions/{id}/cards: requests, tile agents,
// briefs, the plan). compose() puts each card where the conversation made
// it — a request, a plan of admin changes and a brief at the END of the
// turn that filed them (D302: after what the agent wrote about it, never
// before its summary; at the tail while that turn still runs; a decided one
// stays there as its record), the tool call that filed it no longer drawn;
// a question and the steps plan in place of their call; a tile agent after
// the request that started it (its `request`); a refusal after the call it
// answers; else after the line it follows in time — and says which rows
// the cards make redundant (the journal's "asked: …" beside a question
// card, a plan's later updates), and which requests wait in this
// conversation (`waits`: what xbin's chrome may dock where the input is).
// A card whose line isn't held — the transcript is paged and its turn is on
// an earlier page, or a compaction took it — and that no held line precedes
// is an EARLIER card: it belongs above the first row (`head`), drawn there
// only while the transcript's start is on screen; once its page is loaded
// it sits at its turn's end as ever. What still waits for the person — a
// request pending or proposed (or to try again), a brief asked for, a tile
// agent that waits for them — stays in view whatever its age: the tail.
// Summarised lines (a page that keeps its compacted turns, D322: the fold's
// `summarised` blocks, drawn dimmed) are held lines for what is decided —
// a decided card sits at its turn's end there, dimmed with it — and not
// for what waits: a card that waits for the person is placed as if they
// were not held, so it keeps the tail and its full emphasis; a question
// asked there takes no answer, and the plan at work is never set there.
// The window of rows stays the fold's (a row may draw several cards, or
// nothing), so the session's paging is untouched. Pure: node-tested.
import { planBlock, refusalCard, clock, agentCard, requestCard } from './words.js';

/** UPDATES: how the backend heads what xbin and the tile agents report (coord_workspace.go wsUpdatesHead). */
export const UPDATES = '[workspace updates — ';

// a small stable hash of a value: a card's version moves when what it shows does
function hash(v) {
  const s = JSON.stringify(v) || '';
  let h = 5381;
  for (let i = 0; i < s.length; i++) h = ((h * 33) ^ s.charCodeAt(i)) >>> 0;
  return h;
}
/**
 * liveOf(type, data): a card's live state, which the kit's frame draws as
 * the workspace's live mark (D313; docs/frontend-kit.md, "A card of the
 * host's own") — 'needs' while it waits for the person (a tile agent that
 * asks, a request to review or to try again, a brief before its start, the
 * agent's redirect or "can't" question), 'agent' while a tile agent is
 * starting or at work, '' otherwise.
 */
export function liveOf(type, data) {
  const d = data || {};
  switch (type) {
    case 'wsession': return agentCard(d).waits ? 'needs' : d.status === 'starting' || d.status === 'running' ? 'agent' : '';
    case 'request': return requestCard(d).waits ? 'needs' : '';
    case 'brief': return d.state === 'draft' || d.state === 'asked' || !d.state ? 'needs' : '';
    case 'redirect': case 'cant': return d.waits ? 'needs' : '';
  }
  return '';
}

/** host(type, k, data): a host block of the kit (kind 'host'), versioned by its data; its live state when it has one (liveOf). */
export const host = (type, k, data, title = '') => {
  const live = liveOf(type, data);
  return { k, v: hash([type, data]), kind: 'host', type, data, title, ...(live ? { live } : {}) };
};

const num = (re, s) => { const m = re.exec(String(s || '')); return m ? +m[1] : 0; };
const parse = (s) => { try { const v = JSON.parse(s || '{}'); return v && typeof v === 'object' ? v : {}; } catch { return {}; } };

/**
 * askOf(b, ask): an ask_user call's question in fields — {kind: choices |
 * redirect | cant | question, question, choices, tile} — from the cards'
 * `ask` when it is this call's, else from the call's own arguments; an
 * unknown kind is read as choices (API.md §Workspace mode, "In fields").
 */
export function askOf(b, ask) {
  const a = ask && ask.callId && ask.callId === b.callId ? ask : parse(b.args);
  const choices = (Array.isArray(a.choices) ? a.choices : []).map((c) => String(c || '').trim()).filter(Boolean).slice(0, 4);
  let kind = ['choices', 'redirect', 'cant', 'question'].includes(a.kind) ? a.kind : 'choices';
  if (kind === 'choices' && !choices.length) kind = 'question';
  return { kind, question: String(a.question || ''), choices, tile: kind === 'redirect' ? String(a.tile || '').replace(/^\/+|\/+$/g, '') : '', callId: b.callId || '' };
}

/**
 * askBlock(b, answer, live): an ask_user call (its question and choices)
 * as the kit's ask block — a form of the choices with "Something else"
 * riding on it when it has choices, else its words alone (the next message
 * answers it). answer: the person's next message ('' none yet); live: it
 * waits now.
 */
export function askBlock(b, answer, live, words, q = askOf(b, null)) {
  const choices = q.choices;
  const k = 'ws:ask:' + (b.callId || b.id);
  const base = { k, v: hash([choices, q.question, answer, live]), kind: 'ask', eid: '', callId: b.callId || '', message: q.question, park: '' };
  const settled = !live && answer != null;
  if (!choices.length) {
    return { ...base, mode: 'text', schema: null, action: settled ? 'accept' : !live ? 'cancel' : null, by: settled ? 'you' : !live ? 'agent' : null, content: null };
  }
  const schema = { type: 'object', properties: {
    answer: { type: 'string', title: '', enum: choices },
    other: { type: 'string', title: words.somethingElse, description: words.somethingElseHint, _meta: { _askUserQuestionCustomAnswer: { questionId: 'answer' } } },
  } };
  const picked = settled ? (choices.includes(answer) ? { answer } : { other: answer }) : null;
  return { ...base, mode: 'form', schema, submit: words.answer, skip: words.skip,
    action: settled ? 'accept' : !live ? 'cancel' : null, by: settled ? 'you' : !live ? 'agent' : null, content: picked };
}

/** reviewable(q): a request xbin's chrome can open — xbind's own id (`ref`), not one the brief's own button confirms. */
export const reviewable = (q) => !!(q && q.ref && !/^(brief|resume):/.test(q.ref));

/**
 * compose(blocks, cards, run, opts) → {at, head, tail, live, plan, waits}:
 *   at    fold block id → {hide, replace: [block], after: [block], rev}
 *   head  the earlier cards: their line isn't held (an earlier page, or a
 *         compaction took it) and no held line is at or before their time —
 *         nothing decided, nothing that waits for the person; oldest first
 *         (a tile agent right after the request that started it). Drawn
 *         above the first row while the transcript's start is on screen,
 *         else not at all: loading the earlier page brings each one's line,
 *         and it sits there
 *   tail  cards drawn at the transcript's end: the turn that filed them
 *         still runs, or they wait for the person (a request pending,
 *         proposed or to try again, a brief asked for, a tile agent that
 *         waits for them) and their line isn't held
 *   live  what waits in the conversation: {ask: the question's block,
 *         brief: a brief waits for the person}
 *   plan  the plan block (null: none), with waitsForGo
 *   waits what waits for the person's approval in this conversation, oldest
 *         first: [{kind: 'request' | 'changeset', id, turn?}] — xbind's ids
 *         (`ref`) of the pending requests and proposed change sets, a
 *         brief's start among them (D302: the chrome docks them where the
 *         input is) — the requests' own states, wherever their cards are
 *         drawn; turn: true when the turn running now filed it (its card
 *         sits at the tail because that turn hasn't ended — D381: the chrome
 *         holds those until it does; an earlier turn's never)
 * A request (or a brief's) that the turn running now filed and that waits
 * carries busy: true — its card says what waits and offers no "Show it":
 * xbin's chrome shows it in the foot from the moment it is filed, held
 * until that turn ends (D381). One an earlier turn filed has its "Show it"
 * whatever runs.
 * blocks are the fold's (model/fold.js: k, id, name, callId, args, result,
 * created, text); cards GET /ws/sessions/{id}/cards; run the run (status,
 * pendingState); opts {words, goAheadAt} — W of words.js, and (for a test)
 * the time the person said go ahead, which the plan's meta line says. (An
 * earlier card is one no held line precedes, whether older lines exist or a
 * compaction took them: whether `head` is drawn is the view's, from the
 * session's hasOlder and its window.)
 */
export function compose(blocks, cards, run, opts = {}) {
  const words = opts.words || {};
  const c = cards || {};
  const at = new Map();
  const tail = [];
  const head = []; // [{blk, t, s, sub}]: sorted by time at the end
  const slot = (id) => { let e = at.get(id); if (!e) at.set(id, (e = { hide: false, replace: null, after: [] })); return e; };
  const list = blocks || [];
  const r = run || {};

  // times: a block without one has the time of the line before it — and one before any line with a time (the first lines
  // of a page, from a fold before blocks carried their message's time) the first time after it: never "earlier than
  // everything", which set a card from an earlier page after them, at the end of the newest turn
  const times = new Map();
  let t = 0;
  for (const b of list) { if (b.created) t = b.created * 1000; times.set(b.id, t); }
  const known = list.find((b) => b.created);
  if (known) for (const b of list) { if (b === known) break; times.set(b.id, known.created * 1000); }
  const drafty = (b) => b.k === 'draft' || String(b.id).startsWith('draft-'); // the call in flight: not a line yet
  // (fresh: what waits for the person is placed among the lines the agent still holds verbatim — never a summarised one,
  // and never a step: a journal line — the hidden "asked: …", a finish, a compaction's line — is no message, so the fold
  // never flags one summarised, and one among summarised turns took a waiting card up there, out of view (D329))
  const anchorAt = (ms, fresh = false) => {
    let id = null;
    for (const b of list) { if (drafty(b) || (fresh && (b.summarised || b.k === 'step'))) continue; if (times.get(b.id) <= ms) id = b.id; else if (times.get(b.id)) break; }
    return id;
  };
  const old = new Set(list.filter((b) => b.summarised).map((b) => b.id)); // the summarised lines (D322)
  // turns (D302): a turn ends at the next person's message or xbin's "[workspace updates — …]" — both user-role
  // messages. ends: a block's id → the last block of its turn; null for the last turn while it still runs (its cards
  // sit at the tail, below whatever the agent writes next)
  const running = ['running', 'awaiting', 'sleeping'].includes(r.status);
  const ends = new Map();
  {
    let end = null, last = true;
    for (let i = list.length - 1; i >= 0; i--) {
      const b = list[i];
      if (drafty(b)) continue;
      if (end == null) end = b.id;
      ends.set(b.id, last && running ? null : end);
      if (b.k === 'user') { end = null; last = false; }
    }
  }
  const index = new Map(list.map((b, i) => [b.id, i]));
  // a card at the end of the turn its anchor is in: placed last of all, so it follows that line's own cards (a
  // refusal of the call), in the order the turn filed them; a tile agent rides just after its request's card
  const late = [];
  let seq = 0;
  // (an anchor that is no line yet — the call in flight — is the running turn's: the tail; no anchor at all — no held
  // line at or before the card — is an earlier card's: `early`, with the card's time t)
  const lateAt = (anchor, t = 0) => ({ at: anchor != null && ends.has(anchor) ? ends.get(anchor) : null, early: anchor == null, t,
    n: anchor == null ? Infinity : index.get(anchor) ?? Infinity, s: seq++ });
  const placeLate = (blk, pos, waits = false, sub = 0) => late.push({ blk, pos, waits, sub });
  // where each card goes: an anchor id (replace or after); with none, the tail while it waits for the person, else the
  // head (an earlier card, at its time t); one that waits never in a summarised line's row: the tail
  const place = (blk, anchor, how = 'after', waits = false, t = 0) => {
    if (anchor && waits && old.has(anchor)) anchor = null;
    if (!anchor) { if (waits) tail.push(blk); else head.push({ blk, t, s: seq++, sub: 0 }); return; }
    const e = slot(anchor);
    if (how === 'replace') (e.replace ||= []).push(blk);
    else e.after.push(blk);
  };
  // what waits for the person, and so stays in view whatever its age (a decided one is a record of its turn)
  const reqWaits = (q) => ['pending', 'proposed', 'retry'].includes(q.state);
  const briefWaitsFor = (b) => b.state === 'draft' || b.state === 'asked';

  const tools = list.filter((b) => b.k === 'tool');
  const byCall = new Map(tools.map((b) => [b.callId, b]));
  // the call a card is placed by: for one that waits, only a call not summarised (D322)
  const callOf = (id, waits) => { const b = id && byCall.get(id); return b && !(waits && b.summarised) ? b : null; };

  // the plan: in place of its first call, its later calls hidden
  let plan = null;
  const steps = Array.isArray(c.plan) ? c.plan : [];
  const planCalls = tools.filter((b) => b.name === 'plan');
  let planAt = null; // the plan call the plan is drawn in place of
  if (steps.length) {
    // "you said go ahead at 10:02" ("…earlier" where its time isn't known): the person's first go-ahead after the plan was shown
    const from = planCalls.length ? list.indexOf(planCalls[0]) : 0;
    const go = list.slice(from).find((x) => x.k === 'user' && /^\s*go ahead\b/i.test(x.text || ''));
    const goAt = opts.goAheadAt || (go && times.get(go.id) ? clock(times.get(go.id)) : go ? 'earlier' : '');
    plan = planBlock(steps, 'ws:plan', goAt ? `you said go ahead ${goAt === 'earlier' ? goAt : `at ${goAt}`}` : '');
    const busy = ['running', 'awaiting', 'sleeping'].includes(r.status);
    const blks = [plan.block, ...(plan.waitsForGo && !busy ? [host('replies', 'ws:go', { choices: [{ label: words.goAhead || 'Go ahead', send: words.goAhead || 'Go ahead', primary: true, ...(plan.goTip ? { tip: plan.goTip } : {}) }, { label: words.changePlan || 'Change the plan', fill: (words.changePlan || 'Change the plan') + ': ' }] })] : [])];
    const atWork = plan.waitsForGo || steps.some((s) => s.state !== 'done' && s.state !== 'dropped');
    // (the plan at work, or one that waits for a go, in place of its first call the agent still holds verbatim — never a
    // summarised one, D322; a finished plan in place of its first call wherever it is)
    planAt = (atWork ? planCalls.find((b) => !b.summarised) : planCalls[0]) || null;
    if (planAt) for (const blk of blks) place(blk, planAt.id, 'replace');
    else if (atWork) tail.push(...blks); // still the plan at work
    else for (const blk of blks) head.push({ blk, t: 0, s: seq++, sub: 0 }); // every step done: the record of an earlier turn
  }
  for (const b of planCalls) if (b !== planAt) slot(b.id).hide = true;

  // questions (ask_user): the kit's question card in place of the call; the journal's "asked: …" goes
  // the newest question nobody answered yet waits — whatever the run does meanwhile, a message answers it;
  // an older one a newer question replaced is over
  // A question's kind is a field (cards.ask for the newest, the call's own `kind` before it): choices, a redirect
  // (the request was about code: the tile's own agent, or the outcome), can't (the nearest things it can), or a
  // question with no choices.
  let live = null;
  const asks = tools.filter((b) => b.name === 'ask_user');
  const person = (x) => x.k === 'user' && !String(x.text || '').startsWith(UPDATES);
  for (const b of asks) {
    const i = list.indexOf(b);
    const next = list.slice(i + 1).find(person);
    const isLast = b === asks[asks.length - 1];
    // a question in a summarised line that nobody answered takes no answer now (the agent works from a summary of it,
    // D322): drawn as it was asked, its choices inert, nothing waits on it
    const stale = isLast && !next && !!b.summarised;
    const waits = isLast && !next && !stale;
    const q = askOf(b, c.ask);
    if (q.kind === 'redirect' || q.kind === 'cant') {
      // the person's own words, as they wrote them: what a redirect hands to the tile's agent
      const before = list.slice(0, i).reverse().find(person);
      const blk = host(q.kind, 'ws:ask:' + (b.callId || b.id), { ...q, draft: before ? before.text : '', answer: next ? next.text : null, waits, ...(stale ? { stale } : {}) });
      place(blk, b.id, 'replace');
      if (waits) live = blk;
      continue;
    }
    const ab = askBlock(b, next ? next.text : null, waits || stale, words, q);
    place(ab, b.id, 'replace');
    if (!ab.action && ab.mode && !stale) live = ab;
  }
  for (const b of list) if (b.k === 'step' && b.kind === 'ask' && (!b.detail || b.detail.kind === 'ask_user' || !b.detail.kind)) slot(b.id).hide = true;

  // briefs: at the end of the turn whose tile_agent_brief call wrote them (their callId; the call's own row is not
  // drawn), else of the turn they follow in time. ONE card a start (D250): a brief's card carries its latest
  // request — waiting, or what came of it — and no request card of its own is drawn beside it
  const briefAt = new Map(); // brief id → its card's place (lateAt)
  const briefs = Array.isArray(c.briefs) ? c.briefs : [];
  const reqsAll = Array.isArray(c.requests) ? c.requests : [];
  const ofBrief = new Map(); // brief id → its latest request
  for (const q of reqsAll) if (q.brief && (!ofBrief.has(q.brief) || (ofBrief.get(q.brief).createdMs || 0) <= (q.createdMs || 0))) ofBrief.set(q.brief, q);
  for (const br of briefs) {
    const waits = briefWaitsFor(br) || (ofBrief.has(br.id) && reqWaits(ofBrief.get(br.id)));
    const own = br.callId && byCall.get(br.callId);
    const call = callOf(br.callId, waits);
    if (own) slot(own.id).hide = true;
    const pos = lateAt(call ? call.id : anchorAt(br.createdMs || 0, waits), br.createdMs || 0);
    // (its start filed by the turn running now: held by xbin's chrome until it ends, D381 — no "Show it" meanwhile)
    const held = running && ofBrief.has(br.id) && reqWaits(ofBrief.get(br.id)) && pos.at == null && !pos.early;
    const blk = host('brief', 'ws:brief:' + br.id, ofBrief.has(br.id) ? { ...br, request: ofBrief.get(br.id), ...(held ? { busy: true } : {}) } : br);
    placeLate(blk, pos, waits);
    briefAt.set(br.id, pos);
  }

  // requests (a call, a start, a new tile, a plan of admin changes): at the end of the turn whose tool call filed
  // them (their callId; the call's own row is not drawn), else of the turn they follow in time — waiting, or decided:
  // a card never moves when it is decided (D302)
  const reqAt = new Map(); // request id → its card's place (lateAt)
  const reqs = (Array.isArray(c.requests) ? c.requests : []).slice().sort((a, b) => (a.createdMs || 0) - (b.createdMs || 0) || a.id - b.id);
  for (const q of reqs) {
    if (q.brief && briefAt.has(q.brief)) { reqAt.set(q.id, briefAt.get(q.brief)); continue; } // its brief's card is the one card (D250)
    const waits = reqWaits(q);
    const own = q.callId && byCall.get(q.callId);
    const call = callOf(q.callId, waits);
    if (own) slot(own.id).hide = true;
    const pos = lateAt(call ? call.id : anchorAt(q.createdMs || 0, waits), q.createdMs || 0);
    // (one this turn filed says so to its card while the turn runs: xbin's chrome shows it held, D381 — no "Show it" meanwhile)
    placeLate(host('request', 'ws:req:' + q.id, waits && running && pos.at == null && !pos.early ? { ...q, busy: true } : q), pos, waits);
    reqAt.set(q.id, pos);
  }

  // tile agents: after the request that started them — by its id (the agent's `request`), else after the
  // tile_agent_start call that filed it (the agent's `callId`: the request may be off the list of the newest) —,
  // else their brief's card, else by time. A row from before those fields names neither: its request is then
  // found as it was before them, by its outcome's words ("tile agent #N started") or the brief it started from.
  for (const a of Array.isArray(c.agents) ? c.agents : []) {
    const blk = host('wsession', 'ws:agent:' + a.id, a);
    const waits = agentCard(a).waits; // it waits for its person: in view whatever its age
    const call = a.callId && byCall.get(a.callId);
    const q = a.request ? reqs.find((x) => x.id === a.request)
      : a.callId ? null
      : reqs.find((x) => num(/tile agent #(\d+) started/, x.outcome) === a.id) || reqs.find((x) => x.kind === 'session' && a.brief && x.brief === a.brief && x.state === 'used');
    const pos = q ? reqAt.get(q.id) : !call && a.brief && briefAt.has(a.brief) ? briefAt.get(a.brief) : null;
    if (pos) placeLate(blk, pos, waits, 1); else place(blk, call ? call.id : anchorAt(a.startedMs || 0, waits), 'after', waits, a.startedMs || 0);
  }

  // what xbin refused (cards.refusals: the call it answers, its kind): a card after the call, else by time
  for (const f of (Array.isArray(c.refusals) ? c.refusals : []).slice().reverse()) {
    const call = f.callId && byCall.get(f.callId);
    place(host('refusal', 'ws:ref:' + (f.id || f.callId), f), call ? call.id : anchorAt(f.createdMs || 0), 'after', false, f.createdMs || 0);
  }

  // the end-of-turn cards, last: after the line's own cards, in the order their turn filed them; one whose turn still
  // runs, or that waits for the person with no line held, at the tail; an earlier one at the head
  late.sort((a, b) => a.pos.n - b.pos.n || a.pos.s - b.pos.s || a.sub - b.sub);
  for (const x of late) {
    // (with no line — the running turn's — the tail; one that waits never in a summarised line's row: the tail too)
    if (x.pos.at || !x.pos.early || x.waits) {
      const at = x.waits && old.has(x.pos.at) ? null : x.pos.at;
      if (at) slot(at).after.push(x.blk); else tail.push(x.blk);
    }
    else head.push({ blk: x.blk, t: x.pos.t, s: x.pos.s, sub: x.sub });
  }
  // the earlier cards, oldest first — a tile agent right after the request (or brief) it rides with
  head.sort((a, b) => a.t - b.t || a.s - b.s || a.sub - b.sub);

  for (const [, e] of at) e.rev = [e.hide ? 'h' : '', ...(e.replace || []).map((x) => x.k + '@' + x.v), ...e.after.map((x) => x.k + '@' + x.v)].join(',');
  const briefWaits = briefs.some((b) => b.state === 'draft' || b.state === 'asked');
  // what waits for the person's approval here, oldest first: xbind's ids, for the chrome to dock (D302)
  // (filed by the turn running now: placed at the end of that turn, which has no end yet — not an earlier card's head)
  const thisTurn = (q) => { const p = reqAt.get(q.id); return running && !!p && p.at == null && !p.early; };
  const waits = reqs.filter((q) => reviewable(q) && (q.state === 'pending' || q.state === 'proposed'))
    .map((q) => ({ kind: q.kind === 'changeset' ? 'changeset' : 'request', id: q.ref, ...(thisTurn(q) ? { turn: true } : {}) }));
  return { at, head: head.map((x) => x.blk), tail, live: { ask: live, brief: briefWaits }, plan, waits };
}
