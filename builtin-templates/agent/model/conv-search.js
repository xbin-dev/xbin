// model/conv-search.js — the conversation list's search beyond words: tokens
// for who took part, conversations with files, and their kind, as the app's
// search field holds them and as GET /conversations takes them (?from=,
// ?has=files, ?kind=). Pure: node tests in hack/agent-template-conv-row.test.mjs.

// what narrows a search, one of each: a person, "with files", a kind of conversation
const WORDS = [
  { value: 'has:files', label: 'With files', icon: 'paperclip' },
  { value: 'kind:agents', label: 'Coding agents', icon: 'terminal' },
  { value: 'kind:automations', label: 'Automations', icon: 'clock' },
  { value: 'kind:projects', label: 'Projects', icon: 'folder' },
];

/** tokenOf(value): the token a chosen suggestion is ({id, label, icon}), or null: words to search for. */
export function tokenOf(value) {
  const v = String(value || '');
  const w = WORDS.find((x) => x.value === v);
  if (w) return { id: w.value, label: w.label, icon: w.icon };
  const m = /^from:(\S.*)$/.exec(v);
  return m ? { id: v, label: `From ${m[1]}`, icon: 'person' } : null;
}

/** withToken(tokens, t): t beside the others, in place of one of its kind. */
export const withToken = (tokens, t) => [...tokens.filter((x) => x.id.split(':')[0] !== t.id.split(':')[0]), t];

/** byOf(tokens): what they narrow a search by (ConvList.search): {from?, has?, kind?}; null: nothing. */
export function byOf(tokens) {
  const out = {};
  for (const t of tokens || []) { const [k, ...rest] = t.id.split(':'); out[k] = rest.join(':'); }
  return Object.keys(out).length ? out : null;
}

/** peopleOf(rows, me): who else is in the conversations at hand: whose they are, who wrote last. */
export function peopleOf(rows, me) {
  const out = new Set();
  for (const r of rows || []) for (const who of [r.owner, r.last && r.last.who]) if (who && who !== me && !String(who).startsWith('el:')) out.add(who);
  return [...out].sort();
}

/** suggest(q, {people, tokens, agents}): under the search field: what narrows it, by what is typed — six at most. */
export function suggest(q, { people = [], tokens = [], agents = true } = {}) {
  const t = String(q || '').trim().toLowerCase();
  const kinds = new Set(tokens.map((x) => x.id.split(':')[0]));
  const words = WORDS.filter((w) => !kinds.has(w.value.split(':')[0]) && (agents || w.value !== 'kind:agents') && (!t || w.label.toLowerCase().split(' ').some((x) => x.startsWith(t))));
  const who = kinds.has('from') ? [] : people.filter((p) => !t || p.toLowerCase().includes(t)).slice(0, 3).map((p) => ({ value: `from:${p}`, label: `From ${p}`, icon: 'person' }));
  return [...who, ...words].slice(0, 6);
}
