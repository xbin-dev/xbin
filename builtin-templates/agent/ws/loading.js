// ws/loading.js — the workspace agent's page while it starts (D235): what
// boot.js draws the moment it runs on a sealed component's path, before the
// backend has said what this page is. A first start builds or starts the
// person's backend and xbind holds the page's first request meanwhile —
// seconds — so this is already the agent's page, in grey: the strip and
// the conversation as inert blocks and lines, one status line that says
// what happens, and a real message box the person can type into at once.
// ws/page.js takes over from it in one swap once it can draw the real
// content, and what was typed becomes that session's draft, with the caret
// and the focus (handOver).
//
// No lit, no kit: boot.js loads it first and the page's own modules after.
// Its layout is the page's own stylesheet (ws/css.js) and the kit's
// composer box rules (copied below: hack/agent-template-ws-page.test.mjs
// holds them to /vendor/chat/css.js), so the strip and the box don't move
// when the page takes over. Pure but for show().
import { WS_CSS } from './css.js';

/** The times it goes by (ms): when "taking longer" is said, and how long a new try runs before a failure's words go. */
export const LOADING = Object.freeze({ slowAfterMs: 20000, backAfterMs: 2000 });

/** The words: the page's own where it shows the same thing (ws/words.js W.placeholder, W.hint, W.title). */
export const WORDS = Object.freeze({
  title: 'Workspace agent',
  starting: 'Starting your workspace agent…',
  slow: 'Still starting your workspace agent. Its first start sets it up, and some installs compile it first, so this can take a while. This page keeps trying.',
  offline: 'No connection to xbind. What you type stays here; this page keeps trying.',
  refused: (error) => `xbind could not start your workspace agent${error ? `: ${String(error).replace(/[.\s]+$/, '')}` : ''}. What you type stays here; this page keeps trying.`,
  broken: (error) => `The workspace agent’s page did not load${error ? `: ${String(error).replace(/[.\s]+$/, '')}` : ''}. Reload to try again.`,
  tryAgain: 'Try again',
  reload: 'Reload',
  hint: 'Your message stays here while the agent starts.',
  placeholder: 'Ask for an outcome…',
  label: 'Message to your workspace agent',
  sendTitle: 'Send waits until the agent has started',
  // the line the page shows under the box before a first message: its room is kept, so the box doesn't move
  room: 'Say what you want and how you’ll know it’s done. The agent works out the steps.',
});

/**
 * statusOf({state, error}): the status line — {text, tone, working, action}.
 * state: starting | slow | offline | refused | broken. working: the live
 * line (bx-working) is on; tone '' | 'warn' | 'bad'; action '' | 'retry' |
 * 'reload'.
 */
export function statusOf({ state = 'starting', error = '' } = {}) {
  switch (state) {
    case 'slow': return { text: WORDS.slow, tone: '', working: true, action: '' };
    case 'offline': return { text: WORDS.offline, tone: 'warn', working: false, action: 'retry' };
    case 'refused': return { text: WORDS.refused(error), tone: 'warn', working: false, action: 'retry' };
    case 'broken': return { text: WORDS.broken(error), tone: 'bad', working: false, action: 'reload' };
  }
  return { text: WORDS.starting, tone: '', working: true, action: '' };
}

/** The kit's composer box (/vendor/chat/css.js, "the composer"), rule for rule. */
export const KIT_COMPOSER_CSS = [
  '.bxc-compose { display: flex; gap: 8px; align-items: flex-end; }',
  `.bxc-compose textarea { flex: 1; resize: none; box-sizing: border-box; min-height: var(--bx-control-h, 28px);
    background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0);
    border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); padding: 4px 8px; max-height: 40vh; }`,
  '.bxc-compose textarea::placeholder { color: var(--bx-subtle, #8E91A2); opacity: 1; }',
  `.bxc-compose button { box-sizing: border-box; min-height: var(--bx-control-h, 28px); padding: 0 11px; cursor: pointer; font-weight: 600;
    border: 1px solid var(--bx-accent, #8C9BFF); background: var(--bx-accent, #8C9BFF); color: var(--bx-accent-ink, #0B0C12); border-radius: var(--bx-radius, 2px); }`,
  '.bxc-compose button:disabled { opacity: .5; cursor: default; }',
];

