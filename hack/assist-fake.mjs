// hack/assist-fake.mjs — fakes the editor assistant's tests share
// (hack/assist-*.test.mjs; D287): a host that behaves as the editor's
// buffers do, a scripted model behind the loop's `chat`, and a
// sessionStorage with a quota. Not a test file itself.
import { ChatAnswer, LLMError } from '../web/assist/stream.js';

// a host as the editor's buffers behave: proposals pend until decided; read({proposed}) applies the pending one.
// opts: lagging (read never shows a pending proposal), binary: [paths], refuse (propose throws), active
export function fakeHost(files, opts = {}) {
  const pending = new Map(); // path → {text, resolve}
  const host = {
    proposals: [],
    list: async () => Object.keys(files).map((p) => ({ path: p, size: files[p] == null ? 0 : files[p].length })),
    read: async (p, o = {}) => {
      if (o.proposed && pending.has(p) && !opts.lagging) return { content: pending.get(p).text, rev: 'r' };
      if (opts.binary && opts.binary.includes(p)) return { binary: true, size: 2048 };
      if (!(p in files)) return { absent: true };
      return { content: files[p], rev: 'r' };
    },
    propose: (p, text, o) => {
      if (opts.refuse) throw new Error('this file is read-only for you');
      host.proposals.push({ path: p, text, label: o && o.label });
      return new Promise((resolve) => pending.set(p, { text, resolve }));
    },
    // the person's decision: 'all' writes the proposal, 'none' drops it
    decide(p, accepted) {
      const x = pending.get(p);
      if (!x) return;
      pending.delete(p);
      if (accepted === 'all') files[p] = x.text;
      x.resolve({ accepted });
    },
    active: () => (typeof opts.active === 'function' ? opts.active() : opts.active || null),
  };
  return host;
}

const chunk = (d, fin = null, extra = {}) => ({ choices: [{ index: 0, delta: d, finish_reason: fin }], ...extra });

/**
 * answer({text, calls, reasoning, field, finish, usage}) → the chunks a
 * streamed answer is: text in two pieces, each call's arguments in two.
 * calls: [[name, args (object or JSON text), id?]].
 */
export function chunksOf({ text = '', calls = [], reasoning = '', field = 'reasoning_content', finish = null, usage = { prompt_tokens: 100, completion_tokens: 20, total_tokens: 120 } } = {}) {
  const out = [];
  if (reasoning) out.push(chunk({ [field]: reasoning }));
  if (text) { const h = Math.ceil(text.length / 2); out.push(chunk({ content: text.slice(0, h) }), chunk({ content: text.slice(h) })); }
  calls.forEach(([name, args, id], i) => {
    const a = typeof args === 'string' ? args : JSON.stringify(args ?? {});
    const h = Math.floor(a.length / 2);
    out.push(chunk({ tool_calls: [{ index: i, ...(id === null ? {} : { id: id || `call_${name}_${i}` }), type: 'function', function: { name, arguments: a.slice(0, h) } }] }));
    out.push(chunk({ tool_calls: [{ index: i, function: { arguments: a.slice(h) } }] }));
  });
  out.push(chunk({}, finish || (calls.length ? 'tool_calls' : 'stop')));
  if (usage) out.push({ choices: [], usage });
  return out;
}

/**
 * scriptedChat(script): the loop's `chat` over a script — an array (or a
 * function of the request's number and body) of answers: an object for
 * chunksOf, an LLMError to throw, or 'hang' (waits for the stop). Records
 * every request's body in .bodies.
 */
export function scriptedChat(script) {
  const bodies = [];
  const chat = async (body, { signal, onEvent = () => {} } = {}) => {
    const n = bodies.length;
    bodies.push(JSON.parse(JSON.stringify(body)));
    const step = typeof script === 'function' ? script(n, body) : script[Math.min(n, script.length - 1)];
    if (step instanceof Error) throw step;
    if (step === 'hang') {
      await new Promise((resolve) => { if (signal.aborted) resolve(); else signal.addEventListener('abort', resolve, { once: true }); });
      throw new LLMError('assist_stopped', 'stopped', { phase: 'during' });
    }
    const ans = new ChatAnswer();
    for (const c of chunksOf(step)) {
      if (signal && signal.aborted) throw new LLMError('assist_stopped', 'stopped', { phase: 'during', partial: ans });
      for (const e of ans.apply(c)) onEvent(e);
    }
    ans.done = true;
    return ans;
  };
  chat.bodies = bodies;
  return chat;
}

/** memStorage(quota): a Storage whose items together hold at most `quota` characters (setItem throws past it, as a browser does). */
export function memStorage(quota = Infinity) {
  const m = new Map();
  const used = () => [...m].reduce((n, [k, v]) => n + k.length + v.length, 0);
  return {
    get length() { return m.size; },
    key: (i) => [...m.keys()][i] ?? null,
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem(k, v) {
      const before = m.get(k);
      m.set(k, String(v));
      if (used() > quota) { if (before == null) m.delete(k); else m.set(k, before); const e = new Error('quota'); e.name = 'QuotaExceededError'; throw e; }
    },
    removeItem: (k) => { m.delete(k); },
    map: m,
  };
}
