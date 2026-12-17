/**
 * trace/store.js — the debugger's state: what every view reads, and the
 * one selection they follow (/vendor/trace/store.js, D355; kit revision 2).
 * No lit, no DOM.
 *
 *   const dbg = new Dbg({source, host, kinds, provenance, menus, detectors, extras});
 *     extras: a Promise of {builtins, run, cite} — the built-in detectors and their runner
 *     (/vendor/trace/detect/index.js DETECTORS, runDetectors) and the citation check
 *     (/vendor/trace/model/cite.js {verifyCites, partReader}); defaults.js says where from
 *   dbg.on('index' | 'steps' | 'head' | 'select' | 'findings' | 'analyses' | 'search' | 'phase', cb)
 *   await dbg.load()        // head, then the call index and the timeline in pages
 *   dbg.select('call:12')   dbg.callOf(ref)   dbg.refresh()
 *
 * Loading: `head` first; then the call index (the columns the graph draws:
 * INDEX_FIELDS, in pages of `limits.calls`) and the timeline (`steps`, in
 * pages of `limits.steps`) side by side. The debugger is `ready` with the
 * index's first page (a trajectory with no calls: the timeline's first);
 * the rest streams in, each page an event. Findings — the source's, and
 * the in-browser detectors' when the host handed a runner — and analyses
 * come after. The built-in detectors run in the browser only where the
 * source runs none itself (its findings are theirs); an extension's own
 * (`x.<name>`) always do. What a detector could not know (`skipped`) and
 * what failed (`errors`) are kept beside the findings.
 */
import { cachedSource } from './sources/cache.js';
import { CallIndex, StepIndex, INDEX_FIELDS } from './model/index.js';
import { callMask } from './model/search.js';
import { CALL_COLS, LIMITS } from './model/shapes.js';
import { refParts } from './words.js';

const now = () => globalThis.performance?.now?.() ?? 0;

/**
 * The findings an analysis is handed as hints (AnalyseReq.findings): the contract's Finding rows, the most
 * severe first, at most LIMITS.hints of them and 65536 bytes of JSON in all (a finding's own numbers, `data`,
 * dropped first, then the rows past the bound).
 */
export function hintsOf(findings) {
  const rank = { bad: 0, warn: 1, info: 2 };
  const rows = [...findings].sort((a, b) => (rank[a.severity] ?? 3) - (rank[b.severity] ?? 3)).slice(0, LIMITS.hints || 64)
    .map((f) => ({ id: String(f.id || ''), detector: String(f.detector || ''), severity: f.severity || 'info', title: String(f.title || '').slice(0, 200),
      text: String(f.text || '').slice(0, 1000), refs: (f.refs || []).slice(0, 16), calls: Array.isArray(f.calls) && f.calls.length === 2 ? f.calls : null, possible: !!f.possible, data: f.data || {} }));
  const size = (l) => JSON.stringify(l).length;
  if (size(rows) > 65536) for (const r of rows) r.data = {};
  while (rows.length && size(rows) > 65536) rows.pop();
  return rows;
}
/** A task's turn: reads a source answers from memory resolve as microtasks, and back to back they would hold the page's frames. */
const task = () => new Promise((r) => setTimeout(r, 0));

export class Dbg {
  constructor({ source, host, kinds = [], provenance = [], menus = [], detectors = [], extras = null }) {
    this.src = cachedSource(source);
    this.parts = this.src.store;
    this.host = host;
    this.head = null;
    this.calls = new CallIndex();
    this.steps = new StepIndex();
    this.findings = [];
    this.analyses = []; // AnalysisSummary, newest first
    this.analysis = new Map(); // id → Analysis
    this.offer = null; // AnalysisOffer: what this reader may start (the models, the budgets); null: the source says nothing
    this.cites = new Map(); // part hash → [{start, end, ok, analysis, text}]
    this.sel = null;
    this.cur = 0; // the call the selection is about: the request inspector's
    this.range = null; // {h, start, end}: a range of a part's text (a citation, a sentence)
    this.phase = 'loading'; // loading | ready | error
    this.error = null;
    this.note = 'Reading the trajectory…';
    this.t = { open: now() };
    this.kinds = new Map(kinds.map((k) => [k.kind, k]));
    this.provs = provenance;
    this.menus = menus;
    this.detectors = detectors; // an extension's own
    this.extras = Promise.resolve(extras).catch(() => null);
    this.runDetectors = null; // the runner, once extras resolved
    this.skipped = []; // [{id, why}]: detectors that could not know on this source
    this.detectErrors = []; // [{id, error}]
    this.detecting = null; // {done, total, detector} while the detectors run
    this.search = { q: '', hits: [], mask: null, busy: false, total: 0, error: '' };
    this._subs = new Map();
    this._dead = false;
    /** Resolves once the head, the call index and the timeline are read (or the read failed). */
    this.loaded = new Promise((r) => { this._loaded = r; });
    this._unwatch = null;
  }

