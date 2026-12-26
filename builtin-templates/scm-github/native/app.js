// native/app.js — the view put together: the list and what is open over it,
// side by side on an iPad, one over the other on a phone; the sheets over both.
import { html, render, native } from '/vendor/xb-native.js';
import { s, set, onPaint, start as begin, back, go, loadInbox, loadSignin, loadView, mine } from './state.js';
import { list } from './list.js';
import { pull } from './pull.js';
import { filesScreen, filesSheet, check } from './files.js';
import { issue } from './issue.js';
import { writing } from './write.js';
import { settings } from './settings.js';
import { signin } from './signin.js';

const SCREEN = { pull, issue, files: filesScreen, check };
const nothingOpen = () => html`<screen title=""><empty icon="branch" title="Nothing selected"/></screen>`;

function view() {
  if (!mine || (s.inbox && s.inbox.signin !== 'done')) return html`${signin()}${settings()}`;
  const top = s.stack[0];
  return html`
    <split detail=${!!top} @close=${() => back(0)}>
      ${list()}
      ${top ? html`<nav @pop=${(e) => back(Math.max(1, Number(e.depth) || 1))}>${s.stack.map((e) => SCREEN[e.kind](e, top))}</nav>` : nothingOpen()}
    </split>
    ${writing()}
    ${filesSheet()}
    ${settings()}`;
}

export function start() {
  onPaint(() => render(view()));
  addEventListener('hashchange', () => go(location.hash));
  native.on('width', () => set({}));
  native.on('changed', () => { if (!mine) { loadSignin(); return; } loadInbox(true); if (s.stack[0]) loadView(s.stack[0], true); });
  begin();
}
