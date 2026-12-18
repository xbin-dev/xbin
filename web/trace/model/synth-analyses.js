/**
 * trace/model/synth-analyses.js — what a synthetic trajectory's `findings`
 * and `analyses` answer (model/synth.js): the findings the deterministic
 * detectors should make of the planted scenarios, and one finished
 * overview and one "Ask why" whose citations verify (and one that was
 * rejected, one the host moved) — the expectations later phases test
 * against.
 */
import { utf8Len } from './sha256.js';
import { TEXT, jsonInside } from './synth-text.js';


/** The findings, in the order of the calls they are about. */
export function findingsOf(W, { flavor, steps }) {
  const got = (s) => W.planted.find((p) => p.scenario === s);
  const tool = (id) => steps.find((s) => s.kind === 'tool' && s.id === id);
  const acp = flavor === 'acp';
  const out = [];
  const add = (detector, anchor, f) => out.push({ id: `f-${detector}-${anchor}`, detector, possible: false, data: {}, ...f });
  const loop = got('loop');
  if (loop) {
    const n = loop.tools.length;
    add('tool-loop', loop.calls[0], { severity: 'warn', title: `The same test ran ${n} times with the same result`,
      text: `shell ran go test ./upload/ -run TestUploadResume ${n} times in calls ${loop.calls[0]} to ${loop.calls[1]}, and each time the answer was the same.`,
      refs: [...loop.tools.map((t) => `tool:${t}`), `part:${tool(loop.tools[0]).result}`], calls: acp ? null : loop.calls,
      data: { count: n, argsHash: loop.argsHash, result: tool(loop.tools[0]).result } });
  }
  const cut = got('cut');
  if (cut) {
    add('result-cut', cut.call, { severity: 'warn', title: 'A tool result was cut by a cap and not read on',
      text: 'The output of go test ./... -v was cut at 16 KiB of 212 KiB; no later call read the rest.',
      refs: [`tool:${cut.tool}`, `part:${tool(cut.tool).result}`], calls: acp ? null : [cut.call, cut.call], data: { marker: cut.marker } });
  }
  const approval = got('approvalWait');
  if (approval) {
    const st = steps.find((s) => s.kind === 'approval' && s.tool === approval.tool);
    const c = tool(approval.tool).call;
    add('waited', c || `s${st.seq}`, { severity: 'info', title: 'An approval waited 14 minutes',
      text: 'git push origin fix/upload-resume waited 14 minutes for its approval.',
      refs: [`tool:${approval.tool}`, `step:${st.seq}`], calls: acp ? null : [c, c], data: { ms: approval.ms } });
  }
  if (!acp) {
    const drop = got('dropInstruction');
    if (drop) {
      const cmp = steps.find((s) => s.kind === 'compaction' && s.id === drop.compaction);
      add('compaction-lost', cmp.before, { severity: 'bad', title: 'A compaction dropped an instruction',
        text: `Compaction ${drop.compaction} folded the person's message "${drop.sentence}" into a summary that does not say it, and no ask pins it.`,
        refs: [`cmp:${drop.compaction}`, `msg:${drop.msg}`, `part:${drop.part}`], calls: [cmp.before, cmp.after], data: { sentence: drop.sentence, summary: drop.summary } });
    }
    const cc = got('cacheCollapse');
    if (cc) {
      add('cache-collapse', cc.call, { severity: 'warn', title: 'The prompt cache collapsed',
        text: `Cached tokens fell from ${cc.cachedBefore} to ${cc.cachedAfter} at call ${cc.call}: the notes changed near the start of the prompt.`,
        refs: [`call:${cc.call}`, `part:${cc.part}`], calls: [cc.call, cc.call], data: { cachedBefore: cc.cachedBefore, cachedAfter: cc.cachedAfter, part: cc.part, prev: cc.prev } });
    }
    for (const cm of (W.planted || []).filter((p) => p.scenario === 'cacheMiss')) {
      add('cache-miss', cm.call, { severity: cm.cause === 'gap' ? 'info' : 'warn', title: `Call ${cm.call} read ${cm.cached} tokens from the cache; ${cm.could} could have been`,
        text: `The call before it (call ${cm.prev}) sent the same first ${cm.could} tokens, but the provider read only ${cm.cached} of them from its cache: ${cm.could - cm.cached} tokens were sent and billed in full again.${cm.cause === 'gap' ? ` Likely the gap: it came ${Math.round(cm.gap / 60000)} minutes after the call before.` : ' The cause is not known from the trajectory.'}`,
        refs: [`call:${cm.call}`, `call:${cm.prev}`], calls: [cm.prev, cm.call], data: { call: cm.call, prev: cm.prev, cached: cm.cached, could: cm.could, missed: cm.could - cm.cached, cause: cm.cause, gap: cm.gap } });
    }
    const churn = got('cacheChurn');
    if (churn) {
      add('cache-break-repeat', churn.calls[0], { severity: 'info', title: `Coordination (live: coordination) broke the prompt cache on ${churn.calls.length} calls`,
        text: `In one conversation (run r1) coordination (live: coordination) changed on ${churn.calls.length} calls (${churn.calls.join(', ')}): each time the provider could read the prompt from its cache only up to it, and everything after it was sent and billed again.`,
        refs: [...churn.calls.map((n) => `call:${n}`), ...churn.parts.map((h) => `part:${h}`)], calls: [churn.calls[0], churn.calls[0]], data: { kind: 'sys.coord', calls: churn.calls } });
    }
    const rs = got('retryStorm');
    if (rs) {
      add('retry-storm', rs.call, { severity: 'warn', title: `A call was held ${Math.round(rs.heldMs / 1000)} s over ${rs.attempts} attempts`,
        text: `Call ${rs.call} was rate limited ${rs.attempts - 1} times and held ${Math.round(rs.heldMs / 1000)} s; call ${rs.failed} had its reasoning replay refused and was sent again as call ${rs.resend}.`,
        refs: [`call:${rs.call}`, `call:${rs.failed}`, `call:${rs.resend}`], calls: [rs.call, rs.resend], data: { attempts: rs.attempts, heldMs: rs.heldMs } });
    }
    const sw = got('modelSwitch');
    if (sw) {
      add('switch', sw.call, { severity: 'info', title: 'The model changed mid-run', text: `From call ${sw.call} the run used ${sw.to} instead of ${sw.from}.`,
        refs: [`call:${sw.call}`], calls: [sw.call, sw.call], data: { from: sw.from, to: sw.to } });
    }
    const cap = got('stepCap');
    if (cap) {
      const st = steps.find((s) => s.kind === 'cap');
      add('step-cap', cap.call, { severity: 'warn', title: 'A turn stopped at its step cap', text: `The last turn stopped after 6 model calls, at call ${cap.call}.`,
        refs: [`call:${cap.call}`, ...(st ? [`step:${st.seq}`] : [])], calls: [cap.call, cap.call], data: { cap: 6 } });
    }
  }
  return out.sort((a, b) => (a.calls?.[0] ?? Infinity) - (b.calls?.[0] ?? Infinity));
}

