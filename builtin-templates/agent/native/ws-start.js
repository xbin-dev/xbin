// native/ws-start.js — the workspace agent's native view while it starts
// (D319 in the app, D324), and the shape the view's own main screen shares
// with it. native.js draws it at once on a sealed component's path, before
// the backend has said what this tile is: xbind holds the first request
// while it builds and starts the person's backend — seconds, a minute on a
// first start that compiles — so the view is already the agent's: its
// screen, one status card that says what happens (the live mark on it while
// it starts), and a real message box the person can type into at once.
//
// The view (native/ws.js) takes over in one paint once it has the state, the
// sessions and the session in view: what was typed is that session's draft.
// Both draw the same nav and screen — `shell` below holds the slots — so the
// message box keeps its key (`…main.7.1`) and the app gets a patch, not a new
// tree: the box the person types in stays the same box, the keyboard up.
//
// The words are the web's loading state's (ws/loading-words.js WORDS, statusOf):
// starting; after 20 s that it takes longer and why; no connection, or xbind's
// refusal, with Try again; a view that did not load, with Reload.
import { html, render, nothing, native } from '/vendor/xb-native.js';
import { screensTpl } from './screens.js';
import { WORDS, LOADING, statusOf } from '../ws/loading-words.js';
import { folds } from './caps.js';

const has = (name, rev = 1) => { try { return !!native.supports?.(name, rev); } catch { return false; } };

/**
 * shell(parts): the main screen — the screen (titleTap: its title is a control) and its slots, in order:
 * toolbar, connection, top (banners), err, note, body (the transcript),
 * after (the send error), composer (a template whose second root is the
 * composer). The view and the starting screen draw through it, so their
 * nodes share keys.
 */
export const shell = (p) => html`<screen title=${p.title} style="scroll" @appear=${p.appear || nothing} @title=${p.titleTap || nothing}>${p.toolbar ?? nothing}${p.connection ?? nothing}${p.top ?? nothing}${p.err ?? nothing}${p.note ?? nothing}${p.body ?? nothing}${p.after ?? nothing}${p.composer ?? nothing}</screen>`;

/** frame(screens, pop, sheets): the view's tree — its nav of screens ({key, tpl}), the sheets over it. */
export const frame = (screens, pop, sheets = nothing) => html`<nav @pop=${pop || nothing}>${screensTpl(screens)}</nav>${sheets}`;

// the starting screen's state: the status, what was typed, whether Send was tried
const st = { on: false, state: 'starting', error: '', draft: '', sent: false, t0: 0, slowT: null, backT: null, wake: null, painted: false };

function draw() {
  if (!st.on) return;
  const s = statusOf(st);
  const retry = () => {
    if (st.state === 'broken') { try { globalThis.location.reload(); } catch { /* a document that can't */ } return; }
    set(base());
    if (st.wake) st.wake();
  };
  // the status: while it starts, a card with the live mark on it (D313) where the app draws one; a failure a notice
  // with its way forward
  const status = s.tone
    ? html`<notice tone=${s.tone === 'bad' ? 'danger' : 'warn'} text=${s.text}/>${s.action ? html`<button role="primary" @tap=${retry}>${s.action === 'reload' ? WORDS.reload : WORDS.tryAgain}</button>` : nothing}`
    : has('card', 2) ? html`<card live="work"><text>${s.text}</text></card>` : html`<notice tone="info" text=${s.text}/>`;
  const box = html`${nothing}<composer style=${folds() ? 'box' : nothing} value=${st.draft} placeholder=${WORDS.placeholder} hint=${has('composer', 2) && st.sent ? WORDS.sendTitle : nothing}
    @input=${(e) => { st.draft = String(e.value ?? ''); }} @send=${(e) => { st.draft = String(e.value ?? ''); st.sent = true; draw(); }}/>`;
  render(frame([{ key: 'main', tpl: () => shell({ title: WORDS.title, top: status, composer: box }) }]));
  st.painted = true;
}

const base = () => (Date.now() - st.t0 >= LOADING.slowAfterMs ? 'slow' : 'starting');
function set(state, error = '') { st.state = state; st.error = error; draw(); }

/**
 * begin(): the starting screen, drawn now. → its handle, as ws/loading.js
 * show()'s for the web page:
 *   wait(ms)      a wait between two of pageMode's tries, cut short by Try again
 *   asking()      a try starts (a failure's words go once it has run a while)
 *   waiting(why)  a try decided nothing: pageMode's onWait ({kind: offline | refused, error})
 *   broken(err)   the view did not load
 */
export function begin() {
  Object.assign(st, { on: true, state: 'starting', error: '', t0: Date.now() });
  st.slowT = setTimeout(() => { if (st.state === 'starting') set('slow'); }, LOADING.slowAfterMs);
  draw();
  return {
    wait: (ms) => new Promise((resolve) => {
      const t = setTimeout(() => { st.wake = null; resolve(); }, ms);
      st.wake = () => { clearTimeout(t); st.wake = null; resolve(); };
    }),
    asking() {
      clearTimeout(st.backT);
      if (st.state === 'offline' || st.state === 'refused') st.backT = setTimeout(() => { if (st.state === 'offline' || st.state === 'refused') set(base()); }, LOADING.backAfterMs);
    },
    waiting(why) {
      clearTimeout(st.backT);
      if (st.state !== 'broken' && why && (why.kind === 'offline' || why.kind === 'refused')) set(why.kind, why.error || '');
    },
    broken(err) { set('broken', String(err || '')); },
  };
}

/** active(): the starting screen is what the app shows (the view holds its own drawing until it takes over). */
export const active = () => st.on && st.painted;

/**
 * handOver(): the view takes over — the starting screen stops, and what was
 * typed in its box is returned, for the session's draft ('' none).
 */
export function handOver() {
  if (!st.on) return '';
  st.on = false;
  clearTimeout(st.slowT); clearTimeout(st.backT);
  if (st.wake) st.wake();
  return st.draft;
}

/** end(): the normal view follows (the backend said so): nothing to hand over. */
export function end() { handOver(); }

/** testApi: what a test reads of the starting screen. */
export const testApi = () => ({ on: st.on, state: st.state, draft: st.draft });
