/**
 * assist/stream.js — the LLM connector's Chat Completions answer, read
 * (D287): `POST /api/xbin/llm/v1/chat/completions` with `stream: true`
 * answers server-sent events, each `data:` line one chunk of OpenAI's wire
 * (/docs/protocol/llm.md). This module turns the bytes into what an
 * assistant needs — text deltas, the model's reasoning, tool calls assembled
 * from their pieces, `finish_reason`, the usage the connector makes the last
 * chunk carry — and every way an answer fails into one error type.
 *
 *   SSEParser       bytes-as-text in, events out: lines split anywhere (a
 *                   chunk may end mid-line, mid-CRLF), comment lines
 *                   (keep-alives) skipped, multi-line data joined
 *   ChatAnswer      chunks in, the answer so far out (apply → the deltas)
 *   readChat(res)   a fetch Response read to its end: the answer, or an
 *                   LLMError — the connector's or an upstream's error
 *                   (before or during the stream), a connection that
 *                   dropped mid-answer, a call that was stopped
 *   errorOf(res)    a refused call (non-2xx) as an LLMError
 *
 * Pure (no DOM, no imports): node's test runner loads it
 * (hack/assist-stream.test.mjs). The words a person reads for an error are
 * connector.js's.
 */

// ---- server-sent events ---------------------------------------------------------------

/**
 * SSEParser: feed(text) → the events completed by that text ({event, data});
 * end() → what was left when the stream closed. Field names and the space
 * after the colon follow the EventSource rules; `id` and `retry` are
 * ignored. Lenient at the end: data without its blank line is still an event.
 */
export class SSEParser {
  constructor() { this.buf = ''; this.data = []; this.event = ''; }

  feed(text) {
    this.buf += text;
    const out = [];
    for (;;) {
      const i = firstBreak(this.buf);
      if (i < 0) break;
      // a lone CR at the very end may be the first half of CRLF: wait for the next read
      if (this.buf[i] === '\r' && i === this.buf.length - 1) break;
      const width = this.buf[i] === '\r' && this.buf[i + 1] === '\n' ? 2 : 1;
      const line = this.buf.slice(0, i);
      this.buf = this.buf.slice(i + width);
      this._line(line, out);
    }
    return out;
  }

  end() {
    const out = [];
    if (this.buf) { this._line(this.buf.replace(/\r$/, ''), out); this.buf = ''; }
    this._dispatch(out);
    return out;
  }

  _line(line, out) {
    if (line === '') { this._dispatch(out); return; }
    if (line[0] === ':') return; // a comment: a keep-alive
    const c = line.indexOf(':');
    const field = c < 0 ? line : line.slice(0, c);
    let value = c < 0 ? '' : line.slice(c + 1);
    if (value[0] === ' ') value = value.slice(1);
    if (field === 'data') this.data.push(value);
    else if (field === 'event') this.event = value;
  }

  _dispatch(out) {
    if (this.data.length) out.push({ event: this.event || 'message', data: this.data.join('\n') });
    this.data = [];
    this.event = '';
  }
}

function firstBreak(s) {
  const n = s.indexOf('\n'), r = s.indexOf('\r');
  return n < 0 ? r : r < 0 ? n : Math.min(n, r);
}

// ---- errors ---------------------------------------------------------------------------

/**
 * LLMError: a call that did not end in an answer. `code` is the connector's
 * (xbin_llm_*), the upstream's own, or one of this module's:
 *   assist_dropped     the stream ended before the answer did
 *   assist_stopped     the caller stopped it (an abort)
 *   assist_bad_answer  the answer could not be read as the wire
 *   assist_http_<n>    a refusal without a code
 * `phase` is 'before' (refused, nothing streamed) or 'during'; `partial` is
 * the answer so far (a ChatAnswer) when something had streamed.
 */
export class LLMError extends Error {
  constructor(code, detail, o = {}) {
    super(detail || code);
    this.name = 'LLMError';
    this.code = String(code || '');
    this.detail = String(detail || '');
    this.status = o.status || 0;
    this.type = o.type || '';
    this.param = o.param || '';
    this.retryAfter = o.retryAfter || 0;
    this.quota = o.quota || null; // a quota refusal's {quota, resets, limit, used}
    this.phase = o.phase || 'before';
    this.partial = o.partial || null;
  }
}

