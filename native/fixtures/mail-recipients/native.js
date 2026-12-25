// mail-recipients — choosing whom: tokens in every tone with a picture, an
// icon or neither, what is typed and whom it may be (`suggestions`), a paste
// taken apart into one `add` each, phone numbers from the contacts, labels.
import { html, render } from '/vendor/xb-native.js';
import { selfApi } from '/vendor/bx-kit.js';

let to = [], query = '', found = [], asked = 0, open = '';
let phones = [{ id: 'p1', text: '+48 601 202 303', icon: 'phone' }], typing = '';
let labels = ['Travel', 'Receipts'], label = '';
const TONE = { 'ada@analytical.example': 'accent', 'grace@navy.example': 'ok', 'alan@bletchley.example': 'warn', 'joan@bletchley.example': 'muted', 'bob at engine': 'danger' };
const token = (text, name) => ({ id: text, text: name || text, detail: text, tone: TONE[text] ?? undefined,
  ...(name ? { avatar: { name, tone: TONE[text] ?? 'accent', ...(text.startsWith('ada') ? { src: 'people/ada.jpg' } : {}) } } : {}) });

async function look(q) {
  const n = ++asked;
  const r = q.length > 1 ? await selfApi(`/people?q=${encodeURIComponent(q)}`) : [];
  if (n === asked) { found = r; paint(); }
}

const paint = () => render(html`
  <screen title="New message" style="form">
    <section footer="A comma, a semicolon or return ends one.">
      <tokenfield label="To" kind="email" contacts="email" focus="new" value=${to} query=${query} placeholder="Name or address"
        error=${to.some((t) => t.tone === 'danger') ? 'One of them is no address' : ''}
        suggestions=${found.map((p) => ({ value: p.address, label: p.name, detail: p.address, avatar: { name: p.name, tone: p.tone, src: p.src } }))}
        @input=${(e) => { query = e.value; paint(); look(query); }}
        @add=${(e) => { const a = e.value || e.text; if (!to.some((t) => t.id === a)) to = [...to, token(a, e.value ? found.find((p) => p.address === a)?.name : e.name)]; paint(); }}
        @remove=${(e) => { to = to.filter((t) => t.id !== e.id); paint(); }}
        @tap=${(e) => { open = e.id; paint(); }} @focus=${(e) => { if (!e.value) { found = []; paint(); } }}/>
      <tokenfield label="Text to" kind="tel" contacts="tel" value=${phones} query=${typing} hint="Costs as a text message does"
        @input=${(e) => { typing = e.value; paint(); }} @add=${(e) => { phones = [...phones, { id: e.text, text: e.name || e.text, detail: e.text, ...(e.name ? { avatar: { name: e.name, tone: 'danger' } } : { icon: 'phone' }) }]; paint(); }}
        @remove=${(e) => { phones = phones.filter((t) => t.id !== e.id); paint(); }}/>
    </section>
    <section title="Labels">
      <tokenfield kind="text" placeholder="Add a label" value=${labels.map((l) => ({ id: l, text: l, icon: 'tag' }))} query=${label}
        suggestions=${[{ value: 'work', label: 'Work', icon: 'briefcase' }]}
        @input=${(e) => { label = e.value; paint(); }} @add=${(e) => { labels = [...labels, e.value || e.text]; paint(); }}
        @remove=${(e) => { labels = labels.filter((l) => l !== e.id); paint(); }}/>
      <tokenfield label="From" disabled value=${[{ id: 'me', text: 'me@analytical.example', avatar: { name: 'Ada Lovelace', tone: 'muted' } }]}/>
    </section>
    ${open ? html`<section><row title="Tapped" detail=${open}/></section>` : ''}
  </screen>`);

paint();
