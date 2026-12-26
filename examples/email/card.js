// examples/email/card.js — the inbox's card on the xbin app's mobile screens (xbin.json "mobile"; docs/native.md
// "Build a card"): how many letters wait, the newest of them (each opens in the tile), New message, and what the
// calendar has next today. native.js imports it, so a runtime opened for the whole tile draws the card too.
//
// One read, GET /card: kept on the phone and drawn at once, then asked for again under its ETag (an unchanged answer
// is a 304). It is asked again when the backend says something changed: a letter, or an event in apps/calendar, whose
// bus this tile's backend follows. An app from before the kit's cards shows its own card for the tile.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';

const PATH = '/card';
let s = null;        // {mail: {unread, latest: [letter]}, imap: {configured}, calendar: {state, events: [{title, time, at?}]}}
let failed = '';
let state = 'null';  // the card state last sent, as JSON ('null': the tree shows)
const say = (st) => { const k = JSON.stringify(st); if (k !== state) { state = k; native.cardState(st); } };

async function load() {
  try { s = (await cachedApi(PATH)).data; failed = ''; } catch (e) { failed = String(e.message ?? e); }
  paint();
  if (s) native.ready();
}

// what is next in today's calendar, on a line; or why it can't be read
function next(c) {
  if (c?.state === 'refused') return html`<text style="footnote" tone="warn" lines="1">apps/calendar: waiting for approval</text>`;
  if (c?.state !== 'ok') return html`<text style="footnote" tone="warn" lines="1">apps/calendar does not answer</text>`;
  const e = c.events.find((x) => x.at && x.at >= Date.now() - 30 * 60000) ?? c.events.find((x) => !x.at);
  if (!e) return html`<text style="footnote" tone="muted" lines="1">Nothing more today</text>`;
  return html`<stack axis="h" gap="xs"><icon name="calendar" tone="muted"/>
    ${e.at ? html`<time at=${e.at} format="time" style="footnote" tone="muted"/>` : nothing}<text style="footnote" lines="1">${e.title}</text></stack>`;
}

function paint() {
  if (!s) {
    say(failed ? { state: 'error', text: failed } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="row"/><skeleton kind="row"/></stack>`);
    return;
  }
  say(null);
  const box = native.card ?? { span: 2, rows: 3, height: 104 };
  const { unread = 0, latest = [] } = s.mail ?? {};
  const count = html`<text style="headline" lines="1">${unread ? `${unread} unread` : 'All read'}</text>`;
  if (box.span <= 2) {
    const l = latest[0];
    widget(html`<stack gap="xs">${count}
      ${l ? html`<text style="footnote" tone="muted" lines=${box.rows > 2 ? 2 : 1}>${`${l.from.name}: ${l.subject}`}</text>` : nothing}
      ${box.rows > 2 ? next(s.calendar) : nothing}</stack>`);
    return;
  }
  // as many letters as the box holds, 44 points each, between the first line and the last (docs/native.md §Cards)
  const k = Number(box.textScale) > 1 ? box.textScale : 1;
  const tall = box.rows === 'auto' || box.rows > 5;
  const n = box.rows === 'auto' ? 3 : Math.max(1, Math.floor(((box.grownHeight ?? box.height ?? 156) - (tall ? 100 : 66) * k) / (44 * k)));
  widget(html`<stack gap="s">
    <stack axis="h" gap="s" align="center">${count}<spacer/>
      <button style="filled" size="s" icon="compose" action=${{ open: 'new' }}>New</button></stack>
    <stack gap="xs"><agenda rows=${latest.slice(0, n).map((l) => ({ at: l.at, format: Date.now() - l.at < 864e5 ? 'time' : 'date', title: l.from.name, detail: l.subject,
      tone: l.unread ? 'accent' : undefined, action: { open: `m=${l.id}` } }))}/>
      ${next(s.calendar)}</stack>
    ${tall ? html`<kv rows=${[{ label: 'IMAP password', value: s.imap?.configured ? 'Set' : 'Not set', tone: s.imap?.configured ? 'ok' : 'warn' }]}/>` : nothing}
  </stack>`);
}

if (native.supports('cards')) {
  for (const what of ['card', 'widgetsize']) native.on(what, paint);
  for (const what of ['changed', 'refresh']) native.on(what, load);
  const kept = await peekCached(PATH);
  if (kept) s = kept.data;
  paint();
  load();
}
