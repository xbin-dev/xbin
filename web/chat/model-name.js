/**
 * chat/model-name.js — a model's name as a control says it
 * (/vendor/chat/model-name.js, revision 14; D414). Pure.
 */

// a trailing build or date: -1214, -20260512, -2026-05-12, @20260512
const BUILD = /(?:[-@](?:\d{4}|\d{6}|\d{8})|-\d{4}-\d{2}-\d{2})$/;
const last = (ref) => { const s = String(ref ?? '').replace(/\/+$/, ''); return s.slice(s.lastIndexOf('/') + 1); };

/**
 * modelName(ref, among): "default/deepseek/deepseek-v4.1-flash-1214" →
 * "deepseek-v4.1-flash": the last part of the path without its build. Where
 * another of `among` (the references offered beside it) would read the
 * same, as much is kept as tells them apart: the build, then the path.
 * '' for none. The whole reference belongs in the control's tip.
 */
export function modelName(ref, among = []) {
  const s = String(ref ?? '');
  if (!s) return '';
  const tail = last(s) || s;
  const cut = tail.replace(BUILD, '') || tail;
  const others = [...new Set(among || [])].map(String).filter((x) => x && x !== s);
  if (!others.some((x) => (last(x).replace(BUILD, '') || last(x)) === cut)) return cut;
  return others.some((x) => last(x) === tail) ? s : tail;
}
