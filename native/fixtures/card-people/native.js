// card-people — an on-call rota's card on a mobile screen (D350): who is on
// call (a large avatar with its picture), until when (time, the reader's
// own format), the next ones (avatars with initials on their tints), the
// facts with actions — the phone copied, a page sent after a confirmation
// and heard back (@done) — a stat of open pages the tile answers itself
// (@tap), another whose call it hears back, and a row that acknowledges.
import { html, render, widget, native, repeat } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let r = null;
let note = '';
async function load() { r = await selfApi('/rota'); paint(); native.ready(); }
function paint() {
  render(html`<screen title="On call" style="list"><section>
    ${r ? repeat(r.next, (p) => p.name, (p) => html`<row title=${p.name} subtitle=${p.from}/>`) : html`<progress/>`}
  </section></screen>`);
  if (!r) { widget(html`<skeleton kind="row"/>`); return; }
  const small = (native.card?.span ?? 2) < 4;
  const who = html`<stack axis="h" gap="s" align="center">
    <avatar name=${r.now.name} src=${r.now.photo} size=${small ? 'm' : 'l'}/>
    <stack gap="none">
      <text style="headline" lines="1">${r.now.name}</text>
      <stack axis="h" gap="xs"><text style="footnote" tone="muted">until</text><time at=${r.now.until} format=${small ? 'date' : 'datetime'} style="footnote" tone="muted"/></stack>
    </stack>
  </stack>`;
  const facts = html`<kv rows=${[
    { label: 'Phone', value: r.now.phone, mono: true, action: { copy: r.now.phone } },
    { label: 'Page', value: 'Send', tone: 'warn', action: { call: { method: 'POST', path: '/page', body: { who: r.now.name }, confirm: { title: `Page ${r.now.name}?`, message: 'Their phone rings until they acknowledge.', label: 'Page', destructive: false } } } },
  ]} @done=${(e) => { note = e.ok ? 'Paged' : 'The page failed'; paint(); }}/>`;
  if (small) { widget(html`<stack gap="s">${who}${facts}</stack>`); return; }
  widget(html`<stack gap="s">
    ${who}
    <grid columns="2" gap="s">
      <stat label="Open pages" value=${r.open} action=${{ open: 'pages' }} @tap=${() => { note = 'Showing the open pages'; paint(); }}/>
      <stat label="Last handover" value=${r.handover} action=${{ call: { method: 'PATCH', path: '/handover', body: { seen: true } } }} @done=${(e) => { note = e.ok ? 'Handover read' : 'Not saved'; paint(); }}/>
    </grid>
    ${facts}
    <row title="Acknowledge" subtitle=${note || 'Stops the page for everyone'} icon="check" action=${{ call: { path: '/ack', then: 'refresh' } }} @done=${(e) => { note = e.ok ? 'Acknowledged' : 'Not acknowledged'; paint(); }}/>
    <stack axis="h" gap="xs" align="center">
      <text style="caption" tone="muted">Next</text>
      ${repeat(r.next, (p) => p.name, (p) => html`<avatar name=${p.name} size="s" tone=${p.tone}/>`)}
      <spacer/><time at=${r.next[0].from} format="date" style="caption" tone="muted"/><time at=${r.next[0].from} format="time" style="caption" tone="muted"/>
    </stack>
  </stack>`);
}
native.on('card', paint);
native.on('refresh', load);
paint();
load();
