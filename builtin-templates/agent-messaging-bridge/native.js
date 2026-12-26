// native.js — the messaging bridge in the xbin app: the conversations it
// carries (native/list.js), one of them (native/talk.js), the connection and
// what it still needs (native/connect.js). The words are model/bridge.js's.
//
// Its addresses (the inner screens the app opens from the card, and links):
// #c=<account>|<conversation>, #connect, #link (link your chat account).
// Its card on the app's mobile screens is card.js (xbin.json "mobile"),
// imported here so a runtime opened for the whole tile draws it too.
import { html, render, native } from '/vendor/xb-native.js';
import './card.js';
import { s, set, view, wide, kept, load, loadLinks, openTalk } from './native/ui.js';
import { listScreen } from './native/list.js';
import { talkScreen } from './native/talk.js';
import { connectScreen, logScreen, sheetTpl } from './native/connect.js';

const inner = () => (s.open ? [talkScreen()] : s.screen === 'log' ? [connectScreen(), logScreen()] : s.screen === 'connect' ? [connectScreen()] : []);
// left: how many of the pushed screens stay (0: the list)
const pop = (left) => set(left > 0 && s.screen === 'log' ? { screen: 'connect' } : { open: null, msgs: null, screen: '', err: '' });

view.paint = () => {
  const over = inner();
  const body = wide()
    ? html`<split detail=${over.length > 0} @close=${() => pop(0)}>${listScreen()}${over.length ? html`<nav @pop=${(e) => pop(Number(e.depth) || 1)}>${over}</nav>` : s.st ? connectScreen() : html`<screen title="" style="scroll"/>`}</split>`
    : html`<nav @pop=${(e) => pop((Number(e.depth) || 1) - 1)}>${listScreen()}${over}</nav>`;
  render(html`${body}${sheetTpl()}`);
  try { native.saveState({ open: s.open, screen: s.screen }); } catch { /* no app */ }
};

function go(hash) {
  const [k, v = ''] = String(hash || '').replace(/^#/, '').split(/=(.*)/s);
  if (k === 'c' && v.includes('|')) { openTalk(...decodeURIComponent(v).split('|')); return true; }
  if (k === 'connect' || k === 'link') { set({ open: null, screen: 'connect', sheet: k === 'link' ? { kind: 'link', code: v } : null }); return true; }
  return false;
}

// on screen it follows the backend's changed signal; while it connects, or the console is played, it looks every 2 s
let timer = null;
function tick() {
  clearTimeout(timer);
  const p = s.st?.state;
  const soon = p && (p.phase === 'connecting' || (p.platform === 'console' && s.open) || (s.msgs || []).some((m) => m.state === 'sending'));
  timer = setTimeout(async () => { if ((globalThis.document?.visibilityState ?? 'visible') === 'visible' && !s.busy) await load(); tick(); }, soon ? 2000 : 30000);
}

native.on('changed', load);
native.on('width', () => view.paint());
globalThis.addEventListener?.('hashchange', () => go(globalThis.location.hash));
if (!go(globalThis.location?.hash)) {
  const was = native.state;
  if (was?.open) openTalk(was.open.account, was.open.id);
  else if (was?.screen) set({ screen: was.screen });
}
view.paint();
kept().catch(() => {}).then(load).then(() => { tick(); loadLinks(); });
