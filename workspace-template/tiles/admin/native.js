// native.js — the admin console in the xbin app. The console stays its page
// (index.html): this screen shows that page inside the app's own screen (a
// canvas of the tile's page, docs/native.md "Escape hatches"), at the tab its
// address names (#components, #users, …: the page's own fragments). The file
// exists because the console's card on the app's mobile screens (card.js:
// alerts, switched-off and deleted tiles) runs in the tile's native runtime,
// which this file is the entry of. An app too old for a canvas that fills its
// screen shows the page itself, which is the same thing.
import { html, render } from '/vendor/xb-native.js';
import './card.js';

const draw = () => {
  const tab = (globalThis.location?.hash || '').replace(/^#/, '');
  render(html`<screen title="Admin" style="scroll"><canvas src=${tab ? `index.html#${tab}` : 'index.html'} fill/></screen>`);
};
globalThis.addEventListener?.('hashchange', draw);
draw();
