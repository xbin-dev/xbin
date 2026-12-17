// card-schedule — a team's schedule as a card of a mobile screen (D350's
// second round): what's on today as an `agenda` — the times the app formats
// in the reader's locale and keeps current (`at`, `format`), the titles
// left-aligned and tappable — the next days under a word before the time
// (`label`), an all-day line with no time; each line opening its day,
// starting a meeting (a call heard back with @done), or opening its page
// outside the workspace (`link`, behind `action.link`); "Hold {time}" with
// the next free slot the app formats (`labelAt`; the backend picks the slot
// again when it is tapped, so a kept copy never holds a stale one).
import { html, widget, native } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let s = null;
let said = '';
async function load() { s = await selfApi('/schedule'); paint(); native.ready(); }
function paint() {
  if (!s) { widget(html`<skeleton kind="row"/>`); return; }
  const links = native.supports('action.link');
  const today = s.today.map((e) => ({ at: e.at, format: e.soon ? 'relative' : 'time', title: e.title, detail: e.where, tone: e.tone,
    action: e.live ? { call: { path: `/meetings/${e.id}/start`, then: 'refresh' } } : { open: `day=${e.day}` } }));
  const later = s.later.map((e) => ({ label: e.label, at: e.at, format: e.at && e.label ? 'time' : e.at ? 'date' : undefined, title: e.title,
    detail: e.where, action: e.url && links ? { link: e.url } : { open: `day=${e.day}` } }));
  widget(html`<stack gap="s">
    <agenda hour12=${true} rows=${today} @done=${(e) => { said = e.ok ? 'Started: the room is open' : 'Couldn\'t start it'; paint(); }}/>
    ${said ? html`<text style="footnote" tone="ok">${said}</text>` : ''}
    <agenda rows=${later}/>
    <stack axis="h" gap="s" align="center">
      <button style="filled" size="s" icon="clock" labelAt=${s.slot} action=${{ call: { path: '/hold', then: 'refresh' } }}>${'Hold {time}'}</button>
      <spacer/>
      <button style="plain" size="s" action=${{ web: '' }}>All</button>
    </stack>
  </stack>`);
}
native.on('refresh', load);   // an action's then: 'refresh'
paint();
load();