// errorFrom(e, o): an error member ({message, code, type, …} or a string) as an LLMError
function errorFrom(e, o) {
  const obj = e && typeof e === 'object' ? e : null;
  const msg = obj ? String(obj.message || obj.error || JSON.stringify(obj).slice(0, 300)) : String(e ?? '');
  const code = obj && obj.code != null && obj.code !== '' ? String(obj.code) : '';
  const quota = obj && obj.quota ? { quota: String(obj.quota), resets: String(obj.resets || ''), limit: obj.limit ?? null, used: obj.used ?? null } : null;
  return new LLMError(code || (o.status ? `assist_http_${o.status}` : 'assist_upstream'), msg, { ...o, type: obj ? String(obj.type || '') : '', param: obj ? String(obj.param || '') : '', quota });
}

/** errorOf(res): a non-2xx answer as an LLMError — its JSON error member (OpenAI's shape or xbind's), else its text. */
export async function errorOf(res) {
  const text = await res.text().catch(() => '');
  let body = null;
  try { body = text ? JSON.parse(text) : null; } catch { body = null; }
  const o = { status: res.status, retryAfter: Number(res.headers && res.headers.get('retry-after')) || 0, phase: 'before' };
  if (body && body.error != null) return errorFrom(body.error, o);
  return new LLMError(`assist_http_${res.status}`, text.trim().slice(0, 300) || `HTTP ${res.status}`, o);
}

// ---- one answer ---------------------------------------------------------------------------

/**
 * ChatAnswer: one assistant answer, folded from its chunks. apply(chunk)
 * returns the deltas it made:
 *   {type: 'text', delta}
 *   {type: 'thinking', delta}            reasoning (reasoning_content, reasoning)
 *   {type: 'call', index, id, name}      a tool call began (its name is known)
 * and throws an LLMError when the chunk is an error. A whole answer (an
 * upstream that did not stream) goes through apply(body, {whole: true}).
 */
export class ChatAnswer {
  constructor() {
    this.text = '';
    this.reasoning = '';
    this.reasoningField = ''; // the field it came in: what goes back to the same model
    this.calls = []; // [{id, name, args}] by index
    this.finish = '';
    this.usage = null;
    this.model = '';
    this.done = false; // [DONE] was read
    this.chunks = 0;
  }

  apply(chunk, opts = {}) {
    const out = [];
    if (!chunk || typeof chunk !== 'object') return out;
    if (chunk.error != null) throw errorFrom(chunk.error, { phase: 'during', partial: this });
    this.chunks++;
    if (typeof chunk.model === 'string' && chunk.model) this.model = chunk.model;
    if (chunk.usage && typeof chunk.usage === 'object') this.usage = chunk.usage;
    for (const ch of Array.isArray(chunk.choices) ? chunk.choices : []) {
      if (!ch || (ch.index != null && ch.index !== 0)) continue; // one answer (n = 1)
      const d = (opts.whole ? ch.message : ch.delta) || ch.delta || ch.message || {};
      for (const field of ['reasoning_content', 'reasoning']) {
        const r = d[field];
        if (typeof r === 'string' && r) {
          if (!this.reasoningField || field === 'reasoning_content') this.reasoningField = field;
          this.reasoning += r;
          out.push({ type: 'thinking', delta: r });
          break;
        }
      }
      if (typeof d.content === 'string' && d.content) {
        this.text += d.content;
        out.push({ type: 'text', delta: d.content });
      }
      if (Array.isArray(d.tool_calls)) {
        for (const t of d.tool_calls) {
          const ev = this._call(t, !!opts.whole);
          if (ev) out.push(ev);
        }
      }
      if (ch.finish_reason) this.finish = String(ch.finish_reason);
    }
    return out;
  }

