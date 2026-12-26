// A month that shows what is on, small pictures in rows, fields for code: for
// the UI tests (XbinUxExtrasTests) and hack/xb-extras.test.mjs. What the tile
// heard is on every screen, newest first.
import { html, render, nothing } from '/vendor/xb-native.js';

let heard = [], page = '';
const hear = (words) => { heard = [words, ...heard].slice(0, 6); paint(); };
const Heard = () => html`<text style="caption" tone="muted">${`Heard: ${heard.join(' | ') || 'nothing'}`}</text>`;

// ── the month: each one's days come a moment after it is turned to
const ON = {
  '2027-03': [{ day: '2027-03-04', count: 1, label: 'Dentist' }, { day: '2027-03-11', count: 3, label: '3 events' }, { day: '2027-03-18', count: 2, tone: 'warn', label: '2 to confirm' },
    { day: '2027-03-25', count: 1, tone: 'danger', label: 'A holiday' }, { day: '2027-03-25', count: 7, tone: 'ok', label: '7 birthdays' }],
  '2027-04': [{ day: '2027-04-08', count: 2, tone: 'ok', label: '2 birthdays' }],
  '2027-05': [{ day: '2027-05-08', count: 1, label: 'Moving house' }],
};
let day = '2027-03-11', month, days = ON['2027-03'];
const fetchDays = (m) => setTimeout(() => { days = ON[m] ?? []; hear(`days ${m}`); }, 50);
const Month = () => html`
  <screen title="Month" style="list" large=${false}>
    <toolbar place="bottom">
      <button label="Back to March" @tap=${() => { day = '2027-03-11'; month = '2027-03'; fetchDays(month); paint(); }}/>
      <button label="8 May" @tap=${() => { day = '2027-05-08'; paint(); }}/>
    </toolbar>
    <field kind="date" calendar value=${day} month=${month} days=${days} @month=${(e) => { month = e.value; hear(`month ${month}`); fetchDays(month); }} @change=${(e) => { day = e.value; hear(`day ${day}`); }}/>
    <list style="plain"><section>${Heard()}</section></list>
  </screen>`;

// ── rows: there, no picture, one that is gone, by the small copy, by the picture where the small copy is gone
const ROWS = [
  { title: 'red.png', picture: { src: 'red.png' } }, { title: 'notes.md', icon: 'doc' }, { title: 'gone.png', icon: 'photo', picture: { src: 'gone.png' } },
  { title: 'inside', level: 0, open: true, icon: 'folder' }, { title: 'inside.png', level: 1, picture: { src: 'gone.png', low: 'red.png' } },
  { title: 'Lamp', subtitle: 'Brass', picture: { src: 'red.png', low: 'gone.png' } }, { title: 'Budget', subtitle: 'No picture', icon: 'doc', picture: {} },
  { title: 'Kettle', subtitle: 'Steel', text: 'One litre, and it whistles. It comes in three colours, and one of them is this one.', picture: { src: 'red.png' }, unread: true }];
const Rows = () => html`<screen title="Pictures" style="list" large=${false}><list style="plain">
  ${ROWS.map((r) => html`<row title=${r.title} subtitle=${r.subtitle ?? nothing} text=${r.text ?? nothing} icon=${r.icon ?? nothing} picture=${r.picture ?? nothing} level=${r.level ?? nothing}
    open=${r.open ?? nothing} unread=${r.unread ?? nothing} @tap=${() => hear(`row ${r.title}`)}/>`)}</list>${Heard()}</screen>`;

// ── code: a line and a script, with keys
const v = { line: '', script: '' };
let put = null, puts = 0;
const key = (to, label, spoken, text, after) => html`<button spoken=${spoken} @tap=${() => { put = { to, id: `p${++puts}`, text, after }; paint(); }}>${label}</button>`;
const Keys = (to) => html`<toolbar>${key(to, 'Tab', 'Tab key', '\t')}${key(to, '(', 'Brackets', '(', ')')}${key(to, '{', 'Braces', '{', '}')}${key(to, '"', 'Quotes', '"', '"')}</toolbar>`;
const Field = (k, label, kind) => html`<field label=${label} kind=${kind} mono maxLines="0" minLines="6" value=${v[k]} insert=${put?.to === k ? { id: put.id, text: put.text, after: put.after } : nothing}
  @input=${(e) => { v[k] = e.value; paint(); }}>${Keys(k)}</field>`;
const Code = () => html`<screen title="Code" style="form"><section>${Field('line', 'Condition', 'text')}</section><section>${Field('script', 'Script', 'multiline')}</section></screen>`;

const PAGES = { month: Month, rows: Rows, code: Code };
const paint = () => render(html`
  <nav @pop=${() => { page = ''; paint(); }}>
    <screen title="Extras" style="list"><section>
      <button label="Month" @tap=${() => { page = 'month'; paint(); }}/>
      <button label="Pictures" @tap=${() => { page = 'rows'; paint(); }}/>
      <button label="Code" @tap=${() => { page = 'code'; paint(); }}/>
    </section></screen>
    ${page ? PAGES[page]() : nothing}
  </nav>`);
paint();
