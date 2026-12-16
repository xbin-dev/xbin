// debug/boot.js — this agent's context debugger ("Diagnose context", D355):
// the instance's own page in debug mode — index.html at #debug&trace=<run>
// (&call=…&part=…&range=…&at=…&view=…, model/router.js), which the main
// boot.js hands to start() here — so it is the tile's own document with the
// tile's own identity (a directory of its own with an index.html would be a
// component of its own, apps/<agent>/debug, refused the agent's API). Is
// this xbind new enough for it, then the conversation the address names,
// read by source.js over this instance's own backend, drawn by xbind's
// debugger kit with your extensions (ext.js).
//
// The kit is xbind's (/vendor/trace/…) and this page is a copy in a
// workspace, as the main page is (boot.js): it can be newer than the xbind
// it runs on. So the kit's revision is asked first (/vendor/trace/rev.js:
// TRACE, which only grows) and nothing else of it is loaded unless TRACE is
// at least NEEDS.trace — else the page says which xbind it needs. The
// entries that open this window ask the same (debug-open.js), so on an
// older xbind there is none to press; a link still lands here and is told.
//
// NEEDS: raise `trace` when this page (or ext.js) starts to use something a
// later kit revision brought (rev.js lists them), and `xbind` to the first
// release that serves it.
import { NEEDS_TRACE, DEBUG_WORDS, windowTitle } from '../model/debug-menu.js';
import { parse, traceHash } from '../model/router.js';

export const NEEDS = Object.freeze({ trace: NEEDS_TRACE, xbind: 'v0.3.99' });

/** traceRevision(): the debugger kit's revision this xbind serves; 0 when it serves none (the URL is a 404) */
export async function traceRevision(load = () => import('/vendor/trace/rev.js')) {
  try {
    const n = Number((await load()).TRACE);
    return Number.isFinite(n) && n > 0 ? n : 0;
  } catch { return 0; }
}

/** say(doc, head, text, link?, detail?): what the page says in place of the debugger */
export function say(doc, head, text, link = null, detail = '') {
  const box = doc.createElement('div');
  box.className = 'say';
  box.setAttribute('role', 'alert');
  const b = doc.createElement('b');
  b.textContent = head;
  const p = doc.createElement('p');
  p.append(text);
  if (link) {
    const a = doc.createElement('a');
    a.href = link.href;
    a.target = '_blank';
    a.rel = 'noopener noreferrer';
    a.textContent = link.text;
    p.append(' ', a);
  }
  box.append(b, p);
  if (detail) { const c = doc.createElement('code'); c.textContent = String(detail); box.append(c); }
  const main = doc.getElementById('debug');
  main.removeAttribute('aria-busy');
  main.replaceChildren(box);
  return box;
}

/** needsXbind(doc, rev): the page on an xbind older than it needs */
export function needsXbind(doc, rev) {
  const ws = doc.querySelector('meta[name="xbin-workspace-origin"]')?.content || ''; // the docs are the workspace's
  const box = say(doc, `Diagnose context needs xbind ≥ ${NEEDS.xbind} — update xbind`,
    rev ? `This workspace's xbind serves revision ${rev} of the debugger kit; this page needs revision ${NEEDS.trace}. Nothing is lost: update xbind, then open it again.`
      : 'This workspace runs an xbind from before the context debugger. Nothing is lost: update xbind, then open it again.',
    { href: `${ws}/docs/install.md`, text: 'How to update' });
  box.id = 'needs-xbind';
  box.dataset.trace = String(rev);
}

// a ref selected first: the address's node, else its call, else its part
const atOf = (t) => t.at || (t.call ? `call:${t.call}` : t.part ? `part:${t.part}` : '');

