/**
 * xb/preview-kit.js — the preview host's half of the control kit (D350,
 * native/spec/tree.md §14–§17): the browser plays the app for a tile's
 * cards and actions. xb/preview-host.js calls previewKit() as it starts
 * (before the tile's entry runs) and hands it the runtime's messages and
 * `store` calls.
 *
 *   - the store: the app's (caps list `store`), kept in memory here and
 *     seeded from `&store=<JSON object>` or window.xbnPreviewSeed.store
 *     (bx preview's fixture data); xbnPreviewKit.store.dump() shows it
 *   - actions: a node's `action` runs as the app runs it (xb/actions.js) —
 *     a call through xbin.fetch (the tile's own credential) to the tile's
 *     own API only, `then: "refresh"` as xbn.refresh, open as a deep link
 *     (xbn.navigate, after xbn.open() for a runtime booted for its card),
 *     web in a new tab, copy to the clipboard; share has no sheet here
 *   - cards: with a widget (&widget=, or the editor's &card=) the caps list
 *     the wire feature `cards` and the card's box ({span, rows, cols, width,
 *     height} on a phone, or `&width=`: &card='s, else 2 × 3 small and
 *     4 × 3 wide) — `bx preview`/`lint`/`native tree --widget` play the
 *     newest app; cardState messages are drawn on the card
 *   - `&textScale=<n>` (D350's second round): the reader's text size, 1 at
 *     the default — the card's box says it and the box the card grows to
 *     (textScale, grownRows, grownHeight); `&text=large` alone is xxxLarge's
 *     23/17
 *   - `&now=<ISO time | ms>` pins the clock a `time` reads; `&kept=1` draws
 *     the trees as a kept copy (view.live = false: actions run, handlers
 *     aren't asked)
 *
 * What the app does when a tile's code asks (D421, D422; tree.md §5) is
 * played too, its caps listing each call: a toast and a choice are drawn as
 * the app draws them (xb/render-calls.js; ⌘Z runs the newest undo), and what
 * would open a screen of the phone's — files, contacts, the camera, the
 * calendar — is said in the strip and answered from `&calls=<JSON object>` or
 * window.xbnPreviewSeed.calls ({contact: [{name, value}], scan: {…}, dictate: 'what is said', …}; a
 * toast's or a choice's answer there is taken at once, with nothing drawn).
 * The arguments pass the app's own check first (xb/calls.js).
 *
 * window.xbnPreviewKit = {store, actions, calls, cardStates, ready}: what happened.
 */
import { VOCAB, fullCaps } from '/vendor/xb/vocab.js';
import { runAction, checkOpen, openWords } from '/vendor/xb/actions.js';
import { CALLS, checkCall } from '/vendor/xb/calls.js';
import { callWords } from '/vendor/xb/render-calls.js';
import { createMemoryStore } from '/vendor/xb/store-memory.js';
import { cardBox, atMs, LARGE_TEXT_SCALE } from '/vendor/xb/kit-format.js';

const G = globalThis;

/** textScaleOf(q) → the text scale a preview plays: &textScale= (0.5–4), else 23/17 with &text=large, else null (the app says none). */
export function textScaleOf(q) {
  const n = Number(q.get('textScale'));
  if (q.get('textScale') && Number.isFinite(n) && n >= 0.5 && n <= 4) return n;
  return q.get('text') === 'large' ? LARGE_TEXT_SCALE : null;
}

