/**
 * trace/model/acp-fold.js — a tile agent session's event log folded into
 * the trace's timeline (/vendor/trace/model/acp-fold.js, D354): the steps
 * and parts fromAcpLog serves, every field at the truth it deserves — as
 * xbind saw it over ACP (`acp`), a compaction read from a shrinking context
 * `inferred`, and nothing of the model's requests (no call is known).
 *
 * One event at a time (`apply`), never a rebuild: a live session's events
 * extend what was folded. A message's deltas are coalesced as xbind
 * coalesces them (the same role, message and thread; a prompt's own never
 * joined); a tool call is the chat kit's ToolRecord (/vendor/chat/tools.js:
 * the same merge and id-reuse rules as every other reader), and an id used
 * again is a new call, `<id>~2`, `<id>~3`, … — refs stay unique.
 *
 * The event types and payloads are docs/protocol/agents.md's (sdk/acp's
 * Ev* and internal/term's subagent, notice, queue, files.changed). Pure:
 * no DOM, no clock — "now" for a wait still open is the newest event's time
 * (or `meta.now`).
 */
import { ToolRecords } from '../../chat/tools.js';
import { sha256Hex, utf8Len } from './sha256.js';

/** A context that shrank by this share between two usage reports was compacted (or cleared): a turn's work never shrinks it. */
export const ACP_COMPACT_DROP = 0.4;
/** UTF-16 units of a tool's arguments a step's preview keeps (LIMITS.snippet). */
const PREVIEW = 240;
/** Words a cap writes into what it cut (as detect/thresholds.js CUT_MARKERS, for the event log's own text). */
const CUT = [/\[output cut\b/i, /bytes elided\b[^\n]*truncated/i, /…\s*\[cut —/, /\(cut here:/, /…\[cut at /, /\boutput (?:was )?truncated\b/i, /\b(?:truncated|omitted) \d+ (?:lines|bytes|characters)\b/i];

const TOOL_STATUS = new Set(['pending', 'in_progress', 'completed', 'failed', 'cancelled']);
const DONE = new Set(['completed', 'failed', 'cancelled']);
const SUB_STATUS = { starting: 'running', working: 'running', needs: 'running', idle: 'idle', error: 'error', ended: 'done' };
const tokensOf = (units) => Math.max(1, Math.ceil(units / 4));

/** The text a tool call came to, as the event log has it: its content's text, its output, its diffs, else its raw output. */
function resultText(rec, raw) {
  const out = [rec.text, rec.output].filter((s) => typeof s === 'string' && s !== '');
  if (!out.length && rec.diffs?.length) for (const d of rec.diffs) out.push(`${d.kind || 'modified'} ${d.path || ''}`.trim());
  if (!out.length && raw != null) out.push(typeof raw === 'string' ? raw : JSON.stringify(raw));
  return out.join('\n\n');
}

/** A JSON value's text with its keys in order (a hash of arguments that does not move with key order). */
function stable(v) {
  if (Array.isArray(v)) return `[${v.map(stable).join(',')}]`;
  if (v && typeof v === 'object') return `{${Object.keys(v).sort().map((k) => `${JSON.stringify(k)}:${stable(v[k])}`).join(',')}}`;
  return JSON.stringify(v ?? null);
}

/** The amount of a usage report's cost ({amount, currency}, or a number); undefined when it has none. */
function costOf(c) {
  if (typeof c === 'number' && Number.isFinite(c)) return c;
  if (c && typeof c === 'object' && typeof c.amount === 'number' && Number.isFinite(c.amount)) return c.amount;
  return undefined;
}

/**
 * The fold. `state` is what fromAcpLog serves from:
 *   steps (seq order), parts (hash → part), sessions, models, the head's
 *   facts (title, agent, status, mode, usage, t0, t1).
 */
export class AcpFold {
  /** @param {object} meta  the session's (HistoryMeta's fields: id, provider, name, tile, created, ended, parent…) */
  constructor(meta = {}) {
    this.meta = meta;
    this.steps = [];
    this.parts = new Map();
    this.sessions = new Map();
    this.models = [];
    this.title = '';
    this.agentName = '';
    this.status = 'idle';
    this.mode = null;
    this.model = null;
    this.cost = null;
    this.usage = null;
    this.t0 = 0;
    this.tLast = 0;
    this.events = 0;
    this.open = null; // the message being coalesced: {step, role, text, d}
    this.tools = new ToolRecords();
    this.toolStep = new Map(); // ToolRecords entry → its step
    this.toolRaw = new Map(); // ToolRecords entry → its rawOutput
    this.seen = new Map(); // ACP id → how many calls used it
    this.newest = new Map(); // ACP id → the newest step of that id
    this.perms = new Map(); // pid → {step, at}
    this.elicits = new Map(); // eid → {step, at}
    this.subWait = new Map(); // session id → {step, at}
    this.cmpSinceUsage = false;
    this.nCmp = 0;
    this.msgIds = new Set();
    this.nTools = 0;
    this.partBytes = 0;
  }

  /** Now, for a wait still open: meta.now, else the newest event's time. */
  now() { return this.meta.now || this.tLast; }

  step(kind, at, f) {
    const s = { seq: this.steps.length + 1, at, run: this.meta.id || '', kind, truth: 'acp', ...f };
    this.steps.push(s);
    if (kind === 'tool') this.nTools++;
    return s;
  }

  /** A text as a part of `kind`, content-addressed (as seen: its hash is of the text). */
  part(kind, text) {
    const h = sha256Hex(text);
    if (!this.parts.has(h)) {
      this.partBytes += utf8Len(text);
      this.parts.set(h, { h, kind, enc: 'text', bytes: utf8Len(text), units: text.length, tokens: tokensOf(text.length), source: { kind: 'unknown' },
        first: 0, last: 0, uses: 0, spans: [], versionOf: null, truth: 'acp', blob: null, text });
    }
    return h;
  }

  /** Close the message being coalesced: its text becomes its part. */
  close() {
    const o = this.open;
    if (!o) return;
    this.open = null;
    o.step.part = this.part(o.kind, o.text);
  }

  /** The open message's part, as it stands (a live read between deltas): served, not kept. */
  openPart() {
    const o = this.open;
    if (!o) return null;
    const h = sha256Hex(o.text);
    return { h, kind: o.kind, enc: 'text', bytes: utf8Len(o.text), units: o.text.length, tokens: tokensOf(o.text.length), source: { kind: 'unknown' },
      first: 0, last: 0, uses: 0, spans: [], versionOf: null, truth: 'acp', blob: null, text: o.text };
  }

  /** Fold one event of the log. */
  apply(e) {
    if (!e || typeof e !== 'object') return;
    const d = (e.data && typeof e.data === 'object') ? e.data : {};
    const at = Number.isSafeInteger(e.ts) ? e.ts : this.tLast;
    this.events++;
    if (!this.t0) this.t0 = at;
    this.tLast = Math.max(this.tLast, at);
    if (e.type === 'message.delta' || e.type === 'thought.delta') return this.delta(e.type, d, at, e.seq);
    if (e.type !== 'status' && e.type !== 'queue' && e.type !== 'gap') this.close();
    switch (e.type) {
      case 'tool.call': case 'tool.update': case 'files.changed': return this.tool(e, d, at);
      case 'permission.request': return this.permission(d, at);
      case 'permission.resolved': return this.resolved(d, at);
      case 'elicitation.request': return this.elicit(d, at);
      case 'elicitation.resolved': return this.elicited(d, at);
      case 'plan': {
        const text = (Array.isArray(d.entries) ? d.entries : []).map((x) => `[${x.status || 'pending'}] ${x.content || ''}`).join('\n');
        return void this.step('plan', at, { text });
      }
      case 'turn.end': this.tools.apply(e); return this.turnEnd(d, at); // the records' turn: an id used in a later turn is a new call
      case 'status': return this.statusEv(d, at);
      case 'notice': return void (typeof d.text === 'string' && d.text && this.step('notice', at, { text: d.text }));
      case 'subagent': return this.subagent(d, at);
      default: // queue, gap, and types this fold does not know: nothing of the timeline
    }
  }

  delta(type, d, at, seq) {
    const role = type === 'thought.delta' ? 'thought' : d.role === 'user' ? 'user' : 'assistant';
    const text = typeof d.text === 'string' ? d.text : '';
    const own = d.steered || d.preset || d.child || (Array.isArray(d.attachments) && d.attachments.length);
    const o = this.open;
    if (o && !own && !o.own && o.role === role && (o.d.messageId || '') === (d.messageId || '') && (o.d.parent || '') === (d.parent || '') && (o.d.from || '') === (d.from || '')) {
      o.text += text;
      return;
    }
    this.close();
    const kind = role === 'user' ? 'msg.user' : role === 'thought' ? 'reasoning.text' : 'msg.assistant';
    const msg = d.messageId && !this.msgIds.has(d.messageId) ? d.messageId : `m${seq || this.events}`;
    this.msgIds.add(msg);
    let s;
    if (role === 'user' && d.steered) s = this.step('steer', at, { msg, ...(d.from ? { by: d.from } : {}) });
    else s = this.step('msg', at, { role, msg, ...(d.from ? { by: d.from } : {}) });
    this.open = { step: s, role, kind, text, d, own: !!own };
    if (role === 'user' && d.from === 'subagent' && d.child) {
      this.close();
      this.step('deliver', at, { ref: `session:${d.child}`, msg });
    }
  }

  tool(e, d, at) {
    const h = this.tools.apply(e);
    if (!h) return;
    let s = this.toolStep.get(h);
    if (!s) {
      const n = (this.seen.get(h.rec.id) || 0) + 1;
      this.seen.set(h.rec.id, n);
      const id = n === 1 ? h.rec.id : `${h.rec.id}~${n}`;
      if (/^xa-compact-\d+$/.test(h.rec.id)) { s = this.compactionCard(h, id, at); this.toolStep.set(h, s); return; }
      if (/^xa-note-\d+$/.test(h.rec.id)) { // the engine's note, as a card: a note of the timeline
        this.toolStep.set(h, { kind: 'note-card' });
        if (h.rec.text || h.rec.title) this.step('note', at, { text: h.rec.text || h.rec.title });
        return;
      }
      s = this.step('tool', at, { id, call: 0, name: '', argsHash: '', argsPreview: '', result: null, status: 'pending', ms: null, job: '', approval: 0, cut: false, spawned: null });
      this.toolStep.set(h, s);
      this.newest.set(h.rec.id, s);
      for (const [sid, sess] of this.sessions) if (sess.toolCallId === h.rec.id && !s.spawned) s.spawned = `session:${sid}`;
    }
    if (d.rawOutput !== undefined) this.toolRaw.set(h, d.rawOutput);
    if (s.kind === 'compaction') return;
    if (s.kind === 'note-card') return;
    const r = h.rec;
    s.name = r.name || r.title || r.kind || 'tool';
    const args = r.rawInput != null ? stable(r.rawInput) : JSON.stringify(r.title || '');
    s.argsHash = sha256Hex(args);
    s.argsPreview = args.slice(0, PREVIEW);
    if (TOOL_STATUS.has(r.status)) s.status = r.status;
    if (DONE.has(r.status)) {
      const text = resultText(r, this.toolRaw.get(h));
      s.result = this.part('msg.tool', text);
      s.cut = CUT.some((re) => re.test(text)); // a cap's own line in what the agent got (xbind's display caps — a patch's — are not the model's)
      s.ms = Math.max(0, at - s.at);
    }
  }

  /** xbin Agent's compaction card (tile mode: `xa-compact-<step>`): a compaction, its reason read from its words. */
  compactionCard(h, id, at) {
    const text = h.rec.text || '';
    const reason = /on request/i.test(text) ? 'asked' : /long pause/i.test(text) ? 'idle' : 'budget';
    this.cmpSinceUsage = true;
    return this.compaction(at, id, reason, 'acp');
  }

  compaction(at, id, reason, truth) {
    this.nCmp++;
    return this.step('compaction', at, { truth, id, step: '', reason, budget: null, budgetFrom: '', window: null, windowFrom: null, promptTokens: null,
      overheadTokens: null, tight: false, savedTokens: null, summaryTokens: null, masked: [], folded: [], stubs: [], summary: null, summaryCall: 0, before: 0, after: 0 });
  }

  permission(d, at) {
    const tc = d.toolCall || {};
    const tool = this.newest.get(tc.id);
    const s = this.step('approval', at, { tool: tool ? tool.id : String(tc.id || ''), ms: 0, outcome: '', text: String(tc.title || '') });
    this.perms.set(d.pid, { step: s, at, options: Array.isArray(d.options) ? d.options : [] });
    if (tool) tool.approval = s.seq;
  }

  resolved(d, at) {
    const p = this.perms.get(d.pid);
    if (!p) return;
    this.perms.delete(d.pid);
    const opt = p.options.find((o) => o.optionId === d.optionId);
    p.step.ms = Math.max(0, at - p.at);
    p.step.outcome = opt?.kind || String(d.optionId || '');
    if (d.by) p.step.by = String(d.by);
  }

  elicit(d, at) {
    const tool = d.toolCallId ? this.newest.get(d.toolCallId) : null;
    const s = this.step('ask', at, { ms: 0, text: String(d.message || ''), ...(tool ? { tool: tool.id } : {}) });
    this.elicits.set(d.eid, { step: s, at });
  }

  elicited(d, at) {
    const p = this.elicits.get(d.eid);
    if (!p) return;
    this.elicits.delete(d.eid);
    p.step.ms = Math.max(0, at - p.at);
    p.step.outcome = String(d.action || '');
    if (d.by) p.step.by = String(d.by);
  }

  usageEv(u, at) {
    if (!u || typeof u !== 'object' || !Number.isFinite(u.used) || !Number.isFinite(u.size)) return;
    const c = costOf(u.cost);
    if (c !== undefined) this.cost = c;
    const last = this.usage;
    if (last && last.used === u.used && last.size === u.size) return;
    if (last && last.used > 0 && u.used < last.used * (1 - ACP_COMPACT_DROP) && !this.cmpSinceUsage) {
      this.compaction(at, `acp-cmp-${this.nCmp + 1}`, 'inferred', 'inferred');
    }
    this.cmpSinceUsage = false;
    this.usage = { used: u.used, size: u.size };
    this.step('usage', at, { used: u.used, size: u.size, ...(c !== undefined ? { cost: c } : {}) });
  }

  turnEnd(d, at) {
    if (d.stopReason === 'cancelled') this.step('cancel', at, { by: '' });
    if (d.stopReason === 'max_turn_requests') this.step('cap', at, { reason: 'turn requests (max_turn_requests)' });
    if (typeof d.error === 'string' && d.error) this.step('error', at, { text: d.error });
    this.usageEv(d.usage, at);
    this.step('turnEnd', at, { stopReason: String(d.stopReason || '') });
  }

  statusEv(d, at) {
    if (typeof d.title === 'string' && d.title) this.title = d.title;
    if (d.agent && typeof d.agent.name === 'string') this.agentName = d.agent.name;
    if (typeof d.currentMode === 'string' && d.currentMode) {
      if (this.mode !== null && this.mode !== d.currentMode) { this.close(); this.step('mode', at, { from: this.mode, to: d.currentMode }); }
      this.mode = d.currentMode;
    }
    const opt = Array.isArray(d.options) ? d.options.find((o) => o && (o.category === 'model' || o.id === 'model')) : null;
    if (opt && typeof opt.currentValue === 'string' && opt.currentValue) {
      const v = opt.currentValue;
      if (this.model !== null && this.model !== v) { this.close(); this.step('switch', at, { call: 0, reason: 'model', from: this.model, to: v }); }
      this.model = v;
      if (!this.models.includes(v)) this.models.push(v);
    }
    if (d.usage) { this.close(); this.usageEv(d.usage, at); }
    if (typeof d.status === 'string') {
      // a failed turn's error rides its turn.end and the status after it: one error step
      const lastErr = this.steps.findLast((s) => s.kind === 'error' || s.kind === 'msg');
      if (d.status === 'error' && typeof d.detail === 'string' && d.detail && !(lastErr?.kind === 'error' && lastErr.text === d.detail)) { this.close(); this.step('error', at, { text: d.detail }); }
      this.status = { starting: 'running', running: 'running', waiting_permission: 'running', cancelling: 'running', idle: 'idle', error: 'error', exited: 'done' }[d.status] || this.status;
    }
  }

  subagent(d, at) {
    if (typeof d.id !== 'string' || !d.id) return;
    const ref = `session:${d.id}`;
    let sess = this.sessions.get(d.id);
    if (!sess) {
      const tool = d.toolCallId ? this.newest.get(d.toolCallId) : null;
      sess = { id: d.id, provider: String(d.harness || ''), parent: this.meta.id || '', toolCallId: String(d.toolCallId || ''), tile: String(this.meta.tile || ''),
        llm: d.runsOn === 'connector' ? 'connector' : d.runsOn === 'signin' ? 'own' : '', title: String(d.label || d.task || ''), status: 'running', history: '' };
      this.sessions.set(d.id, sess);
      this.step('spawn', at, { ref, tool: tool ? tool.id : sess.toolCallId });
      if (tool && !tool.spawned) tool.spawned = ref;
    }
    if (d.label) sess.title = String(d.label);
    if (d.state === 'ended') sess.status = d.error ? 'error' : d.stop === 'cancelled' ? 'stopped' : 'done';
    else if (d.state) sess.status = SUB_STATUS[d.state] || sess.status;
    const w = this.subWait.get(d.id);
    if (d.state === 'needs' && !w) {
      const s = this.step('ask', at, { ms: 0, text: `${sess.title || d.id} waits for its person: ${d.needs || 'an answer'}`, ref,
        ...(sess.toolCallId && this.newest.get(sess.toolCallId) ? { tool: this.newest.get(sess.toolCallId).id } : {}) });
      this.subWait.set(d.id, { step: s, at });
    } else if (d.state && d.state !== 'needs' && w) {
      this.subWait.delete(d.id);
      w.step.ms = Math.max(0, at - w.at);
      w.step.outcome = d.state;
    }
  }

  /** The waits still open, their `ms` brought up to now (read time). */
  settle() {
    const now = this.now();
    for (const m of [this.perms, this.elicits, this.subWait]) for (const p of m.values()) p.step.ms = Math.max(0, now - p.at);
  }
}
