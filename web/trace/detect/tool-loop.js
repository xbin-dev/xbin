/**
 * trace/detect/tool-loop.js — a tool loop (the study's finding 1).
 *
 * Three shapes, each a repetition that told the agent nothing new:
 *   - the same tool with the same arguments and the same result
 *     T.loopRepeat times within T.loopWindow calls (a command run again
 *     and again with the same answer; with another answer it is progress);
 *   - an A-B-A-B alternation of two such calls (edit, test, the same edit,
 *     the same test);
 *   - the same result of one tool, with other arguments, T.loopRepeat
 *     times within the window — only for results of T.loopMinResultBytes
 *     or more (a short "ok" repeats naturally).
 *
 * "The same result" is the same part — except where a source keeps a tool
 * result as the whole message it was sent in (a connector capture: the
 * message names its call, so no two are alike): there the results of the
 * calls in question are compared by their text with the call's id taken
 * out, and the third shape is not judged (it would need every result
 * read). Over an event log "within N calls" is within N tool calls, and
 * the finding names no call.
 */
import { T } from './thresholds.js';
import { clip } from './text.js';
import { sha256Hex } from '../model/sha256.js';
import { toolsByRun, positions, groupBy, span } from './util.js';

/** Indexes into `pos` of k occurrences falling within `window` consecutive calls, merged into clusters. */
function clusters(pos, k, window) {
  const mark = new Array(pos.length).fill(false);
  for (let j = k - 1; j < pos.length; j++) if (pos[j] - pos[j - k + 1] < window) for (let i = j - k + 1; i <= j; i++) mark[i] = true;
  const out = [];
  let cur = null;
  for (let i = 0; i < pos.length; i++) {
    if (!mark[i]) { cur = null; continue; }
    if (cur && pos[i] - pos[cur.at(-1)] < window) cur.push(i); else out.push((cur = [i]));
  }
  return out.filter((c) => c.length >= k);
}

/** A whole tool message's text without the ids that make each one unique. */
const IDS = /"(?:tool_call_id|call_id|id)"\s*:\s*"[^"]*",?/g;

export const toolLoop = {
  id: 'tool-loop',
  title: 'A tool loop',
  severity: 'warn',
  needs: ['steps', 'parts'],
  async run(m, emit, t = T) {
    for (const [, list] of toolsByRun(m)) {
      const done = list.filter((s) => s.result);
      if (done.length < t.loopRepeat) continue;
      const { pos, byCall } = positions(done);
      const args = done.map((s) => `${s.name}\u0000${s.argsHash}`);
      // the calls worth a result key: those whose arguments repeat closely, or alternate
      const cand = new Set();
      for (const [, idx] of groupBy(done.map((_, i) => i), (i) => args[i])) {
        for (const c of clusters(idx.map((i) => pos[i]), t.loopRepeat, t.loopWindow)) for (const j of c) cand.add(idx[j]);
      }
      for (let i = 0; i + 3 < done.length; i++) {
        if (args[i] !== args[i + 1] && args[i] === args[i + 2] && args[i + 1] === args[i + 3]) for (let k = i; k < i + 4; k++) cand.add(k);
      }
      const key = done.map((s) => s.result);
      if (cand.size) {
        const hs = [...cand].map((i) => done[i].result);
        const meta = await m.parts(hs);
        const wrapped = hs.filter((h) => meta.get(h)?.enc === 'json' && /^msg\.(?:tool|stub)$|^harness\.item$|^unknown$/.test(meta.get(h).kind));
        if (wrapped.length) {
          const heads = await m.heads(wrapped);
          const k = new Map(wrapped.map((h) => {
            const head = String(heads.get(h) || ''), bare = head.replace(IDS, '');
            return [h, `c:${sha256Hex(bare)}:${meta.get(h).units - (head.length - bare.length)}`];
          }));
          for (const i of cand) if (k.has(done[i].result)) key[i] = k.get(done[i].result);
        }
      }
      const sig = done.map((s, i) => `${args[i]}\u0000${key[i]}`);
      const used = new Set();
      const say = (idx, rule, words) => {
        const ts = idx.map((i) => done[i]);
        for (const i of idx) used.add(i);
        const a = pos[idx[0]], b = pos[idx.at(-1)];
        const first = ts[0], n = ts.length;
        const where = byCall ? `in calls ${a} to ${b}` : `in ${b - a + 1} tool calls`;
        const sev = rule === 'result' ? (n >= t.loopWarn ? 'warn' : 'info') : n >= t.loopBad ? 'bad' : 'warn';
        emit({
          key: `${rule}-${first.id}`, severity: sev, ...words(first, n, where),
          refs: [...ts.map((s) => `tool:${s.id}`), `part:${first.result}`],
          calls: byCall ? span(a, b) : null,
          data: { rule, count: n, tool: first.name, argsHash: first.argsHash, result: first.result, tools: ts.map((s) => s.id), calls: byCall ? [a, b] : null },
        });
      };
      // the same call, the same answer
      for (const [, idx] of groupBy([...cand].sort((x, y) => x - y), (i) => sig[i])) {
        for (const c of clusters(idx.map((i) => pos[i]), t.loopRepeat, t.loopWindow)) {
          say(c.map((j) => idx[j]), 'same', (s, n, where) => ({
            title: `${s.name} ran ${n} times with the same arguments and the same result`,
            text: `${s.name} ${clip(s.argsPreview, 100)} ran ${n} times ${where}, and each time the answer was the same: nothing new came of the repeats.`,
          }));
        }
      }
      // A-B-A-B: two calls taking turns, each with the same answer
      for (let i = 0; i + 3 < done.length; i++) {
        if (sig[i] === sig[i + 1] || sig[i] !== sig[i + 2] || sig[i + 1] !== sig[i + 3] || used.has(i)) continue;
        let j = i + 3;
        while (j + 1 < done.length && sig[j + 1] === sig[j - 1]) j++;
        const idx = Array.from({ length: j - i + 1 }, (_, k) => i + k);
        if (idx.some((k) => used.has(k))) continue;
        const other = done[i + 1];
        say(idx, 'alternate', (s, n, where) => ({
          title: `${s.name} and ${other.name} took turns ${n} times with the same results`,
          text: `${s.name} ${clip(s.argsPreview, 60)} and ${other.name} ${clip(other.argsPreview, 60)} alternated ${n} times ${where}, each with the same answer as before.`,
        }));
        i = j;
      }
      // the same answer to other arguments
      const byResult = groupBy(done.map((_, i) => i).filter((i) => !used.has(i)), (i) => `${done[i].name}\u0000${done[i].result}`);
      const same = [...byResult.values()].filter((g) => g.length >= t.loopRepeat && new Set(g.map((i) => done[i].argsHash)).size > 1);
      if (!same.length) continue;
      const meta = await m.parts(same.map((g) => done[g[0]].result));
      for (const g of same) {
        const p = meta.get(done[g[0]].result);
        if (!p || p.bytes < t.loopMinResultBytes) continue;
        for (const c of clusters(g.map((i) => pos[i]), t.loopRepeat, t.loopWindow)) {
          say(c.map((j) => g[j]), 'result', (s, n, where) => ({
            title: `${s.name} gave the same ${p.bytes}-byte answer ${n} times`,
            text: `${s.name} answered the same ${p.bytes} bytes ${n} times ${where}, to different arguments: the agent kept seeing the same output.`,
          }));
        }
      }
    }
  },
};
