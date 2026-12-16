// native.js — this tile in the xbin app. The tile's UI stays its page,
// index.html: the screen below shows that page inside the app's own screen
// (a canvas of the tile's page, docs/native.md "Escape hatches"), so an edit
// to index.html shows on a phone as it does in a browser. The file exists
// because the card on the app's mobile screens (card.js) runs in the tile's
// native runtime, which this file is the entry of.
//
// When you build a native view (docs/native.md: screens, rows, forms drawn
// with the phone's own controls), replace the canvas with it and keep the
// card.js import. An app too old for a canvas that fills its screen shows the
// page itself, which is the same thing.
import { html, render } from '/vendor/xb-native.js';
import './card.js';

render(html`<screen title=${xbin.self.split('/').pop()} style="scroll"><canvas src="index.html" fill/></screen>`);