  on(evt, cb) {
    let s = this._subs.get(evt);
    if (!s) this._subs.set(evt, (s = new Set()));
    s.add(cb);
    return () => s.delete(cb);
  }
  emit(evt, data) {
    for (const cb of this._subs.get(evt) || []) { try { cb(data); } catch (e) { console.error(e); } }
  }
  destroy() { this._dead = true; if (typeof this._unwatch === 'function') this._unwatch(); this._subs.clear(); }

  _fail(e, what) {
    this.phase = 'error';
    const status = e?.status || 0;
    this.error = { code: e?.body?.code || e?.code || CODE_OF[status] || 'unreachable', text: e?.body?.error || e?.message || String(e), what, status };
    this.emit('phase', this.phase);
    this._loaded?.();
  }

  async load() {
    try {
      this.head = await this.src.head();
    } catch (e) { this._fail(e, 'head'); return; }
    if (this._dead) return;
    this.t.head = now();
    this.calls.t0 = this.head.t0;
    this.emit('head', this.head);
    this.note = this.head.totals.calls ? `Reading ${this.head.totals.calls.toLocaleString('en-US')} calls…` : 'Reading the timeline…';
    this.emit('phase', this.phase);
    const idx = this._loadCalls();
    const st = this._loadSteps();
    await Promise.all([idx, st]);
    if (this._dead) return;
    this.t.all = now();
    this.note = '';
    this.emit('phase', this.phase);
    this._loaded();
    this._inferCompactions();
    this._loadFindings();
    this._loadAnalyses();
    if (typeof this.src.watch === 'function' && this.head.caps?.watch) {
      // a source's watch returns its unsubscribe — or a promise of one (a host that made every read a promise)
      const u = this.src.watch((h) => { if (h && h.rev !== this.head.rev) this.refresh(h); });
      this._unwatch = typeof u === 'function' ? u : u && typeof u.then === 'function' ? () => { u.then((f) => { if (typeof f === 'function') f(); }, () => {}); } : null;
    }
  }

  _ready() {
    if (this.phase === 'ready') return;
    this.phase = 'ready';
    this.t.ready = now();
    this.emit('phase', this.phase);
  }

  async _loadCalls(from = 1) {
    if (!this.head.totals.calls) { return; }
    let fields = INDEX_FIELDS.filter((f) => CALL_COLS.some((c) => c[0] === f));
    let next = from;
    while (next !== null && !this._dead) {
      let page;
      try {
        page = await this.src.calls({ from: next, limit: this.head.limits?.calls, fields });
      } catch (e) {
        if (e?.body?.code === 'bad_request' && fields.length > 13) { fields = CALL_COLS.filter((c) => c[2]).map((c) => c[0]); continue; }
        if (this.phase !== 'ready') { this._fail(e, 'calls'); return; }
        this.note = `The call index stopped at call ${this.calls.count}: ${e?.body?.error || e?.message}`;
        return;
      }
      this.calls.add(page);
      if (!this.t.index) this.t.index = now();
      this._ready();
      this.emit('index', this.calls);
      next = page.next;
      if (next !== null) await task(); // a source that answers at once (in memory) would starve the page's frames
    }
  }