const CSS = `
/* the normal page's shell is never shown here (index.html hides it already where xbind names a system component) */
body > .wrap { display: none !important; }
.wsl [hidden] { display: none !important; }
.wsl-composer { display: block; font: var(--bx-font); letter-spacing: var(--bx-tracking-ui); }
${KIT_COMPOSER_CSS.join('\n')}
/* placeholders: the controls and the first content to come, inert, in the tokens */
.wsl [aria-hidden="true"] { pointer-events: none; user-select: none; }
.wsl-b { display: block; flex: none; box-sizing: border-box; height: var(--bx-control-h); border: 1px solid var(--bx-border); border-radius: var(--bx-radius);
  background: var(--bx-panel-2); }
.wsl-sess { width: 96px; }
.wsl-chip { flex: 0 1 240px; min-width: 64px; margin-left: auto; }
.wsl-menu { width: var(--bx-control-h); }
.wsl-ph { max-width: 720px; display: flex; flex-direction: column; gap: 8px; }
.wsl-l { display: block; height: 8px; border-radius: var(--bx-radius); background: var(--bx-border); }
.wsl-l.h { height: 16px; width: 40%; margin: 8px 0 4px; }
.wsl-l.w1 { width: 68%; } .wsl-l.w2 { width: 52%; } .wsl-l.w3 { width: 74%; } .wsl-l.w4 { width: 46%; }
.wsl-cols { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 8px 16px; margin: 8px 0; }
.wsl-cols > div { display: flex; flex-direction: column; gap: 8px; }
.wsl-ph .wsl-b { width: 100%; }
/* the status line: the page's banner, the live line on its top edge while the agent starts */
.wsl-status { align-items: center; }
.wsl-status .wsl-ic { display: inline-flex; flex: none; color: var(--bx-warn); }
.wsl-status.bad .wsl-ic { color: var(--bx-danger); }
.wsl-status > button { flex: none; }
/* the hint keeps the room of the page's own line there, so the box stays where it is */
.wsl-hint { display: grid; }
.wsl-hint > span { grid-area: 1 / 1; }
.wsl-room { visibility: hidden; }
`;

const HTML = `
<div class="wsp-strip" aria-hidden="true"><span class="wsl-b wsl-sess"></span><span class="wsl-b wsl-chip"></span><span class="wsl-b wsl-menu"></span></div>
<div class="wsp-banner wsl-status bx-working" role="status"><span class="wsl-ic" hidden><bx-icon aria-hidden="true"></bx-icon></span><div class="wsp-bt"></div><button type="button" hidden></button></div>
<main class="wsp-main" aria-hidden="true"><div class="wsl-ph">
  <span class="wsl-l h"></span><span class="wsl-l w1"></span>
  <div class="wsl-cols"><div><span class="wsl-l w2"></span><span class="wsl-l w3"></span><span class="wsl-l w4"></span></div><div><span class="wsl-l w4"></span><span class="wsl-l w2"></span></div></div>
  <span class="wsl-b"></span><span class="wsl-b"></span><span class="wsl-b"></span>
</div></main>
<div class="wsp-compose">
  <div class="wsl-composer"><div class="bxc-compose"><textarea rows="1" autocomplete="off" aria-describedby="wsl-hint"></textarea><button class="bxc-send" type="button" disabled>Send</button></div></div>
  <p class="wsp-hint wsl-hint"><span id="wsl-hint"></span><span class="wsl-room" aria-hidden="true"></span></p>
</div>`;

/**
 * show(doc): draw the loading state into doc's body (the normal shell stays,
 * hidden, until ws/page.js or boot.js replaces it). → the handle:
 *   wait(ms)     a wait between two tries of boot.js's pageMode, cut short by Try again
 *   asking()     a try starts (a failure's words go once it has run a while)
 *   waiting(why) a try decided nothing: pageMode's onWait ({kind: offline | refused, error})
 *   broken(err)  ws/page.js did not load
 *   settled()    → a Promise: no IME composition in progress in the box
 *   handOver()   → {text, start, end, dir, focused}: the box as it is now, for the page's composer
 *   remove(normal)  take it away (normal: the normal page follows — its title back)
 */
