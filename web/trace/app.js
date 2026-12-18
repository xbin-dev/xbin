/**
 * trace/app.js — `<bx-trace>`, the "Diagnose context" debugger
 * (/vendor/trace/app.js, D355; kit revision 2). Mounted by createDebugger
 * (kit.js), or used as an element:
 *
 *   const el = document.createElement('bx-trace');
 *   el.source = src; el.host = ctx; el.extensions = [ext];   // then append it
 *
 * The frame: a top bar (the trajectory, its totals, the truth chip, search,
 * close), the run and session tree on the left, two panes of views — the
 * wide one (Graph, Prompts) and the one beside it (Request, Findings,
 * Analyses) — and a status line. Views are ViewDefs loaded when first shown
 * (views/defs.js; an extension adds or replaces them by id); the selection
 * is one ref every view follows. Pane sizes, which pane a view is in and
 * the tree's width are kept per browser.
 */
import { LitElement, html, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import { liveCssText } from '/vendor/bx-live.js';
import { scrollCssText } from '/vendor/bx-scroll.js';
import { onAppearance } from '/vendor/bx-theme.js';
import { Dbg } from './store.js';
import { appCssText } from './app-css.js';
import { KIT_VIEWS } from './views/defs.js';
import { topBar, treeView, statusLine, errorView, loadingView, keysView, menuView, popView } from './app-head.js';
import { encodeState, decodeState, refOfState } from './link.js';
import { navTarget } from './nav.js';
import { provWords, refParts } from './words.js';
import * as DEFAULTS from './defaults.js';

const PREFS = 'xbin-trace-layout';
const loadPrefs = () => { try { return JSON.parse(globalThis.localStorage?.getItem(PREFS) || '{}') || {}; } catch { return {}; } };
const savePrefs = (p) => { try { globalThis.localStorage?.setItem(PREFS, JSON.stringify(p)); } catch { /* private window: kept for this page */ } };
const now = () => globalThis.performance?.now?.() ?? 0;

export class BxTrace extends LitElement {
  static properties = {
    source: { attribute: false },
    host: { attribute: false },
    extensions: { attribute: false },
    _tick: { state: true },
  };
  static styles = [unsafeCSS(appCssText), unsafeCSS(scrollCssText), unsafeCSS(liveCssText)];

  constructor() {
    super();
    this.dbg = null;
    this._tick = 0;
    this._views = new Map(); // id → {def, el, handle, loading, error}
    this._prefs = loadPrefs();
    this._menu = null; // {x, y, items, title}
    this._pop = null;
    this._keys = false;
    this._banners = [];
    this._stateTimer = 0;
    this._onKey = (e) => this._key(e);
  }

  connectedCallback() {
    super.connectedCallback();
    this.addEventListener('keydown', this._onKey);
    this._offTheme = onAppearance(() => { this.dbg?.emit('theme'); });
    if (!this.dbg && this.source && this.host) this.open({ source: this.source, host: this.host, extensions: this.extensions || [] });
  }
  disconnectedCallback() {
    super.disconnectedCallback();
    this.removeEventListener('keydown', this._onKey);
    this._offTheme?.();
    for (const v of this._views.values()) { try { v.handle?.destroy(); } catch (e) { console.error(e); } }
    this._views.clear();
    this.dbg?.destroy();
  }

  /** Take the host's options (createDebugger) and start reading. */
  open(opts) {
    if (this.dbg) return;
    this._opts = opts;
    this.host = opts.host;
    this._openedAt = opts.openedAt ?? now();
    const problemsOf = opts.problemsOf || (() => []);
    const exts = [];
    for (const ext of [...DEFAULTS.EXTENSIONS, ...(opts.extensions || [])]) {
      const p = problemsOf(ext);
      if (p.length) { this._banners.push({ id: ext?.id || '?', problems: p }); console.warn('bx-trace: extension refused', ext?.id, p); continue; }
      exts.push(ext);
    }
    this._defs = this._viewDefs(exts);
    this.dbg = new Dbg({
      source: opts.source, host: opts.host,
      kinds: exts.flatMap((e) => e.kinds || []), provenance: exts.flatMap((e) => e.provenance || []), menus: exts.flatMap((e) => e.menus || []),
      detectors: exts.flatMap((e) => e.detectors || []),
      extras: this._extras(),
    });
    this.dbg.t.open = this._openedAt;
    const st = typeof opts.state === 'string' ? decodeState(opts.state) : opts.state || {};
    const at = refOfState(st) || (typeof opts.at === 'string' && opts.at ? opts.at : null);
    let range = st.part && st.range ? { h: st.part, start: st.range[0], end: st.range[1] } : null;
    if (!range && Array.isArray(opts.range) && opts.range.length === 2 && /^part:[0-9a-f]{64}$/.test(at || '')) range = { h: at.slice(5), start: opts.range[0], end: opts.range[1] };
    let view = st.view || opts.view || null;
    const why = view === 'why'; // "Why?": the Analyses view, asking about the ref
    if (why) view = 'analyses';
    this._want = { view, ref: at, range, why, given: !!at };
    const d = this.dbg;
    const paint = () => { this._tick++; };
    for (const e of ['phase', 'head', 'findings', 'analyses', 'search', 'cache']) d.on(e, paint);
    d.on('index', () => { if (!this._idxPaint) { this._idxPaint = true; requestAnimationFrame(() => { this._idxPaint = false; paint(); }); } });
    d.on('steps', () => { if (!this._stPaint) { this._stPaint = true; requestAnimationFrame(() => { this._stPaint = false; paint(); }); } });
    d.on('select', (ref) => {
      paint();
      this._tellState();
      for (const v of this._views.values()) { try { v.handle?.select?.(ref); } catch (e) { console.error(e); } }
    });
    d.on('head', () => { for (const v of this._views.values()) { try { v.handle?.update?.(); } catch (e) { console.error(e); } } });
    d.on('phase', (p) => { if (p === 'ready') this._onReady(); });
    d.load();
    this._tick++;
  }

  /** The defaults' detectors and citation check (defaults.js), each loaded on its own: one that fails leaves the other. */
  async _extras() {
    const [det, cite, infer] = await Promise.all([
      DEFAULTS.detectors().catch((e) => { console.warn('bx-trace: the built-in detectors did not load', e); return null; }),
      DEFAULTS.citeCheck().catch((e) => { console.warn('bx-trace: the citation check did not load', e); return null; }),
      DEFAULTS.compactionInference().catch((e) => { console.warn('bx-trace: the compaction inference did not load', e); return null; }),
    ]);
    return { builtins: det?.defs || [], run: det?.run || null, cite, infer };
  }

  _viewDefs(exts) {
    const defs = new Map(KIT_VIEWS.map((v) => [v.id, { ...v }]));
    for (const ext of exts) {
      for (const v of ext.views || []) {
        const target = v.replaces && defs.has(v.replaces) ? v.replaces : v.id;
        const base = defs.get(target) || { pane: 'main', order: 100 };
        defs.set(target, { ...base, ...v, id: target, viewId: v.id, ext: ext.id, pane: v.pane || base.pane });
      }
    }
    return defs;
  }

  /** The views this trajectory shows (ViewDef.when), in order, with the pane each is in. */
  _shown() {
    const out = [];
    for (const v of this._defs?.values() || []) {
      try { if (v.when && this.dbg.head && !v.when(this.dbg.head)) continue; } catch { continue; }
      out.push({ ...v, pane: this._prefs.panes?.[v.id] || v.pane || 'main' });
    }
    return out.sort((a, b) => (a.order ?? 100) - (b.order ?? 100));
  }
  _active(pane) {
    const shown = this._shown().filter((v) => v.pane === pane);
    const want = this._prefs.active?.[pane];
    return (shown.find((v) => v.id === want) || shown[0])?.id || null;
  }

  _onReady() {
    if (this._readyDone) return; // 'phase' says ready again as the rest arrives: the first time only
    this._readyDone = true;
    const w = this._want || {};
    this._want = null;
    const d = this.dbg;
    if (w.view) this.show(w.view);
    // a ref the host gave is selected once what it names is read (a tool call, a message: the timeline); one that names
    // nothing here (message ids differ between sources) opens the debugger with nothing selected, and no error
    const apply = () => {
      if (d._dead) return;
      const ok = w.ref && this._known(w.ref);
      const ref = ok ? w.ref : w.given ? null : d.calls.count ? `call:${d.calls.count}` : null;
      if (ref) d.select(ref, w.range || null);
      if (w.why) this.why(ok ? targetOf(ref, d, w.range) : {});
      this._tick++;
    };
    if (w.ref && /^(tool|msg|step|cmp|finding|session):/.test(w.ref) && !d.t.all) d.loaded.then(apply); else apply();
    this._tick++;
    // the keys work at once: the graph takes the focus when it is there, else the frame
    this.updateComplete.then(() => setTimeout(() => this.renderRoot.querySelector('.app')?.focus({ preventScroll: true }), 50));
  }

  /** Whether a ref names something in this trajectory (a part is taken on trust: it is read when shown). */
  _known(ref) {
    const d = this.dbg, [k, id] = refParts(ref);
    switch (k) {
      case 'call': { const n = Number(id); return Number.isSafeInteger(n) && n >= 1 && n <= d.calls.count; }
      case 'tool': return d.steps.tools.has(id);
      case 'msg': return d.steps.msgs.has(id);
      case 'step': return d.steps.bySeq.has(Number(id));
      case 'cmp': return d.steps.compactions.some((c) => c.id === id);
      case 'run': return !!d.head?.runs?.some((r) => r.id === id);
      case 'session': return !!d.head?.sessions?.some((s) => s.id === id);
      case 'part': return /^[0-9a-f]{64}$/.test(id);
      case 'finding': return d.findings.some((f) => f.id === id);
      case 'analysis': return d.analyses.some((a) => a.id === id);
      default: return false;
    }
  }

  /** Focus a view (its own choice of element), else the frame: the keys never fall out of the debugger. */
  _focusView(id) {
    try { this._views.get(id)?.handle?.focus?.(); } catch (e) { console.error(e); }
    const deep = (r) => { let a = r.activeElement; while (a?.shadowRoot?.activeElement) a = a.shadowRoot.activeElement; return a; };
    const inside = this.shadowRoot.activeElement && deep(this.shadowRoot) && deep(this.shadowRoot).offsetParent !== null;
    if (!inside) this.renderRoot.querySelector('.app')?.focus({ preventScroll: true });
  }

  // ---- what the host and the handle call ----
  select(ref, range) { this.dbg?.select(ref, range || null); }
  show(id) {
    const v = this._shown().find((x) => x.id === id || x.viewId === id);
    if (!v) return;
    const p = { ...this._prefs, active: { ...(this._prefs.active || {}), [v.pane]: v.id } };
    this._prefs = p;
    savePrefs(p);
    this._tick++;
    this._tellState();
    this.updateComplete.then(() => requestAnimationFrame(() => this._focusView(v.id)));
  }
  refresh() { this.dbg?.refresh(); }
  /** After an error: read the trajectory again from its head. */
  retry() {
    const opts = this._opts;
    for (const v of this._views.values()) { try { v.handle?.destroy(); } catch (e) { console.error(e); } v.el.remove(); }
    this._views.clear();
    this.dbg?.destroy();
    this.dbg = null;
    this._banners = [];
    if (opts) this.open({ ...opts, openedAt: now() });
  }
  moveView(id) {
    const v = this._shown().find((x) => x.id === id);
    if (!v) return;
    const to = v.pane === 'main' ? 'side' : 'main';
    this._prefs = { ...this._prefs, panes: { ...(this._prefs.panes || {}), [id]: to }, active: { ...(this._prefs.active || {}), [to]: id } };
    savePrefs(this._prefs);
    this._tick++;
  }

  _tellState() {
    if (!this.host?.onState) return;
    clearTimeout(this._stateTimer);
    this._stateTimer = setTimeout(() => {
      const d = this.dbg;
      if (!d) return;
      const [k, id] = refParts(d.sel);
      const st = { view: this._active('main') || undefined, call: d.cur || undefined };
      if (k === 'part') st.part = id;
      else if (d.range?.h) st.part = d.range.h;
      if (d.range && st.part === d.range.h) st.range = [d.range.start, d.range.end];
      if (d.sel && k !== 'call' && k !== 'part') st.sel = d.sel;
      try { this.host.onState(st, encodeState(st)); } catch (e) { console.error(e); }
    }, 150);
  }

  // ---- the views ----
  _api(id) {
    const d = this.dbg, app = this;
    return {
      get head() { return d.head; },
      source: d.src, ctx: this.host, dbg: d,
      calls: d.calls, steps: d.steps, parts: d.parts,
      select: (ref) => d.select(ref),
      selectRange: (ref, range) => d.select(ref, range),
      selection: () => d.sel,
      current: () => d.cur,
      range: () => d.range,
      on: (evt, cb) => d.on(evt, cb),
      whole: (n) => d.src.whole(n),
      findings: () => d.findings,
      show: (v) => app.show(v),
      menu: (ref, ev, extra) => app.openMenu(ref, ev, extra),
      provLabel: (p) => d.provLabel(p, provWords),
      provOpen: (p) => d.provOpen(p),
      kind: (k) => d.kinds.get(k),
      color: (name) => getComputedStyle(app).getPropertyValue(name).trim(),
      why: (target) => app.why(target),
      viewId: id,
    };
  }

  _mountViews() {
    for (const pane of ['main', 'side']) {
      const slot = this.renderRoot.querySelector(`.slot[data-pane=${pane}]`);
      if (!slot) continue;
      const active = this._active(pane);
      for (const v of this._shown().filter((x) => x.pane === pane)) {
        let m = this._views.get(v.id);
        if (m && m.el.parentNode !== slot) slot.appendChild(m.el); // moved to the other pane: the same element, its state kept
        if (v.id !== active) { if (m) m.el.hidden = true; continue; }
        if (!m) {
          const el = this.ownerDocument.createElement('div');
          el.className = 'vw';
          el.dataset.view = v.id;
          slot.appendChild(el);
          m = { def: v, el, handle: null, loading: true, error: null };
          this._views.set(v.id, m);
          const t = now();
          Promise.resolve().then(() => v.load()).then((mod) => {
            if (!this.isConnected) return;
            m.handle = mod.mount(el, this._api(v.id));
            m.loading = false;
            m.ms = now() - t;
            if (this.dbg.sel) m.handle.select?.(this.dbg.sel);
            this._tick++;
          }).catch((e) => {
            m.loading = false;
            m.error = e?.message || String(e);
            el.textContent = `The view "${v.title}" could not load: ${m.error}`;
            el.classList.add('verr');
            console.error(e);
          });
        }
        m.el.hidden = false;
      }
    }
  }

  updated() {
    if (this.dbg?.phase === 'ready') this._mountViews();
  }

  // ---- menus ----
  /** The context menu of a ref at a pointer event: the kit's items, a view's own, and every extension's. */
  openMenu(ref, ev, extra = []) {
    ev?.preventDefault?.();
    const d = this.dbg, h = this.host;
    const [k, id] = refParts(ref);
    const items = [...extra];
    const n = d.callOf(ref);
    if (n && k !== 'call') items.push({ label: `Inspect call ${n}`, run: () => { d.select(`call:${n}`); this.show('inspector'); } });
    if (k === 'call') items.push({ label: 'Inspect request', hint: 'Enter', run: () => { d.select(ref); this.show('inspector'); } });
    if (n || k === 'cmp') items.push({ label: 'Show in graph', hint: 'g', run: () => { d.select(ref); this.show('graph'); } });
    if (d.head?.caps?.analyse && (k === 'call' || k === 'tool' || k === 'part' || k === 'msg')) {
      items.push({ label: 'Why?', run: () => this.why(k === 'call' ? { call: Number(id) } : k === 'tool' ? { tool: id, call: n || undefined } : k === 'msg' ? { msg: id } : { part: id, ...(d.range?.h === id ? { start: d.range.start, end: d.range.end } : {}) }) });
    }
    if (h?.openInHost && (k === 'run' || k === 'session')) items.push({ label: k === 'session' ? 'Open the session' : 'Open the conversation', run: () => h.openInHost(ref) });
    if (k === 'part') { const meta = d.parts.meta(id); const open = meta && d.provOpen(meta); if (open) items.push({ label: 'Open where it came from', run: open }); }
    const own = d.menus.filter((m) => m.where === k && (!m.when || safe(() => m.when(ref))));
    if (own.length) { items.push({ sep: true }); for (const m of own) items.push({ label: m.label, run: () => m.run(ref, h) }); }
    items.push({ sep: true });
    items.push({ label: 'Copy ref', run: () => this.copy(ref) });
    if (h?.link) items.push({ label: 'Copy link', run: () => this.copy(h.link(ref)) });
    this._menu = { x: ev?.clientX ?? 100, y: ev?.clientY ?? 100, title: ref, items };
    this._tick++;
    this.updateComplete.then(() => this.renderRoot.querySelector('.menu .mi')?.focus());
  }
  closeMenu() { if (this._menu) { this._menu = null; this._tick++; } }
  copy(text) {
    if (this.host?.copy) return this.host.copy(text);
    try { navigator.clipboard?.writeText(text); } catch { /* none here */ }
  }
  pop(p) { this._pop = p; this._tick++; }

  /** "Ask why" on a target: the Analyses view opens with the question box filled in. */
  why(target) {
    this.dbg.whyTarget = target;
    this.dbg.emit('why', target);
    this.show('analyses');
  }

  // ---- keys ----
  _key(e) {
    const path = e.composedPath();
    const inField = path.some((n) => n instanceof HTMLElement && (n.tagName === 'INPUT' || n.tagName === 'TEXTAREA' || n.tagName === 'SELECT' || n.isContentEditable));
    if (e.key === 'Escape') {
      if (this._menu || this._pop || this._keys) { this._menu = null; this._pop = null; this._keys = false; this._tick++; e.preventDefault(); }
      return;
    }
    if (inField || e.ctrlKey || e.metaKey) return;
    const own = path.some((n) => n instanceof HTMLElement && n.dataset?.keys === 'own');
    const d = this.dbg;
    if (!d || d.phase !== 'ready') return;
    const go = (ref) => { if (ref) { d.select(ref); e.preventDefault(); } };
    if (e.key === '/') { e.preventDefault(); this.renderRoot.querySelector('.find input')?.focus(); return; }
    if (e.key === '?') { this._keys = !this._keys; this._tick++; e.preventDefault(); return; }
    const view = this._shown().find((v) => v.key === e.key && !e.altKey && !e.shiftKey);
    if (view) { this.show(view.id); e.preventDefault(); return; }
    if (own && ['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', 'Home', 'End', 'Enter', ' ', 'PageUp', 'PageDown'].includes(e.key)) return;
    const graph = this._views.get('graph');
    const vkey = e.shiftKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown'); // the token axis: taller, shorter
    if (graph && !graph.el.hidden && (('+=-_0tlh'.includes(e.key) && e.key.length === 1) || vkey) && graph.handle?.key?.(e)) return; // the graph's zoom and axes, wherever the focus is
    switch (e.key) {
      case 'ArrowRight': return go(navTarget(d, e.shiftKey ? 'turn' : 'call', 1, { anyRun: e.altKey }));
      case 'ArrowLeft': return go(navTarget(d, e.shiftKey ? 'turn' : 'call', -1, { anyRun: e.altKey }));
      case 'PageDown': return go(navTarget(d, 'turn', 1));
      case 'PageUp': return go(navTarget(d, 'turn', -1));
      case ']': return go(navTarget(d, 'cmp', 1));
      case '[': return go(navTarget(d, 'cmp', -1));
      case 'n': return go(navTarget(d, 'finding', 1));
      case 'N': return go(navTarget(d, 'finding', -1));
      case 'Home': return go(navTarget(d, 'first'));
      case 'End': return go(navTarget(d, 'last'));
      case 'Enter': if (d.cur) { this.show('inspector'); e.preventDefault(); } return;
      default:
    }
  }

  // ---- drawing ----
  render() {
    void this._tick;
    const d = this.dbg;
    if (!d) return loadingView('Waiting for the trajectory…');
    if (d.phase === 'error') return errorView(this, d.error);
    if (d.phase !== 'ready') return loadingView(d.note, d.head && topBar(this));
    const shown = this._shown();
    const sideW = Math.max(320, Math.min(this._prefs.side || Math.round((this.clientWidth || 1600) * 0.4), (this.clientWidth || 1600) - 420));
    const treeW = this._prefs.tree || 232;
    return html`<div class="app" tabindex="-1">
      ${topBar(this)}
      ${this._banners.map((b) => html`<div class="banner" role="alert"><b>Extension refused</b><span>${b.id}: ${b.problems.join('; ')}</span></div>`)}
      <div class="body">
        ${this._prefs.treeOff ? nothing : html`<aside class="tree" style="width:${treeW}px" aria-label="Runs and sessions">${treeView(this)}</aside>`}
        ${this._pane('main', shown)}
        <div class="split" role="separator" aria-orientation=${this._narrow() ? 'horizontal' : 'vertical'} aria-label="Resize the panes" tabindex="0"
          title=${this._narrow() ? 'Drag to give the graph more or less height (↑ ↓; a double-click resets)' : 'Drag to resize the panes (← →; a double-click resets)'}
          @pointerdown=${(e) => this._drag(e)} @keydown=${(e) => this._splitKey(e)} @dblclick=${() => (this._narrow() ? this._setSideH(null) : this._setSide(null))}></div>
        ${this._pane('side', shown, sideW)}
      </div>
      ${statusLine(this)}
      ${this._keys ? keysView(this) : nothing}
      ${this._menu ? menuView(this, this._menu) : nothing}
      ${this._pop ? popView(this, this._pop) : nothing}
    </div>`;
  }

  _pane(pane, shown, width) {
    const views = shown.filter((v) => v.pane === pane);
    const active = this._active(pane);
    const n = this.dbg.findings;
    const worst = n.some((f) => f.severity === 'bad') ? 'bad' : n.some((f) => f.severity === 'warn') ? 'warn' : '';
    const sideH = pane === 'side' && this._prefs.sideH ? `;--side-h:${this._prefs.sideH * 100}%` : '';
    return html`<section class="pane ${pane}" style=${width ? `width:${width}px${sideH}` : ''} aria-label=${pane === 'main' ? 'Views' : 'Details'}>
      <div class="tabs" role="tablist">
        ${views.map((v) => html`<button class="tab" role="tab" aria-selected=${v.id === active ? 'true' : 'false'} data-view=${v.id}
            title=${`${v.title}${v.key ? ` (${v.key})` : ''}`} @click=${() => this.show(v.id)}
            @contextmenu=${(e) => { e.preventDefault(); this._menu = { x: e.clientX, y: e.clientY, title: v.title, items: [{ label: `Move to the ${pane === 'main' ? 'side' : 'main'} pane`, run: () => this.moveView(v.id) }] }; this._tick++; }}>
          ${v.icon ? html`<bx-icon name=${v.icon}></bx-icon>` : nothing}<span>${v.title}</span>
          ${v.id === 'findings' && n.length ? html`<span class="n ${worst}">${n.length}</span>` : nothing}
          ${v.id === 'analyses' && this.dbg.analyses.length ? html`<span class="n">${this.dbg.analyses.length}</span>` : nothing}
        </button>`)}
        <span class="sp"></span>
        ${active ? html`<button class="ib" title="Move this view to the ${pane === 'main' ? 'side' : 'main'} pane" aria-label="Move to the other pane" @click=${() => this.moveView(active)}>
          <bx-icon name=${pane === 'main' ? 'arrow-right' : 'arrow-left'}></bx-icon></button>` : nothing}
      </div>
      <div class="slot" data-pane=${pane}></div>
    </section>`;
  }

  _setSide(w) { this._prefs = { ...this._prefs, side: w || undefined }; savePrefs(this._prefs); this._tick++; }
  /** The stacked layout (under 1000 px, as on a phone): the side pane's share of the height, kept per viewer like the other sizes. */
  _narrow() { return (this.clientWidth || 1600) < 1000; }
  _setSideH(f) { this._prefs = { ...this._prefs, sideH: f ? Math.round(f * 1000) / 1000 : undefined }; savePrefs(this._prefs); this._tick++; }
  _dragH(e) {
    const side = this.renderRoot.querySelector('.pane.side'), body = this.renderRoot.querySelector('.body');
    if (!side || !body) return;
    e.preventDefault();
    const box = body.getBoundingClientRect();
    const target = e.currentTarget;
    target.setPointerCapture?.(e.pointerId);
    const frac = (ev) => Math.max(0.15, Math.min(0.85, (box.bottom - ev.clientY) / Math.max(1, box.height)));
    const move = (ev) => { side.style.setProperty('--side-h', `${frac(ev) * 100}%`); };
    const up = (ev) => {
      target.removeEventListener('pointermove', move); target.removeEventListener('pointerup', up); target.removeEventListener('pointercancel', up);
      this._setSideH(frac(ev));
    };
    target.addEventListener('pointermove', move); target.addEventListener('pointerup', up); target.addEventListener('pointercancel', up);
  }
  _drag(e) {
    if (e.button !== 0) return;
    if (this._narrow()) { this._dragH(e); return; }
    const side = this.renderRoot.querySelector('.pane.side');
    if (!side) return;
    e.preventDefault();
    const x0 = e.clientX, w0 = side.getBoundingClientRect().width;
    const target = e.currentTarget;
    target.setPointerCapture?.(e.pointerId);
    const move = (ev) => { side.style.width = `${Math.max(320, Math.min(this.clientWidth - 420, w0 - (ev.clientX - x0)))}px`; };
    const up = () => {
      target.removeEventListener('pointermove', move); target.removeEventListener('pointerup', up); target.removeEventListener('pointercancel', up);
      this._setSide(Math.round(side.getBoundingClientRect().width));
    };
    target.addEventListener('pointermove', move); target.addEventListener('pointerup', up); target.addEventListener('pointercancel', up);
  }
  _splitKey(e) {
    const side = this.renderRoot.querySelector('.pane.side');
    if (!side) return;
    if (this._narrow()) {
      const f = this._prefs.sideH || 0.46;
      if (e.key === 'ArrowUp' || e.key === 'ArrowDown') { this._setSideH(Math.max(0.15, Math.min(0.85, f + (e.key === 'ArrowUp' ? 0.05 : -0.05)))); e.preventDefault(); e.stopPropagation(); }
      return;
    }
    const w = side.getBoundingClientRect().width;
    if (e.key === 'ArrowLeft') { this._setSide(Math.round(Math.min(this.clientWidth - 420, w + 40))); e.preventDefault(); e.stopPropagation(); }
    if (e.key === 'ArrowRight') { this._setSide(Math.round(Math.max(320, w - 40))); e.preventDefault(); e.stopPropagation(); }
  }
  toggleTree() { this._prefs = { ...this._prefs, treeOff: !this._prefs.treeOff }; savePrefs(this._prefs); this._tick++; }

  /** For the UI harness: what is on screen, and how long each stage took. */
  testApi() {
    const d = this.dbg;
    const rel = (t) => (t === undefined ? null : Math.round(t - (this._openedAt ?? 0)));
    return {
      phase: d?.phase, error: d?.error, sel: d?.sel, cur: d?.cur, note: d?.note,
      timings: d ? { head: rel(d.t.head), index: rel(d.t.index), ready: rel(d.t.ready), steps: rel(d.t.steps), all: rel(d.t.all) } : {},
      calls: d?.calls.count, steps: d?.steps.list.length, findings: d?.findings.length, analyses: d?.analyses.length,
      views: Object.fromEntries([...this._views].map(([k, v]) => [k, { shown: !v.el.hidden, loading: v.loading, error: v.error, ms: v.ms }])),
      active: { main: this._active('main'), side: this._active('side') },
      view: (id) => this._views.get(id)?.handle?.test?.() ?? null,
      banners: this._banners,
      search: d ? { q: d.search.q, hits: d.search.hits.length, busy: d.search.busy } : null,
    };
  }
}

const safe = (f) => { try { return f(); } catch { return false; } };

/** What "Why?" asks about for a ref: an analysis's Target. */
function targetOf(ref, d, range) {
  const [k, id] = refParts(ref);
  const n = d.callOf(ref) || undefined;
  if (k === 'call') return { call: Number(id) };
  if (k === 'tool') return { tool: id, call: n };
  if (k === 'msg') return { msg: id, call: n };
  if (k === 'part') return range ? { part: id, start: range.start, end: range.end, call: n } : { part: id, call: n };
  return n ? { call: n } : {};
}

if (!customElements.get('bx-trace')) customElements.define('bx-trace', BxTrace);