  async _loadSteps(from = 1) {
    let next = from;
    while (next !== null && !this._dead) {
      let page;
      try {
        page = await this.src.steps({ from: next, limit: this.head.limits?.steps });
      } catch (e) {
        if (!this.head.totals.calls && this.phase !== 'ready') { this._fail(e, 'steps'); return; }
        this.stepsError = e?.body?.error || e?.message || String(e);
        this.emit('steps', this.steps);
        return;
      }
      this.steps.add(page);
      this._stepsNext = page.next;
      if (!this.head.totals.calls) this._ready();
      this.emit('steps', this.steps);
      next = page.next;
      if (next !== null) await task();
    }
    this.t.steps = now();
  }

  async _loadFindings() {
    const out = new Map();
    const put = (f, from) => {
      if (!f) return;
      const id = f.id || `${f.detector || from}:${(f.refs || []).join(',')}`;
      out.set(id, { id, detector: f.detector || from, severity: f.severity || 'info', title: f.title || f.detector || '', text: f.text || '', refs: f.refs || [],
        calls: f.calls || null, possible: !!f.possible, data: f.data || {}, from });
    };
    if (this.head.caps?.findings) {
      try {
        let from = 0;
        for (let guard = 0; from !== null && guard < 100; guard++) {
          const a = await this.src.findings({ from });
          for (const f of a.items) put(f, 'source');
          from = a.next;
        }
      } catch (e) { this.findingsError = e?.body?.error || e?.message; }
    }
    const served = this.head.caps?.findings && !this.findingsError;
    this.findings = sortFindings([...out.values()]);
    this.emit('findings', this.findings);
    const ex = await this.extras;
    if (this._dead) return;
    this.runDetectors = typeof ex?.run === 'function' ? ex.run : null;
    // the source's findings are the built-in detectors': run them here only for a source that runs none
    const defs = [...(served ? [] : ex?.builtins || []), ...this.detectors];
    if (!this.runDetectors || !defs.length) {
      if (this.detectors.length && !this.runDetectors) this.skipped = this.detectors.map((d) => ({ id: d.id, why: 'this xbind\'s kit has no detector runner' }));
      this.emit('findings', this.findings);
      return;
    }
    this.detecting = { done: 0, total: defs.length, detector: '' };
    this.emit('findings', this.findings);
    try {
      const r = await this.runDetectors(this.src, defs, (f) => {
        const def = defs.find((d) => d.id === f.detector);
        put({ ...f, detector: f.detector || def?.id || 'x.unknown', severity: f.severity || def?.severity, title: f.title || def?.title }, 'kit');
        this.findings = sortFindings([...out.values()]);
        this.emit('findings', this.findings);
      }, { progress: (p) => { if (p.phase === 'detect') { this.detecting = { done: p.done, total: p.total, detector: p.detector || '' }; this.emit('findings', this.findings); } } });
      this.skipped = r?.skipped || [];
      this.detectErrors = r?.errors || [];
    } catch (e) { this.findingsError = `the detectors stopped: ${e?.message || e}`; }
    this.detecting = null;
    this.emit('findings', this.findings);
  }

  async _loadAnalyses() {
    try {
      const page = await this.src.analyses({});
      this.analyses = page.items || [];
      this.offer = page.offer || null;
    } catch (e) {
      this.analyses = [];
      this.offer = null;
      this.analysesError = e?.body?.code === 'unsupported' ? '' : e?.body?.error || e?.message;
    }
    this.emit('analyses', this.analyses);
    // the newest overview (the phase band) and every finished answer (the citations shown in place)
    const want = [];
    const ov = this.analyses.find((a) => a.kind === 'overview' && a.status === 'done');
    if (ov) want.push(ov.id);
    for (const a of this.analyses) if (a.kind === 'why' && a.status === 'done' && want.length < 12) want.push(a.id);
    await Promise.all(want.map((id) => this.readAnalysis(id)));
  }