  // one tool call's delta: a new call, or more of one (its arguments arrive in pieces)
  _call(t, whole) {
    if (!t || typeof t !== 'object') return null;
    let i = Number.isInteger(t.index) ? t.index : -1;
    if (i < 0) { // no index: a whole call each (a whole answer), or more of the last one unless another id begins
      const last = this.calls[this.calls.length - 1];
      i = whole || !last || (t.id && last.id && t.id !== last.id) ? this.calls.length : this.calls.length - 1;
    }
    const isNew = !this.calls[i];
    const c = this.calls[i] || (this.calls[i] = { id: '', name: '', args: '' });
    if (t.id) c.id = String(t.id);
    const f = t.function || {};
    const named = !c.name;
    if (typeof f.name === 'string' && f.name) c.name = !c.name || f.name.startsWith(c.name) ? f.name : c.name + f.name;
    if (typeof f.arguments === 'string') c.args += f.arguments;
    else if (f.arguments && typeof f.arguments === 'object') c.args = JSON.stringify(f.arguments);
    return (isNew || named) && c.name ? { type: 'call', index: i, id: c.id, name: c.name } : null;
  }

  /** toolCalls: the calls in order, holes left out (an index the stream skipped). */
  get toolCalls() { return this.calls.filter(Boolean); }
}

// ---- reading a response ---------------------------------------------------------------

const aborted = (signal) => !!(signal && signal.aborted);

/**
 * readChat(res, {signal, onEvent}): the answer of a 2xx response, read to its
 * end, each delta handed to onEvent as it arrives. A JSON body (an upstream
 * that answered whole) is read as one answer. Throws an LLMError: the
 * stream's own error chunk, a stop (signal), a connection that broke or an
 * answer that ended before its finish_reason (assist_dropped).
 */
export async function readChat(res, opts = {}) {
  const { signal = null, onEvent = () => {} } = opts;
  const ans = new ChatAnswer();
  const ctype = String((res.headers && res.headers.get('content-type')) || '').toLowerCase();
  if (!ctype.includes('text/event-stream')) {
    let body;
    try { body = JSON.parse(await res.text()); } catch (e) {
      if (aborted(signal)) throw new LLMError('assist_stopped', 'stopped', { phase: 'during', partial: ans });
      throw new LLMError('assist_bad_answer', 'the answer is neither a stream nor JSON', { status: res.status });
    }
    for (const ev of ans.apply(body, { whole: true })) onEvent(ev);
    ans.done = true;
    if (!ans.finish) ans.finish = ans.toolCalls.length ? 'tool_calls' : 'stop';
    return ans;
  }
  if (!res.body || typeof res.body.getReader !== 'function') throw new LLMError('assist_bad_answer', 'the stream cannot be read here');
  const reader = res.body.getReader();
  const dec = new TextDecoder('utf-8');
  const sse = new SSEParser();
  const cancel = () => { reader.cancel().catch(() => {}); };
  if (signal) signal.addEventListener('abort', cancel, { once: true });
  const stopped = () => new LLMError('assist_stopped', 'stopped', { phase: 'during', partial: ans });
  const take = (events) => {
    for (const ev of events) {
      const data = ev.data.trim();
      if (data === '[DONE]') { ans.done = true; continue; }
      if (!data) continue;
      let obj;
      try { obj = JSON.parse(data); } catch { continue; } // not the wire (a proxy's ping): skipped
      if (ev.event === 'error' && obj && obj.error == null) obj = { error: obj };
      for (const d of ans.apply(obj)) onEvent(d);
    }
  };
  try {
    for (;;) {
      if (aborted(signal)) throw stopped();
      let r;
      try {
        r = await reader.read();
      } catch (e) {
        if (aborted(signal)) throw stopped();
        throw new LLMError('assist_dropped', `the answer broke off (${(e && e.message) || e})`, { phase: 'during', partial: ans });
      }
      if (aborted(signal)) throw stopped();
      if (r.done) { take([...sse.feed(dec.decode()), ...sse.end()]); break; }
      take(sse.feed(dec.decode(r.value, { stream: true })));
      if (ans.done) { cancel(); break; } // [DONE]: nothing follows
    }
  } finally {
    if (signal) signal.removeEventListener('abort', cancel);
  }
  if (!ans.finish && !ans.done) throw new LLMError('assist_dropped', 'the answer ended before it was complete', { phase: 'during', partial: ans });
  if (!ans.finish) ans.finish = ans.toolCalls.length ? 'tool_calls' : 'stop';
  return ans;
}
