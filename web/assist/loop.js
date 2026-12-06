/**
 * assist/loop.js — the editor assistant's loop (D287): the person's message
 * and the editor's context go to the model with the tools; the tool calls it
 * answers run against the host and their results go back; again, until it
 * answers without a call.
 *
 *   const a = new Assistant({tile, host, chat, model, window, onEvent});
 *   await a.send('rename foo to bar', {attached});   // one turn; resolves when it ends
 *   a.stop();                                         // stops the network call; the turn ends
 *
 * chat(body, {signal, onEvent}) is connector.js's (or a test's): one
 * streamed call, resolving to stream.js's ChatAnswer or throwing its
 * LLMError. A host whose canEdit() says false (the person may only read the
 * tile) is offered the reading tools only. Bounds: LOOP_LIMITS.steps model calls a turn; tools.js's calls
 * per answer; prompt.js's context budget (old contexts and tool results are
 * cut before the conversation is). One tool's error is a result the model
 * reads, never the end of the turn; a refused or broken call ends it.
 *
 * Events, each {type, turn, …} — what a view draws (fold.js):
 *   turn {text, attached}                 the person's message
 *   thinking {step, delta}                the model's reasoning, as it streams
 *   text {step, delta}                    its answer, as it streams
 *   call {step, key, name}                a tool call is being written
 *   tool-start {step, key, name, label}   it runs
 *   tool-done {step, key, name, result}   it ran (tools.js's result: label, summary, outcome, diff…)
 *   proposal {step, key, path, seq, add, del, created, decided}
 *                                         a change staged in the editor; decided resolves with the
 *                                         person's {accepted} (or rejects: the editor dropped it)
 *   dropped {step, keys}                  calls being written when the answer broke off
 *   notice {step, text}                   the answer was cut, the step limit, an empty answer
 *   error {step, error, words}            the call failed (connector.js refusal's words)
 *   done {usage, stopped?, limit?, error?}
 * Pure: node's test runner loads it (hack/assist-loop.test.mjs).
 */
import { makeTools, callLabel, TOOL_LIMITS } from './tools.js';
import { editorContext, wireMessages, budgetFor } from './prompt.js';
import { refusal } from './connector.js';

/** proposedWords(paths): the turn's closing line when the model gave none — where its changes wait. */
export function proposedWords(paths) {
  const names = paths.length > 3 ? `${paths.length} files` : paths.join(paths.length === 2 ? ' and ' : ', ');
  return `Proposed changes to ${names}. Accept or reject them in the editor.`;
}

export const LOOP_LIMITS = Object.freeze({
  steps: 20, // model calls in one turn: a read-edit task takes 5 to 12; past 20 it is looping or the task wants splitting
});

const STOPPED_RESULT = 'Not run: the person stopped the assistant.';

export class Assistant {
  constructor({ tile = '', host = null, chat = null, model = '', window = 0, onEvent = () => {}, limits = {} } = {}) {
    this.tile = tile;
    this.host = host;
    this.chat = chat;
    this.model = model;   // the model asked for ('' the workspace's default)
    this.window = window; // its context window in tokens (0 not known)
    this.onEvent = onEvent;
    this.limits = { ...LOOP_LIMITS, ...limits };
    this.history = [];
    this.turns = 0;
    this.seq = 0;
    this.tools = makeTools(host);
    this._ac = null;
  }

  get running() { return !!this._ac; }

  /** stop(): the running turn ends — its network call is cancelled, no further tool runs. */
  stop() { if (this._ac) this._ac.abort(); }

  /** clear(): a new conversation. */
  clear() {
    this.stop();
    this.history = [];
    this.turns = 0;
    this.tools = makeTools(this.host);
  }

  /** setHost(host): another host for the same tile (the window made its buffers again); the conversation stays. */
  setHost(host) {
    if (host === this.host) return;
    this.host = host;
    this.tools = makeTools(host);
  }

  /** snapshot() / restore(s): the conversation as plain data (store.js keeps it). */
  snapshot() { return { model: this.model, turns: this.turns, seq: this.seq, history: this.history }; }
  restore(s) {
    if (!s || !Array.isArray(s.history)) return;
    this.history = s.history.filter((m) => m && (m.role === 'user' || m.role === 'assistant' || m.role === 'tool'));
    this.turns = Number(s.turns) || this.history.filter((m) => m.role === 'user').length;
    this.seq = Number(s.seq) || 0;
    if (typeof s.model === 'string') this.model = s.model;
  }

