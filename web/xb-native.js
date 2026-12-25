/**
 * xb-native.js — the template layer of a tile's native UI in the xbin app.
 *
 * A tile opts in by shipping `native.js` beside its xbin.json; the app runs
 * it in a hidden WebKit document (the tile's own sandbox, frame token and
 * `window.xbin`) and draws what it renders with platform UI. The API is
 * lit-shaped over the native vocabulary:
 *
 *   import { html, render, repeat, nothing } from '/vendor/xb-native.js';
 *   render(html`
 *     <screen title="Counter" style="form">
 *       <section>
 *         <row title="Count" detail=${count}/>
 *         <button role="primary" @tap=${inc}>+1</button>
 *       </section>
 *     </screen>`);
 *
 * render() coalesces per frame, diffs against what the app shows and posts
 * patches — an unchanged re-render costs nothing. Events arrive as
 * {type, value, …payload}. widget(template) renders the tile's widget — a
 * card on the app's screens, from a small vocabulary, at the size class
 * xbin.native.widgetSize ("small" | "wide"; xbin.native.on('widgetsize', fn)
 * hears it change) — and does nothing in an app that shows no widgets.
 * In an app that shows the cards of its mobile screens (D350) the widget is
 * the tile's card: the control kit's vocabulary, its box xbin.native.card
 * (on('card')), cardState(), and actions the app runs without the runtime.
 * `xbin.native` (caps, supports, meta, copy, share, open, state, saveState,
 * widgetSize, width, card, on, agent, ready, cardState, store, and what the
 * app does when asked: toast, undo, haptic, choose, preview, contact, scan,
 * addEvent) is the small app API; it is also exported here as `native`. The vocabulary is /vendor/xb/vocab.js; the wire contract the app
 * implements is native/spec/tree.md in the xbin repository.
 *
 * Transports: the app's WKScriptMessageHandler `xbn` (messages posted as
 * JSON strings); otherwise a preview host that called attach(post) or set
 * globalThis.xbnHost = {post}; otherwise messages queue until attach().
 * The app talks back through globalThis.xbn = {event, visibility, resolve,
 * frame, remount, widgetSize, navigate, width, agent, open, card, changed, refresh, undo}. createRuntime({post}) makes an independent runtime (node, tests);
 * with {global: true} it becomes the one render() and globalThis.xbn use.
 *
 * FROZEN once shipped: the exports, the vocabulary and the wire format change
 * additively only (docs/compat.md).
 */
import { html, repeat, nothing } from '/vendor/xb/rt-template.js';
import { createRuntime as makeRuntime } from '/vendor/xb/rt-runtime.js';
import { VOCAB } from '/vendor/xb/vocab.js';
import { applyOps } from '/vendor/xb/rt-diff.js';

export { html, repeat, nothing, VOCAB, applyOps };

const G = globalThis;
let current = null;
let hostPost = null;
const outbox = [];

function transport(msg) {
  const wk = G.webkit?.messageHandlers?.xbn;
  if (wk) { wk.postMessage(JSON.stringify(msg)); return; }
  const p = hostPost || (typeof G.xbnHost?.post === 'function' ? G.xbnHost.post : null);
  if (p) p(msg);
  else if (outbox.length < 10000) outbox.push(msg);
}

// attach(post): a preview host (the reference renderer, bx preview) takes the
// default runtime's messages; queued ones are replayed first.
export function attach(post) {
  hostPost = post;
  for (const m of outbox.splice(0)) post(m);
}

// The app injects `window.xbin = {native: {caps, state}}` at document start;
// xbin-client.js carries `native` over into the frozen xbin object.
const injected = () => (G.xbin && typeof G.xbin.native === 'object' ? G.xbin.native : null);

function current$() {
  if (!current) {
    const inj = injected();
    install(makeRuntime({ post: transport, caps: inj?.caps, state: inj?.state,
      document: typeof G.document === 'object' ? G.document : null,
      window: G.location ? G : null,
      self: typeof G.xbin?.self === 'string' ? G.xbin.self : '',
      events: typeof G.xbin?.events?.on === 'function' ? (cb) => G.xbin.events.on(cb) : null }));
    listenForErrors();
  }
  return current;
}

// install(rt): rt becomes the runtime render() and globalThis.xbn talk to, and
// its API becomes xbin.native (merged into the app-injected object).
function install(rt) {
  current = rt;
  const inj = injected();
  if (inj && Object.isExtensible(inj)) {
    try { Object.defineProperties(inj, Object.getOwnPropertyDescriptors(rt.native)); } catch { /* frozen by someone */ }
  } else if (G.xbin && typeof G.xbin === 'object' && Object.isExtensible(G.xbin) && !G.xbin.native) {
    G.xbin.native = rt.native;
  }
}

export function createRuntime(opts = {}) {
  const rt = makeRuntime(opts);
  if (opts.global) install(rt);
  return rt;
}

export const render = (value) => current$().render(value);
// widget(value): the widget tree (tree.md §13) — dropped unless the app's
// caps list the "widget" feature.
export const widget = (value) => current$().widget(value);

