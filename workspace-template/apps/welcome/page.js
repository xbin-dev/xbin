/**
 * page.js — which of the welcome tile's two views shows (D328): one thing at
 * a time, never both.
 *
 *   the showcase        the tour (intro.js) alone, centred, stopped until
 *                       the person starts it — on a first visit, and when
 *                       they ask for it again
 *   the working parts   the notes (notes.js), with "Watch the showcase
 *                       again" in their bar — once the showcase was watched
 *                       to its end or skipped, and on every visit after
 *
 * "Watched or skipped" is remembered per person in the tile's own prefs
 * (key "tour", PUT /api/xbin/prefs/tour through xbin.fetch: the person's bucket for
 * this tile, the same on every device they use; docs/protocol/workspace.md
 * §Preferences): {"done": "ended" | "skipped", "at": <ISO time>}. A link to
 * a note (#rbac, #storage/kv) opens the working parts whatever it says. The
 * switch is a plain replacement with a short fade (none under reduced motion).
 */
import { tour } from './intro.js';
import { noteInHash } from './notes.js';

const PREFS = '/api/xbin/prefs', PREF = `${PREFS}/tour`;
const body = document.body;
const again = document.querySelector('[data-again]');
let record = null;

// xbin.fetch: the person's own bucket for this tile (the client is in every tile's page; a bare fetch elsewhere)
const xfetch = (url, init) => (window.xbin?.fetch ? window.xbin.fetch(url, init) : fetch(url, { credentials: 'same-origin', ...init }));

// (the whole bucket, {} when empty: one key's GET answers a first visit 404, which a browser logs as an error)
async function readRecord() {
  try {
    const r = await Promise.race([xfetch(PREFS), new Promise((res) => setTimeout(() => res(null), 2500))]);
    if (!r || !r.ok) return null; // (anything but an answer: as if new — the showcase is only offered again)
    const v = (await r.json())?.tour;
    return v && (v.done === 'ended' || v.done === 'skipped') ? v : null;
  } catch { return null; }
}
// what the person did with the showcase: watched to its end, or skipped it — a skip never overwrites an end
function writeRecord(done) {
  if (record?.done === 'ended' || record?.done === done) return;
  record = { done, at: new Date().toISOString() };
  xfetch(PREF, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(record) }).catch(() => {});
}

function show(view, focus) {
  const was = body.dataset.view;
  if (was === view) return;
  body.dataset.view = view;
  if (view === 'parts') tour.reset();
  if (was) scrollTo(0, 0);
  focus?.focus({ preventScroll: true });
}

// "N seconds", from the tour's own length (sceneLengths), in the way back
function seconds(n) {
  if (!n) return;
  for (const el of document.querySelectorAll('[data-secs]')) el.textContent = `, ${n} seconds`;
  for (const el of document.querySelectorAll('[data-secs-short]')) el.textContent = `, ${n} s`;
  again.setAttribute('aria-label', `Watch the showcase again, ${n} seconds`);
}
seconds(tour.seconds);

document.addEventListener('welcome-tour', (e) => {
  const { what } = e.detail;
  if (what === 'length') seconds(e.detail.seconds);
  else if (what === 'ended') writeRecord('ended');
  else if (what === 'skip') { writeRecord('skipped'); show('parts', document.querySelector('welcome-notes h1')); }
  else if (what === 'on') show('parts', document.querySelector('welcome-notes h1'));
});
// the showcase again: it plays from its first scene (stills, under reduced motion), Next under the stage
again.addEventListener('click', () => {
  show('showcase', document.querySelector('#tour [data-next]'));
  tour.jump(0);
});
addEventListener('hashchange', () => { if (noteInHash()) show('parts'); });

if (noteInHash()) {
  show('parts');
  readRecord().then((r) => { record = r; });
} else {
  readRecord().then((r) => { record = r; show(r ? 'parts' : 'showcase'); });
}

// The way on to the app, for a phone's browser inside the shell: settings → Devices → Add a device there has "Open the xbin
// app on this phone" (D276). Never in the app itself, which shows this page bare, and not on a desk (D278).
const onPhone = document.getElementById('onphone');
if (onPhone) {
  const mq = matchMedia('(pointer: coarse) and (max-width: 820px)');
  const shown = () => { onPhone.hidden = !(window.parent !== window && mq.matches); };
  mq.addEventListener('change', shown);
  shown();
}
