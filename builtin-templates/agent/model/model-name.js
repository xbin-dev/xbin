// model/model-name.js — a model's short name, as the composer's picker says
// it (D414): "apps/llm-gw|default/deepseek/deepseek-v4.1-flash-1214" is
// deepseek-v4.1-flash. The rule is xbind's (/vendor/chat/model-name.js, chat
// kit revision 14); an instance may run on an older xbind, and then the last
// part of the path is the name. The whole reference goes in the tip. Pure
// but for the one import.
let kit = null;
let asked = null;
/** loadNames(load): ask once for xbind's rule (load: a test's); then paint again. */
export const loadNames = (load = () => import('/vendor/chat/model-name.js')) => (asked ||= load().then((m) => (kit = m.modelName), () => null));

// a reference is provider|id (GET /models)
const split = (ref) => { const s = String(ref || ''), i = s.indexOf('|'); return i < 0 ? ['', s] : [s.slice(0, i), s.slice(i + 1)]; };
const plain = (id) => id.replace(/\/+$/, '').split('/').pop() || id;

/** shortModel(ref, among): ref's short name; as much more of it as tells it from another of among (the references offered beside it): its build, its path, its provider. */
export function shortModel(ref, among = []) {
  const [prov, id] = split(ref);
  const all = [...new Set(among)].map(split);
  const others = all.map((x) => x[1]).filter((x) => x !== id);
  let name = kit ? kit(id, others) : plain(id);
  if (!kit && others.some((x) => plain(x) === name)) name = id;
  return all.some(([p, x]) => x === id && p !== prov) ? `${name} (${prov.replace(/^apps\//, '')})` : name;
}
