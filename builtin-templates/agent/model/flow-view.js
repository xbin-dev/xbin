// model/flow-view.js — a workflow's view (model/flows.js) as a phone reads
// it, for native/flow.js: the phases as a line of time, in each who is at
// work and on what, what failed and why, how many are done (a number, not
// sixty rows), how long it took; and the whole against its limits. The
// counting is xbind's (K: flowKit(), /vendor/chat/workflow-model.js). Pure:
// hack/agent-template-flow-view.test.mjs.
//
//   flowView(K, v, now) → {state, tone, live, done, total, failed, waiting, running, tokens, limit, phases, needs}
//     phase: {key, title, detail, state, count, share, took, since, work, failed, done, queued, all}
//     an agent: {key, a, s, label, line, took, tokens, tone, live}
const TONE = { running: '', done: 'ok', failed: 'danger', canceled: 'muted' };

function agentRow(K, v, a, key, now, phase) {
  const s = K.agentState(a, v), live = s === 'running' || s === 'waiting', t = s === 'queued' ? null : K.spent(a, now), answer = K.answerOf(a);
  const line = s === 'waiting' ? `Waits for you${a.last ? `: ${a.last}` : ''}` : live ? a.last || '' : s === 'failed' ? (answer ? K.gistOf(K.jsonOf(answer) ?? answer) : a.last || 'No answer')
    : s === 'reused' ? 'Taken from the workflow before' : s === 'queued' ? '' : answer ? K.gistOf(K.jsonOf(answer) ?? answer) : '';
  return { key, a, s, phase, label: a.label || 'Agent', line, took: t == null || (!live && !a.ended) ? '' : K.clock(t), tokens: a.tokens || 0,
    tone: s === 'failed' ? 'danger' : s === 'done' || s === 'reused' ? 'ok' : s === 'waiting' ? 'warn' : '', live: s === 'waiting' ? 'needs' : live ? 'agent' : '' };
}

/** agentsOf(K, v, now): every agent as a row, by phase, in order. */
export const agentsOf = (K, v, now) => (v.phases || []).flatMap((p, n) => (p.agents || []).map((a, i) => agentRow(K, v, a, K.agentKey(a, n, i), now, p.title || '')));

export function flowView(K, v, now = Date.now() / 1000) {
  const t = K.totalsOf(v), state = K.stateOf(v), live = state === 'running', limit = v.budget || 0;
  const phases = K.phasesOf(v).map((p) => {
    const all = p.agents.map((a, i) => agentRow(K, v, a, K.agentKey(a, p.i, i), now, p.title)), of = (...s) => all.filter((r) => s.includes(r.s));
    const c = p.counts, over = c.done + c.reused + c.failed + c.canceled, took = p.started ? K.clock(Math.max(0, (p.ended || (p.state === 'running' ? now : p.started)) - p.started)) : '';
    return { key: `p${p.i}`, title: p.title, detail: p.detail, state: p.state, count: p.state === 'none' ? K.phaseWords(p, v).text : `${c.done + c.reused} of ${c.total}`, share: c.total ? over / c.total : 0, took: p.state === 'none' ? '' : took,
      since: p.started, work: [...of('waiting'), ...of('running')], failed: of('failed'), done: of('done', 'reused'), queued: c.queued, stopped: c.canceled, all };
  });
  const spent = Number(v.tokens) || 0, warn = v.warn || 0;
  return { state, tone: TONE[state], live, done: t.done, total: t.total, failed: t.failed, waiting: t.waiting, running: t.running, tokens: spent,
    // against what: the limit it stops at, else the figure it is called large at once it is past half of it
    limit: limit ? { max: limit, words: `${K.tokenWords(spent) || '0'} of ${K.tokenWords(limit)}`, warn, tone: spent >= limit * 0.9 ? 'danger' : spent >= (warn || limit * 0.8) ? 'warn' : '' }
      : warn && spent > warn / 2 ? { max: warn, words: K.tokenWords(spent), warn: 0, tone: spent >= warn ? 'warn' : '' } : null,
    took: K.spent(v, now) == null ? '' : K.clock(K.spent(v, now)), phases, needs: phases.flatMap((p) => p.work.filter((r) => r.s === 'waiting')) };
}
