// examples/email/card.js — the email demo's card on the xbin app's mobile
// screens (xbin.json "mobile": {"screen": "./card.js"}; docs/native.md §The
// control kit, D350). native.js imports it, so a runtime opened for the
// whole tile draws the card too.
//
// The demo has no mail: it shows one tile reading another's API (today's
// events, read from apps/calendar by this tile's backend with its own
// identity — a grant that waits for the owner's approval until it is
// given) and a secret in its vault (the IMAP password, set or not). The
// card says both: today's events, or why they can't be read; whether the
// password is set, opening the page that says how to set it.
//
// One read, GET /card, kept in the store and revalidated under its ETag;
// ready() once it shows real data. It reloads when the backend says
// something changed (it follows apps/calendar's bus and calls TileChanged)
// and when the screen is pulled. An app before the kit's cards gets no card
// from it — the app's own — and it reads nothing there.
import { html, widget, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';

const PATH = '/card';
const GRACE = 30 * 60 * 1000;   // an event that started this long ago is still listed

let s = null;        // GET /card: {imap: {configured}, calendar: {state, status?, error?, day, events}}
let failed = '';
let told = false;
let shown = 'null';  // the card state last sent, as JSON ('null': the tree shows)
const state = (st) => { const k = JSON.stringify(st); if (k !== shown) { shown = k; native.cardState(st); } };

async function load() {
  try {
    s = (await cachedApi(PATH)).data;
    failed = '';
  } catch (e) {
    if (!s) failed = String(e.message ?? e);
  }
  paint();
  if (s && !told) { told = true; native.ready(); }
}

// the calendar's part: what it says when it can't be read — in full where
// the box holds three lines of it, else the gist
function refusal(c, roomy) {
  if (c.state === 'refused') {
    return roomy ? 'Waiting for the owner to approve apps/email reading apps/calendar (the grants panel, or bx grant apps/email apps/calendar:reader).'
      : 'Waiting for the owner to approve its grant on apps/calendar.';
  }
  return `apps/calendar didn't answer${c.status ? ` (${c.status})` : ''}: is it installed and running?`;
}

const imapRow = (imap) => ({ label: 'IMAP password', value: imap?.configured ? 'Set' : 'Not set',
  tone: imap?.configured ? 'ok' : 'warn', action: { web: '' } });

export function paintCard() {
  if (!s) {
    state(failed ? { state: 'error', text: `Couldn't read apps/email: ${failed}` } : { state: 'loading' });
    widget(html`<stack gap="s"><skeleton kind="text" lines="2"/><skeleton kind="row"/></stack>`);
    return;
  }
  state(null);
  const box = native.card ?? (native.widgetSize === 'wide' ? { span: 4, rows: 3 } : { span: 2, rows: 3 });
  const c = s.calendar ?? { state: 'unreachable', events: [] };
  const now = Date.now();
  const events = (c.events ?? []).filter((e) => !e.at || e.at >= now - GRACE);
  if (box.span <= 2) {
    // small: how many events today and the next one, or the grant it waits
    // for; the password's state in words
    const first = events.find((e) => e.at) ?? events[0];
    widget(html`<stack gap="s">
      ${c.state !== 'ok' ? html`<text style="subheadline" tone="warn" lines="3">${c.state === 'refused' ? 'Waits for a grant to read apps/calendar' : "apps/calendar doesn't answer"}</text>`
        : first ? html`<stack gap="none">
            <text style="footnote" tone="muted" lines="1">${`${events.length} today in apps/calendar`}</text>
            <text style="headline" lines="1">${first.title}</text>
            <stack axis="h" gap="xs">${first.at ? html`<time at=${first.at} format="time" style="subheadline"/>` : html`<text style="subheadline">${first.time || 'all day'}</text>`}
              ${first.at ? html`<time at=${first.at} style="subheadline" tone="accent"/>` : nothing}</stack>
          </stack>`
        : html`<text style="subheadline" tone="muted">Nothing more today in apps/calendar</text>`}
      <text style="footnote" tone=${s.imap?.configured ? 'ok' : 'warn'}>${s.imap?.configured ? 'IMAP password set' : 'No IMAP password'}</text>
    </stack>`);
    return;
  }
  // wide: today's events as read from apps/calendar (as many as the box
  // holds), or the grant it waits for; the password's state
  // (at a large text size: the box the card grows to, grownHeight, where every line is textScale taller —
  // docs/native.md §Cards)
  const k = Number(box.textScale) > 1 ? Number(box.textScale) : 1;
  const h = Number(box.grownHeight) || (box.height ?? (Number(box.rows) || 3) * 52 - 52);
  const fit = box.rows === 'auto' ? 8 : Math.max(1, Math.floor((h - 70 * k) / (27 * k)));
  const listed = events.slice(0, fit);
  widget(html`<stack gap="s">
    <group title=${c.state === 'ok' && events.length > listed.length ? `Today in apps/calendar: ${listed.length} of ${events.length}` : 'Today in apps/calendar'}
        tone=${c.state === 'ok' ? undefined : 'warn'}>
      ${c.state !== 'ok' ? html`<text style="footnote">${refusal(c, h >= 130 * k)}</text>`
        : listed.length ? html`<kv rows=${listed.map((e) => ({ label: e.time || 'all day', value: e.title }))}/>`
        : html`<text style="subheadline" tone="muted">Nothing more today</text>`}
    </group>
    <kv rows=${[imapRow(s.imap)]}/>
  </stack>`);
}
const paint = paintCard;

if (native.supports('cards')) {
  native.on('card', paint);
  native.on('widgetsize', paint);
  native.on('changed', load);
  native.on('refresh', load);
  const kept = await peekCached(PATH);
  if (kept) s = kept.data;
  paint();
  if (s) { told = true; native.ready(); }   // a kept answer is real data too
  load();
}