  /**
   * send(text, {attached}): one turn. Resolves {stopped?, limit?, error?,
   * usage} when it ends; never rejects (an error is an event and the
   * result's `error`).
   */
  async send(text, { attached = [] } = {}) {
    if (this._ac) throw new Error('the assistant is answering: stop it first');
    const ac = new AbortController();
    this._ac = ac;
    const turn = ++this.turns;
    const emit = (e) => { try { this.onEvent({ turn, ...e }); } catch { /* a view's error is not the turn's */ } };
    const usage = { prompt: 0, completion: 0, total: 0, last: null, steps: 0 };
    const end = (how) => { emit({ type: 'done', usage, ...how }); return { usage, ...how }; };
    const proposed = new Set(); // the files this turn proposed changes to
    try {
      emit({ type: 'turn', text, attached });
      // a person who may only read the tile: the edit tools aren't offered, and the context says why
      let readOnly = false;
      try { readOnly = !!this.host && typeof this.host.canEdit === 'function' && (await this.host.canEdit()) === false; } catch { readOnly = false; }
      let ctx = '';
      try { ctx = await editorContext(this.host, { tile: this.tile, attached, readOnly }); } catch { ctx = ''; }
      this.history.push({ role: 'user', text: String(text ?? ''), ctx });
      for (let step = 1; ; step++) {
        if (ac.signal.aborted) return end({ stopped: true });
        if (step > this.limits.steps) {
          emit({ type: 'notice', step, text: `Stopped after ${this.limits.steps} steps. Send “go on” to let it continue.` });
          return end({ limit: true });
        }
        const { messages } = wireMessages(this.history, { budget: budgetFor(this.window), model: this.model });
        const body = { messages, tools: readOnly ? this.tools.readDefs : this.tools.defs };
        if (this.model) body.model = this.model;
        const keys = new Map(); // the answer's call index → the call's key in the view
        const keyOf = (i) => { if (!keys.has(i)) keys.set(i, `c${++this.seq}`); return keys.get(i); };
        let ans;
        try {
          ans = await this.chat(body, {
            signal: ac.signal,
            onEvent: (d) => {
              if (d.type === 'text') emit({ type: 'text', step, delta: d.delta });
              else if (d.type === 'thinking') emit({ type: 'thinking', step, delta: d.delta });
              else if (d.type === 'call') emit({ type: 'call', step, key: keyOf(d.index), name: d.name });
            },
          });
        } catch (err) {
          const partial = err && err.partial;
          if (partial && partial.text) this.history.push({ role: 'assistant', text: partial.text, model: this.model });
          if (keys.size) emit({ type: 'dropped', step, keys: [...keys.values()] });
          if (ac.signal.aborted || (err && err.code === 'assist_stopped')) return end({ stopped: true });
          emit({ type: 'error', step, error: err, words: refusal(err) });
          return end({ error: err });
        }
        usage.steps = step;
        if (ans.usage) {
          usage.last = ans.usage;
          usage.prompt += Number(ans.usage.prompt_tokens) || 0;
          usage.completion += Number(ans.usage.completion_tokens) || 0;
          usage.total += Number(ans.usage.total_tokens) || (Number(ans.usage.prompt_tokens) || 0) + (Number(ans.usage.completion_tokens) || 0);
        }
        // the calls, each with an id unique in the conversation's wire (a provider may leave it out or reuse one)
        const seen = new Set();
        const calls = [];
        ans.calls.forEach((c, i) => {
          if (!c) return;
          let id = c.id && !seen.has(c.id) ? c.id : `call_${turn}_${step}_${i}`;
          seen.add(id);
          calls.push({ key: keyOf(i), id, name: c.name, args: c.args });
        });
        const msg = { role: 'assistant', text: ans.text, model: this.model };
        if (calls.length) msg.calls = calls.map(({ id, name, args }) => ({ id, name, args }));
        if (ans.reasoning && ans.reasoningField) { msg.reasoning = ans.reasoning; msg.field = ans.reasoningField; }
        if (ans.text || calls.length) this.history.push(msg);
        if (ans.finish === 'length') emit({ type: 'notice', step, text: 'The answer reached the model’s length limit and was cut.' });
        if (ans.finish === 'content_filter') emit({ type: 'notice', step, text: 'The provider’s content filter stopped the answer.' });
        if (!calls.length) {
          // a model may end a turn of edits without a word (seen with real ones): the turn says where its changes are
          if (!String(ans.text || '').trim()) emit({ type: 'notice', step, text: proposed.size ? proposedWords([...proposed]) : 'The model answered nothing.' });
          return end({});
        }
        for (let i = 0; i < calls.length; i++) {
          const c = calls[i];
          let result;
          if (ac.signal.aborted) {
            result = { ok: false, content: STOPPED_RESULT, summary: 'Not run', label: callLabel(c.name, c.args), stopped: true };
          } else if (i >= TOOL_LIMITS.calls) {
            result = { ok: false, content: `Error: not run — at most ${TOOL_LIMITS.calls} calls are run from one answer. Make the rest in your next answer.`, summary: 'Not run: too many calls at once', label: callLabel(c.name, c.args) };
          } else {
            emit({ type: 'tool-start', step, key: c.key, name: c.name, label: callLabel(c.name, c.args), args: c.args });
            result = await this.tools.run(c.name, c.args);
          }
          this.history.push({ role: 'tool', id: c.id, name: c.name, content: result.content, summary: result.summary });
          emit({ type: 'tool-done', step, key: c.key, name: c.name, result });
          if (result.proposal) { proposed.add(result.proposal.path); emit({ type: 'proposal', step, key: c.key, ...result.proposal }); }
        }
        if (ac.signal.aborted) return end({ stopped: true });
      }
    } finally {
      if (this._ac === ac) this._ac = null;
    }
  }
}