  /**
   * A connector's capture holds no compaction of the harness's own: read
   * them from successive requests of a run (model/infer.js) where the prompt
   * shrank, and add each as a step of reason and truth `inferred` (the graph
   * draws it as a fold, dashed). At most 200 places are looked at.
   */
  async _inferCompactions() {
    if (this.head?.source !== 'connector' || this.steps.compactions.length || !this.calls.count) return;
    const infer = (await this.extras)?.infer;
    if (typeof infer !== 'function' || this._dead) return;
    const c = this.calls, cand = [];
    for (let n = 2; n <= c.count && cand.length < 200; n++) {
      const p = c.stepInRun(n, -1);
      if (!p) continue;
      const a = c.num('in', p), b = c.num('in', n);
      if ((a > 0 && b >= 0 && b < a * 0.85) || c.flag(n, 'compacted')) cand.push([p, n]);
    }
    const out = [];
    for (const [p, n] of cand) {
      if (this._dead) return;
      await task(); // many reads back to back: let the page draw between them
      try {
        const [A, B] = await Promise.all([this.src.whole(p), this.src.whole(n)]);
        const msgOf = (h) => { const m = this.parts.meta(h); return m?.source?.kind === 'msg' ? m.source.id : ''; };
        const r = infer({ ...A, recipe: A.request.recipe }, { ...B, recipe: B.request.recipe }, { seq: INFERRED + n, id: `inferred-${n}`, msgOf });
        if (r?.compacted && r.step) out.push({ ...r.step, seq: INFERRED + n, run: r.step.run || B.run, at: r.step.at || B.at, before: r.step.before || p, after: r.step.after || n, reason: 'inferred', truth: 'inferred' });
      } catch { /* a call that cannot be read: no fold drawn there */ }
    }
    if (out.length && !this._dead) { this.inferred = out.length; this.steps.add({ items: out }); this.emit('steps', this.steps); }
  }

  /** Read one analysis whole (kept), and index its citations by part. */
  async readAnalysis(id) {
    let a;
    try { a = await this.src.analysis({ id }); } catch (e) { return null; }
    const cite = (await this.extras)?.cite;
    if (cite?.verifyCites && cite.partReader && a.status === 'done') {
      // checked again on display (D356): each citation against the request it is of — a decision's call, a problem's first,
      // the question's target — the range moved where the quote occurs once, else shown as not supported
      const hashesOf = async (n) => { if (!n) return []; try { const c = await this.src.whole(n); return c.request.recipe.filter((e) => e.h).map((e) => e.h); } catch { return []; } };
      // the host's word that it moved a range (`fixed`) stays: checked again here, the moved range verifies as it stands
      const moved = new Set();
      const walk = (x, f) => { for (const it of [...(x?.answer?.claims || []), ...(x?.overview?.decisions || []), ...(x?.overview?.problems || [])]) for (const c of it.cites || []) f(c); };
      walk(a, (c) => { if (c.fixed) moved.add(`${c.part}:${c.start}:${c.end}`); });
      try {
        const r = await cite.verifyCites(a, cite.partReader(this.src), { request: (it, path) => hashesOf(path.startsWith('decisions') ? it.call : path.startsWith('problems') ? it.calls?.[0] : a.target?.call) });
        a = { ...r.answer, rejected: a.rejected || [], checked: r.rejected.length };
        walk(a, (c) => { if (c.ok && moved.has(`${c.part}:${c.start}:${c.end}`)) c.fixed = true; });
      } catch { /* shown as the analysis says */ }
    }
    this.analysis.set(id, a);
    const add = (c, text) => {
      if (!c?.part) return;
      let l = this.cites.get(c.part);
      if (!l) this.cites.set(c.part, (l = []));
      if (!l.some((x) => x.analysis === id && x.start === c.start && x.end === c.end)) l.push({ start: c.start, end: c.end, ok: !!c.ok, analysis: id, text, quote: c.quote });
    };
    for (const d of a.overview?.decisions || []) for (const c of d.cites || []) add(c, d.text);
    for (const p of a.overview?.problems || []) for (const c of p.cites || []) add(c, p.text);
    for (const cl of a.answer?.claims || []) for (const c of cl.cites || []) add(c, cl.text);
    this.emit('analyses', this.analyses);
    return a;
  }

  /** The newest finished overview, whole, or null. */
  overview() {
    const s = this.analyses.find((a) => a.kind === 'overview' && a.status === 'done');
    return s ? this.analysis.get(s.id) || null : null;
  }