const dropCalls = (W, drop) => { const c = W.steps.find((s) => s.kind === 'compaction' && s.id === drop.compaction); return [c.before, c.after]; };

/** The analyses, newest first: an overview and an "Ask why", both done. */
export function analysesOf(W, { flavor, P }) {
  if (flavor === 'acp') return [];
  const got = (s) => W.planted.find((p) => p.scenario === s);
  /** A citation of `quote` in a part, verified (offsets in UTF-16 units, and in the part's bytes). */
  const cite = (h, quote) => {
    const p = P(h);
    const start = p.text.indexOf(quote);
    if (start < 0) throw new Error(`synth: "${quote}" is not in part ${h}`);
    const end = start + quote.length;
    const len = (t) => utf8Len(p.enc === 'str' ? jsonInside(t) : t);
    return { part: h, start, end, quote, bytes: [len(p.text.slice(0, start)), len(p.text.slice(0, end))], ok: true };
  };
  const N = W.calls.length;
  const t1 = W.t;
  const loop = got('loop'), cut = got('cut'), cap = got('stepCap'), drop = got('dropInstruction'), why = got('why');
  const out = [];
  let overview;
  if (loop && cut && cap && loop.calls[0] > 1 && cut.call > loop.calls[1] && cap.call - 5 > cut.call + 1) {
    const capStart = cap.call - 5;
    const loopTool = W.steps.find((s) => s.kind === 'tool' && s.id === loop.tools[0]);
    overview = {
      phases: [
        { id: 'p1', title: 'Reading the test', summary: 'Read the failing test and the resume path; reproduced the timeout.', calls: [1, loop.calls[0] - 1], kind: 'explore', outcome: 'reproduced', confidence: 0.9 },
        { id: 'p2', title: 'Running the same test', summary: 'Ran the failing test again and again with the same result.', calls: loop.calls, kind: 'stuck', outcome: 'no new information', confidence: 0.95 },
        { id: 'p3', title: 'Reading the retry path', summary: 'Changed approach: read the retry path, ran the whole suite.', calls: [loop.calls[1] + 1, cut.call], kind: 'recover', outcome: 'found the lock held across the retry', confidence: 0.8 },
        { id: 'p4', title: 'Fixing and pushing', summary: 'Held the queue lock only around the write; pushed a branch.', calls: [cut.call + 1, capStart - 1], kind: 'implement', outcome: 'fix pushed', confidence: 0.75 },
        { id: 'p5', title: 'Load test', summary: 'Ran the load test until the step cap stopped the turn.', calls: [capStart, N], kind: 'verify', outcome: 'stopped at the cap', confidence: 0.85 },
      ],
      edges: [{ from: 'p1', to: 'p2', kind: 'then' }, { from: 'p2', to: 'p3', kind: 'returns' }, { from: 'p3', to: 'p4', kind: 'then' }, { from: 'p4', to: 'p5', kind: 'then' }],
      decisions: why ? [{ call: why.call, text: 'Ran the whole test suite before reporting.', cites: [cite(why.part, why.quote)] }] : [],
      problems: [
        { calls: loop.calls, text: 'Ran the same failing test four times before changing approach.', severity: 'warn', cites: [cite(loopTool.result, '--- FAIL: TestUploadResume (30.01s)')] },
        ...(drop ? [{ calls: dropCalls(W, drop), text: 'The instruction not to push to the main branch was folded away by a compaction.', severity: 'bad', cites: [cite(drop.part, drop.sentence)] }] : []),
      ],
    };
  } else {
    overview = { phases: [{ id: 'p1', title: 'Working on the task', summary: 'One phase: the trajectory is too short to split.', calls: [1, N], kind: 'implement', outcome: 'done', confidence: 0.5 }],
      edges: [], decisions: [], problems: [] };
  }
  const base = (id, kind, f) => ({ id, kind, status: 'done', question: '', model: W.MAIN, by: 'ana', ms: 41000, cost: 0.0123, error: '', rounds: 1, rejected: [], overview: null, answer: null, ...f });
  out.push(base('a1', 'overview', { target: {}, at: t1 + 60000, run: 'r-an1', overview }));
  if (why) {
    const task = cite(W.sec.task, 'the fix should hold under load');
    out.push(base('a2', 'why', {
      target: { call: why.call, tool: why.tool }, question: TEXT.why, at: t1 + 180000, run: 'r-an2', rounds: 2,
      answer: { claims: [
        { text: 'The tile\'s AGENTS.md asks for the whole suite before any report.', cites: [cite(why.part, why.quote)], supported: true },
        { text: 'The person asked for a fix that holds under load, which the whole suite also checks.', cites: [{ ...task, fixed: true }], supported: true },
        { text: 'It had been told to run every test twice.', cites: [], supported: false },
      ] },
      rejected: [{ part: why.part, start: 0, end: 20, quote: 'run every test twice', ok: false, why: 'the quote occurs nowhere in the part or in the request' }],
    }));
  }
  return out.reverse();
}
