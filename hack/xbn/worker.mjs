// hack/xbn/worker.mjs — runs one tile native.js in a worker thread against a
// scripted `xbin` stub, on a virtual clock, and posts back the rendered tree.
// Started by node.mjs (runNative); workerData: {entry, data, steps, caps, state, widget, agent, card, store}.
// See node.mjs for the data/steps formats.
import { workerData, parentPort } from 'node:worker_threads';
import { pathToFileURL } from 'node:url';
import { installHooks } from './hooks.mjs';
import { selectKey, findNode } from './select.mjs';
import { VOCAB, fullCaps } from '../../web/xb/vocab.js';

installHooks();
// (after the hooks: these import /vendor/ modules)
const { runAction, actionOf, actionEvent } = await import('/vendor/xb/actions.js');
const { createMemoryStore } = await import('/vendor/xb/store-memory.js');
const { CALLS, checkCall } = await import('/vendor/xb/calls.js');

const { entry, data = {}, steps = [], state, widget, agent, card, store } = workerData;
// Without caps of its own a run plays the newest app: the whole vocabulary,
// and what the app does when a tile's code asks (D421, xb/calls.js).
const given = workerData.caps ?? (() => { const c = fullCaps(); return { ...c, features: [...c.features, ...CALLS] }; })();
// widget: the run plays an app that shows widgets (caps list the feature;
// widgetSize is the initial size class) — the widget tree comes back too.
const caps0 = widget ? (() => {
  const c = given;
  const features = [...new Set([...(c.features || []), VOCAB.widget.feature])];
  return { ...c, features, widgetSize: VOCAB.widget.sizes.includes(widget) ? widget : c.widgetSize ?? 'small' };
})() : given;
// agent: the run plays the app showing this tile as the person's workspace
// agent (D233): the caps list the wire feature "agent".
const caps1 = agent ? { ...caps0, features: [...new Set([...(caps0.features || []), 'agent'])] } : caps0;
// card: the run plays an app that shows the kit's cards (D350, tree.md §15):
// the caps list the wire features widget and card, with the card's box (and
// the size class an app before cards would say); store (a seed object, or
// true): the app keeps xbin.native.store — answered here from memory, seeded,
// its contents back as r.store.
const caps = (() => {
  if (!card && !store) return caps1;
  const c = caps1;
  const features = new Set(c.features || []);
  const out = { ...c };
  if (card) {
    features.add(VOCAB.widget.feature); features.add(VOCAB.card.feature);
    out.card = card;
    out.widgetSize = card.span <= 2 ? 'small' : 'wide';
  }
  if (store) features.add('store');
  out.features = [...features];
  return out;
})();
const appStore = store ? createMemoryStore({ seed: typeof store === 'object' ? store : null }) : null;
const own = (o, k) => o != null && Object.prototype.hasOwnProperty.call(o, k);
const realImmediate = setImmediate;
let activity = 0;

// ── the virtual clock: Date, timers and rAF only move when a step waits ──────
let now = Number(data.now ?? Date.UTC(2026, 0, 1, 12));
const RealDate = Date;
class VirtualDate extends RealDate {
  constructor(...a) { if (a.length === 0) super(now); else super(...a); }
  static now() { return now; }
}
globalThis.Date = VirtualDate;
if (data.tz) process.env.TZ = data.tz;

const timers = new Map();
let timerSeq = 0;
const addTimer = (fn, ms, args, every) => {
  const id = ++timerSeq;
  const d = Math.max(0, Number(ms) || 0);
  timers.set(id, { id, due: now + d, fn, args, every: every ? Math.max(1, d) : 0 });
  return id;
};
globalThis.setTimeout = (fn, ms, ...args) => addTimer(fn, ms, args, false);
globalThis.setInterval = (fn, ms, ...args) => addTimer(fn, ms, args, true);
globalThis.clearTimeout = globalThis.clearInterval = (id) => { timers.delete(id); };
globalThis.requestAnimationFrame = (fn) => addTimer(() => fn(now), 0, [], false);
globalThis.cancelAnimationFrame = (id) => { timers.delete(id); };