  /**
   * Start an analysis; poll it until it ends. Resolves to the Analysis, or rejects with the refusal. The
   * findings the kit's detectors found go with it as hints (AnalyseReq.findings, rev. 3), bounded as the
   * contract says, unless the request names its own.
   */
  async analyse(req, { every = 1500, onState } = {}) {
    const body = { ...req };
    if (!body.findings && this.findings.length) body.findings = hintsOf(this.findings);
    const started = await this.src.analyse(body);
    const id = started.id;
    this.analyses = [{ id, kind: req.kind, status: started.status, target: req.target, question: req.question || '', model: req.model || this.offer?.model || '', by: this.host?.me || '', at: Date.now(), ms: 0, cost: null, run: '', error: '', ...(started.budget ? { budget: started.budget } : {}) },
      ...this.analyses.filter((a) => a.id !== id)];
    this.emit('analyses', this.analyses);
    return this.follow(id, { every, onState });
  }

  /** Poll a running analysis until it ends (its progress and what it spent kept in the list as it goes). */
  async follow(id, { every = 1500, onState } = {}) {
    for (let i = 0; i < 2400 && !this._dead; i++) {
      let a;
      try { a = await this.src.analysis({ id }); } catch (e) { if (i > 3) throw e; await new Promise((r) => setTimeout(r, every)); continue; }
      onState?.(a);
      const k = this.analyses.findIndex((x) => x.id === id);
      if (k >= 0) { this.analyses[k] = { ...this.analyses[k], status: a.status, error: a.error || '', progress: a.progress || '', used: a.used, ms: a.ms, model: a.model || this.analyses[k].model, run: a.run || '' }; this.emit('analyses', this.analyses); }
      if (a.status !== 'queued' && a.status !== 'running') return this.readAnalysis(id);
      await new Promise((r) => setTimeout(r, every));
    }
    return null;
  }

  /** Stop a running analysis (rev. 3: a source with stopAnalysis); resolves to its summary. */
  async stopAnalysis(id) {
    if (typeof this.src.stopAnalysis !== 'function') throw new Error('this source cannot stop an analysis');
    const a = await this.src.stopAnalysis({ id });
    const k = this.analyses.findIndex((x) => x.id === id);
    if (k >= 0) { this.analyses[k] = { ...this.analyses[k], ...a }; this.emit('analyses', this.analyses); }
    return a;
  }

  /** Select a ref (every view follows); `range` a span of a part's text to show. */
  select(ref, range = null) {
    if (ref === this.sel && !range && !this.range) return;
    this.sel = ref || null;
    this.range = range;
    const c = this.callOf(this.sel);
    if (c) this.cur = this._lastCall = c;
    this.emit('select', this.sel);
  }

  /** The call a ref is about, for the request inspector: 0 none. */
  callOf(ref) {
    const [k, id] = refParts(ref);
    const n = Number(id);
    switch (k) {
      case 'call': return n > 0 ? n : 0;
      case 'step': { const s = this.steps.bySeq.get(n); return s ? this.stepCall(s) : 0; }
      case 'tool': { const s = this.steps.tools.get(id); return s ? this.stepCall(s) : 0; }
      case 'cmp': { const s = this.steps.compactions.find((c) => c.id === id); return s ? s.after || s.before || 0 : 0; }
      case 'msg': { const s = this.steps.msgs.get(id); return s ? this.stepCall(s) : 0; }
      case 'run': { const r = this.head?.runs?.find((x) => x.id === id); return r?.first || 0; }
      case 'session': {
        const s = this.steps.of('spawn').find((x) => x.ref === ref) || [...this.steps.tools.values()].find((t) => t.spawned === ref);
        return s ? this.stepCall(s) : 0;
      }
      case 'finding': {
        const f = this.findings.find((x) => x.id === id);
        if (!f) return 0;
        for (const r of f.refs) { if (refParts(r)[0] !== 'part') { const c = this.callOf(r); if (c) return c; } }
        return f.calls?.[0] || 0;
      }
      case 'part': {
        const cur = this._lastCall || 0;
        const m = this.parts.meta(id);
        if (m && cur && m.spans?.some(([a, b]) => a <= cur && cur <= b)) return cur;
        return m?.last || cur;
      }
      default: return 0;
    }
  }

