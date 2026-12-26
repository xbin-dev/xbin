/**
 * xb/rt-runtime.js — one native runtime: render scheduling, the shadow of
 * the tree the app shows, diffs to patches, event dispatch (with controlled
 * props), the xbin.native API and the messages to the app. The wire
 * contract is native/spec/tree.md; /vendor/xb-native.js wires a runtime to
 * the document (the app's message handler or a preview host).
 *
 * createRuntime({post, caps, state, schedule, document}):
 *   post(msg)      receives every runtime → app message (a fresh JSON-safe object)
 *   caps           what the app supports (default: the full vocabulary)
 *   state          the blob the app kept for this tile (xbin.native.state)
 *   schedule(fn)   run fn at the next frame (default: requestAnimationFrame,
 *                  with a 50 ms timer as a backstop; setTimeout 0 without rAF);
 *                  xbn.frame() flushes a pending render at once
 *   document       the document whose visibilityState xbn.visibility drives
 *   window         the window whose location.hash xbn.navigate sets (and
 *                  that hears its `hashchange`; default: none — no deep links)
 *   log            false: no console lines for diagnostics and errors (they
 *                  are messages either way)
 *   self           the tile's path (xbin.self): actions are checked against it
 *   events(cb)     subscribe to the document's event stream (xbin.events.on)
 *                  → an unsubscribe function; on('changed') listens there
 *                  when the app doesn't deliver `tile-changed` itself
 *
 * Two trees (targets): the main one — render(), the tile's screen — and,
 * when the app's caps list the feature "widget", the widget — widget(), a
 * card on the app's screens, drawn from a small vocabulary (VOCAB.widget).
 * Each has its own shadow, handlers, keys and message counter `n`; widget
 * messages carry target:"widget" (tree.md §13). Without the feature,
 * widget() does nothing and nothing about the main tree changes.
 *
 * The control kit (D350, tree.md §14–§17): with the wire feature `card` the
 * widget is a card of a mobile screen — the card vocabulary (VOCAB.card), its
 * box (xbin.native.card, xbn.card), its state (cardState); `store` — the app
 * keeps xbin.native.store (otherwise it lives in memory here); `changed` —
 * the app delivers `tile-changed` (xbn.changed; otherwise on('changed')
 * listens to the document's own event stream). ready() and on('refresh')
 * need no feature.
 *
 * What the app does when a tile's code asks (D421, D422; xb/calls.js): toast,
 * undo, haptic, choose, preview, contact, scan, addEvent — each a wire feature
 * of its own; without it the call rejects at once (haptic does nothing).
 */
import { VOCAB, fullCaps } from '/vendor/xb/vocab.js';
import { buildTree, Built } from '/vendor/xb/rt-build.js';
import { diff, cloneJSON } from '/vendor/xb/rt-diff.js';
import { MarkdownCache } from '/vendor/xb/rt-markdown.js';
import { moveRow, orderOps, ownEvent, rowsOf } from '/vendor/xb/rt-lists.js';
import { createMemoryStore, checkKey, jsonText } from '/vendor/xb/store-memory.js';
import { checkOpen } from '/vendor/xb/actions.js';
import { checkCall, UNDO_MAX } from '/vendor/xb/calls.js';

const own = (o, k) => o != null && Object.prototype.hasOwnProperty.call(o, k);
export const TREE_V = 1;
const STATE_MAX = 64 << 10;
// The horizontal size classes a screen comes in (xbin.native.width).
const WIDTHS = ['compact', 'regular'];
// The wire feature an app lists for the one tile it shows as the person's
// workspace agent (tree.md §8) — like `widget`, not a vocabulary feature.
const AGENT_FEATURE = 'agent';
// D350's wire features (tree.md §8): the app shows kit cards, keeps the
// per-tile store, delivers `tile-changed` itself.
const CARD_FEATURE = VOCAB.card.feature;
const STORE_FEATURE = 'store';
const CHANGED_FEATURE = 'changed';
// D420's: `open` takes http, mailto, tel and sms addresses too
const SCHEMES_FEATURE = 'open.schemes';
// cardState's states, and meta's live marks (D313)
const CARD_STATES = ['loading', 'error', 'empty'];
const LIVE_MARKS = ['work', 'agent', 'needs'];

