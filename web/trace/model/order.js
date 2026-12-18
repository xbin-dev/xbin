/**
 * trace/model/order.js — the order in which a provider reads a request,
 * which is not the order of its JSON body (/vendor/trace/model/order.js,
 * D366; kit revision 4). Pure: no DOM.
 *
 * A recipe is the body as sent: its entries in the bytes' order. A
 * provider does not cache those bytes: it parses the body and renders one
 * prompt from it with its own template, and its prompt cache holds a prefix
 * of that prompt. Where a part sits in it is decided by what the part is,
 * not by where the JSON put it: the system prompt first, then the tool
 * definitions, then the conversation — whatever the JSON's order. Our
 * engine's chat request carries `tools` after `messages`
 * (builtin-templates/agent/_backend/llm_chat.go); synth's carries them
 * before. Walking the body's order cut "what could have been cached" short
 * at the first changed message although the provider had read the tools,
 * and everything before them, from its cache.
 *
 * Per wire (`call.wire`):
 *   chat       the system message, then the tool definitions, then the
 *              conversation. KNOWN for DeepSeek over the chat wire through
 *              the workspace's connector — observed 2026-12-18 on a real
 *              workspace-agent conversation (the real-model run's s37): with
 *              the tools after the messages in the body, a call read 21,184
 *              of 22,663 tokens from the cache (the tools were read before
 *              the conversation), and a call whose system prompt changed at
 *              its coordination section, 4.8k tokens in, read 4,608 (the
 *              tools come after the system prompt). ASSUMED for the other
 *              providers of the wire: OpenAI's rendering agrees (the system
 *              text, then the functions, then the messages); a provider that
 *              renders the tools before the system prompt (Anthropic's)
 *              differs only when the system prompt changes, and the
 *              provider's own count bounds every verdict there
 *              (model/cache.js).
 *   responses  the instructions, then the tools, then the input items.
 *              ASSUMED (OpenAI renders the instructions and the tools before
 *              the input); not yet observed in a capture.
 *   other      as chat. ASSUMED.
 *
 * The JSON around the parts is not what a provider renders: a literal
 * entry goes with the part after it (the last ones with the part before
 * them) and is never itself a change of the prompt — a closing bracket that
 * moved because the tools moved is not a new prompt.
 */
import { utf8Len } from './sha256.js';

/** The regions of a provider's prompt, in its order. */
export const REGIONS = Object.freeze(['system', 'tools', 'conversation']);

/** What is known and what is assumed of each wire's order (the protocol page and the inspector say it). */
export const ORDER_RULES = Object.freeze({
  chat: { order: REGIONS, known: 'observed on DeepSeek over the chat wire (2026-12-18, a real conversation)', assumed: 'for the other providers of the wire' },
  responses: { order: REGIONS, known: '', assumed: 'not yet observed in a capture' },
});

/** The region of a part kind: 0 the system prompt, 1 the tool definitions, 2 the conversation. */
export function regionOf(kind) {
  const k = String(kind || '');
  if (k === 'tool.def' || k === 'harness.tools') return 1;
  if (k.startsWith('sys.') || k === 'instr.file' || k === 'mcp.instr' || k === 'harness.system') return 0;
  return 2;
}

/**
 * A recipe's entries in the order its provider reads them: body indexes,
 * system first, then tools, then the conversation, each region in the
 * body's order. A literal goes with the next part (trailing ones with the
 * last part; a recipe of literals only keeps its order).
 * @param {object[]} recipe
 * @returns {Int32Array}
 */
export function promptOrder(recipe) {
  const n = recipe.length;
  const reg = new Uint8Array(n);
  let next = -1;
  for (let i = n - 1; i >= 0; i--) {
    const e = recipe[i];
    if (!('lit' in e)) next = regionOf(e.kind);
    reg[i] = next;
  }
  let last = 0;
  for (let i = 0; i < n; i++) { if (reg[i] === 255) reg[i] = last; else last = reg[i]; } // trailing literals: the last part's region
  const out = new Int32Array(n);
  let k = 0;
  for (let r = 0; r < REGIONS.length; r++) for (let i = 0; i < n; i++) if (reg[i] === r) out[k++] = i;
  return out;
}

/**
 * Tokens in the provider's order, cumulative, scaled to the provider's
 * count as attribution.js scales them (the literals' tokens by their
 * bytes): out[p] the tokens of the entries before position p of `order`.
 * Estimated.
 */
export function promptCum(call, order) {
  const r = call?.request || {};
  const recipe = r.recipe || [];
  const total = call?.usage?.in ?? 0;
  let partTok = 0, litBytes = 0;
  for (const e of recipe) { if ('lit' in e) litBytes += utf8Len(e.lit); else partTok += e.tokens || 0; }
  const lit = r.litTokens || 0;
  const est = partTok + lit;
  const scale = total > 0 && est > 0 ? total / est : 1;
  const perByte = litBytes > 0 ? (lit * scale) / litBytes : 0;
  const out = new Float64Array(order.length + 1);
  for (let p = 0; p < order.length; p++) {
    const e = recipe[order[p]];
    out[p + 1] = out[p] + ('lit' in e ? utf8Len(e.lit) * perByte : (e.tokens || 0) * scale);
  }
  return out;
}

/**
 * The first change of the prompt between two calls, in their provider's
 * order, parts only: {pos, at, a, b, could, order}, or null when both hold
 * the same parts. `pos` is the position in the later call's order where
 * the prompt stops being shared (the literals just before the changed part
 * go with it), `a` and `b` the parts there (undefined past an end),
 * `could` the later call's tokens before it, `order` its promptOrder.
 * `at` is the changed part's own body index (-1 when the later call has
 * none there: its prompt ended). `tail`: the change is in the earlier
 * call's last message (its last two conversation parts: the text and its
 * reminder) — the conversation's own tail, expected to change.
 * @param {object} prev  a whole call
 * @param {object} call  a whole call
 */
export function promptChange(prev, call) {
  const ra = prev.request?.recipe || [], rb = call.request?.recipe || [];
  const oa = promptOrder(ra), ob = promptOrder(rb);
  const pa = [], pb = []; // the positions of the parts in each order
  for (let p = 0; p < oa.length; p++) if (!('lit' in ra[oa[p]])) pa.push(p);
  for (let p = 0; p < ob.length; p++) if (!('lit' in rb[ob[p]])) pb.push(p);
  const cum = promptCum(call, ob);
  const n = Math.max(pa.length, pb.length);
  for (let k = 0; k < n; k++) {
    const a = k < pa.length ? ra[oa[pa[k]]] : undefined, b = k < pb.length ? rb[ob[pb[k]]] : undefined;
    if (a && b && a.h === b.h && (a.s || 0) === (b.s || 0) && a.len === b.len) continue;
    let pos = ob.length;
    if (k < pb.length) {
      pos = pb[k];
      const floor = k > 0 ? pb[k - 1] + 1 : 0;
      while (pos > floor && 'lit' in rb[ob[pos - 1]]) pos--;
    }
    // the conversation's own tail: the change is in the earlier call's last message (its text or its reminder), which is expected to change
    const tail = a !== undefined && regionOf(a.kind) === 2 && k >= pa.length - 2;
    return { pos, at: b ? ob[pb[k]] : -1, a, b, could: cum[pos], order: ob, tail };
  }
  return null;
}
