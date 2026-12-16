/**
 * trace/detect/tool-error-repeat.js — the same tool error again and again
 * (the study's finding 14): T.errorRepeat failed calls of one tool whose
 * error reads the same (its first T.errorChars characters, digits, hex ids
 * and spacing folded), or the same error of the run's own (an `error`
 * event) that often. The agent is not learning from it. Over an event log
 * the failures are as xbind saw them; the rule is the same.
 */
import { T } from './thresholds.js';
import { clip } from './text.js';
import { callOf, span, groupBy } from './util.js';

/** An error's text, folded for comparing. */
export function errorKey(text, chars = T.errorChars) {
  return String(text || '').slice(0, chars * 2).toLowerCase()
    .replace(/\b[0-9a-f]{6,}\b/g, '#').replace(/\d+(?:\.\d+)?/g, '#').replace(/\s+/g, ' ').trim().slice(0, chars);
}

export const toolErrorRepeat = {
  id: 'tool-error-repeat',
  title: 'The same tool error again and again',
  severity: 'warn',
  needs: ['steps', 'parts'],
  async run(m, emit, t = T) {
    const failed = m.tools.filter((s) => s.status === 'failed');
    for (const [name, list] of groupBy(failed, (s) => s.name)) {
      if (list.length < t.errorRepeat) continue;
      const keyed = [];
      for (const s of list) keyed.push([s, s.result ? errorKey((await m.text(s.result)) ?? s.result, t.errorChars) : '']);
      for (const [key, group] of groupBy(keyed, ([, k]) => k || null)) {
        if (group.length < t.errorRepeat) continue;
        const ss = group.map(([s]) => s);
        emit({
          key: ss[0].id, severity: group.length >= 2 * t.errorRepeat ? 'bad' : 'warn',
          title: `${name} failed ${ss.length} times with the same error`,
          text: `${name} failed ${ss.length} times with the same error ("${clip(key, 140)}"): the agent kept calling it the same way.`,
          refs: [...ss.map((s) => `tool:${s.id}`), `part:${ss[0].result}`],
          calls: span(callOf(m, ss[0]), callOf(m, ss.at(-1))), data: { tool: name, count: ss.length, error: clip(key, 240), tools: ss.map((s) => s.id) },
        });
      }
    }
    for (const [key, list] of groupBy(m.of('error'), (s) => errorKey(s.text, t.errorChars) || null)) {
      if (list.length < t.errorRepeat) continue;
      emit({
        key: `error-${list[0].seq}`, severity: list.length >= 2 * t.errorRepeat ? 'bad' : 'warn',
        title: `The same error ${list.length} times`,
        text: `The run hit the same error ${list.length} times ("${clip(list[0].text, 140)}").`,
        refs: [...list.map((s) => `step:${s.seq}`), ...list.filter((s) => s.call > 0).map((s) => `call:${s.call}`)],
        calls: span(callOf(m, list[0]), callOf(m, list.at(-1))), data: { count: list.length, error: clip(key, 240) },
      });
    }
  },
};