// normalizeCard(c) → a card's box {span, rows, cols?, width?, height?} with
// what is valid in c, or null (tree.md §15).
export function normalizeCard(c) {
  if (!c || typeof c !== 'object') return null;
  const int = (v, lo, hi) => Number.isInteger(v) && v >= lo && v <= hi;
  const span = int(c.span, VOCAB.card.span.min, VOCAB.card.span.max) ? c.span : null;
  const rows = c.rows === 'auto' || int(c.rows, VOCAB.card.rows.min, VOCAB.card.rows.max) ? c.rows : null;
  if (span == null || rows == null) return null;
  const out = { span, rows };
  if (int(c.cols, 1, 64)) out.cols = c.cols;
  for (const f of ['width', 'height']) if (typeof c[f] === 'number' && Number.isFinite(c[f]) && c[f] >= 0) out[f] = c[f];
  // the reader's text size (1 at the default) and the box the card grows to
  // at it (D350's second round): a card shows fewer things at large text
  if (typeof c.textScale === 'number' && Number.isFinite(c.textScale) && c.textScale > 0 && c.textScale <= 8) {
    out.textScale = c.textScale;
    if (int(c.grownRows, 1, 64)) out.grownRows = c.grownRows;
    if (typeof c.grownHeight === 'number' && Number.isFinite(c.grownHeight) && c.grownHeight >= 0) out.grownHeight = c.grownHeight;
  }
  return out;
}
// The size class an app before cards tells a widget of a card that wide.
const sizeOfSpan = (span) => (span <= 2 ? 'small' : 'wide');

// Which props each primitive's events report (controlled state), from the vocabulary.
const REPORTED = {};
for (const [name, p] of Object.entries(VOCAB.prims)) {
  const set = new Set();
  for (const ev of Object.values(p.events)) if (ev.reports) set.add(ev.reports.prop);
  REPORTED[name] = set;
}

export function normalizeCaps(c) {
  if (!c || typeof c !== 'object' || !c.prims) return fullCaps();
  const out = { v: Number(c.v) || VOCAB.v, renderer: String(c.renderer ?? ''), app: c.app ?? null,
    prims: { ...c.prims }, features: Array.isArray(c.features) ? [...c.features] : [] };
  if (VOCAB.widget.sizes.includes(c.widgetSize)) out.widgetSize = c.widgetSize;
  if (WIDTHS.includes(c.width)) out.width = c.width;
  const card = normalizeCard(c.card);
  if (card) out.card = card;
  return out;
}

function defaultSchedule(fn) {
  let done = false;
  const once = () => { if (!done) { done = true; fn(); } };
  if (typeof requestAnimationFrame === 'function') { requestAnimationFrame(once); setTimeout(once, 50); }
  else setTimeout(once, 0);
}