function nextTimer(limit) {
  let best = null;
  for (const t of timers.values()) if (t.due <= limit && (!best || t.due < best.due || (t.due === best.due && t.id < best.id))) best = t;
  return best;
}
function runTimer(t) {
  if (t.every) t.due += t.every; else timers.delete(t.id);
  activity++;
  try { if (typeof t.fn === 'function') t.fn(...t.args); } catch (e) { rt.uncaught(e, 'timer'); }
}

// ── the document and the xbin stub ───────────────────────────────────────────
const self = String(data.self ?? 'apps/tile');
const metas = { 'xbin-component': self, 'xbin-sandbox': 'allow-scripts allow-downloads', 'xbin-native': '1', 'xbin-frame-token': 'node-runner' };
const docListeners = new Map();
globalThis.window = globalThis;
globalThis.location = new URL(`https://xbin.test/c/${self}/${data.hash ? `#${String(data.hash).replace(/^#/, '')}` : ''}`);
// the window's own events (hashchange): node's globalThis is no EventTarget
const winListeners = new Map();
globalThis.addEventListener ??= (type, fn) => { if (!winListeners.has(type)) winListeners.set(type, new Set()); winListeners.get(type).add(fn); };
globalThis.removeEventListener ??= (type, fn) => { winListeners.get(type)?.delete(fn); };
globalThis.dispatchEvent ??= (ev) => { for (const fn of [...(winListeners.get(ev.type) || [])]) fn(ev); return true; };
globalThis.document = {
  visibilityState: 'visible',
  hidden: false,
  baseURI: pathToFileURL(entry).href,
  querySelector(sel) {
    const m = String(sel).match(/^meta\[name=["']?([^"'\]]+)["']?\]$/);
    return m && own(metas, m[1]) ? { content: metas[m[1]], getAttribute: (a) => (a === 'content' ? metas[m[1]] : null) } : null;
  },
  addEventListener(type, fn) { if (!docListeners.has(type)) docListeners.set(type, new Set()); docListeners.get(type).add(fn); },
  removeEventListener(type, fn) { docListeners.get(type)?.delete(fn); },
  dispatchEvent(ev) { for (const fn of docListeners.get(ev.type) || []) fn(ev); return true; },
};

const requests = [];
const unmatched = [];
const routeUse = new Map();
function routeFor(method, url) {
  const routes = data.routes || {};
  const path = url.split('?')[0];
  for (const k of [`${method} ${url}`, `${method} ${path}`, url, path]) if (own(routes, k)) return [k, routes[k]];
  return [null, null];
}
function responseOf(spec) {
  const headers = new Headers(spec.headers || {});
  let body = null;
  if (own(spec, 'json')) { body = JSON.stringify(spec.json); if (!headers.has('content-type')) headers.set('content-type', 'application/json'); }
  else if (own(spec, 'sse')) {
    const frame = (f) => `${f.event ? `event: ${f.event}\n` : ''}${f.id ? `id: ${f.id}\n` : ''}data: ${typeof f.data === 'string' ? f.data : JSON.stringify(f.data)}\n\n`;
    body = spec.open || spec.sse.some((f) => f.after) ? sseStream(spec.sse, frame, !!spec.open) : spec.sse.map(frame).join('');
    if (!headers.has('content-type')) headers.set('content-type', 'text/event-stream');
  } else if (own(spec, 'text')) body = String(spec.text);
  const status = spec.status ?? 200;
  return new Response(status === 204 || status === 304 ? null : body, { status, headers });
}
// A scripted event stream: each frame is written `after` virtual ms after the
// previous one (so a tile sees tokens arrive as the clock moves); `open`
// leaves the stream open after the last frame (a turn still streaming).
function sseStream(frames, frame, open) {
  const enc = new TextEncoder();
  return new ReadableStream({
    start(ctl) {
      let at = 0;
      frames.forEach((f, i) => {
        at += Math.max(0, Number(f.after) || 0);
        setTimeout(() => {
          activity++;
          ctl.enqueue(enc.encode(frame(f)));
          if (i === frames.length - 1 && !open) ctl.close();
        }, at);
      });
      if (!frames.length && !open) ctl.close();
    },
  });
}

async function stubFetch(input, opts = {}) {
  const url = String(input?.url ?? input);
  const method = String(opts.method || input?.method || 'GET').toUpperCase();
  let body = opts.body;
  if (typeof body === 'string') { try { body = JSON.parse(body); } catch { /* keep text */ } }
  requests.push({ method, url, body: body ?? null, at: now });
  activity++;
  const [key, route] = routeFor(method, url);
  if (!key) { unmatched.push(`${method} ${url}`); return new Response(JSON.stringify({ error: `no stub for ${method} ${url}` }), { status: 404 }); }
  let spec = route;
  if (Array.isArray(route)) { const i = routeUse.get(key) ?? 0; routeUse.set(key, i + 1); spec = route[Math.min(i, route.length - 1)]; }
  if (spec?.error) throw new TypeError(String(spec.error));
  if (spec?.delay) await new Promise((r) => setTimeout(r, spec.delay));
  return responseOf(spec || {});
}

const eventHandlers = new Set();
const published = [];
globalThis.xbin = {
  self,
  iface: (slot) => data.iface?.[slot] ?? null,
  fetch: stubFetch,
  url: (p) => `https://xbin.test${p}`,
  ws() { throw new Error('xbin.ws is not available in the node runner'); },
  download() {},
  bus: {
    on(prefix, cb) {
      const h = (e) => { if (e.type === 'bus' && e.topic?.startsWith(prefix)) cb(e.topic, e.data); };
      eventHandlers.add(h);
      return () => eventHandlers.delete(h);
    },
    async publish(resource, topic, payload) { published.push({ resource, topic, data: payload }); },
  },
  events: { on(cb) { eventHandlers.add(cb); return () => eventHandlers.delete(cb); } },
  dialog: async () => data.dialog ?? null,
  window: async () => null,
  status: async () => {},
  clearStatus: async () => {},
  notify: async () => {},
  notifyFinished: async () => ({ ok: true }),
  notifyNeeds: async () => ({ ok: true }),
  notifyKnow: async () => ({ ok: true }),
  notifyDone: async () => ({ ok: true }),
  native: { caps, state },
};

// ── the runtime ──────────────────────────────────────────────────────────────
const messages = [];
const xb = await import(new URL('../../web/xb-native.js', import.meta.url).href);
const rt = xb.createRuntime({
  global: true,
  log: false, // diagnostics and errors come back as messages
  caps,
  state,
  document: globalThis.document,
  window: globalThis,
  self,
  events: (cb) => globalThis.xbin.events.on(cb),
  schedule: () => { activity++; }, // settle() flushes
  post(m) {
    messages.push(m);
    activity++;
    if (m.op === 'call' && m.what === 'store' && appStore) {
      // the app's store (tree.md §16), from memory: an answer or its error
      // (data.storeSlow, ms by key: how long the device takes for it)
      const late = Number(data?.storeSlow?.[m.args?.key]) || 0;
      (late ? new Promise((ok) => { setTimeout(ok, late); }) : Promise.resolve()).then(() => appStore.handle(m.args))
        .then((v) => rt.xbn.resolve(m.id, v), (e) => rt.xbn.resolve(m.id, null, String(e?.message ?? e)));
    } else if (m.op === 'call') play(m);
  },
});

// The app's half of a tile's calls (tree.md §5): each is kept in r.calls and
// answered from data.calls — one of D421's by the app's own check first, and
// by what a person who does nothing leaves it with when the script says
// nothing. `calls: false`: nothing answers ({resolve} steps do).
const appCalls = [];
const undos = []; // [{id, label}], the newest last: what {undo} steps ask for
const UNSAID = { toast: 'gone', undo: true, preview: true, addEvent: 'cancelled' };
function play(m) {
  const mine = CALLS.includes(m.what);
  const c = mine ? checkCall(m.what, m.args, { self }) : { ok: m.args };
  appCalls.push({ what: m.what, args: c.ok ?? m.args, ...(c.error ? { refused: c.error } : {}) });
  if (m.what === 'haptic') return;
  const say = (v, err = null) => { if (data.calls !== false) queueMicrotask(() => { activity++; rt.xbn.resolve(m.id, v, err); }); };
  if (c.error) { say(null, `${m.what}: ${c.error}`); return; }
  if (m.what === 'undo' || (m.what === 'toast' && c.ok.undo)) {
    const id = m.what === 'undo' ? c.ok.id : c.ok.undo;
    const i = undos.findIndex((u) => u.id === id);
    if (i >= 0) undos.splice(i, 1);
    if (!c.ok.drop) undos.push({ id, label: c.ok.label ?? c.ok.text });
  }
  let v = own(data.calls, m.what) ? data.calls[m.what] : UNSAID[m.what] ?? null;
  if (m.what === 'choose' && !c.ok.options.some((o) => o.id === v && !o.disabled)) v = null;
  if (m.what === 'toast' && v === 'action' && c.ok.undo) queueMicrotask(() => askUndo(c.ok.undo));
  say(v);
}
function askUndo(id) {
  const i = undos.findIndex((u) => u.id === id);
  if (i < 0) return;
  undos.splice(i, 1);
  activity++;
  rt.xbn.undo(id);
}
process.on('unhandledRejection', (e) => rt.uncaught(e, 'unhandled rejection'));

async function settle() {
  let quiet = 0;
  for (let rounds = 0; quiet < 3; rounds++) {
    if (rounds > 20000) throw new Error('native.js never settles (a loop at the pinned time?)');
    const before = activity;
    await new Promise((r) => realImmediate(r));
    for (let t = nextTimer(now), guard = 0; t; t = nextTimer(now)) {
      if (++guard > 10000) throw new Error('timers at the pinned time never stop');
      runTimer(t);
    }
    if (rt.pending) rt.flush();
    quiet = activity === before ? quiet + 1 : 0;
  }
}
async function advance(ms) {
  const target = now + Math.max(0, Number(ms) || 0);
  for (let t = nextTimer(target), guard = 0; t; t = nextTimer(target)) {
    if (++guard > 100000) throw new Error('too many timers while waiting');
    now = Math.max(now, t.due);
    runTimer(t);
    await settle();
  }
  now = target;
  await settle();
}

// A step may name its node by key or by a matcher: {t?, p?: {prop: value}
// (each equal as JSON), has?: text (a substring of the node's props as JSON),
// in?: <matcher of an ancestor>, nth?: n (the n-th match, from 0)}. The
// first match in tree order is taken; none is a fatal error naming it.
function matches(n, m) {
  if (m.t && n.t !== m.t) return false;
  for (const [k, v] of Object.entries(m.p || {})) if (JSON.stringify(n.p?.[k]) !== JSON.stringify(v)) return false;
  if (m.has != null && !JSON.stringify(n.p || {}).includes(String(m.has))) return false;
  return true;
}
function findAll(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  if (inside && matches(root, m)) out.push(root);
  const deeper = inside || matches(root, m.in);
  for (const c of root.c || []) findAll(c, m, out, deeper);
  return out;
}
const treeOf = (tgt) => (tgt === 'widget' ? rt.widgetTree : rt.tree);
function keyOf(x, tgt) {
  if (typeof x === 'string') return x;
  const hits = findAll(treeOf(tgt)?.root, x);
  const hit = hits[x.nth ?? 0];
  if (!hit) throw new Error(`no node matches ${JSON.stringify(x)}`);
  return hit.k;
}

// target(e): the key of a {k | select, type} event step (k: a key or a
// matcher, keyOf), checked against the tree the app shows now — the node
// exists and takes the event (listens to it, the event reports one of its
// controlled props, or it carries an action the event runs).
function target(e) {
  const root = treeOf(e.target)?.root;
  const k = e.select != null ? selectKey(root, e.select) : keyOf(e.k, e.target);
  const node = findNode(root, k);
  if (!node) throw new Error(`event ${JSON.stringify(e.type)}: no node ${JSON.stringify(k)} in the tree`);
  const rep = VOCAB.prims[node.t]?.events?.[e.type]?.reports;
  // (or carries an action that event runs, D350: the app runs it)
  const acts = actionOf(node, e.payload) && follows(node, e.type);
  if (!(node.e || []).includes(e.type) && !(rep && own(node.p, rep.prop)) && !acts) {
    throw new Error(`event ${JSON.stringify(e.type)} on ${k} (${node.t}): the node does not listen to it (e: ${JSON.stringify(node.e || [])})`);
  }
  return k;
}

// Whether a node's action follows this event (a picker of several: its `select`, the call carrying them all).
const follows = (node, type) => type === actionEvent(node.t) || (node.t === 'picker' && type === 'select');

// The app's half of an action (D350, tree.md §14): a user's event on a node
// that carries an `action` and whose handler doesn't take it (the runtime is
// live here, so a JS handler for the event wins) runs it as the app would —
// a call to the tile's own API through the scripted routes, `done` to a
// listener, `then: "refresh"` as xbn.refresh — and logs it in r.actions.
const actions = [];
async function appAction(k, type, payload, tgt, handled) {
  const node = findNode(treeOf(tgt)?.root, k);
  const a = actionOf(node, payload);
  if (!a || handled || !follows(node, type)) return;
  activity++;
  const value = type === 'change' ? payload?.value : type === 'select' ? payload?.values : undefined;
  const log = { k, target: tgt ?? null };
  const r = await runAction(a, {
    self, value, valued: type === 'change' || type === 'select',
    fetch: (path, init) => stubFetch(path, init),
    confirm: async () => true,
    copy: async (text) => { log.copy = text; return true; },
    share: async (o) => { log.share = o; return data.calls?.share ?? true; },
    open: async (route) => { log.open = route; rt.xbn.navigate(route); },
    web: async (path) => { log.web = path; },
    link: async (url, host) => { log.link = url; log.host = host; return data.calls?.link ?? true; },
    refresh: async () => { log.refresh = true; rt.xbn.refresh('action'); },
  });
  actions.push({ ...log, ...r });
  if (r.kind === 'call' && !r.refused && !r.cancelled && (node.e || []).includes('done')) {
    const done = { status: r.status ?? 0, ok: !!r.ok, body: r.body ?? null };
    if (node.t === 'kv' || node.t === 'agenda') done.index = Number(payload?.index);
    rt.xbn.event(k, 'done', done, undefined, tgt);
  }
}

async function step(s) {
  // s.target "widget": the step acts on (or snapshots) the widget tree
  const ev = (k, type, payload, n, tgt = s.target) => {
    activity++;
    const key = keyOf(k, tgt);
    const handled = rt.xbn.event(key, type, payload ?? {}, n, tgt);
    return appAction(key, type, payload ?? {}, tgt, handled);
  };
  if (own(s, 'wait')) return advance(s.wait);
  if (own(s, 'snapshot')) { snapshots[s.snapshot] = treeOf(s.target); return undefined; }
  if (own(s, 'call')) {
    const [name, ...args] = s.call;
    if (typeof setupMod?.[name] !== 'function') throw new Error(`the setup module has no export ${name}`);
    activity++;
    await setupMod[name](...args);
    return settle();
  }
  if (own(s, 'tap')) await ev(s.tap, 'tap');
  else if (own(s, 'event')) { const e = s.event; await (Array.isArray(e) ? ev(...e) : ev(target({ target: s.target, ...e }), e.type, e.payload, e.n, e.target ?? s.target)); }
  else if (own(s, 'input')) await ev(s.input[0], 'input', { value: s.input[1] });
  else if (own(s, 'bus')) { const [topic, payload] = s.bus; for (const h of [...eventHandlers]) h({ type: 'bus', topic, data: payload }); activity++; }
  else if (own(s, 'visibility')) rt.xbn.visibility(s.visibility);
  else if (own(s, 'widgetSize')) { activity++; rt.xbn.widgetSize(s.widgetSize); }
  else if (own(s, 'navigate')) { activity++; rt.xbn.navigate(s.navigate); }
  else if (own(s, 'width')) { activity++; rt.xbn.width(s.width); }
  else if (own(s, 'agent')) { activity++; rt.xbn.agent(s.agent); }
  else if (own(s, 'card')) { activity++; rt.xbn.card(s.card); }
  else if (own(s, 'refresh')) { activity++; rt.xbn.refresh(s.refresh); }
  else if (own(s, 'changed')) {
    // the tile's backend said its data changed (D349): the app delivers it
    // (caps feature `changed`), or the document's event stream does
    activity++;
    const d = { keys: Array.isArray(s.changed?.keys) ? s.changed.keys : [] };
    if ((caps?.features || []).includes('changed')) rt.xbn.changed(d);
    else for (const h of [...eventHandlers]) h({ type: 'tile-changed', component: self, data: d });
  }
  else if (own(s, 'resolve')) rt.xbn.resolve(...s.resolve);
  else if (own(s, 'undo')) {
    // the person shakes the phone: the newest undo waiting, or the one with that label
    const u = s.undo === true ? undos.at(-1) : undos.find((x) => x.label === s.undo);
    if (!u) throw new Error(`undo ${JSON.stringify(s.undo)}: none waits (${JSON.stringify(undos.map((x) => x.label))})`);
    askUndo(u.id);
  }
  else throw new Error(`unknown step ${JSON.stringify(s)}`);
  return settle();
}

// data.setup: a module (a path) imported before the tile — its default export
// is called with {data, touch} and may replace parts of `xbin` (a test's own
// fake backend); `{call: [name, …args]}` steps call its other exports, and
// its `result()` (if any) comes back as `extra`. `touch()` counts as activity
// (settling waits for it to stop).
const snapshots = {};
let setupMod = null;
let fatal = null;
try {
  if (data.setup) {
    setupMod = await import(pathToFileURL(String(data.setup)).href);
    await setupMod.default?.({ data, touch: () => { activity++; } });
  }
  let loaded = false;
  const loading = import(pathToFileURL(entry).href).catch((e) => { rt.moduleError(e, entry); }).finally(() => { loaded = true; });
  // (a store that takes its time: the clock goes on while the view starts, which waits for it)
  while (data.storeSlow && !loaded) await advance(1);
  await loading;
  await settle();
  for (const s of steps) await step(s);
} catch (e) { fatal = String(e?.stack ?? e); }

let extra = null;
try { extra = (await setupMod?.result?.()) ?? null; } catch (e) { extra = { error: String(e) }; }

parentPort.postMessage({
  tree: rt.tree,
  widget: rt.widgetTree,
  snapshots,
  extra,
  messages,
  diagnostics: rt.diagnostics,
  errors: messages.filter((m) => m.op === 'error'),
  requests,
  unmatched,
  published,
  now,
  markdown: rt.markdownStats,
  actions,
  calls: appCalls,
  undos: undos.map((u) => u.label),
  store: appStore ? appStore.dump() : rt.storeDump,
  ready: rt.readySent,
  fatal,
});
