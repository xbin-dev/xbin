// examples/counter-go/native.js — the counter as a native screen for the xbin
// app (docs/frontend-kit.md). Same endpoints as index.html: GET /count to show
// it, POST /count then a reload to increment. The web page stays the tile's UI
// everywhere else; this file is only loaded by the app's native runtime.
//
// Its card on the app's mobile screens is card.js (xbin.json "mobile"),
// imported here so a runtime the app opened for the whole tile draws the card
// too. `#history` is its inner screen (the card opens it): the last
// increments, pushed over the counter.
import { html, render, native, nothing, repeat } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';
import './card.js';

let count = null, busy = false, err = '', history = null;
let route = location.hash.replace(/^#/, '');

async function load() {
  try {
    count = (await selfApi('/count')).count;
    if (route === 'history') history = (await selfApi('/stats')).history;
    err = '';
  } catch (e) { err = String(e.message ?? e); }
  paint();
}
async function inc() {
  busy = true; paint();
  try { await selfApi('/count', { method: 'POST' }); await load(); } catch (e) { err = String(e.message ?? e); }
  finally { busy = false; paint(); }
}
const counter = () => html`
  <screen title="Counter" style="form">
    <section>
      <row title="Count" detail=${count ?? '…'} mono="detail"/>
      <button role="primary" icon="plus" ?busy=${busy} @tap=${inc}>+1</button>
      ${err ? html`<notice tone="danger" text=${err}/>` : nothing}
    </section>
  </screen>`;
const paint = () => {
  if (route !== 'history') { render(counter()); return; }
  // the inner screen: pushed over the counter, Back pops it
  render(html`<nav @pop=${() => { route = ''; history = null; paint(); }}>
    ${counter()}
    <screen title="History" style="list"><section>
      ${history === null ? html`<progress label="loading…"/>` : !history.length ? html`<empty icon="clock" title="No increments yet"/>`
        : repeat(history, (h) => h.at, (h) => html`<row title=${String(h.count)} subtitle=${h.by} detail=${new Date(h.at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })} mono="title"/>`)}
    </section></screen>
  </nav>`);
};
addEventListener('hashchange', () => { route = location.hash.replace(/^#/, ''); load(); });
native.on('changed', load);
paint();   // at once: the app wants a tree before the backend answers (a cold start can take seconds)
load();
