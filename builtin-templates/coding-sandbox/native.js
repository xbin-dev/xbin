// native.js — the coding-sandbox tile's native view: what the xbin app draws
// with platform UI instead of the web page, from the model both views share
// (model/).
//
//   Sandboxes   the list (native/boxes.js) → one (native/box.js) → its files
//               (native/files.js), ports, snapshots; a terminal (native/term.js)
//   Images      the list → one (native/images.js)
//   Settings    native/settings.js → what is in use, the host
//   + a sheet for everything that is written (native/sheets.js)
//
// Images and Settings are an operator's. On a phone the places are tabs, each
// a stack of screens; on an iPad they are chips over the first column, what
// is chosen beside it. Everyone else has the sandboxes alone.
//
// Its addresses (the inner screens the app opens from the card, and links):
// #mine, #mine=<id>, #ops (everyone's), #images, #settings, #new — read at
// start and on hashchange (go()). Its card on the app's mobile screens is
// native/card.js (xbin.json "mobile"), imported here so a runtime opened for
// the whole tile draws it.
//
// The web's features and this view's are held level by model/features.js
// (native-features.js says what this view implements; the parity test is
// hack/coding-sandbox-ui.test.mjs).
import { html, render, repeat, nothing, native } from '/vendor/xb-native.js';
import { createApp } from './model/app.js';
import * as B from './model/boxes.js';
import { ui, ctx, PLACES, stack, wide, can, nextFrame, fail } from './native/ui.js';
import { listScreen, rows, filter } from './native/boxes.js';
import { boxScreen, snapsScreen, portsScreen } from './native/box.js';
import { filesScreen, fileScreen } from './native/files.js';
import { termScreen, leave, leaveAll } from './native/term.js';
import { imagesScreen, imageScreen } from './native/images.js';
import { settingsScreen, usageScreen, hostScreen } from './native/settings.js';
import { sheetTpl, openSheet, remember } from './native/sheets.js';
import('./native/card.js').catch(() => {}); // the card beside the view: a card that can't load costs the card, not the view

const app = createApp();
ctx.app = app;

let queued = false;
function paint() {
  if (queued) return;
  queued = true;
  nextFrame(() => { queued = false; draw(); });
}
ctx.paint = paint;

const ROOTS = { boxes: listScreen, images: imagesScreen, settings: settingsScreen };
const TABS = [['boxes', 'Sandboxes', 'box'], ['images', 'Images', 'archive'], ['settings', 'Settings', 'gear']];
const SCREENS = { box: boxScreen, snaps: snapsScreen, ports: portsScreen, files: filesScreen, file: fileScreen, term: termScreen, image: imageScreen, usage: usageScreen, host: hostScreen };
const keyOf = (s, i) => `${i}:${s.kind}:${s.id || ''}:${s.path || ''}${s.eid || ''}`;
const drawn = (list) => repeat(list, (s) => keyOf(s, list.indexOf(s)), (s) => SCREENS[s.kind](s));

// pop: the person went back to `depth` of the place's screens over its root;
// the ones above leave (a terminal's shell ends with it).
function pop(place, depth) {
  const st = ui.stacks[place];
  st.splice(Math.max(0, depth)).forEach(leave);
  ui.err = '';
  const t = st[st.length - 1];
  if (t && t.kind === 'files') app.browse(t.id, t.path); // back to a directory: read it again
  paint();
}

const go2 = (place) => { ui.place = place; ui.err = ''; paint(); };
const badge = (n) => (n ? String(n) : nothing);

// placesRow: an iPad's places, one row of chips over the first column: whose sandboxes, the images, the settings.
function placesRow() {
  const all = rows();
  const options = [...B.filters(all, true), ...TABS.slice(1).map(([value, label, icon]) => ({ value, label, icon }))];
  const pick = (v) => { if (v === 'mine' || v === 'all') { ui.filter = v; go2('boxes'); } else go2(v); };
  return html`<picker style=${can.chips() ? 'chips' : 'segmented'} value=${ui.place === 'boxes' ? filter(all) : ui.place} options=${options} @change=${(e) => pick(e.value)}/>`;
}

function layout() {
  const operator = app.operator;
  if (!operator) ui.place = 'boxes';
  const st = stack();
  ctx.selected = wide() && st[0] ? st[0].id : '';
  if (wide()) {
    const places = operator ? placesRow() : nothing;
    return html`<split detail=${st.length > 0} @close=${() => pop(ui.place, 0)}>
      ${ROOTS[ui.place](places)}
      ${st.length ? html`<nav @pop=${(e) => pop(ui.place, Number(e.depth) || 1)}>${drawn(st)}</nav>`
        : ui.place === 'settings' && app.ops ? usageScreen()
        : html`<screen title="" style="scroll"><empty icon=${TABS.find((t) => t[0] === ui.place)[2]} title=${ui.place === 'images' ? 'Choose an image' : 'Choose a sandbox'}/></screen>`}
    </split>`;
  }
  const nav = (place) => html`<nav @pop=${(e) => pop(place, (Number(e.depth) || 1) - 1)}>${ROOTS[place]()}${drawn(ui.stacks[place])}</nav>`;
  if (!operator) return nav('boxes');
  const failed = app.images().filter((im) => im.built && im.built.state === 'error').length;
  return html`<tabs style="bar" selected=${ui.place} @change=${(e) => go2(e.key)}>
    ${TABS.map(([key, title, icon]) => html`<tab key=${key} title=${title} icon=${icon} badge=${key === 'images' ? badge(failed) : nothing}>${nav(key)}</tab>`)}
  </tabs>`;
}

