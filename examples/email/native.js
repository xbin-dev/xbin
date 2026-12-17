// examples/email/native.js — the email demo as a native screen for the xbin
// app (docs/native.md): the same facts as index.html, from the backend's
// GET /card (the card's read, kept and revalidated the same way) — today's events read from apps/calendar (or why they can't
// be), and whether the IMAP password is in the vault. Thin on purpose: the
// demo is about the backend.
//
// Its card on the app's mobile screens is card.js (xbin.json "mobile"),
// imported here so a runtime opened for the whole tile draws the card too.
import { html, render, repeat, native, nothing } from '/vendor/xb-native.js';
import { cachedApi, peekCached } from '/vendor/bx-kit.js';
import './card.js';

let s = null, err = '';

async function load() {
  try { s = (await cachedApi('/card')).data; err = ''; } catch (e) { err = String(e.message ?? e); }
  paint();
}
const calendar = (c) => (c.state === 'ok'
  ? (c.events.length ? repeat(c.events, (e) => e.id, (e) => html`<row title=${e.title} detail=${e.time || 'all day'} mono="detail"/>`)
    : html`<empty icon="calendar" title="Nothing today"/>`)
  : html`<notice tone="warn" text=${c.state === 'refused'
    ? 'apps/email may read apps/calendar once the owner approves its grant: the grants panel, or bx grant apps/email apps/calendar:reader.'
    : `apps/calendar didn't answer${c.status ? ` (${c.status})` : ''}.`}/>`);
const paint = () => render(html`
  <screen title="email" style="form" refreshable @refresh=${load}>
    ${err ? html`<section><notice tone="danger" text=${err}/></section>` : nothing}
    <section title="Inbox (demo)" footer="No mail: this demo shows one tile reading another's API, and a secret kept in its vault.">
      <row title="IMAP password" detail=${s ? (s.imap.configured ? 'set' : 'not set') : '…'} tone=${s && !s.imap.configured ? 'warn' : undefined}
        subtitle=${s && !s.imap.configured ? 'bx vault set apps/email imap-pass' : undefined} mono="subtitle"/>
    </section>
    <section title="Today from apps/calendar">
      ${s ? calendar(s.calendar) : html`<progress label="loading…"/>`}
    </section>
  </screen>`);

native.on('changed', load);   // the backend follows apps/calendar's bus and says so
s = (await peekCached('/card'))?.data ?? null;   // the card's kept copy, when there is one
paint();   // at once: the app wants a tree before the backend answers
load();