export function previewKit({ q, view, widgetView = null, note = () => {}, known = async () => [] }) {
  // the caps the runtime reads at its first render: the app keeps the store,
  // and with &card= shows kit cards in that box
  const inj = G.xbin && typeof G.xbin.native === 'object' ? G.xbin.native : null;
  const width = Math.min(1400, Math.max(320, Number(q.get('width')) || 390));
  const scale = textScaleOf(q) ?? undefined;
  const box = q.get('card') ? cardBox(q.get('card'), width, scale) : null;
  if (inj && Object.isExtensible(inj)) {
    const c = inj.caps ?? fullCaps();
    const features = new Set(c.features || []);
    for (const f of ['store', ...CALLS]) features.add(f);
    // a preview plays the newest app: a widget is a kit card (its box from
    // &card=, else the size class's: small 2 × 3, wide 4 × 3)
    let card = null;
    if (features.has(VOCAB.widget.feature)) {
      features.add(VOCAB.card.feature);
      card = box ?? cardBox(c.widgetSize === 'wide' ? '4x3' : '2x3', width, scale);
    }
    inj.caps = { ...c, features: [...features], ...(card ? { card } : {}) };
  }

  let seed = G.xbnPreviewSeed?.store ?? null;
  try { if (q.get('store')) seed = JSON.parse(q.get('store')); } catch { note('&store= is not JSON: the store starts empty'); }
  const store = createMemoryStore({ seed: seed && typeof seed === 'object' && !Array.isArray(seed) ? seed : null });

  const pinned = atMs(/^\d+$/.test(q.get('now') ?? '') ? Number(q.get('now')) : q.get('now'));
  const kept = q.get('kept') === '1';
  const kit = { store, actions: [], calls: [], cardStates: [], ready: false };
  let said = G.xbnPreviewSeed?.calls ?? null;
  try { if (q.get('calls')) said = JSON.parse(q.get('calls')); } catch { note('&calls= is not JSON: nothing is answered from it'); }
  said = said && typeof said === 'object' && !Array.isArray(said) ? said : {};
  // a composer's mic (D426): `&calls={"dictate": "words"}`, heard one after another as a recogniser hands them over
  view.ondictate = (say) => {
    const words = typeof said?.dictate === 'string' ? said.dictate.split(' ') : [];
    let i = 0;
    const t = setInterval(() => { if (i < words.length) say(words.slice(0, i += 1).join(' ')); else clearInterval(t); }, 180);
    return () => clearInterval(t);
  };
  const calls = document.createElement('xb-calls');
  calls.view = view;
  calls.theme = view.theme;
  calls.text = view.text;
  calls.onundo = (id) => G.xbn?.undo?.(id);
  calls.style.position = 'fixed';
  if (!widgetView) view.after(calls);

  const onaction = async (n, action, { value }) => {
    const self = String(G.xbin?.self ?? '');
    const r = await runAction(action, {
      self, known: await known(), value, valued: value !== undefined,
      fetch: (path, init) => G.xbin.fetch(path, init),
      confirm: async (c) => (typeof view.confirm === 'function' ? view.confirm({ label: c.label, ...c }) : true),
      copy: (text) => view.oncopy?.(text) ?? false,
      share: (o) => { note(`share: ${JSON.stringify(o)} — the xbin app shows its share sheet; a preview has none`); return false; },
      open: async (route) => { await G.xbn?.open?.(); G.xbn?.navigate?.(route); },
      web: (path) => { G.open(path, '_blank', 'noopener'); },
      // a link leaves the app for the system browser: never the tile's credential, no referrer (tree.md §14)
      link: (url, host, words) => { note(`link: ${words}`); if (host) G.open(url, '_blank', 'noopener,noreferrer'); },
      refresh: () => { G.xbn?.refresh?.('action'); },
    });
    kit.actions.push({ k: n.k, action, result: r });
    if (r.refused) note(`action refused: ${r.error}`);
    else if (r.kind === 'call' && !r.ok && !r.cancelled) note(`action: ${r.status ? `the call answered ${r.status}` : r.error}`);
    return r;
  };
  for (const v of [view, widgetView]) {
    if (!v) continue;
    v.onaction = onaction;
    if (pinned !== null) v.now = pinned;
    if (kept) v.live = false;
  }

  // the runtime's messages the kit cares about; true when handled
  kit.message = (m) => {
    if (m.op === 'cardState') {
      kit.cardStates.push(m);
      if (widgetView) widgetView.cardState = m.state ? { state: m.state, text: m.text ?? '' } : null;
      return true;
    }
    if (m.op === 'ready') { kit.ready = true; return true; }
    return false;
  };
  // a {op:"call", what:"store"}: the answer, or throws (its message is the error)
  kit.call = (args) => store.handle(args);
  // a tile's other calls: open, and D421's by the app's own check
  kit.has = (what) => what === 'open' || CALLS.includes(what);
  kit.ask = async (what, args) => {
    if (what === 'open') {
      const o = checkOpen(String(args?.url ?? ''));
      if (o.error) throw new Error(`open: ${o.error}`);
      if (o.host) G.open(o.url, '_blank', 'noopener'); else note(`open: ${openWords(o)}`); // (noopener: open() returns null)
      return true;
    }
    const c = checkCall(what, args, { self: String(G.xbin?.self ?? ''), known: await known() });
    if (c.error) throw new Error(`${what}: ${c.error}`);
    kit.calls.push({ what, args: c.ok });
    const answered = Object.hasOwn(said, what);
    if (widgetView && !answered && what !== 'haptic') throw new Error(`${what}: only while the tile's own screen is in front`);
    if (what === 'undo') { if (c.ok.drop) calls.drop(c.ok.id); else calls.keep(c.ok.id, c.ok.label); return true; }
    if (what === 'toast') {
      if (!answered) return calls.toast(c.ok);
      if (c.ok.undo) { calls.keep(c.ok.undo, c.ok.text); if (said.toast === 'action') calls.ask(c.ok.undo); }
      return said.toast;
    }
    if (what === 'choose') return answered ? (c.ok.options.some((o) => o.id === said.choose && !o.disabled) ? said.choose : null) : calls.choose(c.ok);
    if (what === 'haptic') { note(callWords(what, c.ok)); return true; }
    note(callWords(what, c.ok));
    return answered ? said[what] : { preview: true, addEvent: 'cancelled' }[what] ?? null;
  };
  G.xbnPreviewKit = kit;
  return kit;
}