// loading: who the person is isn't known yet (nothing kept from before).
const loading = () => html`<screen title="Sandboxes" style="list" large><list style="plain">${app.err
  ? html`<notice tone="danger" title="The sandboxes can't be reached" text=${app.err}>${can.notice() ? html`<button icon="refresh" @tap=${() => app.load()}>Try again</button>` : nothing}</notice>`
  : html`<section>${Array.from({ length: 5 }, () => html`<skeleton kind="row"/>`)}</section>`}</list></screen>`;

let meta = '';
function draw() {
  render(app.me ? html`${layout()}${sheetTpl()}` : loading());
  if (!app.me) return;
  // the tile's badge and mark in the app's navigator: how many of yours run, and whether something works in one
  const mine = rows().filter((r) => r.here && r.state === 'running');
  const m = { badge: mine.length ? String(mine.length) : null, live: mine.some((r) => r.execs) ? 'work' : null };
  if (JSON.stringify(m) !== meta) { meta = JSON.stringify(m); try { native.meta(m); } catch { /* no app */ } }
  try { native.saveState({ place: ui.place, filter: ui.filter, stacks: Object.fromEntries(PLACES.map((p) => [p, untilTerm(ui.stacks[p])])) }); } catch { /* too big, no app */ }
}
// what a restart comes back to: the screens under a terminal (its shell is gone)
const untilTerm = (st) => { const i = st.findIndex((s) => s.kind === 'term'); return (i < 0 ? st : st.slice(0, i)).map(({ kind, id, path }) => ({ kind, id, path })); };

// go: an address — a place, one of your sandboxes over the list, or the new
// sandbox sheet; anything else leaves the view where it is.
export function go(hash) {
  const [k, id] = String(hash || '').replace(/^#/, '').split('=');
  if (!['mine', 'ops', 'images', 'settings', 'new'].includes(k)) return false;
  ui.place = k === 'images' || k === 'settings' ? k : 'boxes';
  stack().splice(0).forEach(leave);
  ui.sheet = null; ui.err = '';
  if (k === 'mine' || k === 'ops') { ui.filter = k === 'ops' ? 'all' : 'mine'; ui.query = ''; }
  if (id && (k === 'mine' || k === 'ops')) stack().push({ kind: 'box', id: decodeURIComponent(id) });
  if (k === 'new') wantNew = true;
  settle();
  paint();
  return true;
}
let wantNew = false; // #new before the manager answered: the sheet opens once it can be filled
function settle() {
  if (wantNew && app.hello && app.me) { wantNew = false; if (!app.createForm({}).cant) openSheet('create'); }
}

// load reads everything again; what is on its way or worked in is looked at sooner.
let timer = null;
async function load() {
  await app.load();
  settle();
  const st = ui.stacks.boxes;
  const s = st.find((x) => x.kind === 'box');
  if (s && app.mySandbox(s.id)) await app.lookAt(s.id);
  if (!app.err) native.store?.set('kept', app.kept()).catch(() => {});
  clearTimeout(timer);
  const soon = [...(app.mine || []), ...((app.ops && app.ops.sandboxes) || [])].some((x) => B.moving(x.state)) || ((app.ops && app.ops.images) || []).some((b) => b.state === 'building');
  timer = setTimeout(tick, soon ? 3000 : 20000);
}
// while the tile is on screen it follows the manager; hidden, it rests
function tick() {
  if ((globalThis.document?.visibilityState ?? 'visible') === 'visible' && !ui.busy) load().catch(() => {});
  else timer = setTimeout(tick, 20000);
}
ctx.refresh = async () => { ui.refreshing = true; paint(); try { await load(); } catch (e) { fail(e); } ui.refreshing = false; paint(); };

app.on(paint);
const was = native.state;
if (!go(globalThis.location?.hash) && was && was.stacks) {
  ui.place = PLACES.includes(was.place) ? was.place : 'boxes';
  ui.filter = was.filter || '';
  for (const p of PLACES) ui.stacks[p] = (was.stacks[p] || []).filter((s) => SCREENS[s.kind]);
  const t = stack()[stack().length - 1];
  if (t && t.kind === 'files') app.browse(t.id, t.path);
}
globalThis.addEventListener?.('hashchange', () => go(globalThis.location.hash));
globalThis.addEventListener?.('pagehide', leaveAll);
native.on('changed', () => { if (!ui.busy) load().catch(() => {}); });
native.on('width', paint);
paint();
(async () => {
  try { remember(await native.store?.get('create')); app.restore(await native.store?.get('kept')); settle(); } catch { /* nothing kept */ }
  await load();
})();

export { app };
