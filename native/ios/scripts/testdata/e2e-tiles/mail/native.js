// A mail inbox as a native view (see xbin.json): the list and a letter side
// by side on a wide screen, one over the other on a phone.
import { html, render } from '/vendor/xb-native.js';
import { s, set, paint, onPaint, letters } from './state.js';
import { list, drawer } from './list.js';
import { letter } from './letter.js';
import { compose } from './compose.js';
import { assistant } from './chat.js';

onPaint(() => render(html`
  <split detail=${s.open !== null} @close=${() => set({ open: null })}>
    ${list()}
    ${s.open === 'agent' ? assistant() : letter()}
  </split>
  ${drawer()}
  ${compose()}`));

const linked = () => new URLSearchParams(location.hash.slice(1)).get('m');
const go = () => { const id = linked(); if (letters.some((l) => l.id === id) || id === 'agent') set({ open: id }); else paint(); };
window.addEventListener('hashchange', go);
go();