  /** The call a step belongs to: its own (`call`), or the one after it (a message, an approval). */
  stepCall(s) {
    if (s.kind === 'tool' && s.call > 0) return s.call;
    if (s.call > 0) return s.call;
    if (s.kind === 'compaction') return s.after || s.before || 0;
    const a = this.steps.anchor(s, this.calls);
    return a.side === 'on' ? a.n : Math.min(this.calls.count, a.n + 1);
  }

  /** The refs a finding marks, and its calls, as a set of call numbers (for drawing). */
  findingCalls(f) {
    const out = new Set();
    if (f.calls) for (let n = f.calls[0]; n <= f.calls[1] && out.size < 5000; n++) out.add(n);
    for (const r of f.refs) { const [k] = refParts(r); if (k !== 'part' && k !== 'finding') { const c = this.callOf(r); if (c) out.add(c); } }
    return out;
  }

  /** Search the parts' text; the calls holding a hit are marked (`search.mask`). */
  async find(q) {
    q = String(q || '').trim();
    this.search = { q, hits: [], mask: null, busy: !!q, total: 0, error: '' };
    this.emit('search', this.search);
    if (!q) return;
    try {
      const a = await this.src.search({ q, limit: this.head?.limits?.hits || 200 });
      if (this.search.q !== q) return;
      await this.parts.ensure([...new Set(a.hits.map((h) => h.h))]);
      const metas = [...new Set(a.hits.map((h) => h.h))].map((h) => this.parts.meta(h)).filter(Boolean);
      this.search = { q, hits: a.hits, mask: callMask(this.calls.count, metas), busy: false, total: a.total ?? a.hits.length, error: '', cut: a.cut || a.next !== null };
    } catch (e) {
      if (this.search.q !== q) return;
      this.search = { q, hits: [], mask: null, busy: false, total: 0, error: e?.body?.code === 'unsupported' ? 'This trajectory\'s source does not search its parts.' : e?.body?.error || e?.message || String(e) };
    }
    this.emit('search', this.search);
  }

  /** Read the head again; when it moved, read what is new (the last call again: it may have been running). */
  async refresh(given) {
    if (!this.head || this._refreshing) return;
    this._refreshing = true;
    try {
      const h = given || await this.src.head();
      if (h.rev === this.head.rev) return;
      this.head = h;
      this.src.forget(false);
      this.emit('head', h);
      const from = Math.max(1, this.calls.count);
      await Promise.all([this._loadCalls(from), this._loadSteps(this._stepsNext ?? Math.max(1, this.steps.list.length))]);
      this._loadFindings();
    } catch { /* the next refresh tries again */ } finally { this._refreshing = false; }
  }

  /** Where a part came from, in a line: an extension's resolver first, else the kit's words. */
  provLabel(part, fallback) {
    for (const p of this.provs) { try { if (p.match(part)) return p.label(part); } catch { /* a resolver's own bug */ } }
    return fallback(part?.source);
  }
  provOpen(part) {
    for (const p of this.provs) { try { if (p.match(part) && p.open) return () => p.open(part, this.host); } catch { /* */ } }
    if (part?.source && this.host?.openSource) return () => this.host.openSource(part.source);
    if (part?.source?.kind === 'file' && this.host?.openFile) return () => this.host.openFile(part.source.file);
    return null;
  }
}

/** A refusal's code from its HTTP status, for a transport that answered no TraceError. */
const CODE_OF = { 400: 'bad_request', 403: 'forbidden', 404: 'not_found', 410: 'gone', 413: 'too_large', 501: 'unsupported', 503: 'unavailable' };

/** Where the kit numbers the steps it adds: compactions inferred from a capture's requests (2,000,000 + the call after). */
const INFERRED = 2000000;

const SEV = { bad: 0, warn: 1, info: 2 };
function sortFindings(l) {
  return l.sort((a, b) => (SEV[a.severity] ?? 3) - (SEV[b.severity] ?? 3) || (a.calls?.[0] ?? 1e9) - (b.calls?.[0] ?? 1e9) || a.id.localeCompare(b.id));
}