// native — xbin.native, also for documents whose xbin object could not take it.
export const native = {
  get caps() { return current$().native.caps; },
  get state() { return current$().native.state; },
  supports: (name, rev) => current$().native.supports(name, rev),
  meta: (m) => current$().native.meta(m),
  copy: (text) => current$().native.copy(text),
  share: (o) => current$().native.share(o),
  open: (url) => current$().native.open(url),
  toast: (o) => current$().native.toast(o),
  undo: (label, fn) => current$().native.undo(label, fn),
  haptic: (kind) => current$().native.haptic(kind),
  choose: (o) => current$().native.choose(o),
  preview: (files, index) => current$().native.preview(files, index),
  contact: (o) => current$().native.contact(o),
  scan: () => current$().native.scan(),
  addEvent: (o) => current$().native.addEvent(o),
  saveState: (obj) => current$().native.saveState(obj),
  get widgetSize() { return current$().native.widgetSize; },
  get width() { return current$().native.width; },
  get card() { return current$().native.card; },
  get store() { return current$().native.store; },
  on: (type, fn) => current$().native.on(type, fn),
  agent: (msg) => current$().native.agent(msg),
  ready: () => current$().native.ready(),
  cardState: (o) => current$().native.cardState(o),
};

// globalThis.xbn — how the app calls in (callAsyncJavaScript):
//   xbn.event(k, type, payload, n?, target?)  a user action on node k (target "widget": the widget's)
//   xbn.visibility('visible'|'hidden')
//   xbn.resolve(id, value, error?)   answers a {op:"call"}
//   xbn.frame()                      the renderer's frame clock: flush a pending render
//   xbn.remount(target?)             send a tree again (a fresh mount; "widget": the widget's)
//   xbn.widgetSize('small'|'wide')   the app shows the widget at another size class
//   xbn.navigate('#c=42')            a deep link: location.hash becomes it and hashchange fires
//   xbn.width('compact'|'regular')   the screen changed width class (xbin.native.width)
//   xbn.agent({type, …})             the app's chrome tells the workspace agent's view something (D233)
//   xbn.open()                       a runtime booted for its card (boot's opts.screen): import the full entry now (D348)
//   xbn.card({span, rows, cols, width, height})   the card's box changed (D350)
//   xbn.changed({keys})              the tile's backend said its data changed (tile-changed, D349)
//   xbn.refresh('pull'|'action')     the card is to refresh: a pull on the screen, an action's call
//   xbn.undo(id)                     the person asked for an undo the tile offered (D421)
G.xbn = {
  event: (k, type, payload, n, target) => current$().xbn.event(k, type, payload, n, target),
  visibility: (s) => current$().xbn.visibility(s),
  resolve: (id, v, err) => current$().xbn.resolve(id, v, err),
  frame: () => current$().xbn.frame(),
  remount: (target) => current$().xbn.remount(target),
  widgetSize: (size) => current$().xbn.widgetSize(size),
  navigate: (hash) => current$().xbn.navigate(hash),
  width: (w) => current$().xbn.width(w),
  agent: (msg) => current$().xbn.agent(msg),
  open: () => openFull(),
  card: (box) => current$().xbn.card(box),
  changed: (data) => current$().xbn.changed(data),
  refresh: (reason) => current$().xbn.refresh(reason),
  undo: (id) => current$().xbn.undo(id),
};

let listening = false;
function listenForErrors() {
  if (listening || typeof G.addEventListener !== 'function') return;
  listening = true;
  G.addEventListener('error', (e) => current?.uncaught(e.error ?? e.message, e.filename ? `${e.filename}:${e.lineno}` : ''));
  G.addEventListener('unhandledrejection', (e) => current?.uncaught(e.reason, 'unhandled rejection'));
}

// boot(entry, opts?): import the tile's native module, reporting a load
// failure as {op:"error", kind:"module"} (the app then shows the web page).
// `entry` resolves against the document, e.g. boot('./native.js'). opts.screen
// is the tile's mobile card entry (its xbin.json "mobile": {"screen"}, D348),
// which xbind's runtime document passes when the tile has one. An app that
// opened this runtime for a card says so at document start (xbin.native.surface
// = 'card'): the card entry is imported first, and the full entry only when the
// app calls xbn.open() — once, into this same document, so what the two share
// loads once. Every other runtime, every app before D348's included, imports
// the full entry exactly as it always did. boot(null, {screen}) — a tile with
// a card entry and no native view (D350's second round) — imports the card
// entry alone, and xbn.open() imports nothing.
let openFull = () => Promise.resolve(false);
export async function boot(entry, opts) {
  const rt = current$();
  const base = G.document?.baseURI ?? G.location?.href;
  const load = async (spec) => {
    try {
      await import(base ? new URL(spec, base).href : spec);
      return true;
    } catch (e) {
      rt.moduleError(e, String(spec));
      return false;
    }
  };
  const screen = typeof opts?.screen === 'string' ? opts.screen : '';
  // a card entry and no full entry (D350's second round: a tile whose UI is
  // its web page): the card is all this runtime runs, whatever it was opened for
  if (screen && (entry == null || entry === '' || injected()?.surface === 'card')) {
    let full = null;
    openFull = () => (full ??= entry ? load(entry) : Promise.resolve(false));
    await load(screen);
    return;
  }
  await load(entry);
}
