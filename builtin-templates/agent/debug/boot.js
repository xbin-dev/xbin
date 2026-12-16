// debug/boot.js — this agent's context debugger ("Diagnose context", D355):
// is this xbind new enough for the page, then the conversation the address
// names (#trace=<run>&call=…&part=…&range=…&at=…&view=…, model/router.js),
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

if (typeof document !== 'undefined' && document.getElementById('debug')) boot();