// the page's look until the kit draws, and what it says instead of the debugger (the theme's tokens only)
const CSS = `
    [hidden] { display: none !important; }
    html, body { height: 100%; }
    body { margin: 0; overflow: hidden; background: var(--bx-bg); color: var(--bx-text); font: var(--bx-font); letter-spacing: var(--bx-tracking-ui); }
    #debug { height: 100vh; display: flex; }
    /* the grey layout until the kit draws (boot.js replaces it): tabs, the list, the graph, the inspector */
    .grey { flex: 1; display: grid; grid-template-columns: 260px 1fr 320px; grid-template-rows: 28px 1fr 120px; gap: 1px; background: var(--bx-border); }
    .grey > div { background: var(--bx-panel); padding: 8px; display: flex; flex-direction: column; gap: 8px; overflow: hidden; }
    .grey .bar { height: 12px; background: var(--bx-panel-2); border-radius: var(--bx-radius); }
    .grey .tabs { grid-column: 1 / 4; flex-direction: row; align-items: center; }
    .grey .tabs .bar { width: 72px; }
    .grey .side { grid-row: 2 / 4; }
    .grey .foot { grid-column: 2 / 4; }
    .grey .main .bar { flex: 1; }
    @media (max-width: 820px) { .grey { grid-template-columns: 1fr; grid-template-rows: 28px 1fr; } .grey .side, .grey .rail, .grey .foot { display: none; } }
    /* what the page says instead of the debugger: an older xbind, an older backend, no conversation, a refusal */
    .say { margin: 48px auto; max-width: 640px; padding: 16px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); background: var(--bx-panel);
           display: flex; flex-direction: column; gap: 8px; align-self: flex-start; }
    .say b { font: var(--bx-font-title); letter-spacing: var(--bx-tracking-ui); }
    .say p { margin: 0; color: var(--bx-muted); }
    .say code { font: var(--bx-font-code); letter-spacing: var(--bx-tracking-code); overflow-wrap: anywhere; }
    .say a { color: var(--bx-link); }
`;
const GREY = `<div class="grey" aria-hidden="true">
      <div class="tabs"><div class="bar"></div><div class="bar"></div><div class="bar"></div><div class="bar"></div></div>
      <div class="side"><div class="bar" style="width: 80%"></div><div class="bar" style="width: 55%"></div><div class="bar" style="width: 70%"></div><div class="bar" style="width: 45%"></div><div class="bar" style="width: 65%"></div><div class="bar" style="width: 50%"></div></div>
      <div class="main"><div class="bar"></div></div>
      <div class="rail"><div class="bar" style="width: 60%"></div><div class="bar" style="width: 85%"></div><div class="bar" style="width: 40%"></div></div>
      <div class="foot"><div class="bar" style="width: 90%"></div><div class="bar" style="width: 75%"></div></div>
    </div>`;

/** start(doc): the debug page in this document — its own look, its grey layout at once, then boot() */
export function start(doc = document) {
  doc.title = DEBUG_WORDS.window;
  const style = doc.createElement('style');
  style.textContent = CSS;
  doc.head.append(style);
  const main = doc.createElement('main');
  main.id = 'debug';
  main.setAttribute('aria-busy', 'true');
  main.setAttribute('aria-label', DEBUG_WORDS.window);
  main.innerHTML = GREY;
  doc.body.className = 'bx';
  doc.body.replaceChildren(main);
  return boot();
}

async function boot() {
  const doc = document;
  const rev = await traceRevision();
  if (rev < NEEDS.trace) {
    console.warn(`[debug] this page needs xbind ≥ ${NEEDS.xbind} (debugger kit revision ${NEEDS.trace}; this xbind serves ${rev || 'none'})`);
    needsXbind(doc, rev);
    return;
  }
  const t = parse(location.hash).trace;
  if (!t) { say(doc, 'No conversation named', `Open ${DEBUG_WORDS.item} from a conversation: its row's menu, a right-click on its title, or ${DEBUG_WORDS.pc}.`); return; }
  const [kit, src, ext] = await Promise.all([import('/vendor/trace/kit.js'), import('./source.js'), import('./ext.js')]);
  let got;
  try {
    got = await src.runSource(t.run);
  } catch (e) {
    const [head, text] = src.refusal(e);
    say(doc, head, text, null, e && e.body ? e.body.error : e && e.message);
    return;
  }
  const title = got.view && got.view.run ? got.view.run.title || `run ${t.run}` : `run ${t.run}`;
  doc.title = windowTitle(title);
  const main = doc.getElementById('debug');
  main.removeAttribute('aria-busy');
  main.replaceChildren();
  let dbg = null;
  const host = src.hostCtx(t, got, {
    close: () => { try { dbg?.destroy(); } catch { /* fine */ } say(doc, 'Closed', 'Close this window with the × on its title bar, or open the debugger again from the conversation.'); },
  });
  try {
    dbg = kit.createDebugger({ el: main, source: got.source, host, extensions: ext.EXTENSIONS, at: atOf(t) || undefined, view: t.view || undefined, range: t.range || undefined });
  } catch (e) {
    say(doc, 'The debugger didn\'t open', /not built yet/.test((e && e.message) || '') ? 'This xbind serves the debugger\'s contract only: its views come with a later xbind.' : 'Reload this window; if it stays so, xbind may need an update.', null, e && e.message);
    return;
  }
  // the address moves (a link followed here, the debugger's own Copy link): select what it names now
  addEventListener('hashchange', () => {
    const n = parse(location.hash).trace;
    if (n && n.run === t.run && dbg) { if (atOf(n)) dbg.select(atOf(n)); if (n.view) dbg.show(n.view); }
    else if (n && n.run !== t.run) location.reload();
  });
  void traceHash;
}

