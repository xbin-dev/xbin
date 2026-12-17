// card.js — this tile's card on the xbin app's mobile screens: the smallest
// correct card, to copy and grow (docs/native.md "Build a card" walks
// through it). The app shows it in a grid box under a title bar it draws
// itself (the tile's name, its marks); this module draws only the body.
//
// 1. Where it comes from. xbin.json's "mobile" names this file as the card
//    entry ("screen": "./card.js"): the app boots it alone for the card, so
//    it stays small. The tile has no native view (no native.js): opening it
//    opens its page, index.html. When you build one (docs/native.md), have
//    its native.js import this file, so a runtime opened for the whole tile
//    draws the card as well.
import { html, widget, native } from '/vendor/xb-native.js';

function paint() {
  // 2. Only for an app that draws the control kit's cards. Without it
  //    (an older app) draw nothing: the app shows its standard card.
  if (!native.supports('cards')) return;
  // 3. The box the person chose: columns of the screen's grid (span) and
  //    rows of 44 pt (or "auto"). Show fewer things on a small card, not
  //    smaller ones. null where the app says nothing: lay out for 2 × 3.
  const box = native.card ?? { span: 2, rows: 3 };
  const small = box.span <= 2;
  const short = box.rows !== 'auto' && box.rows <= 2; // two rows hold two lines of words: the title bar opens the page
  const roomy = !small && (box.rows === 'auto' || box.rows >= 4); // room for one more line: a fact
  //    A larger text size grows the card by whole rows: the app adds the
  //    reader's textScale and the box the card grows to, grownHeight (the
  //    content's points). Lay out in it, each line textScale taller (20 pt
  //    a line of words, 40 a button with its gap, about 8.5 pt a
  //    character): the button only where the whole sentence still fits
  //    beside it — the title bar opens the page too. Fewer things first.
  const TEXT = 'A blank tile. Edit card.js to show what matters here at a glance.';
  const k = box.textScale > 1 ? box.textScale : 1;
  const room = box.grownHeight || box.height || 104;
  const need = Math.ceil(TEXT.length / Math.max(8, Math.floor((box.width || (small ? 167 : 358)) / (8.5 * k))));
  const lines = (extra) => Math.floor((room - extra * 40 * k) / (20 * k));
  const button = !short && (k === 1 || lines(roomy ? 2 : 1) >= need);
  const words = k === 1 ? (small && !short ? 3 : 2) : Math.max(2, lines((button ? 1 : 0) + (roomy ? 1 : 0)));
  // 4. widget() draws the card: the same templates as render(), with the
  //    card's vocabulary (stat, kv, meter, time, row, button, …).
  //    `action` is what THE APP does on a tap, even from its kept copy of
  //    this card while this code isn't running: open the web page here.
  widget(html`<stack gap="s">
    <text style="subheadline" tone="muted" lines=${words}>${TEXT}</text>
    ${roomy ? html`<kv rows=${[{ label: 'Tile', value: xbin.self, mono: true, action: { copy: xbin.self } }]}/>` : ''}
    ${button ? html`<button style="bordered" size="s" icon="external" action=${{ web: '' }}>Open the page</button>` : ''}
  </stack>`);
}

// 5. Lay out again when the person resizes the card.
native.on('card', paint);
paint();
// 6. Say the card shows real data now: the app swaps the copy it kept of
//    this card for this one, by key — nothing that didn't change moves.
native.ready();

// 7. A card that shows data (docs/native.md "Build a card", "The changed
//    signal"):
//    - read ONE small route of your backend with cachedApi('/card') from
//      /vendor/bx-kit.js, and paint at once from peekCached('/card') — the
//      answer this phone kept from last time — before the request returns;
//    - call native.ready() after the first paint of real data, and
//      native.cardState({state: 'loading' | 'error' | 'empty', text}) while
//      there is none to show (null clears it);
//    - answer that route with xbin.JSONETag in the backend (an unchanged
//      answer is a 304), and call xbin.TileChanged after every write that
//      changes it; reload here on native.on('changed', …) and
//      native.on('refresh', …) — never on a timer;
//    - a button that changes something carries an action the app sends to
//      your own API: {call: {path: '/count', then: 'refresh'}}.