export function show(doc = globalThis.document, { now = () => Date.now() } = {}) {
  const win = doc.defaultView || globalThis.window;
  const t0 = now();
  const title = doc.title;
  const style = doc.createElement('style');
  style.dataset.of = 'ws-loading';
  style.textContent = WS_CSS + CSS;
  doc.head.append(style);
  doc.title = WORDS.title;
  const root = doc.createElement('div');
  root.id = 'ws-loading';
  root.className = 'wsp wsl';
  root.innerHTML = HTML;
  const $ = (s) => root.querySelector(s);
  const ta = $('textarea'), line = $('.wsl-status'), say = $('.wsl-status .wsp-bt'), act = $('.wsl-status > button'), ic = $('.wsl-ic'), glyph = $('.wsl-ic bx-icon');
  ta.placeholder = WORDS.placeholder;
  ta.setAttribute('aria-label', WORDS.label);
  $('.bxc-send').title = WORDS.sendTitle;
  $('#wsl-hint').textContent = WORDS.hint;
  $('.wsl-room').textContent = WORDS.room;
  doc.body.append(root);
  import('/vendor/bx-icons.js').catch(() => { /* an older xbind: words without the glyph */ });

  const st = { state: 'starting', error: '' };
  const base = () => (now() - t0 >= LOADING.slowAfterMs ? 'slow' : 'starting');
  const timers = new Set();
  const later = (fn, ms) => { const t = setTimeout(() => { timers.delete(t); fn(); }, ms); timers.add(t); return t; };
  const drop = (t) => { if (t) { clearTimeout(t); timers.delete(t); } };
  function draw() {
    const s = statusOf(st);
    say.textContent = s.text;
    line.classList.toggle('bx-working', s.working);
    line.classList.toggle('warn', s.tone === 'warn');
    line.classList.toggle('bad', s.tone === 'bad');
    ic.hidden = !s.tone;
    glyph.setAttribute('name', s.tone === 'bad' ? 'error' : 'warning');
    act.hidden = !s.action;
    act.textContent = s.action === 'reload' ? WORDS.reload : WORDS.tryAgain;
  }
  const set = (state, error = '') => { st.state = state; st.error = error; draw(); };
  draw();
  later(() => { if (st.state === 'starting') set('slow'); }, LOADING.slowAfterMs);

  // the box: as tall as its text, up to 40 % of the page (the kit's composer: _fit); Enter sends nothing yet
  function fit() {
    ta.style.height = 'auto';
    const border = ta.offsetHeight - ta.clientHeight;
    const cap = Math.max(48, (root.getBoundingClientRect().height || win.innerHeight) * 0.4);
    const want = ta.scrollHeight + border;
    ta.style.height = Math.min(want, cap) + 'px';
    ta.style.overflowY = want > cap ? 'auto' : 'hidden';
  }
  fit();
  ta.addEventListener('input', fit);
  ta.addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229) e.preventDefault(); });
  // an IME composition is never cut short: the page takes over once it ended
  let composing = false;
  const idle = [];
  // (after the composition's own last input event; a new composition begun meanwhile is waited for in turn)
  const settle = () => { composing = false; later(() => { if (!composing) for (const f of idle.splice(0)) f(); }, 0); };
  ta.addEventListener('compositionstart', () => { composing = true; });
  ta.addEventListener('compositionend', settle);
  ta.addEventListener('blur', () => { if (composing) settle(); });
  // the chrome opened the dock to type (xbin:agent-context, as ws/page.js answers it): the box takes the keys
  const focusBox = () => { if (root.isConnected && !ta.readOnly) ta.focus(); };
  const early = globalThis.wsEarlyContext;
  if (early && early.type === 'xbin:agent-context') focusBox();
  const onMessage = (e) => { if (e.source === win.parent && e.data && e.data.type === 'xbin:agent-context') focusBox(); };
  win.addEventListener('message', onMessage);

  let wake = null, back = null;
  act.addEventListener('click', () => {
    if (st.state === 'broken') { win.location.reload(); return; }
    set(base());
    if (wake) wake();
  });

  return {
    el: root,
    wait(ms) {
      return new Promise((resolve) => {
        const t = later(() => { wake = null; resolve(); }, ms);
        wake = () => { drop(t); wake = null; resolve(); };
      });
    },
    asking() {
      drop(back);
      if (st.state === 'offline' || st.state === 'refused') back = later(() => { if (st.state === 'offline' || st.state === 'refused') set(base()); }, LOADING.backAfterMs);
    },
    waiting(why) {
      drop(back);
      if (st.state !== 'broken' && why && (why.kind === 'offline' || why.kind === 'refused')) set(why.kind, why.error || '');
    },
    broken(err) { set('broken', String(err || '')); },
    settled() { return composing ? new Promise((r) => idle.push(r)) : Promise.resolve(); },
    handOver() {
      const h = { text: ta.value, start: ta.selectionStart, end: ta.selectionEnd, dir: ta.selectionDirection || 'none', focused: doc.activeElement === ta };
      ta.readOnly = true; // nothing lands here any more
      return h;
    },
    remove(normal = false) {
      for (const t of timers) clearTimeout(t);
      timers.clear();
      win.removeEventListener('message', onMessage);
      root.remove();
      style.remove();
      if (normal && doc.title === WORDS.title) doc.title = title;
    },
  };
}
