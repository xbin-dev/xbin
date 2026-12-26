// examples/counter-go/native.js — the counter as a native view for the xbin app: a list screen, a form in a
// sheet, a write that can be taken back, and the card. Read it beside docs/native.md; the web page (index.html)
// stays the tile's UI in the browser.
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { cachedApi, peekCached, selfApi, jbody } from '/vendor/bx-kit.js';
import './card.js'; // the tile's card on the app's mobile screens

let s = null;      // GET /stats: {count, step, goal, history: [{at, by, count}]}
let failed = '';   // why the last request didn't work
let draft = null;  // the open form: {goal, step}

async function load() {
  try { s = (await cachedApi('/stats')).data; failed = ''; } catch (e) { failed = String(e.message ?? e); }
  paint();
}
// act: one write, then what it changed
async function act(path, opts = { method: 'POST' }) {
  try { await selfApi(path, opts); } catch (e) { failed = String(e.message ?? e); paint(); return false; }
  await load();
  return true;
}
async function reset() { // it can be taken back, so it happens at once and nothing asks first
  if (await act('/reset')) native.toast({ text: 'Counter reset', undo: () => act('/reset/undo') }).catch(() => {});
}
async function save() {
  const { goal, step } = draft;
  if (await act('/goal', jbody({ value: goal }, 'PUT')) && await act('/step', jbody({ value: step }, 'PUT'))) edit(null);
}
const edit = (o) => { draft = o && { ...draft, ...o }; paint(); };

const counter = () => html`
  <screen title="Counter" style="list" refreshable @refresh=${load}>
    <toolbar>
      <menu icon="ellipsis" label="More">
        <button icon="sliders" ?disabled=${!s} @tap=${() => edit({ goal: s.goal, step: s.step })}>Goal and step</button>
        <button icon="history" ?disabled=${!s?.count} @tap=${reset}>Reset</button>
      </menu>
    </toolbar>
    <toolbar place="bottom">
      <button style="filled" ?disabled=${!s} @tap=${() => act('/count')}>${`+${s?.step ?? 1}`}</button>
    </toolbar>
    ${failed ? html`<notice tone="danger" text=${failed}><button @tap=${load}>Try again</button></notice>` : nothing}
    <section>
      <stack>
        ${s ? html`<stat label="Count" value=${s.count}/>
          <meter label="Goal" value=${s.count} max=${s.goal} detail=${`${s.count} of ${s.goal}`}/>` : html`<skeleton kind="stat"/>`}
      </stack>
    </section>
    ${s?.history.length ? html`<section title="Last counted">
      ${repeat(s.history, (h) => h.at, (h) => html`<row avatar=${{ name: h.by }} title=${h.count} subtitle=${h.by} detailAt=${h.at} detailPlace="title"/>`)}
    </section>` : nothing}
  </screen>`;

const form = () => html`
  <sheet open=${!!draft} title="Goal and step" detents="fit" @dismiss=${() => edit(null)}>
    <toolbar><button role="primary" ?disabled=${!draft || (draft.goal === s.goal && draft.step === s.step)} @tap=${save}>Save</button></toolbar>
    ${draft ? html`<section>
      <stepper label="Goal" value=${draft.goal} min="10" max="1000" step="10" @change=${(e) => edit({ goal: e.value })}/>
      <slider label="Step" value=${draft.step} min="1" max="10" step="1" @change=${(e) => edit({ step: e.value })}/>
    </section>` : nothing}
  </sheet>`;

const paint = () => render(html`${counter()}${form()}`);

native.on('changed', load);                      // the backend said something changed (xbin.TileChanged)
s = (await peekCached('/stats'))?.data ?? null;  // what this phone kept from last time, before anything is asked
paint();
load();
