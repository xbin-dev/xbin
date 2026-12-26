// card.js — the chat tile's card on the app's mobile screens (xbin.json
// "mobile"; docs/native.md §The control kit): New chat, and the last ones to
// go back to. What it shows is the phone's own (chats.js): it calls nothing.
// native.js imports it, so a runtime opened for the whole tile draws it too.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import * as C from './chats.js';

let list = null;

function paint() {
  const box = native.card ?? { span: 2, rows: 3, height: 104 };
  const k = box.textScale > 1 ? box.textScale : 1;
  const room = (box.grownHeight || box.height || (box.rows === 'auto' ? 372 : 104)) / k;
  const wide = box.span > 2, n = Math.max(0, Math.floor((room - 38) / 29));
  widget(html`<stack gap="s">
    <button style="filled" size="s" icon="compose" action=${{ open: 'new' }}>New chat</button>
    ${list?.length && n ? html`<agenda rows=${list.slice(0, n).map((c) => ({ at: wide ? c.at : undefined, format: 'relative', title: c.title, action: { open: `c=${c.id}` } }))}/>` : nothing}
  </stack>`);
}
async function load() { list = await C.all(); paint(); native.ready(); }
if (native.supports('cards')) {
  native.on('card', paint);
  native.on('refresh', load);
  document.addEventListener('visibilitychange', load);
  load();
}