export function createRuntime(opts = {}) {
  const post = typeof opts.post === 'function' ? opts.post : () => {};
  const caps = normalizeCaps(opts.caps);
  const schedule = typeof opts.schedule === 'function' ? opts.schedule : defaultSchedule;
  const doc = opts.document || null;
  const win = opts.window || null;
  const log = opts.log !== false && typeof console !== 'undefined';
  const self = typeof opts.self === 'string' ? opts.self : '';
  const subscribe = typeof opts.events === 'function' ? opts.events : null;
  let state = opts.state === undefined ? null : cloneJSON(opts.state);

  const md = new MarkdownCache();
  // One per tree: the main one (render) and the widget (widget(), only when
  // the app's caps list the "widget" feature).
  const target = (name) => ({
    name, // null (main) | 'widget'
    tree: null, // the shadow: what the app shows (reported controlled values included)
    nodes: new Map(), // k -> shadow node
    own: new Map(), // k -> the tile's own key of that node (rt-lists.js)
    handlers: new Map(), // k -> {type: fn}
    pending: false,
    value: undefined,
    n: 0, // tree messages sent for this tree (mount/patch carry it)
    sentAt: new Map(), // `${k}\0${prop}` -> n of the patch that last set a controlled prop
    told: new Map(), // k -> {prop: value}: reported since the render that waits was made (keepTold)
  });
  const main = target(null);
  const wdg = target('widget');
  const widgetOn = caps.features.includes(VOCAB.widget.feature);
  // D350: the widget is a card of a mobile screen (the card vocabulary, a box)
  const cardOn = widgetOn && caps.features.includes(CARD_FEATURE);
  const targetOf = (t) => (t === undefined || t === null || t === '' ? main : t === 'widget' && widgetOn ? wdg : null);
  let card = cardOn ? caps.card ?? null : null;
  let widgetSize = caps.widgetSize ?? (card ? sizeOfSpan(card.span) : VOCAB.widget.sizes[0]);
  const cardListeners = new Set();
  const changedListeners = new Set();
  const refreshListeners = new Set();
  let unsubscribeEvents = null;
  let readySent = false;
  // the store: the app's (the wire feature `store`), else this runtime's memory
  const storeOn = caps.features.includes(STORE_FEATURE);
  const memoryStore = storeOn ? null : createMemoryStore();
  const changedOn = caps.features.includes(CHANGED_FEATURE);
  const sizeListeners = new Set();
  let width = caps.width ?? null; // null: the app doesn't say (an older app, a preview)
  const widthListeners = new Set();
  // The app shows this tile as the person's workspace agent (the wire feature
  // "agent", D233): xbin.native.agent(msg) asks the app's chrome, xbn.agent(msg)
  // is what the chrome tells the tile.
  const agentOn = caps.features.includes(AGENT_FEATURE);
  const agentListeners = new Set();
  let building = null; // the target a flush is building: its diag/error messages name it
  let scheduled = false;
  const seen = new Set();
  const diagnostics = [];
  const calls = new Map();
  let callSeq = 0;
  // The undos the app may ask for (xbn.undo): id -> fn. The ids are this
  // runtime's own: one an earlier runtime of the tile gave names nothing here.
  const undos = new Map();
  let undoSeq = 0;
  const undoTag = Math.random().toString(36).slice(2, 8) || '0';
  let visibility = 'visible';

  const send = (m) => {
    try { post(m); } catch (e) { if (typeof console !== 'undefined') console.error('[xb-native] post failed', e); }
  };
  const once = (key) => {
    if (seen.has(key)) return false;
    if (seen.size >= 10000) seen.clear(); // a tile that invents new invalid values forever
    seen.add(key);
    return true;
  };
  const tagged = (m) => { if (building?.name) m.target = building.name; return m; };
  function diag(level, code, message, where = '') {
    if (!once(`d\0${building?.name ?? ''}\0${code}\0${message}\0${where}`)) return;
    const d = tagged({ op: 'diag', level, code, message, where });
    if (diagnostics.length < 1000) diagnostics.push(d);
    if (log) {
      const line = `[xb-native] ${message}${where ? ` (${where})` : ''}`;
      if (level === 'error') console.error(line); else if (level === 'warn') console.warn(line); else console.info(line);
    }
    send(d);
  }
  function unsupported(message, where = '') {
    if (!once(`u\0${building?.name ?? ''}\0${message}\0${where}`)) return;
    send(tagged({ op: 'error', kind: 'unsupported', message, where }));
  }
  function fail(kind, e, where = '') {
    const message = String(e?.message ?? e);
    if (log) console.error(`[xb-native] ${kind}: ${message}${where ? ` (${where})` : ''}`, e);
    const m = tagged({ op: 'error', kind, message, where });
    if (e?.stack) m.stack = String(e.stack);
    send(m);
  }
  const reuse = () => (opts.reuse === false ? null : new Built()); // (false: a test's comparison)
  const env = { caps, diag, unsupported, md, self, built: reuse() };
  // the widget's own markdown cache: a build evicts what it did not touch;
  // its vocabulary is a card's with the `card` feature, else rev 1's list —
  // where a kit primitive the app doesn't know is unsupported (§15)
  const widgetEnv = { ...env, md: new MarkdownCache(), built: reuse(), allow: cardOn ? VOCAB.card.prims : VOCAB.widget.prims,
    kit: VOCAB.card.prims, cards: cardOn };

  function renderTo(T, v) {
    T.value = v;
    T.told.clear();
    T.pending = true;
    if (!scheduled) { scheduled = true; schedule(flush); }
  }
  const render = (v) => renderTo(main, v);
  // widget(v): the widget tree — dropped (silently) unless the app shows widgets.
  function widget(v) { if (widgetOn) renderTo(wdg, v); }

  // flush(): render what is pending now (the main tree, then the widget);
  // returns the tree message sent (the main tree's first), or null.
  function flush() {
    scheduled = false;
    const a = flushTarget(main);
    const b = widgetOn ? flushTarget(wdg) : null;
    return a ?? b;
  }
  function flushTarget(T) {
    if (!T.pending) return null;
    T.pending = false;
    const v = T.value;
    T.value = undefined;
    let built;
    const e$ = T === wdg ? widgetEnv : env;
    building = T;
    try {
      e$.md.begin();
      try { built = buildTree(v, e$); } catch (e) { fail('exception', e); return null; }
      e$.md.end();
    } finally { building = null; }
    if (T.told.size) keepTold(T, built.root, e$);
    T.handlers = built.handlers;
    // (kept from render to render: a pick may name a row that a patch on its way takes out)
    if (T.own.size > 4 * built.own.size + 10000) T.own = built.own; else for (const [k, v] of built.own) T.own.set(k, v);
    const root = built.root;
    const tgt = T.name ? { target: T.name } : {};
    let msg;
    if (!T.tree || T.tree.k !== root.k || T.tree.t !== root.t) {
      msg = { op: 'mount', ...tgt, v: TREE_V, n: ++T.n, root };
    } else {
      const ops = diff(T.tree, root);
      if (!ops.length) { adopt(T, root); return null; }
      msg = { op: 'patch', ...tgt, n: ++T.n, ops };
      for (const op of ops) {
        if (op[0] !== 'set') continue;
        const t = T.nodes.get(op[1])?.t; // a set targets a node kept from the old tree
        for (const prop of Object.keys(op[2])) if (REPORTED[t]?.has(prop)) T.sentAt.set(`${op[1]}\0${prop}`, T.n);
      }
    }
    adopt(T, root);
    const out = cloneJSON(msg); // the shadow keeps changing; the message must not
    send(out);
    return out;
  }
  // keepTold(T, root): a render is made before the frame that sends it, and a
  // person types in between. What the tile was told since, and heard, its
  // template could not know: that value stands, or the older one would go out
  // as a reset — ". " of "Draft. " was taken back an instant after it was
  // typed, and stayed gone where no other render followed (2026-12-26). A tile
  // that wants another value renders again, and that render is newer. Another
  // control in the same place (a form that got a line more) keeps its own.
  function keepTold(T, root, e$) {
    const walk = (x) => {
      const told = T.told.get(x.k), was = told && T.nodes.get(x.k);
      if (was && was.t === x.t && x.p && ['label', 'title', 'kind'].every((p) => was.p?.[p] === x.p[p])) {
        for (const prop of Object.keys(told)) if (own(x.p, prop)) { x.p[prop] = cloneJSON(told[prop]); e$.built?.touch(x.k); }
      }
      for (const c of x.c || []) walk(c);
    };
    walk(root);
    T.told.clear();
  }
  function adopt(T, root) {
    T.tree = root;
    T.nodes = new Map();
    const walk = (x) => { T.nodes.set(x.k, x); for (const c of x.c || []) walk(c); };
    walk(root);
    for (const key of T.sentAt.keys()) if (!T.nodes.has(key.slice(0, key.indexOf('\0')))) T.sentAt.delete(key);
  }

  // xbn.event(k, type, payload, n?, target?) — the app reports a user action
  // on node k of the main tree, or (target "widget") of the widget. A payload
  // value for a controlled prop updates the shadow first (so an unchanged
  // re-render sends nothing back), unless the app says (n) it produced the
  // event before it applied the patch that last set that prop.
  function event(k, type, payload, seenN, targetName) {
    const T = targetOf(targetName);
    if (!T) return false;
    const pl = payload && typeof payload === 'object' ? payload : {};
    const node = T.nodes.get(k);
    if (node) {
      const rep = VOCAB.prims[node.t]?.events?.[type]?.reports;
      if (rep && own(node.p, rep.prop)) {
        const v = own(rep, 'value') ? rep.value : pl[rep.from || rep.prop];
        const stale = typeof seenN === 'number' && (T.sentAt.get(`${k}\0${rep.prop}`) ?? 0) > seenN;
        if (v !== undefined && !stale) {
          node.p[rep.prop] = cloneJSON(v);
          (T === wdg ? widgetEnv : env).built?.touch(k);
          if (T.pending && typeof T.handlers.get(k)?.[type] === 'function') T.told.set(k, { ...T.told.get(k), [rep.prop]: v });
        }
      }
    }
    const list = node?.t === 'list' ? node : null; // (its rows by key: rt-lists.js)
    if (list && type === 'move') { (T === wdg ? widgetEnv : env).built?.touch(k); if (!moved(T, list, pl, seenN)) return false; }
    const h = T.handlers.get(k)?.[type];
    if (typeof h !== 'function') return false;
    const given = list ? ownEvent(type, pl, T.own) : pl;
    const ev = { type, value: given.value, ...given };
    try {
      const r = h(ev);
      if (r && typeof r.then === 'function') r.then(null, (e) => fail('uncaught', e, `@${type} on ${k}`));
    } catch (e) { fail('uncaught', e, `@${type} on ${k}`); }
    return true;
  }

  // moved(T, list, {key, before}, seenN): the app dropped a row and shows it
  // there already, so the shadow follows — the next render then sends only
  // what differs from what the person sees, and a tile that keeps its old
  // order puts the row back. A patch that crossed the drop on its way (n)
  // counted its places in the other order: the list's order is said again.
  // → whether the row is still there (the tile hears of no other).
  function moved(T, list, pl, seenN) {
    const there = rowsOf(list).some((r) => r.k === pl.key);
    if (there) moveRow(list, pl.key, pl.before ?? null);
    if (typeof seenN === 'number' && seenN < T.n) {
      const ops = orderOps(list);
      if (ops.length) send({ op: 'patch', ...(T.name ? { target: T.name } : {}), n: ++T.n, ops });
    }
    return there;
  }

  function setVisibility(s) {
    visibility = s === 'hidden' ? 'hidden' : 'visible';
    if (!doc) return;
    try {
      Object.defineProperty(doc, 'visibilityState', { configurable: true, get: () => visibility });
      Object.defineProperty(doc, 'hidden', { configurable: true, get: () => visibility === 'hidden' });
    } catch { /* a document that refuses the override keeps its own state */ }
    try { if (typeof doc.dispatchEvent === 'function' && typeof Event === 'function') doc.dispatchEvent(new Event('visibilitychange')); } catch { /* no events here */ }
  }

  // xbn.navigate(hash) — the app opens a deep link into the native view (its
  // URL's fragment, `#c=42`): location.hash becomes `hash` and `hashchange`
  // fires, also when it is the hash already (the user asked to go there
  // again). The first fragment needs no call: the app loads the runtime
  // document with it, so a tile reads location.hash as it starts.
  function navigate(hash) {
    const loc = win?.location;
    if (!loc) return false;
    let h = String(hash ?? '');
    if (h && !h.startsWith('#')) h = `#${h}`;
    if (h === '#') h = '';
    const oldURL = String(loc.href);
    const newURL = oldURL.split('#')[0] + h;
    const hist = win.history;
    if (hist && typeof hist.replaceState === 'function') {
      try { hist.replaceState(hist.state ?? null, '', newURL); } catch {
        // a document that refuses the rewrite: the browser fires hashchange
        // itself when the hash changes
        if ((loc.hash || '') !== h) { try { loc.hash = h; } catch { return false; } return true; }
      }
    } else {
      try { loc.hash = h; } catch { return false; } // no history (node): a plain URL
    }
    try {
      let ev;
      if (typeof HashChangeEvent === 'function') ev = new HashChangeEvent('hashchange', { oldURL, newURL });
      else { ev = new Event('hashchange'); Object.defineProperties(ev, { oldURL: { value: oldURL }, newURL: { value: newURL } }); }
      if (typeof win.dispatchEvent === 'function') win.dispatchEvent(ev);
    } catch (e) { fail('uncaught', e, 'hashchange'); }
    return true;
  }

  function resolve(id, v, error) {
    const c = calls.get(id);
    if (!c) return false;
    calls.delete(id);
    if (error != null && error !== false) c.reject(new Error(String(error)));
    else c.resolve(v);
    return true;
  }

  function call(what, args) {
    const id = `c${++callSeq}`;
    return new Promise((res, rej) => {
      calls.set(id, { resolve: res, reject: rej });
      send({ op: 'call', id, what, args });
    });
  }

  // ask(what, args) — one of D421's calls: its feature, its arguments
  // checked (xb/calls.js; the app checks them again), then the message.
  const refused = (what, why) => Promise.reject(new Error(`xbin.native.${what}: ${why}`));
  const cannot = 'this version of the app can\'t do it (update the app)';
  function ask(what, args) {
    if (!caps.features.includes(what)) return refused(what, cannot);
    const c = checkCall(what, args, { self });
    return c.error ? refused(what, c.error) : call(what, c.ok);
  }

  // keepUndo(fn) → its id: at most UNDO_MAX wait, the oldest goes first.
  function keepUndo(fn) {
    const id = `u${undoTag}.${++undoSeq}`;
    undos.set(id, fn);
    while (undos.size > UNDO_MAX) undos.delete(undos.keys().next().value);
    return id;
  }

  // xbn.undo(id) — the person asked for it: a toast's button, a shake, three
  // fingers, ⌘Z. It runs once, whichever way; returns whether it ran.
  function undo(id) {
    const fn = undos.get(id);
    if (!fn) return false;
    undos.delete(id);
    try {
      const r = fn();
      if (r && typeof r.then === 'function') r.then(null, (e) => fail('uncaught', e, 'undo'));
    } catch (e) { fail('uncaught', e, 'undo'); }
    return true;
  }

  // xbn.widgetSize(size) — the app shows the widget at another size class.
  function setWidgetSize(size) {
    if (!widgetOn || !VOCAB.widget.sizes.includes(size) || size === widgetSize) return false;
    widgetSize = size;
    for (const fn of [...sizeListeners]) {
      try {
        const r = fn(size);
        if (r && typeof r.then === 'function') r.then(null, (e) => fail('uncaught', e, 'widgetsize listener'));
      } catch (e) { fail('uncaught', e, 'widgetsize listener'); }
    }
    return true;
  }

  // xbn.width(w) — the screen the tile is drawn on changed width class.
  function setWidth(w) {
    if (!WIDTHS.includes(w) || w === width) return false;
    width = w;
    for (const fn of [...widthListeners]) {
      try {
        const r = fn(w);
        if (r && typeof r.then === 'function') r.then(null, (e) => fail('uncaught', e, 'width listener'));
      } catch (e) { fail('uncaught', e, 'width listener'); }
    }
    return true;
  }

  // xbn.agent(msg) — the app's chrome tells the workspace agent's view
  // something ({type: 'xbin:agent-context', tile | screen}: what it was
  // opened about). Only where the app listed the feature.
  function agentMessage(msg) {
    if (!agentOn || !msg || typeof msg !== 'object') return false;
    const m = cloneJSON(msg);
    for (const fn of [...agentListeners]) {
      try {
        const r = fn(m);
        if (r && typeof r.then === 'function') r.then(null, (e) => fail('uncaught', e, 'agent listener'));
      } catch (e) { fail('uncaught', e, 'agent listener'); }
    }
    return agentListeners.size > 0;
  }

  // fire(set, value, what): each listener, an error reported as uncaught.
  function fire(set, value, what) {
    for (const fn of [...set]) {
      try {
        const r = fn(value);
        if (r && typeof r.then === 'function') r.then(null, (e) => fail('uncaught', e, `${what} listener`));
      } catch (e) { fail('uncaught', e, `${what} listener`); }
    }
    return set.size > 0;
  }

  // xbn.card(box) — the app shows the card at another box (D350, §15): the
  // tile hears on('card'); a change of size class is a `widgetsize` too.
  function setCard(box) {
    if (!cardOn) return false;
    const b = normalizeCard(box);
    if (!b || JSON.stringify(b) === JSON.stringify(card)) return false;
    card = b;
    fire(cardListeners, cloneJSON(b), 'card');
    setWidgetSize(sizeOfSpan(b.span));
    return true;
  }

  // xbn.changed({keys}) — the tile's backend said its data changed (the
  // `tile-changed` event, D349; tree.md §17); the tile hears on('changed').
  const changedData = (d) => ({ keys: Array.isArray(d?.keys) ? d.keys.filter((k) => typeof k === 'string').slice(0, 32) : [] });
  const changed = (d) => fire(changedListeners, changedData(d), 'changed');
  // Without the app's delivery, the document's own event stream (a preview,
  // an app before D350 — which has no xbn.changed to call).
  function listenForChanged() {
    if (changedOn || unsubscribeEvents || !subscribe) return;
    try {
      unsubscribeEvents = subscribe((e) => {
        if (e?.type === 'tile-changed' && (!self || e.component === self)) changed(e.data);
      }) || (() => {});
    } catch { unsubscribeEvents = null; }
  }

  // xbn.refresh(reason) — the card (or the screen of cards) is to refresh:
  // the person pulled the screen, or an action's call asked for it (§14).
  const refresh = (reason) => fire(refreshListeners, { reason: reason === 'action' ? 'action' : 'pull' }, 'refresh');

  // The store (§16): the app's through {op:"call", what:"store"}, else memory.
  const storeCall = (req) => (storeOn ? call('store', req) : memoryStore.handle(req));
  const store = {
    get(key) { try { checkKey(key); } catch (e) { return Promise.reject(e); } return storeCall({ op: 'get', key }); },
    set(key, value) {
      let text;
      try { checkKey(key); text = jsonText(value); } catch (e) { return Promise.reject(e); }
      return storeCall({ op: 'set', key, value: JSON.parse(text) }).then(() => undefined);
    },
    delete(key) { try { checkKey(key); } catch (e) { return Promise.reject(e); } return storeCall({ op: 'delete', key }).then((x) => x === true); },
    keys(prefix = '') { return storeCall({ op: 'keys', prefix: String(prefix ?? '') }).then((x) => (Array.isArray(x) ? x : [])); },
  };

  const native = {
    caps,
    get state() { return state; },
    // the size class the app shows the widget at: "small" (one column) | "wide" (two)
    get widgetSize() { return widgetSize; },
    // the screen's horizontal size class: "compact" (a phone) | "regular"
    // (an iPad) — null when the app doesn't say
    get width() { return width; },
    // the card's box {span, rows, cols, width, height} (D350) — null where
    // the app shows this tile's widget as no card of the kit (or none)
    get card() { return card ? cloneJSON(card) : null; },
    // on('widgetsize' | 'width' | 'agent' | 'card' | 'changed' | 'refresh', fn(value)) → an unsubscribe function
    on(type, fn) {
      const set = { widgetsize: sizeListeners, width: widthListeners, agent: agentListeners, card: cardListeners,
        changed: changedListeners, refresh: refreshListeners }[type];
      if (!set) throw new Error(`xbin.native.on: unknown event ${JSON.stringify(type)} (widgetsize, width, agent, card, changed, refresh)`);
      if (typeof fn !== 'function') throw new Error('xbin.native.on: the listener must be a function');
      set.add(fn);
      if (type === 'changed') listenForChanged();
      return () => {
        set.delete(fn);
        if (type === 'changed' && !set.size && unsubscribeEvents) { try { unsubscribeEvents(); } catch { /* gone */ } unsubscribeEvents = null; }
      };
    },
    // ready(): the tile shows real data now (D350, §17) — the app swaps a
    // kept copy for the trees rendered so far (a diff by key: what didn't
    // change doesn't move). Once per runtime; pending renders go first.
    ready() {
      if (readySent) return;
      readySent = true;
      flush();
      send({ op: 'ready' });
    },
    // cardState({state, text}): the app draws the card in its own look for
    // `loading`, `error` or `empty` (with `text`), over the tile's tree;
    // null or {} clears it. Only where the app shows kit cards.
    cardState(o = {}) {
      if (!cardOn) return;
      const st = o && typeof o === 'object' ? o.state : o;
      const m = { op: 'cardState', state: CARD_STATES.includes(st) ? st : null };
      if (m.state && o && typeof o.text === 'string' && o.text) m.text = o.text.slice(0, 200);
      send(m);
    },
    store,
    supports(name, rev = 1) {
      if (own(caps.prims, name)) return caps.prims[name] >= rev;
      return caps.features.includes(name);
    },
    meta(m = {}) {
      const o = { op: 'meta' };
      for (const f of ['title', 'icon', 'badge']) if (m[f] !== undefined) o[f] = m[f] === null ? null : String(m[f]);
      // the live mark on the card's title bar and the tile's bar (D313, D350)
      if (m.live !== undefined) o.live = LIVE_MARKS.includes(m.live) ? m.live : null;
      send(o);
    },
    copy: (text) => call('copy', { text: String(text ?? '') }),
    share(o = {}) {
      const args = {};
      for (const f of ['text', 'url', 'file']) if (o[f] != null) args[f] = String(o[f]);
      return call('share', args);
    },
    // open(url): a page, a draft, a call, a message — in the system's own app,
    // where the person sends or calls, or doesn't (D420; xb/actions.js checkOpen)
    open(url) {
      const o = checkOpen(String(url ?? ''));
      const all = caps.features.includes(SCHEMES_FEATURE);
      if (!all && o.scheme !== 'https') return refused('open', o.error && /^https:\/\//i.test(String(url)) ? o.error : 'https URLs only');
      return o.error ? refused('open', o.error) : call('open', { url: o.url });
    },
    // toast({text, action, undo, icon, tone, seconds}) → 'action' | 'gone' |
    // 'replaced': a bar at the foot of the screen for a moment. `undo`, a
    // function, is its button and the system's undo too (undo()): it runs once.
    toast(o = {}) {
      const fn = typeof o?.undo === 'function' ? o.undo : null;
      const c = checkCall('toast', { ...(o && typeof o === 'object' ? o : {}), undo: undefined });
      if (!caps.features.includes('toast')) return refused('toast', cannot);
      if (c.error) return refused('toast', c.error);
      const id = fn ? keepUndo(fn) : undefined;
      return ask('toast', { ...o, undo: id }).then((how) => {
        if (how === 'action' && id) undo(id); // (the app asked for it already: once)
        return how === 'action' || how === 'replaced' ? how : 'gone';
      });
    },
    // undo(label, fn) → a function that withdraws it: the system's "Undo
    // <label>" (a shake, three fingers, ⌘Z) while the tile's screen is open.
    undo(label, fn) {
      if (typeof fn !== 'function') throw new Error('xbin.native.undo: (label, fn), fn a function');
      if (!caps.features.includes('undo')) throw new Error(`xbin.native.undo: ${cannot}`);
      const c = checkCall('undo', { id: 'x', label });
      if (c.error) throw new Error(`xbin.native.undo: ${c.error}`);
      const id = keepUndo(fn);
      const none = () => {}; // an app that refuses (the tile isn't in front): there is nothing to undo with
      call('undo', { id, label: c.ok.label }).then(null, () => { undos.delete(id); });
      return () => { if (undos.delete(id)) call('undo', { id, drop: true }).then(none, none); };
    },
    // haptic(kind): a tap in the hand; nothing to wait for, nothing without it.
    haptic(kind) {
      if (!caps.features.includes('haptic')) return;
      const c = checkCall('haptic', { kind });
      if (c.error) { diag('warn', 'bad-value', `xbin.native.haptic: ${c.error}`); return; }
      send({ op: 'call', id: `c${++callSeq}`, what: 'haptic', args: c.ok });
    },
    // choose({title, message, options, cancel}) → the chosen option's id, or null
    choose: (o) => ask('choose', o),
    // preview(files, index) → true when the app's viewer shows them
    preview: (files, index) => ask('preview', { files, index }),
    // contact({kind, multiple}) → [{name, value}], or null
    contact: (o) => ask('contact', o),
    // scan() → {text, format}, or null
    scan: () => ask('scan', {}),
    // addEvent({title, start, end, allDay, location, notes, url}) → 'saved' | 'cancelled'
    addEvent: (o) => ask('addEvent', o),
    // agent(msg): the workspace agent's view asks the app's chrome to show
    // something of its own — an approval or a change set by id, one of the
    // person's sessions, a panel (the messages of docs/protocol/delegation.md
    // §The chrome: {type: 'xbin:agent-open-request', id}, …). It can only
    // ask: the app reads what it shows from xbind, and nothing here decides.
    // Rejects where the app doesn't show this tile as an agent.
    agent(msg) {
      if (!agentOn) return Promise.reject(new Error('xbin.native.agent: this app does not show the tile as a workspace agent'));
      if (!msg || typeof msg !== 'object' || typeof msg.type !== 'string') return Promise.reject(new Error('xbin.native.agent: a message {type, …}'));
      return call('agent', { msg: cloneJSON(msg) });
    },
    saveState(obj) {
      const c = cloneJSON(obj ?? null);
      if ((JSON.stringify(c) ?? '').length > STATE_MAX) throw new Error('xbin.native.saveState: the state is over 64 KiB');
      state = c;
      send({ op: 'state', state: c });
    },
  };

  // remount(target?): the app lost its copy of a tree (a recreated view, a
  // patch it could not apply) — send it again as a mount.
  function remount(targetName) {
    const T = targetOf(targetName);
    if (!T) return false;
    flush();
    if (!T.tree) return false;
    const out = cloneJSON({ op: 'mount', ...(T.name ? { target: T.name } : {}), v: TREE_V, n: ++T.n, root: T.tree });
    send(out);
    return true;
  }

  const xbn = {
    event,
    visibility: setVisibility,
    resolve,
    frame: () => flush() !== null,
    remount,
    widgetSize: setWidgetSize,
    width: setWidth,
    navigate,
    agent: agentMessage,
    card: setCard,
    changed,
    refresh,
    undo,
  };

  return {
    render, widget, flush, xbn, native, diagnostics,
    get tree() { return main.tree ? { v: TREE_V, root: cloneJSON(main.tree) } : null; },
    get widgetTree() { return wdg.tree ? { v: TREE_V, root: cloneJSON(wdg.tree) } : null; },
    get pending() { return main.pending || wdg.pending; },
    get visibility() { return visibility; },
    get readySent() { return readySent; },
    // the memory store's contents (tests), null when the app keeps the store
    get storeDump() { return memoryStore ? memoryStore.dump() : null; },
    get reused() { return env.built?.reused ?? 0; }, // how often a kept template gave its nodes again (tests)
    get markdownStats() { return { ...md.stats }; },
    // uncaught(e, where): report an error thrown outside a render or handler.
    uncaught: (e, where) => fail('uncaught', e, where),
    moduleError: (e, where) => fail('module', e, where),
  };
}
